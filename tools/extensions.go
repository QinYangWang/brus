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
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
		Description: "Spawn a single-level child agent for parallel research, isolated implementation, adversarial review, or independent verification",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"prompt":   map[string]any{"type": "string", "description": "Clear, self-contained brief for the child agent"},
				"role":     map[string]any{"type": "string", "enum": []string{"researcher", "implementer", "verifier", "reviewer"}, "description": "Child role (default researcher). verifier runs read-only/checks and returns a structured pass/fail verdict"},
				"model":    map[string]any{"type": "string", "description": "Optional registered model ID override"},
				"effort":   map[string]any{"type": "string", "enum": []string{"", "low", "medium", "high"}, "description": "Optional reasoning effort override"},
				"worktree": map[string]any{"type": "boolean", "description": "When true and role=implementer, isolate edits in a new git worktree"},
				"criteria": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional explicit exit criteria for the child"},
			},
			"required":             []string{"prompt"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{Schema: schema, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) {
		return "", errors.New("requires durable scheduler")
	}}
}

// UpdatePlan records structured playbook steps and exit criteria for the active run.
// It is intercepted by the durable scheduler and unavailable in memory-only loops.
func UpdatePlan() agent.Tool {
	schema := ai.Schema{
		Name:        "update_plan",
		Description: "Record or update the active run's structured plan, playbook, exit criteria, and step statuses",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"playbook":      map[string]any{"type": "string", "description": "Selected playbook name (e.g. feature, bug-fix, refactor, autonomous-run)"},
				"goal":          map[string]any{"type": "string", "description": "Concise goal statement"},
				"exit_criteria": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Checkable completion predicates"},
				"steps": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":     map[string]any{"type": "string"},
							"title":  map[string]any{"type": "string"},
							"status": map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "done", "blocked"}},
							"note":   map[string]any{"type": "string"},
						},
						"required":             []string{"id", "title", "status"},
						"additionalProperties": false,
					},
				},
			},
			"required":             []string{"steps"},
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
	mu   sync.Mutex
	buf  bytes.Buffer
	drop int
	send ai.Emit
}

func (w *output) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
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

// Shell runs commands inside an OS-native workspace sandbox (Seatbelt on macOS,
// Bubblewrap on Linux) without network access unless bypass_sandbox is approved.
func Shell() agent.Tool {
	return shellTool("shell", "Run a command in a sandboxed workspace without networking (read-only inspection commands auto-run; mutating or bypass_sandbox commands require approval)", false)
}

// Bash is the Pi-style shell tool name backed by the same OS-native workspace sandbox.
func Bash() agent.Tool {
	return shellTool("bash", "Execute a shell command (ls, rg, find, git, build, test)", true)
}

