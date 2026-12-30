package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/QinYangWang/brus/agent"
)

const (
	maxShellCaptureBytes    = 512 << 10
	maxPiBashTimeoutSeconds = 2147483647.0 / 1000.0
)

type BashToolDetails struct {
	ExitCode       int           `json:"exitCode"`
	DurationMS     int64         `json:"durationMs"`
	TimedOut       bool          `json:"timedOut,omitempty"`
	Aborted        bool          `json:"aborted,omitempty"`
	Truncated      bool          `json:"truncated,omitempty"`
	FullOutputPath string        `json:"fullOutputPath,omitempty"`
	Truncation     *piTruncation `json:"truncation,omitempty"`
}

type shellOutput struct {
	capture  func([]byte)
	mu       sync.Mutex
	buf      bytes.Buffer
	drop     int
	fullFile *os.File
	send     func(string)
}

func (w *shellOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.capture != nil {
		w.capture(p)
	}
	if w.fullFile != nil {
		_, _ = w.fullFile.Write(p)
	}
	keep := min(len(p), maxShellCaptureBytes-w.buf.Len())
	if keep > 0 {
		w.buf.Write(p[:keep])
	}
	w.drop += len(p) - keep
	if w.send != nil {
		w.send(string(p))
	}
	return len(p), nil
}

func sliceTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}

func piBashDescription() string {
	return fmt.Sprintf("Execute a bash command in the current working directory. Returns stdout and stderr. Output is truncated to last %d lines or %dKB (whichever is hit first). If truncated, full output is saved to a temp file. Optionally provide a timeout in seconds.", piDefaultMaxLines, piDefaultMaxBytes/1024)
}

