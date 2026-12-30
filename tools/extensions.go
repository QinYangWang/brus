package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

func one(name, description, key string) ai.Schema {
	return ai.Schema{Name: name, Description: description, Parameters: map[string]any{"type": "object", "properties": map[string]any{key: map[string]string{"type": "string"}}, "required": []string{key}, "additionalProperties": false}}
}

// Delegate is intercepted by the durable scheduler. It is unavailable in memory-only loops.
func Delegate() agent.Tool {
	schema := ai.Schema{
		Name:        "delegate",
		Description: "Run a single-level child agent for isolated exploration, review, verification, or parallel implementation",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"background": map[string]any{"type": "boolean", "description": "Run asynchronously (non-readonly requires worktree=true)"},
				"prompt":     map[string]any{"type": "string", "description": "Self-contained brief for the child"},
				"role":       map[string]any{"type": "string", "description": "Preset or custom agent name (researcher, explore, reviewer, verifier, implementer)"},
				"readonly":   map[string]any{"type": "boolean", "description": "Override write access (true strips write/edit)"},
				"max_turns":  map[string]any{"type": "integer", "minimum": 1, "maximum": 24, "description": "Optional child turn cap"},
				"model":      map[string]any{"type": "string", "description": "Optional model ID override"},
				"effort":     map[string]any{"type": "string", "enum": []string{"", "low", "medium", "high"}, "description": "Optional effort override"},
				"worktree":   map[string]any{"type": "boolean", "description": "Isolate edits in a git worktree"},
				"criteria":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional exit criteria"},
			},
			"required":             []string{"prompt"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{Schema: schema, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) {
		return "", errors.New("requires durable scheduler")
	}}
}

// AskUser pauses execution to ask the user a structured clarifying question.
// It is intercepted by the durable scheduler and unavailable in memory-only loops.
func AskUser() agent.Tool {
	schema := ai.Schema{
		Name:        "ask_user",
		Description: "Ask the user a structured clarifying question and wait for their answer",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"question":     map[string]any{"type": "string", "description": "Clear, concise question for the user"},
				"options":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional selectable choices"},
				"multi_select": map[string]any{"type": "boolean", "description": "Allow selecting multiple options when true"},
			},
			"required":             []string{"question"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Safe,
		Execute: func(context.Context, string, string) (string, error) {
			return "", errors.New("requires durable scheduler")
		},
	}
}

const (
	maxShellCaptureBytes = 512 << 10
	maxShellReturnBytes  = 8 << 10
	shellHeadBytes       = 2 << 10
	shellTailBytes       = 6 << 10
	maxShellReturnLines  = 200
	shellHeadLines       = 50
	shellTailLines       = 150
)

type output struct {
	capture  func([]byte)
	mu       sync.Mutex
	buf      bytes.Buffer
	drop     int
	send     ai.Emit
	fullFile *os.File
}

func (w *output) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.capture != nil {
		w.capture(p)
	}
	if w.fullFile != nil {
		_, _ = w.fullFile.Write(p)
	}
	n := len(p)
	keep := min(n, maxShellCaptureBytes-w.buf.Len())
	if keep > 0 {
		w.buf.Write(p[:keep])
	}
	w.drop += n - keep
	if keep > 0 && w.send != nil {
		if err := w.send(string(p[:keep])); err != nil {
			return 0, err
		}
	}
	return n, nil
}

var (
	ansiCSIRegex = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	ansiOSCRegex = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

func sanitizeShellOutput(s string) string {
	if s == "" {
		return s
	}
	s = ansiOSCRegex.ReplaceAllString(s, "")
	s = ansiCSIRegex.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")

	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		if idx := strings.LastIndexByte(line, '\r'); idx >= 0 {
			line = line[idx+1:]
		}
		line = strings.TrimRight(line, " \t")
		cleaned = append(cleaned, line)
	}

	out := make([]string, 0, len(cleaned))
	blankRun := 0
	for i := 0; i < len(cleaned); {
		line := cleaned[i]
		if line == "" {
			blankRun++
			if blankRun <= 2 {
				out = append(out, line)
			}
			i++
			continue
		}
		blankRun = 0
		j := i + 1
		for j < len(cleaned) && cleaned[j] == line {
			j++
		}
		count := j - i
		if count >= 3 {
			out = append(out, line, fmt.Sprintf("... [repeated %d more times]", count-1))
		} else {
			for k := i; k < j; k++ {
				out = append(out, line)
			}
		}
		i = j
	}
	return strings.Join(out, "\n")
}

func sliceHeadUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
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

func needsShellTruncation(raw string, dropped int) bool {
	if dropped > 0 {
		return true
	}
	clean := sanitizeShellOutput(raw)
	return len(clean) > maxShellReturnBytes || strings.Count(clean, "\n")+1 > maxShellReturnLines
}

func spillShellOutput(raw string) string {
	f, err := os.CreateTemp("", "brus-bash-*.log")
	if err != nil {
		return ""
	}
	path := f.Name()
	_ = f.Chmod(0o600)
	_, werr := f.WriteString(raw)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(path)
		return ""
	}
	return path
}

func formatShellOutput(raw string, dropped int) string {
	return formatShellOutputWithSpill(raw, dropped, "")
}

func formatShellOutputWithSpill(raw string, dropped int, fullPath string) string {
	clean := sanitizeShellOutput(raw)
	lines := strings.Split(clean, "\n")
	if len(clean) <= maxShellReturnBytes && len(lines) <= maxShellReturnLines && dropped == 0 {
		return clean
	}
	hint := "; run a narrower command or redirect output to a file"
	if fullPath != "" {
		hint = "; full output: " + fullPath
		if dropped > 0 {
			hint = "; partial output: " + fullPath
		}
	}
	if len(clean) <= maxShellReturnBytes && len(lines) <= maxShellReturnLines {
		return fmt.Sprintf("%s\n... [truncated %d trailing bytes%s] ...", clean, dropped, hint)
	}
	if len(clean) > maxShellReturnBytes {
		head := sliceHeadUTF8(clean, shellHeadBytes)
		tail := sliceTailUTF8(clean, shellTailBytes)
		omitted := (len(clean) - len(head) - len(tail)) + dropped
		return fmt.Sprintf("%s\n... [truncated %d bytes%s] ...\n%s", head, omitted, hint, tail)
	}
	headText := strings.Join(lines[:shellHeadLines], "\n")
	tailText := strings.Join(lines[len(lines)-shellTailLines:], "\n")
	omittedLines := len(lines) - shellHeadLines - shellTailLines
	return fmt.Sprintf("%s\n... [truncated %d lines%s] ...\n%s", headText, omittedLines, hint, tailText)
}

// Shell runs commands in the workspace with session-mode and gate policies.
func Shell() agent.Tool {
	return shellTool("shell", "Run a shell command in the workspace (read-only commands auto-run; mutating commands follow session mode and gate policy).", false)
}

// BashOptions optionally overrides bash timeout defaults and caps.
type BashOptions struct {
	DefaultTimeout time.Duration
	MaxTimeout     time.Duration
	WorkspaceRoot  string
}

type BashToolDetails struct {
	ExitCode       int           `json:"exitCode"`
	DurationMS     int64         `json:"durationMs"`
	TimedOut       bool          `json:"timedOut,omitempty"`
	Aborted        bool          `json:"aborted,omitempty"`
	Truncated      bool          `json:"truncated,omitempty"`
	FullOutputPath string        `json:"fullOutputPath,omitempty"`
	Truncation     *piTruncation `json:"truncation,omitempty"`
}

type shellRunResult struct {
	text           string
	rawOutput      string
	piText         string
	exitCode       int
	durationMS     int64
	timedOut       bool
	aborted        bool
	truncated      bool
	fullOutputPath string
	truncation     *piTruncation
}

const maxPiBashTimeoutSeconds = 2147483647.0 / 1000.0

func piBashDescription() string {
	return fmt.Sprintf("Execute a bash command in the current working directory. Returns stdout and stderr. Output is truncated to last %d lines or %dKB (whichever is hit first). If truncated, full output is saved to a temp file. Optionally provide a timeout in seconds.", piDefaultMaxLines, piDefaultMaxBytes/1024)
}

// Bash is the Pi-style shell tool name backed by direct POSIX shell execution.
func Bash() agent.Tool {
	return bashTool(BashOptions{})
}

func bashTool(opts BashOptions) agent.Tool {
	desc := fmt.Sprintf("Execute a bash command in the current working directory. Returns stdout and stderr. Output is truncated when too long and full output is saved to a temp file. Optionally provide a timeout in seconds (up to %.3f).", maxPiBashTimeoutSeconds)
	return shellToolOptsMode("bash", desc, true, opts, false)
}

