package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
)

func TestWorkflowPermissions(t *testing.T) {
	registry := RuntimeTools(true)
	registry["Bash"] = Builtins(Options{})["Bash"]
	registry["code"] = Code()
	registry["git_status"] = GitInspect(false)
	registry["git_diff"] = GitInspect(true)
	for name, tool := range registry {
		if tool.Name != name {
			t.Fatalf("registry key %q != tool.Name %q", name, tool.Name)
		}
		if name != "process" && name != "workspace" && name != "Bash" && name != "apply_patch" && tool.PolicyFor("{}") != agent.Safe {
			t.Fatalf("expected Safe for %s, got %v", name, tool.PolicyFor("{}"))
		}
	}
	for _, tc := range []struct {
		name, raw string
		policy    agent.Policy
	}{
		{"process", `{"action":"stop"}`, agent.Never}, {"process", `{"action":"logs"}`, agent.Safe},
		{"process", `{"action":"wait"}`, agent.Safe}, {"process", `{"action":"invalid"}`, agent.Never},
		{"Bash", `{"command":"pwd","background":true}`, agent.Never},
		{"apply_patch", `{"patch":"x"}`, agent.Verify}, {"apply_patch", `{"dry_run":true}`, agent.Safe},
		{"workspace", `{"action":"list"}`, agent.Safe}, {"workspace", `{"action":"rollback"}`, agent.Verify},
	} {
		if policy := registry[tc.name].PolicyFor(tc.raw); policy != tc.policy {
			t.Errorf("%s %s: %s, want %s", tc.name, tc.raw, policy, tc.policy)
		}
	}
}

func TestRuntimeHooksQueryDispatch(t *testing.T) {
	var gotTool, gotRaw string
	h := RuntimeHooks{
		Query: func(ctx context.Context, name, raw string) (string, error) {
			gotTool, gotRaw = name, raw
			return "query-ok", nil
		},
	}
	rt := RuntimeTools(false)
	res := rt["tools_search"].ExecuteCall(WithRuntime(t.Context(), h), t.TempDir(), `{"query":"git"}`, nil)
	if res.IsError || res.Content != "query-ok" || gotTool != "tools_search" || !strings.Contains(gotRaw, "git") {
		t.Fatalf("runtime query dispatch mismatch: res=%+v tool=%q raw=%q", res, gotTool, gotRaw)
	}
	if _, ok := rt["process"]; ok {
		t.Fatal("process tool must be absent when shell=false")
	}
}

func patchArgs(diff string) string {
	b, _ := json.Marshal(map[string]string{"patch": diff})
	return string(b)
}

func TestPatchValidationAndRollback(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a")
	os.WriteFile(p, []byte("a\n"), 0600)
	first := "--- a/a\n+++ b/a\n@@ -1 +1 @@\n-a\n+b\n"
	add := "--- /dev/null\n+++ b/new\n@@ -0,0 +1 @@\n+new\n"
	for _, bad := range []string{"../other", ".git/config", ".brus/foo", "id_rsa", "a", "x/../../y"} {
		if _, e := PlanPatch(dir, patchArgs(first+strings.Replace(add, "b/new", "b/"+bad, 1))); e == nil {
			t.Fatal(bad)
		}
	}
	if _, e := PlanPatch(dir, patchArgs(first+first)); e == nil {
		t.Fatal("duplicate path")
	}
	changes, e := PlanPatch(dir, patchArgs(first+add))
	if e != nil {
		t.Fatal(e)
	}
	os.WriteFile(filepath.Join(dir, "new"), []byte("user"), 0600)
	if _, e = ApplyChanges(t.Context(), dir, changes); e == nil {
		t.Fatal("no conflict")
	}
	if b, _ := os.ReadFile(p); string(b) != "a\n" {
		t.Fatal("partial write")
	}
	os.Remove(filepath.Join(dir, "new"))
	more := "--- /dev/null\n+++ b/new/sub\n@@ -0,0 +1 @@\n+z\n"
	res := PatchTool().ExecuteCall(t.Context(), dir, patchArgs(first+add+more), nil)
	if !res.IsError || !strings.Contains(res.Content, "changed after preview") {
		t.Fatalf("expected rollback error: %+v", res)
	}
	if b, _ := os.ReadFile(p); string(b) != "a\n" {
		t.Fatal("rollback lost original")
	}
	if _, e = os.Stat(filepath.Join(dir, "new")); !os.IsNotExist(e) {
		t.Fatal("leftover file")
	}
	if _, e = ApplyChanges(t.Context(), dir, changes); e != nil || !ChangesMatch(dir, changes) {
		t.Fatal(e)
	}
	rename := "--- a/a\n+++ b/b\n@@ -1 +1 @@\n-b\n+c\n"
	del := "--- a/new\n+++ /dev/null\n@@ -1 +0,0 @@\n-new\n"
	if _, e = PatchTool().Execute(t.Context(), dir, patchArgs(rename+del), nil); e != nil {
		t.Fatal(e)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "b")); string(b) != "c\n" {
		t.Fatal(string(b))
	}
}

