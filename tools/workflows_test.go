package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func TestWorkflowPermissions(t *testing.T) {
	registry := RuntimeTools(true)
	registry["bash"] = Bash()
	registry["code"] = Code()
	registry["git_status"] = GitInspect(false)
	registry["git_diff"] = GitInspect(true)
	for name, tool := range registry {
		if tool.Schema.Name != name {
			t.Fatal(name)
		}
		if name != "process" && name != "workspace" && name != "bash" && name != "apply_patch" && tool.PolicyFor("{}") != agent.Safe {
			t.Fatal(name)
		}
	}
	for _, tc := range []struct {
		name, raw string
		policy    agent.Policy
	}{
		{"process", `{"action":"stop"}`, agent.Never}, {"process", `{"action":"logs"}`, agent.Safe},
		{"process", `{"action":"wait"}`, agent.Safe}, {"process", `{"action":"invalid"}`, agent.Never},
		{"bash", `{"command":"pwd","background":true}`, agent.Never},
		{"apply_patch", `{"patch":"x"}`, agent.Verify}, {"apply_patch", `{"dry_run":true}`, agent.Safe},
		{"workspace", `{"action":"list"}`, agent.Safe}, {"workspace", `{"action":"rollback"}`, agent.Verify},
	} {
		if policy := registry[tc.name].PolicyFor(tc.raw); policy != tc.policy {
			t.Errorf("%s %s: %s", tc.name, tc.raw, policy)
		}
		if tc.policy != agent.Safe {
			m := (agent.Engine{Tools: registry}).Invoke(t.Context(), t.TempDir(), ai.Call{Function: ai.Function{Name: tc.name, Arguments: tc.raw}}, false)
			if !strings.Contains(m.Content, "permission denied") {
				t.Fatal(m.Content)
			}
		}
	}
}

func TestEditPlanningAndReadMany(t *testing.T) {
	dir := t.TempDir()
	f := Files()
	original := "one\r\nnext\r\nnext\r\n"
	if e := os.WriteFile(filepath.Join(dir, "f"), []byte(original), 0600); e != nil {
		t.Fatal(e)
	}
	raw := `{"path":"f","edits":[{"old":"one","content":"next"},{"old":"next","start_line":3,"content":"last"}]}`
	planned, e := PreviewEdit(original, raw)
	if e != nil || planned != "next\r\nnext\r\nlast\r\n" {
		t.Fatal(planned, e)
	}
	if _, err := f["edit"].Execute(t.Context(), dir, raw); err != nil {
		t.Fatal(err)
	}
	disk, _ := os.ReadFile(filepath.Join(dir, "f"))
	if string(disk) != planned {
		t.Fatal(string(disk))
	}
	out, e := f["read"].Execute(t.Context(), dir, `{"paths":["f","../bad"],"numbered":true}`)
	if e != nil || !strings.Contains(out, "3: last") || !strings.Contains(out, "error:") {
		t.Fatal(out, e)
	}
	for _, tc := range []struct{ old, want string }{{"next", "[1 2]"}, {" next", "candidate 1"}} {
		if _, err := PreviewEdit(planned, `{"old":"`+tc.old+`","content":"x"}`); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(err)
		}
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
	// Creating a file under a path also added as a regular file must roll back earlier writes.
	more := "--- /dev/null\n+++ b/new/sub\n@@ -0,0 +1 @@\n+z\n"
	if _, e = PatchTool().Execute(t.Context(), dir, patchArgs(first+add+more)); e == nil {
		t.Fatal("expected rollback")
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
	if _, e = PatchTool().Execute(t.Context(), dir, patchArgs(rename+del)); e != nil {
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
	if text, e := Files()["read"].Execute(t.Context(), dir, `{"path":"demo.go","symbol":"Y"}`); e != nil || !strings.Contains(text, "3: func Y") || strings.Contains(text, "func X") {
		t.Fatal(text, e)
	}
	for _, act := range []string{"outline", "symbols"} {
		out, e := Code().Execute(t.Context(), dir, `{"action":"`+act+`","path":"demo.go","symbol":"X"}`)
		if e != nil || !strings.Contains(out, "demo.go:2-2 func X") || strings.Contains(out, "func Y") {
			t.Fatal(out, e)
		}
	}
	if _, e := Code().Execute(t.Context(), dir, `{"action":"outline","path":"../demo.go"}`); e == nil {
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
	out, e := GitInspect(true).Execute(t.Context(), dir, `{"staged":true,"path":"demo.go"}`)
	if e != nil || !strings.Contains(out, "+func X") {
		t.Fatal(out, e)
	}
	if _, e = GitInspect(false).Execute(t.Context(), dir, `{"path":"../outside"}`); e == nil {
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
		out, e := Code().Execute(t.Context(), dir, fmt.Sprintf(`{"action":%q,"path":"demo.go","line":%d,"column":%d}`, tc.action, tc.line, tc.column))
		if e != nil || !strings.Contains(out, tc.want) {
			t.Errorf("%s: %q: %v", tc.action, out, e)
		}
	}
}

func TestSearchPagingAndCounts(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.go", "skip.go"} {
		if e := os.WriteFile(filepath.Join(dir, name), []byte("hit\ncontext\nhit\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	for _, tc := range []struct{ name, raw, want string }{
		{"glob", `{"path":"*.go","offset":1,"limit":1,"exclude":"skip*"}`, "b.go"},
		{"grep", `{"query":"hit","offset":2,"limit":1,"context":1}`, "b.go:2- context"},
		{"grep", `{"query":"hit","offset":1,"limit":1,"mode":"count"}`, "b.go: 2"},
		{"grep", `{"query":"hit","path":"b.go","offset":1}`, "3: hit"},
	} {
		text, err := Files()[tc.name].Execute(t.Context(), dir, tc.raw)
		if err != nil || !strings.Contains(text, tc.want) {
			t.Fatal(tc.name, text, err)
		}
	}
}
