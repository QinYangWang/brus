package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/QinYangWang/brus/agent"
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
	tool := registry["mcp_echo"]
	if tool.Name != "mcp_echo" || tool.PolicyFor(`{"text":"hi"}`) != agent.Never {
		t.Fatalf("mcp tool metadata mismatch: %+v", tool.Definition())
	}
	res := tool.ExecuteCall(t.Context(), ".", `{"text":"hi"}`, nil)
	if res.IsError || res.Content != "hi" {
		t.Fatalf("unexpected mcp result: %+v", res)
	}
}

func TestBashSandboxPolicyAndSession(t *testing.T) {
	d := t.TempDir()
	b := Builtins(Options{WorkspaceRoot: d})["Bash"]
	if b.Name != "Bash" {
		t.Fatalf("unexpected bash name %q", b.Name)
	}
	if p := b.PolicyFor(`{"command":"touch blocked.txt"}`); p == agent.Safe {
		t.Fatal("mutating bash must not be Safe")
	}
	if !b.SandboxWrite(`{"command":"touch blocked.txt"}`) {
		t.Fatal("expected SandboxWrite=true for workspace-write command")
	}
	if b.SandboxWrite(`{"command":"curl https://example.com"}`) {
		t.Fatal("dangerous command must never qualify for SandboxWrite auto-approval")
	}
	res := b.ExecuteCall(t.Context(), d, `{"command":"printf ok"}`, nil)
	if res.IsError || res.Content != "ok" {
		t.Fatalf("expected read-only bash ok, got %+v", res)
	}
}

func TestBashStripsParentSecrets(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("BRUS_TOKEN", "super-secret-brus-token")
	t.Setenv("OPENAI_API_KEY", "sk-super-secret-openai-key")

	b := Builtins(Options{WorkspaceRoot: ws})["Bash"]
	if got := b.ExecuteCall(t.Context(), ws, `{"command":"printf ok"}`, nil).Content; got != "ok" {
		t.Fatalf("expected ok, got %q", got)
	}
	rawEnv, _ := json.Marshal(map[string]any{"command": `printf "%s|%s" "${BRUS_TOKEN:-}" "${OPENAI_API_KEY:-}"`})
	if got := b.ExecuteCall(t.Context(), ws, string(rawEnv), nil).Content; got != "|" {
		t.Fatalf("secret env leaked into shell: %q", got)
	}
	if got := b.ExecuteCall(t.Context(), ws, `{"command":"printf inside > inside.txt"}`, nil); got.IsError || strings.HasPrefix(got.Content, "error:") {
		t.Fatalf("expected inside write to succeed, got %+v", got)
	}
	data, err := os.ReadFile(filepath.Join(ws, "inside.txt"))
	if err != nil || string(data) != "inside" {
		t.Fatalf("inside.txt = %q, err=%v", data, err)
	}
}

func TestBuildSafePATHPreservesSafeToolsExcludesSensitive(t *testing.T) {
	safeExtra := "/Users/demo/.pi/agent/bin"
	got := buildSafePATH(strings.Join([]string{
		".",
		"relative/dir",
		"/Users/demo/.ssh/bin",
		"/Users/demo/.brus/bin",
		safeExtra,
		safeExtra,
	}, string(os.PathListSeparator)))
	parts := filepath.SplitList(got)
	foundExtra := 0
	for _, p := range parts {
		if p == safeExtra {
			foundExtra++
		}
		if p == "." || p == "relative/dir" || strings.Contains(p, "/.ssh") || strings.Contains(p, "/.brus") {
			t.Fatalf("unsafe PATH entry leaked: %q in %q", p, got)
		}
	}
	if foundExtra != 1 {
		t.Fatalf("expected deduplicated safe extra PATH dir, got count=%d in %q", foundExtra, got)
	}
}

