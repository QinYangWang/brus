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

func TestBashOutputHeadTailTruncation(t *testing.T) {
	head := strings.Repeat("H", shellHeadBytes)
	mid := strings.Repeat("M", 10000)
	tail := strings.Repeat("T", shellTailBytes)
	got := formatShellOutput(head+mid+tail, 0)
	if !strings.HasPrefix(got, head) || !strings.HasSuffix(got, tail) || !strings.Contains(got, "[truncated 10000 bytes;") {
		t.Fatalf("unexpected head/tail truncation: len=%d", len(got))
	}
	if small := formatShellOutput("short", 0); small != "short" {
		t.Fatalf("small output should not truncate: %q", small)
	}
	if dropped := formatShellOutput("kept", 99); !strings.Contains(dropped, "kept") || !strings.Contains(dropped, "99 trailing bytes") {
		t.Fatalf("dropped trailing marker missing: %q", dropped)
	}

	// Line-count cap (200 lines -> head 50 + tail 150).
	var lines []string
	for i := 1; i <= 260; i++ {
		lines = append(lines, "line-"+string(rune('0'+(i%10))))
	}
	lineOut := formatShellOutput(strings.Join(lines, "\n"), 0)
	if !strings.Contains(lineOut, "[truncated 60 lines;") {
		t.Fatalf("expected 60 omitted lines marker, got %q", lineOut[:min(200, len(lineOut))])
	}

	// ANSI stripping, \r progress collapsing, and duplicate-line collapsing.
	noisy := "\x1b[32mOK\x1b[0m\x1b]0;title\x07\nstep 1\rstep 2\rstep 3   \ndup\ndup\ndup\ndup\nkeep2\nkeep2\n\n\n\nend"
	sanitized := sanitizeShellOutput(noisy)
	for _, bad := range []string{"\x1b[", "\x1b]", "step 1", "step 2", "   ", "\n\n\n\n"} {
		if strings.Contains(sanitized, bad) {
			t.Fatalf("sanitized output still contains %q: %q", bad, sanitized)
		}
	}
	for _, want := range []string{"OK", "step 3", "... [repeated 3 more times]", "keep2\nkeep2", "end"} {
		if !strings.Contains(sanitized, want) {
			t.Fatalf("sanitized output missing %q: %q", want, sanitized)
		}
	}

	// UTF-8 multi-byte rune safety on head/tail truncation.
	zh := strings.Repeat("中", 4000)
	zhTrunc := formatShellOutput(zh, 0)
	if !utf8.ValidString(zhTrunc) {
		t.Fatal("truncated UTF-8 output is invalid")
	}

	// Full-output spill preserves complete output on disk.
	raw := head + mid + tail
	spillPath := spillShellOutput(raw)
	if spillPath == "" {
		t.Fatal("expected temp spill file path")
	}
	t.Cleanup(func() { _ = os.Remove(spillPath) })
	spilled := formatShellOutputWithSpill(raw, 0, spillPath)
	if !strings.Contains(spilled, "full output: "+spillPath) {
		t.Fatalf("expected spill path in output, got %q", spilled)
	}
	diskBytes, err := os.ReadFile(spillPath)
	if err != nil || string(diskBytes) != raw {
		t.Fatalf("spilled file mismatch: err=%v len=%d", err, len(diskBytes))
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

func TestBashMinimalSchemaTimeoutAndProcessGroupKill(t *testing.T) {
	b := Bash()
	props, ok := b.Schema.Parameters["properties"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected bash schema: %+v", b.Schema.Parameters)
	}
	if _, hasWorkdir := props["workdir"]; hasWorkdir {
		t.Fatal("Pi-minimal bash schema should omit workdir")
	}
	if _, hasTimeout := props["timeout"]; !hasTimeout {
		t.Fatal("Pi-minimal bash schema should include timeout")
	}

	if runtime.GOOS == "windows" {
		t.Skip("unix process group test")
	}
	ws := t.TempDir()
	// Background sleep holding stdout would hang if only the parent shell were killed.
	out, err := b.Stream(t.Context(), ws, `{"command":"sh -c 'sleep 30 & wait'","timeout":1,"bypass_sandbox":true}`, nil)
	if err != nil {
		t.Fatalf("unexpected stream error: %v", err)
	}
	if !strings.Contains(out, "error: Command timed out after 1s") {
		t.Fatalf("expected timeout error message, got %q", out)
	}
	// Non-zero exit code uses concise Pi-style message.
	exitOut, err := b.Stream(t.Context(), ws, `{"command":"exit 7","bypass_sandbox":true}`, nil)
	if err != nil || !strings.HasPrefix(exitOut, "error: Command exited with code 7") {
		t.Fatalf("unexpected exit code format: %q err=%v", exitOut, err)
	}
}