func shellTool(name, description string, minimalSchema bool) agent.Tool {
	return shellToolOptsMode(name, description, minimalSchema, BashOptions{}, false)
}

func shellToolOpts(name, description string, minimalSchema bool, bashOpts BashOptions) agent.Tool {
	return shellToolOptsMode(name, description, minimalSchema, bashOpts, false)
}

func shellToolOptsMode(name, description string, minimalSchema bool, bashOpts BashOptions, piTail bool) agent.Tool {
	type shellArgs struct {
		Command    string   `json:"command"`
		Background bool     `json:"background,omitempty"`
		Workdir    string   `json:"workdir,omitempty"`
		Cwd        string   `json:"cwd,omitempty"`
		Timeout    *float64 `json:"timeout,omitempty"`
		TimeoutSec float64  `json:"timeout_sec,omitempty"`
	}
	props := map[string]any{
		"command":     map[string]any{"type": "string", "description": "Shell command to execute"},
		"workdir":     map[string]any{"type": "string", "description": "Optional subdirectory inside the workspace (omit to use workspace root)"},
		"timeout_sec": map[string]any{"type": "integer", "description": "Optional timeout in seconds (default 120, range 1..600)"},
	}
	if minimalSchema {
		props = map[string]any{
			"command": map[string]any{"type": "string", "description": "Shell command to execute"},
			"timeout": map[string]any{"type": "number", "description": "Timeout in seconds (optional, no default timeout)"},
		}
	}
	schema := ai.Schema{
		Name:        name,
		Description: description,
		Parameters: map[string]any{
			"type":                 "object",
			"properties":           props,
			"required":             []string{"command"},
			"additionalProperties": false,
		},
	}
	t := agent.Tool{
		Schema:  schema,
		Replay:  agent.Never,
		Timeout: 10 * time.Minute,
		Classify: func(raw string) agent.Policy {
			var a shellArgs
			if json.Unmarshal([]byte(raw), &a) != nil {
				return agent.Never
			}
			workdir := a.Workdir
			if a.Cwd != "" {
				workdir = a.Cwd
			}
			if !a.Background && ClassifyShellCommandInDir(a.Command, false, bashOpts.WorkspaceRoot, workdir) == ShellReadOnly {
				return agent.Safe
			}
			return agent.Never
		},
		SandboxWrite: func(raw string) bool {
			var a shellArgs
			if json.Unmarshal([]byte(raw), &a) != nil {
				return false
			}
			workdir := a.Workdir
			if a.Cwd != "" {
				workdir = a.Cwd
			}
			kind := ClassifyShellCommandInDir(a.Command, false, bashOpts.WorkspaceRoot, workdir)
			return kind == ShellWorkspaceWrite || (a.Background && kind == ShellReadOnly)
		},
	}
	run := func(ctx context.Context, root, raw string, send ai.Emit) (shellRunResult, error) {
		var a shellArgs
		if uerr := json.Unmarshal([]byte(raw), &a); uerr != nil {
			return shellRunResult{text: "error: " + uerr.Error(), exitCode: -1}, nil
		}
		if strings.TrimSpace(a.Command) == "" {
			return shellRunResult{}, errors.New("missing command")
		}
		h := runtimeHooks(ctx)
		if a.Background {
			if h.Start == nil || !minimalSchema {
				return shellRunResult{}, errors.New("background requires managed bash")
			}
			a.Background = false
			if a.Cwd == "" && a.Workdir == "" {
				a.Cwd = "."
			}
			arg, _ := json.Marshal(a)
			out, err := h.Start(ctx, root, string(arg))
			return shellRunResult{text: out}, err
		}
		if a.Cwd != "" {
			a.Workdir = a.Cwd
		}
		started := time.Now()
		realRoot, realWorkdir, err := resolveShellWorkdir(root, a.Workdir)
		if err != nil {
			return shellRunResult{}, err
		}
		sessionKey := shellSessionFromContext(ctx)
		trackCwd := sessionKey != "" && strings.TrimSpace(a.Workdir) == ""
		if trackCwd {
			realWorkdir = savedSessionWorkdir(sessionKey, realRoot)
		}
		var timeout time.Duration
		if minimalSchema {
			if a.Timeout != nil {
				sec := *a.Timeout
				if math.IsNaN(sec) || math.IsInf(sec, 0) || sec <= 0 {
					return shellRunResult{}, errors.New("Invalid timeout: must be a finite number of seconds")
				}
				if sec > maxPiBashTimeoutSeconds {
					return shellRunResult{}, fmt.Errorf("Invalid timeout: maximum is %s seconds", strconv.FormatFloat(maxPiBashTimeoutSeconds, 'f', -1, 64))
				}
				timeout = max(time.Duration(sec*float64(time.Second)), time.Millisecond)
				if bashOpts.MaxTimeout > 0 && timeout > bashOpts.MaxTimeout {
					timeout = bashOpts.MaxTimeout
				}
			} else if a.TimeoutSec > 0 {
				timeout = time.Duration(a.TimeoutSec * float64(time.Second))
			} else if h.Capture != nil && h.Start == nil {
				timeout = 1800 * time.Second
			} else {
				timeout = bashOpts.DefaultTimeout
			}
		} else {
			timeout = 120 * time.Second
			upper := 600.0
			if h.Capture != nil && h.Start == nil {
				timeout = 1800 * time.Second
				upper = 3600
			}
			timeoutVal := a.TimeoutSec
			if a.Timeout != nil {
				timeoutVal = *a.Timeout
			}
			if timeoutVal > 0 {
				sec := min(max(timeoutVal, 1), upper)
				timeout = time.Duration(sec * float64(time.Second))
			}
		}
		var runCtx context.Context
		var cancel context.CancelFunc
		if timeout > 0 {
			runCtx, cancel = context.WithTimeout(ctx, timeout)
		} else {
			runCtx, cancel = context.WithCancel(ctx)
		}
		defer cancel()

		w := &output{send: send, capture: h.Capture}
		var spillPath string
		keepSpill := false
		if piTail {
			sf, ferr := os.CreateTemp("", "pi-bash-*.log")
			if ferr != nil {
				return shellRunResult{}, ferr
			}
			spillPath = sf.Name()
			_ = sf.Chmod(0o600)
			w.fullFile = sf
			defer func() {
				_ = sf.Close()
				if !keepSpill {
					_ = os.Remove(spillPath)
				}
			}()
		}
		var outcome shellExecOutcome
		tmpDir, terr := os.MkdirTemp("", "brus-cmd-*")
		if terr != nil {
			return shellRunResult{}, terr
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

		rawOut := w.buf.String()
		fullPath := ""
		formatted := ""
		var piTrunc *piTruncation
		if piTail {
			if w.fullFile != nil {
				_ = w.fullFile.Sync()
			}
			fullBytes, rerr := os.ReadFile(spillPath)
			if rerr != nil {
				fullBytes = []byte(rawOut)
			}
			rawOut = string(fullBytes)
			tr := piTruncateTail(rawOut, piDefaultMaxLines, piDefaultMaxBytes)
			piTrunc = &tr
			body := tr.Content
			if tr.Truncated {
				keepSpill = true
				fullPath = spillPath
				fullOutput := "Full output: " + fullPath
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
			formatted = body
		} else {
			if h.Capture == nil && needsShellTruncation(rawOut, w.drop) {
				fullPath = spillShellOutput(rawOut)
			}
			formatted = formatShellOutputWithSpill(rawOut, w.drop, fullPath)
		}
		if resetNotice != "" {
			if formatted == "" {
				formatted = resetNotice
			} else {
				formatted += "\n" + resetNotice
			}
		}
		timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded)
		aborted := !timedOut && runCtx.Err() != nil
		elapsed := time.Since(started).Milliseconds()
		code := 0
		var ex *exec.ExitError
		var ie interpExitError
		if errors.As(err, &ex) {
			code = ex.ExitCode()
		} else if errors.As(err, &ie) {
			code = ie.code
		} else if err != nil {
			code = -1
		}
		if h.Exit != nil {
			h.Exit(code, elapsed, timedOut)
		}

		joinBody := func(status string) string {
			if formatted == "" {
				return status
			}
			return status + "\n" + formatted
		}
		res := shellRunResult{
			rawOutput:      rawOut,
			exitCode:       code,
			durationMS:     elapsed,
			timedOut:       timedOut,
			aborted:        aborted,
			truncated:      fullPath != "" || strings.Contains(formatted, "[truncated"),
			fullOutputPath: fullPath,
			truncation:     piTrunc,
		}
		switch {
		case timedOut:
			if piTail {
				res.text = joinBody("error: Command timed out after " + strconv.FormatFloat(timeout.Seconds(), 'f', -1, 64) + " seconds")
			} else {
				res.text = joinBody("error: Command timed out after " + strconv.FormatFloat(timeout.Seconds(), 'f', -1, 64) + "s")
			}
		case errors.As(err, &ex), errors.As(err, &ie):
			res.text = joinBody(fmt.Sprintf("error: Command exited with code %d", code))
		case aborted:
			res.text = joinBody("error: Command aborted")
		case err != nil:
			res.text = joinBody("error: " + err.Error())
		default:
			res.text = formatted
			if piTail && res.text == "" {
				res.text = "(no output)"
			}
		}
		if h.Exit != nil {
			footer := fmt.Sprintf("[exit_code=%d duration_ms=%d]", code, elapsed)
			if res.text == "" {
				res.text = footer
			} else {
				res.text += "\n" + footer
			}
		}
		return res, nil
	}
	t.Stream = func(ctx context.Context, root, raw string, send ai.Emit) (string, error) {
		res, err := run(ctx, root, raw, send)
		return res.text, err
	}
	t.Execute = func(ctx context.Context, root, raw string) (string, error) {
		return t.Stream(ctx, root, raw, nil)
	}
	t.ExecuteRich = func(ctx context.Context, root, raw string, send ai.Emit) (agent.ToolResult, error) {
		res, err := run(ctx, root, raw, send)
		if err != nil {
			return agent.ToolResult{}, err
		}
		out := res.rawOutput
		if len(out) > 1<<20 {
			out = out[len(out)-(1<<20):]
		}
		structured := map[string]any{
			"output":            out,
			"truncated":         res.truncated,
			"exit_code":         res.exitCode,
			"wall_time_seconds": math.Round(float64(res.durationMS)/100) / 10,
		}
		if res.fullOutputPath != "" {
			structured["full_output_path"] = res.fullOutputPath
		}
		return agent.ToolResult{
			Text:    res.text,
			Content: res.text,
			Details: BashToolDetails{
				ExitCode:       res.exitCode,
				DurationMS:     res.durationMS,
				TimedOut:       res.timedOut,
				Aborted:        res.aborted,
				Truncated:      res.truncated,
				FullOutputPath: res.fullOutputPath,
				Truncation:     res.truncation,
			},
			StructuredContent: structured,
			IsError:           strings.HasPrefix(res.text, "error:"),
		}, nil
	}
	return t
}

// MCP discovers tools from a trusted, operator-configured Streamable HTTP endpoint.
func MCP(ctx context.Context, url string) (map[string]agent.Tool, error) {
	connect := func(ctx context.Context) (*mcp.ClientSession, error) {
		c := mcp.NewClient(&mcp.Implementation{Name: "brus", Version: "1"}, nil)
		return c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, MaxRetries: -1, DisableStandaloneSSE: true, HTTPClient: &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil)
	}
	s, e := connect(ctx)
	if e != nil {
		return nil, e
	}
	defer s.Close()
	out := map[string]agent.Tool{}
	valid := regexp.MustCompile("^[a-zA-Z0-9_-]{1,60}$")
	for t, e := range s.Tools(ctx, nil) {
		if e != nil {
			return nil, e
		}
		if !valid.MatchString(t.Name) || len(out) >= 64 {
			continue
		}
		name := t.Name
		var params map[string]any
		b, e := json.Marshal(t.InputSchema)
		if e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &params); e != nil {
			return nil, e
		}
		out["mcp_"+name] = agent.Tool{Schema: ai.Schema{Name: "mcp_" + name, Description: t.Description, Parameters: params}, Replay: agent.Never, Execute: func(ctx context.Context, root, raw string) (string, error) {
			var args map[string]any
			if e := json.Unmarshal([]byte(raw), &args); e != nil {
				return "", e
			}
			session, e := connect(ctx)
			if e != nil {
				return "", errors.New("MCP connection failed")
			}
			defer session.Close()
			res, e := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			if e != nil {
				return "", errors.New("MCP call failed")
			}
			var buf strings.Builder
			if res.IsError {
				buf.WriteString("error: ")
			}
			for _, v := range res.Content {
				if text, ok := v.(*mcp.TextContent); ok {
					buf.WriteString(text.Text)
				}
			}
			if res.StructuredContent != nil {
				b, _ := json.Marshal(res.StructuredContent)
				buf.Write(b)
			}
			return buf.String(), nil
		}}
	}
	return out, nil
}
