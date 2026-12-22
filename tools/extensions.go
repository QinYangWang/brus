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
	return agent.Tool{Schema: one("delegate", "Ask a read-only child agent to investigate one question", "prompt"), Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) {
		return "", errors.New("requires durable scheduler")
	}}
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

// Shell requires Linux user namespaces. Never fall back to the host shell.
func Shell() agent.Tool {
	return agent.Tool{Schema: one("shell", "Run a command in an isolated Linux workspace without networking", "command"), Replay: agent.Never, Stream: func(ctx context.Context, root, raw string, send ai.Emit) (string, error) {
		var a struct{ Command string }
		if json.Unmarshal([]byte(raw), &a) != nil || a.Command == "" {
			return "", errors.New("missing command")
		}
		exe, err := exec.LookPath("bwrap")
		if err != nil {
			return "", errors.New("bubblewrap required")
		}
		if root == "/" || !filepath.IsAbs(root) {
			return "", errors.New("invalid shell workspace")
		}
		args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/home/user"}
		for _, dir := range []string{"/usr", "/bin", "/lib", "/lib64", "/sbin"} {
			if _, e := os.Stat(dir); e == nil {
				args = append(args, "--ro-bind", dir, dir)
			}
		}
		args = append(args, "--bind", root, "/work", "--chdir", "/work", "--", "/bin/sh", "-c", a.Command)
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = []string{"PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin", "HOME=/home/user", "LANG=C.UTF-8", "TMPDIR=/tmp"}
		cmd.WaitDelay = time.Second
		w := &output{send: send}
		cmd.Stdout = w
		cmd.Stderr = w
		if err = cmd.Run(); err != nil {
			return "error: " + err.Error() + "\n" + w.buf.String(), nil
		}
		return w.buf.String(), nil
	}}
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