func TestCodeAndGitInspection(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "demo.go")
	os.WriteFile(p, []byte("package demo\nfunc X() {}\nfunc Y() { X() }\n"), 0600)
	readRes := Builtins(Options{})["Read"].ExecuteCall(t.Context(), dir, `{"path":"demo.go"}`, nil)
	if readRes.IsError || !strings.Contains(readRes.Content, "func X()") {
		t.Fatal(readRes)
	}
	for _, act := range []string{"outline", "symbols"} {
		res := Code().ExecuteCall(t.Context(), dir, `{"action":"`+act+`","path":"demo.go","symbol":"X"}`, nil)
		if res.IsError || !strings.Contains(res.Content, "demo.go:2-2 func X") || strings.Contains(res.Content, "func Y") {
			t.Fatal(act, res)
		}
	}
	if res := Code().ExecuteCall(t.Context(), dir, `{"action":"outline","path":"../demo.go"}`, nil); !res.IsError {
		t.Fatal("escape")
	}
	if !strings.Contains(diagnostics("a.go", "package"), "syntax:") {
		t.Fatal("missing diagnostic")
	}
	if _, e := exec.LookPath("git"); e != nil {
		return
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "demo.go"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if e := cmd.Run(); e != nil {
			t.Fatal(e)
		}
	}
	out := GitInspect(true).ExecuteCall(t.Context(), dir, `{"staged":true,"path":"demo.go"}`, nil)
	if out.IsError || !strings.Contains(out.Content, "+func X") {
		t.Fatal(out)
	}
	if res := GitInspect(false).ExecuteCall(t.Context(), dir, `{"path":"../outside"}`, nil); !res.IsError {
		t.Fatal("escape")
	}
}

func TestGoplsQuery(t *testing.T) {
	if os.Getenv("BRUS_TEST_GOPLS") == "" {
		t.Skip("optional gopls integration")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.25\n"), 0600)
	os.WriteFile(filepath.Join(dir, "demo.go"), []byte("package demo\nfunc X() {}\nfunc Y() { X() }\n"), 0600)
	for _, tc := range []struct {
		action       string
		line, column int
		want         string
	}{
		{"definition", 3, 12, "demo.go:2"}, {"references", 2, 6, "demo.go:3"}, {"callers", 2, 6, "caller["}, {"callees", 3, 6, "callee["}, {"hover", 3, 12, "func X()"}, {"check", 2, 6, ""},
	} {
		res := Code().ExecuteCall(t.Context(), dir, fmt.Sprintf(`{"action":%q,"path":"demo.go","line":%d,"column":%d}`, tc.action, tc.line, tc.column), nil)
		if res.IsError || !strings.Contains(res.Content, tc.want) {
			t.Errorf("%s: %+v, want %q", tc.action, res, tc.want)
		}
	}
}

func TestGlobAndPiGrepPaging(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.go", "skip.go"} {
		if e := os.WriteFile(filepath.Join(dir, name), []byte("hit\nctx\nhit\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	g := globTool().ExecuteCall(t.Context(), dir, `{"path":"*.go","offset":1,"limit":1,"exclude":"skip*"}`, nil)
	if g.IsError || g.Content != "b.go" {
		t.Fatalf("glob paging = %+v", g)
	}
	grep := Builtins(Options{})["Grep"]
	l1 := grep.ExecuteCall(t.Context(), dir, `{"pattern":"hit","limit":2}`, nil)
	if l1.IsError || strings.Count(strings.TrimSpace(strings.Split(l1.Content, "\n\n[")[0]), "\n") != 1 {
		t.Fatalf("Pi grep limit 2 output unexpected: %q", l1.Content)
	}
}

func TestDelegateAndAskUserMetadata(t *testing.T) {
	for _, tool := range []agent.Tool{Delegate(), AskUser()} {
		if tool.Name == "" || tool.Execute == nil || tool.PolicyFor("{}") != agent.Safe {
			t.Fatalf("feature tool misconfigured: %+v", tool.Definition())
		}
		raw := `{"prompt":"hi"}`
		if tool.Name == "AskUserQuestion" {
			raw = `{"question":"hi?"}`
		}
		res := tool.ExecuteCall(t.Context(), t.TempDir(), raw, nil)
		if !res.IsError || !strings.Contains(res.Content, "requires durable scheduler") {
			t.Fatalf("in-memory execution should report durable requirement: %+v", res)
		}
	}
}

func TestRedactSecrets(t *testing.T) {
	in := "token=ghp_1234567890abcdefghijklmnop sk-1234567890abcdefghijkl Bearer abcdefghijklmnop1234 password: hunter2"
	got := redactSecrets(in)
	if strings.Contains(got, "ghp_") || strings.Contains(got, "hunter2") || strings.Contains(got, "sk-1234567890") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("redactSecrets failed: %q", got)
	}
}