func TestResolveShellWorkdirAllowsWorkspaceAbsAndBlocksEscape(t *testing.T) {
	ws := t.TempDir()
	sub := filepath.Join(ws, "pkg")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	escapeLink := filepath.Join(ws, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Skip(err)
	}

	realWS, err := filepath.EvalSymlinks(ws)
	if err != nil {
		t.Fatal(err)
	}
	realSub, err := filepath.EvalSymlinks(sub)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		rel  string
		want string
	}{
		{"empty", "", realWS},
		{"dot", ".", realWS},
		{"relSub", "pkg", realSub},
		{"absRoot", ws, realWS},
		{"absRealRoot", realWS, realWS},
		{"absSub", sub, realSub},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got, err := resolveShellWorkdir(ws, tc.rel)
			if err != nil || got != tc.want {
				t.Fatalf("resolveShellWorkdir(%q, %q) = (%q, %v), want %q", ws, tc.rel, got, err, tc.want)
			}
		})
	}

	for _, bad := range []string{"../outside", outside, "escape", escapeLink} {
		if _, _, err := resolveShellWorkdir(ws, bad); err == nil {
			t.Fatalf("expected resolveShellWorkdir to reject %q", bad)
		}
	}
}

func TestBashSchemaTimeoutAndProcessGroupKill(t *testing.T) {
	b := Builtins(Options{})["Bash"]
	props, ok := b.Parameters["properties"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected bash schema: %+v", b.Parameters)
	}
	if _, hasWorkdir := props["workdir"]; hasWorkdir {
		t.Fatal("Pi-minimal bash schema should omit workdir")
	}
	if _, hasBypass := props["bypass_sandbox"]; hasBypass {
		t.Fatal("Pi-minimal bash schema should omit bypass_sandbox")
	}
	if _, hasTimeout := props["timeout"]; !hasTimeout {
		t.Fatal("Pi-minimal bash schema should include timeout")
	}

	if runtime.GOOS == "windows" {
		t.Skip("unix process group test")
	}
	ws := t.TempDir()
	res := b.ExecuteCall(t.Context(), ws, `{"command":"sh -c 'sleep 30 & wait'","timeout":1}`, nil)
	if !res.IsError || !strings.Contains(res.Content, "error: Command timed out after 1 seconds") {
		t.Fatalf("expected timeout error message, got %+v", res)
	}
	exitOut := b.ExecuteCall(t.Context(), ws, `{"command":"exit 7"}`, nil)
	if !exitOut.IsError || !strings.HasPrefix(exitOut.Content, "error: Command exited with code 7") {
		t.Fatalf("unexpected exit code format: %+v", exitOut)
	}
}

func TestBashBackgroundViaRuntimeHooks(t *testing.T) {
	ws := t.TempDir()
	started := ""
	h := RuntimeHooks{
		Start: func(ctx context.Context, root, raw string) (string, error) {
			started = raw
			return "job-1 started", nil
		},
	}
	res := Builtins(Options{})["Bash"].ExecuteCall(WithRuntime(t.Context(), h), ws, `{"command":"sleep 10","background":true}`, nil)
	if res.IsError || !strings.Contains(res.Content, "job-1 started") || !strings.Contains(started, "sleep 10") {
		t.Fatalf("unexpected background result: %+v started=%q", res, started)
	}
	// Without runtime Start hook background is refused.
	noHook := Builtins(Options{})["Bash"].ExecuteCall(t.Context(), ws, `{"command":"sleep 10","background":true}`, nil)
	if !noHook.IsError {
		t.Fatalf("expected background error without runtime Start, got %+v", noHook)
	}
}

func TestUTF8TailSlice(t *testing.T) {
	zh := strings.Repeat("中", 100)
	got := sliceTailUTF8(zh, 1000)
	if got != zh || !utf8.ValidString(sliceTailUTF8(zh, 7)) {
		t.Fatalf("UTF-8 tail slice invalid: %q", sliceTailUTF8(zh, 7))
	}
}
