package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
)

func one(name, description, key string) ai.Schema {
	return ai.Schema{Name: name, Description: description, Parameters: map[string]any{"type": "object", "properties": map[string]any{key: map[string]string{"type": "string"}}, "required": []string{key}, "additionalProperties": false}}
}

// Delegate is intercepted by the durable scheduler. It is unavailable in memory-only loops.
func Delegate() agent.Tool {
	return agent.Tool{Schema: one("delegate", "Ask a read-only child agent to investigate one independent question; prefer investigating directly unless parallel delegation helps", "prompt"), Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) {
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

type output struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	send ai.Emit
}

func (w *output) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	p = p[:min(n, 65536-w.buf.Len())]
	w.buf.Write(p)
	if len(p) > 0 && w.send != nil {
		if err := w.send(string(p)); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// Shell runs commands inside an OS-native workspace sandbox (Seatbelt on macOS,
// Bubblewrap on Linux) without network access unless bypass_sandbox is approved.
func Shell() agent.Tool {
	type shellArgs struct {
		Command       string `json:"command"`
		Workdir       string `json:"workdir"`
		TimeoutSec    int    `json:"timeout_sec"`
		BypassSandbox bool   `json:"bypass_sandbox"`
	}
	schema := ai.Schema{
		Name:        "shell",
		Description: "Run a command in a sandboxed workspace without networking (read-only inspection commands auto-run; mutating or bypass_sandbox commands require approval)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command":        map[string]any{"type": "string", "description": "Shell command to execute"},
				"workdir":        map[string]any{"type": "string", "description": "Optional relative subdirectory within the workspace"},
				"timeout_sec":    map[string]any{"type": "integer", "description": "Optional timeout in seconds (default 120, range 1..600)"},
				"bypass_sandbox": map[string]any{"type": "boolean", "description": "Set true only when host/network access is required (always requires approval)"},
			},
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
			if a.TimeoutSec > 0 {
				sec := min(max(a.TimeoutSec, 1), 600)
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
			cmd.WaitDelay = time.Second
			w := &output{send: send}
			cmd.Stdout = w
			cmd.Stderr = w
			if err = cmd.Run(); err != nil {
				return "error: " + err.Error() + "\n" + w.buf.String(), nil
			}
			return w.buf.String(), nil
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