func shellTool(name, description string, minimalSchema bool) agent.Tool {
	type shellArgs struct {
		Command       string `json:"command"`
		Workdir       string `json:"workdir"`
		Timeout       int    `json:"timeout"`
		TimeoutSec    int    `json:"timeout_sec"`
		BypassSandbox bool   `json:"bypass_sandbox"`
	}
	props := map[string]any{
		"command":        map[string]any{"type": "string", "description": "Shell command to execute"},
		"workdir":        map[string]any{"type": "string", "description": "Optional subdirectory inside the workspace (omit to use workspace root)"},
		"timeout_sec":    map[string]any{"type": "integer", "description": "Optional timeout in seconds (default 120, range 1..600)"},
		"bypass_sandbox": map[string]any{"type": "boolean", "description": "Set true only when host or network access is needed (requires approval)"},
	}
	if minimalSchema {
		props = map[string]any{
			"command":        map[string]any{"type": "string", "description": "Shell command to execute"},
			"timeout":        map[string]any{"type": "integer", "description": "Optional timeout in seconds (default 120, range 1..600)"},
			"bypass_sandbox": map[string]any{"type": "boolean", "description": "Set true only when host or network access is needed (requires approval)"},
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
	return agent.Tool{
		Schema:  schema,
		Replay:  agent.Never,
		Timeout: 10 * time.Minute,
		Classify: func(raw string) agent.Policy {
			var a shellArgs
			if json.Unmarshal([]byte(raw), &a) != nil || !SandboxAvailable() {
				return agent.Never
			}
			if ClassifyShellCommand(a.Command, a.BypassSandbox) == ShellReadOnly {
				return agent.Safe
			}
			return agent.Never
		},
		SandboxWrite: func(raw string) bool {
			var a shellArgs
			if json.Unmarshal([]byte(raw), &a) != nil || !SandboxAvailable() {
				return false
			}
			return ClassifyShellCommand(a.Command, a.BypassSandbox) == ShellWorkspaceWrite
		},
		Stream: func(ctx context.Context, root, raw string, send ai.Emit) (string, error) {
			var a shellArgs
			if json.Unmarshal([]byte(raw), &a) != nil || strings.TrimSpace(a.Command) == "" {
				return "", errors.New("missing command")
			}
			realRoot, realWorkdir, err := resolveShellWorkdir(root, a.Workdir)
			if err != nil {
				return "", err
			}
			timeout := 120 * time.Second
			timeoutVal := a.Timeout
			if timeoutVal <= 0 {
				timeoutVal = a.TimeoutSec
			}
			if timeoutVal > 0 {
				sec := min(max(timeoutVal, 1), 600)
				timeout = time.Duration(sec) * time.Second
			}
			runCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			var cmd *exec.Cmd
			cleanup := func() {}
			if a.BypassSandbox {
				cmd = exec.CommandContext(runCtx, "/bin/sh", "-c", a.Command)
				cmd.Dir = realWorkdir
				tmpDir, terr := os.MkdirTemp("", "brus-cmd-*")
				if terr != nil {
					return "", terr
				}
				cleanup = func() { _ = os.RemoveAll(tmpDir) }
				cmd.Env = safeShellEnv(tmpDir, tmpDir)
			} else {
				cmd, cleanup, err = buildSandboxedCmd(runCtx, realRoot, realWorkdir, a.Command)
				if err != nil {
					return "", err
				}
			}
			defer cleanup()
			configureCmdProcessGroup(cmd)
			cmd.WaitDelay = time.Second
			w := &output{send: send}
			cmd.Stdout = w
			cmd.Stderr = w
			err = cmd.Run()
			rawOut := w.buf.String()
			fullPath := ""
			if needsShellTruncation(rawOut, w.drop) {
				fullPath = spillShellOutput(rawOut)
			}
			formatted := formatShellOutputWithSpill(rawOut, w.drop, fullPath)
			if err != nil {
				var exitErr *exec.ExitError
				if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
					return fmt.Sprintf("error: Command timed out after %ds\n%s", int(timeout.Seconds()), formatted), nil
				}
				if errors.As(err, &exitErr) {
					return fmt.Sprintf("error: Command exited with code %d\n%s", exitErr.ExitCode(), formatted), nil
				}
				return "error: " + err.Error() + "\n" + formatted, nil
			}
			return formatted, nil
		},
	}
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

// Skills loads explicitly configured SKILL.md files as read-only tools.
func Skills(dir string) (map[string]agent.Tool, error) {
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	out := map[string]agent.Tool{}
	valid := regexp.MustCompile("^[a-zA-Z0-9_-]{1,56}$")
	for _, entry := range entries {
		if !entry.IsDir() || !valid.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(entry.Name(), "SKILL.md")
		st, e := root.Stat(path)
		if e != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
			continue
		}
		b, e := root.ReadFile(path)
		if e != nil {
			return nil, e
		}
		name := "skill_" + entry.Name()
		out[name] = agent.Tool{Schema: ai.Schema{Name: name, Description: "Read instructions for " + entry.Name(), Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) { return string(b), nil }}
	}
	return out, nil
}