func bashTool(opts Options) agent.Tool {
	type shellArgs struct {
		Command    string   `json:"command"`
		Background bool     `json:"background"`
		Workdir    string   `json:"workdir"`
		Cwd        string   `json:"cwd"`
		Timeout    *float64 `json:"timeout"`
	}
	classifyKind := func(a shellArgs) ShellClass {
		wd := a.Workdir
		if wd == "" {
			wd = a.Cwd
		}
		return ClassifyShellCommandInDir(a.Command, false, opts.WorkspaceRoot, wd)
	}
	return agent.Tool{
		Name:        "bash",
		Description: piBashDescription(),
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command": map[string]any{"type": "string", "description": "Shell command to execute"},
				"timeout": map[string]any{"type": "number", "description": "Timeout in seconds (optional, no default timeout)"},
			},
			"required": []string{"command"},
		},
		Replay:  agent.Never,
		Timeout: time.Duration(maxPiBashTimeoutSeconds*float64(time.Second)) + time.Minute,
		Classify: func(raw string) agent.Policy {
			var a shellArgs
			if json.Unmarshal([]byte(raw), &a) != nil || a.Background {
				return agent.Never
			}
			if classifyKind(a) == ShellReadOnly {
				return agent.Safe
			}
			return agent.Never
		},
		SandboxWrite: func(raw string) bool {
			var a shellArgs
			if json.Unmarshal([]byte(raw), &a) != nil {
				return false
			}
			kind := classifyKind(a)
			return kind == ShellWorkspaceWrite || (a.Background && kind == ShellReadOnly)
		},
		Guidelines: []string{"Use bash to run shell commands for builds, tests, and git; output is tail-truncated to 2000 lines or 50KB."},
		Execute: func(ctx context.Context, root, raw string, emit func(string)) (agent.ToolResult, error) {
			var a shellArgs
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return agent.ToolResult{}, err
			}
			if strings.TrimSpace(a.Command) == "" {
				return agent.ToolResult{}, errors.New("missing command")
			}
			h := runtimeHooks(ctx)
			if a.Background {
				if h.Start == nil {
					return agent.ToolResult{}, errors.New("background requires managed bash")
				}
				fwd := map[string]any{"command": a.Command}
				if a.Workdir != "" {
					fwd["workdir"] = a.Workdir
				} else if a.Cwd != "" {
					fwd["workdir"] = a.Cwd
				}
				if a.Timeout != nil {
					fwd["timeout"] = *a.Timeout
				}
				b, _ := json.Marshal(fwd)
				out, err := h.Start(ctx, root, string(b))
				if err != nil {
					return agent.ToolResult{Content: err.Error()}, err
				}
				return agent.ToolResult{Content: out}, nil
			}
			workdir := a.Workdir
			if workdir == "" {
				workdir = a.Cwd
			}
			started := time.Now()
			realRoot, realWorkdir, err := resolveShellWorkdir(root, workdir)
			if err != nil {
				return agent.ToolResult{}, err
			}
			sessionKey := shellSessionFromContext(ctx)
			trackCwd := sessionKey != "" && strings.TrimSpace(workdir) == ""
			if trackCwd {
				realWorkdir = savedSessionWorkdir(sessionKey, realRoot)
			}

			var timeout time.Duration
			if a.Timeout != nil {
				sec := *a.Timeout
				if math.IsNaN(sec) || math.IsInf(sec, 0) || sec <= 0 {
					return agent.ToolResult{}, errors.New("Invalid timeout: must be a finite number of seconds")
				}
				if sec > maxPiBashTimeoutSeconds {
					return agent.ToolResult{}, fmt.Errorf("Invalid timeout: maximum is %s seconds", strconv.FormatFloat(maxPiBashTimeoutSeconds, 'f', -1, 64))
				}
				timeout = max(time.Duration(sec*float64(time.Second)), time.Millisecond)
				if opts.MaxTimeout > 0 && timeout > opts.MaxTimeout {
					timeout = opts.MaxTimeout
				}
			} else if opts.DefaultTimeout > 0 {
				timeout = opts.DefaultTimeout
			} else if h.Capture != nil && h.Start == nil {
				timeout = 30 * time.Minute
			}

			var runCtx context.Context
			var cancel context.CancelFunc
			if timeout > 0 {
				runCtx, cancel = context.WithTimeout(ctx, timeout)
			} else {
				runCtx, cancel = context.WithCancel(ctx)
			}
			defer cancel()

			sf, ferr := os.CreateTemp("", "pi-bash-*.log")
			if ferr != nil {
				return agent.ToolResult{}, ferr
			}
			spillPath := sf.Name()
			_ = sf.Chmod(0o600)
			keepSpill := false
			defer func() {
				_ = sf.Close()
				if !keepSpill {
					_ = os.Remove(spillPath)
				}
			}()

			w := &shellOutput{capture: h.Capture, fullFile: sf, send: emit}
			var outcome shellExecOutcome
			tmpDir, terr := os.MkdirTemp("", "brus-cmd-*")
			if terr != nil {
				return agent.ToolResult{}, terr
			}
			defer func() { _ = os.RemoveAll(tmpDir) }()
			realTmp := tmpDir
			if resolved, rerr := filepath.EvalSymlinks(tmpDir); rerr == nil {
				realTmp = resolved
			}
			env := safeShellEnv(realTmp, realTmp)
			if shellBin, ok := ResolvePOSIXShell(); ok {
				script := a.Command
				sentinel := ""
				if trackCwd {
					sentinel = filepath.Join(realTmp, ".brus_cwd")
					script = wrapCommandWithCwdTrap(a.Command, sentinel)
				}
				cmd := exec.CommandContext(runCtx, shellBin, "-c", script)
				cmd.Dir = realWorkdir
				cmd.Env = env
				cmd.WaitDelay = osWaitDelay
				cmd.Stdout = w
				cmd.Stderr = w
				err = runManagedCmd(runCtx, cmd)
				if sentinel != "" {
					if rawCwd, rerr := os.ReadFile(sentinel); rerr == nil {
						outcome.finalDir = strings.TrimSpace(string(rawCwd))
					}
				}
			} else {
				outcome, err = runEmbeddedPOSIXShell(runCtx, realRoot, realWorkdir, realTmp, a.Command, env, false, w)
				if err == nil && outcome.exitCode != 0 {
					err = interpExitError{code: outcome.exitCode}
				}
			}

			resetNotice := ""
			if trackCwd && outcome.finalDir != "" {
				resetNotice = updateSessionWorkdir(sessionKey, realRoot, outcome.finalDir)
			}

			_ = sf.Sync()
			fullBytes, rerr := os.ReadFile(spillPath)
			if rerr != nil {
				fullBytes = w.buf.Bytes()
			}
			rawOut := string(fullBytes)
			tr := piTruncateTail(rawOut, piDefaultMaxLines, piDefaultMaxBytes)
			body := tr.Content
			if tr.Truncated {
				keepSpill = true
				fullOutput := "Full output: " + spillPath
				startLine := tr.TotalLines - tr.OutputLines + 1
				endLine := tr.TotalLines
				switch {
				case tr.LastLinePartial:
					lastLine := rawOut
					if idx := strings.LastIndexByte(rawOut, '\n'); idx >= 0 {
						lastLine = rawOut[idx+1:]
					}
					body += fmt.Sprintf("\n\n[Showing last %s of line %d (line is %s). %s]", piFormatSize(tr.OutputBytes), startLine, piFormatSize(len(lastLine)), fullOutput)
				case tr.TruncatedBy == "lines":
					body += fmt.Sprintf("\n\n[Showing lines %d-%d of %d. %s]", startLine, endLine, tr.TotalLines, fullOutput)
				default:
					body += fmt.Sprintf("\n\n[Showing lines %d-%d of %d (%s limit). %s]", startLine, endLine, tr.TotalLines, piFormatSize(piDefaultMaxBytes), fullOutput)
				}
			}
			if resetNotice != "" {
				if body == "" {
					body = resetNotice
				} else {
					body += "\n" + resetNotice
				}
			}
			timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded)
			aborted := !timedOut && runCtx.Err() != nil
			elapsed := time.Since(started).Milliseconds()
			code := 0
			var ex *exec.ExitError
			var ie interpExitError
			switch {
			case errors.As(err, &ex):
				code = ex.ExitCode()
			case errors.As(err, &ie):
				code = ie.code
			case err != nil:
				code = -1
			}
			if h.Exit != nil {
				h.Exit(code, elapsed, timedOut)
			}

			joinBody := func(status string) string {
				if body == "" {
					return status
				}
				return status + "\n" + body
			}
			res := agent.ToolResult{
				Details: BashToolDetails{
					ExitCode:       code,
					DurationMS:     elapsed,
					TimedOut:       timedOut,
					Aborted:        aborted,
					Truncated:      tr.Truncated,
					FullOutputPath: spillPathIf(tr.Truncated, spillPath),
					Truncation:     &tr,
				},
			}
			switch {
			case timedOut:
				res.Content = joinBody("error: Command timed out after " + strconv.FormatFloat(timeout.Seconds(), 'f', -1, 64) + " seconds")
				res.IsError = true
			case errors.As(err, &ex), errors.As(err, &ie):
				res.Content = joinBody(fmt.Sprintf("error: Command exited with code %d", code))
				res.IsError = true
			case aborted:
				res.Content = joinBody("error: Command aborted")
				res.IsError = true
			case err != nil:
				res.Content = joinBody("error: " + err.Error())
				res.IsError = true
			default:
				res.Content = body
				if res.Content == "" {
					res.Content = "(no output)"
				}
			}
			if h.Exit != nil {
				footer := fmt.Sprintf("[exit_code=%d duration_ms=%d]", code, elapsed)
				if res.Content == "" {
					res.Content = footer
				} else {
					res.Content += "\n" + footer
				}
			}
			return res, nil
		},
	}
}

func spillPathIf(truncated bool, path string) string {
	if truncated {
		return path
	}
	return ""
}
