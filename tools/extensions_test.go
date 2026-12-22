package tools

import (
	"context"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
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
	c := ai.Call{Function: ai.Function{Name: "shell", Arguments: `{"command":"printf ok"}`}}
	if !(strings.Contains((agent.Engine{Tools: m}).Invoke(t.Context(), d, c, false).Content, "denied")) {
		t.Fatal("unapproved shell")
	}
	t.Setenv("PATH", t.TempDir())
	if _, e = m["shell"].Stream(t.Context(), d, c.Function.Arguments, nil); e == nil {
		t.Fatal("silent fallback")
	}
}
