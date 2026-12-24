package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"net/http/httptest"
)

func TestMCP(t *testing.T) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "demo", Version: "1"}, nil)
	type Input struct {
		Text string `json:"text"`
	}
	mcp.AddTool(srv, &mcp.Tool{Name: "echo"}, func(ctx context.Context, req *mcp.CallToolRequest, v Input) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: v.Text}}}, nil, nil
	})
	h := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil))
	defer h.Close()
	registry, e := MCP(t.Context(), h.URL)
	if e != nil {
		t.Fatal(e)
	}
	engine := agent.Engine{Tools: registry}
	c := ai.Call{Function: ai.Function{Name: "mcp_echo", Arguments: `{"text":"hi"}`}}
	if !strings.Contains(engine.Invoke(t.Context(), ".", c, false).Content, "denied") {
		t.Fatal("no approval")
	}
	if v := engine.Invoke(t.Context(), ".", c, true); v.Content != "hi" {
		t.Fatal(v)
	}
}

func TestSkillsShell(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(d+"/go", 0700)
	os.WriteFile(d+"/go/SKILL.md", []byte("test"), 0600)
	m, e := Skills(d)
	if e != nil {
		t.Fatal(e)
	}
	v, e := m["skill_go"].Execute(t.Context(), d, "{}")
	if e != nil || v != "test" {
		t.Fatal(v, e)
	}
	m["shell"] = Shell()
	eng := agent.Engine{Tools: m}

	// Mutating and bypass_sandbox calls require approval even when sandbox is available.
	mutCall := ai.Call{Function: ai.Function{Name: "shell", Arguments: `{"command":"touch blocked.txt"}`}}
	if !strings.Contains(eng.Invoke(t.Context(), d, mutCall, false).Content, "denied") {
		t.Fatal("unapproved mutating shell should be denied")
	}
	bypassCall := ai.Call{Function: ai.Function{Name: "shell", Arguments: `{"command":"printf ok","bypass_sandbox":true}`}}
	if !strings.Contains(eng.Invoke(t.Context(), d, bypassCall, false).Content, "denied") {
		t.Fatal("unapproved bypass_sandbox shell should be denied")
	}
	if m["shell"].SandboxWrite(mutCall.Function.Arguments) != SandboxAvailable() {
		t.Fatalf("unexpected SandboxWrite for mutating command: avail=%v", SandboxAvailable())
	}
	if m["shell"].SandboxWrite(bypassCall.Function.Arguments) {
		t.Fatal("bypass_sandbox must never qualify for SandboxWrite auto-approval")
	}

	// Read-only command auto-runs inside sandbox when available, and fails cleanly when sandbox binary is missing.
	readCall := ai.Call{Function: ai.Function{Name: "shell", Arguments: `{"command":"printf ok"}`}}
	if SandboxAvailable() {
		res := eng.Invoke(t.Context(), d, readCall, false)
		if res.Content != "ok" {
			t.Fatalf("expected read-only shell ok, got %q", res.Content)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if _, e = m["shell"].Stream(t.Context(), d, readCall.Function.Arguments, nil); e == nil {
		t.Fatal("silent fallback when sandbox binary missing")
	}
}

func TestDarwinSandboxBlocksOutsideWriteAndSecrets(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin seatbelt test")
	}
	if !SandboxAvailable() {
		t.Skip("sandbox-exec unavailable")
	}
	ws := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "escaped.txt")
	// Fake secret env vars in parent process must never leak to shell commands.
	t.Setenv("BRUS_TOKEN", "super-secret-brus-token")
	t.Setenv("OPENAI_API_KEY", "sk-super-secret-openai-key")

	sh := Shell()
	eng := agent.Engine{Tools: map[string]agent.Tool{"shell": sh}}

	// Read-only works.
	if got := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "shell", Arguments: `{"command":"printf ok"}`}}, false).Content; got != "ok" {
		t.Fatalf("expected ok, got %q", got)
	}
	// Parent secrets must not be visible inside shell.
	rawEnv, _ := json.Marshal(map[string]any{"command": `printf "%s|%s" "${BRUS_TOKEN:-}" "${OPENAI_API_KEY:-}"`})
	if got := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "shell", Arguments: string(rawEnv)}}, true).Content; got != "|" {
		t.Fatalf("secret env leaked into sandbox: %q", got)
	}
	// Writing outside workspace must fail inside sandbox.
	rawWrite, _ := json.Marshal(map[string]any{"command": `printf bad > "` + outsideFile + `"`})
	res := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "shell", Arguments: string(rawWrite)}}, true).Content
	if !strings.HasPrefix(res, "error:") {
		t.Fatalf("expected outside write to fail, got %q", res)
	}
	if _, err := os.Stat(outsideFile); err == nil {
		t.Fatal("sandbox allowed creating file outside workspace")
	}
	// Writing inside workspace succeeds when approved.
	insideArgs := `{"command":"printf inside > inside.txt"}`
	if got := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "shell", Arguments: insideArgs}}, true).Content; strings.HasPrefix(got, "error:") {
		t.Fatalf("expected inside write to succeed, got %q", got)
	}
	data, err := os.ReadFile(filepath.Join(ws, "inside.txt"))
	if err != nil || string(data) != "inside" {
		t.Fatalf("inside.txt = %q, err=%v", data, err)
	}
	// Reading denied ~/.brus path fails if it exists.
	if home, err := os.UserHomeDir(); err == nil {
		brusDir := filepath.Join(home, ".brus")
		if st, err := os.Stat(brusDir); err == nil && st.IsDir() {
			rawRead, _ := json.Marshal(map[string]any{"command": `ls "` + brusDir + `"`})
			readRes := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "shell", Arguments: string(rawRead)}}, true).Content
			if !strings.HasPrefix(readRes, "error:") {
				t.Fatalf("expected ~/.brus read to be denied, got %q", readRes)
			}
		}
	}
}
