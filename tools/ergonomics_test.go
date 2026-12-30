package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditMissRichCandidateBlocks(t *testing.T) {
	src := "package demo\n\nfunc processOrder(id string, total int) (int, error) {\n\tif total < 0 {\n\t\treturn 0, ErrInvalid\n\t}\n\treturn total * 2, nil\n}\n\nfunc main() {}\n"
	_, err := PreviewEdit(src, `{"path":"x.go","edits":[{"oldText":"func processOrder(id string, total int) (int, error) {\n\tif total < 0 {\n\t\treturn 0, ErrInvalidOrder\n\t}\n\treturn total * 3, nil\n}","newText":"x"}]}`)
	if err == nil {
		t.Fatal("expected miss")
	}
	msg := err.Error()
	for _, want := range []string{"old text not found", "candidate 1", "processOrder"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected %q in %q", want, msg)
		}
	}
	if !strings.Contains(msg, "\n") || len(msg) > 2200 {
		t.Fatalf("candidate block missing context or too verbose (%d bytes): %q", len(msg), msg)
	}
}

func TestEditNoFormatBranchAndSchemaClean(t *testing.T) {
	dir := t.TempDir()
	orig := "package demo\nfunc f( x int )int{return x}\n"
	if err := os.WriteFile(filepath.Join(dir, "m.go"), []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := `{"path":"m.go","format":true,"edits":[{"oldText":"return x","newText":"return x+1"}]}`
	res := Builtins(Options{})["edit"].ExecuteCall(t.Context(), dir, raw, nil)
	if res.IsError {
		t.Fatalf("edit failed: %+v", res)
	}
	disk, _ := os.ReadFile(filepath.Join(dir, "m.go"))
	if string(disk) != "package demo\nfunc f( x int )int{return x+1}\n" {
		t.Fatalf("format parameter must be ignored without formatting: %q", string(disk))
	}
}

func TestPortableCoreutilsHeadTailWc(t *testing.T) {
	ws, _ := filepath.EvalSymlinks(t.TempDir())
	tmpDir, _ := filepath.EvalSymlinks(t.TempDir())
	var sb strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&sb, "line%02d\n", i)
	}
	lines := sb.String()
	if err := os.WriteFile(filepath.Join(ws, "lines.txt"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".ssh", "secret.txt"), []byte("TOPSECRET\nline2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=", "HOME=" + tmpDir, "TMPDIR=" + tmpDir, "LANG=C.UTF-8"}
	run := func(script string) (string, int) {
		var buf bytes.Buffer
		out, _ := runEmbeddedPOSIXShell(context.Background(), ws, ws, tmpDir, script, env, true, &buf)
		return buf.String(), out.exitCode
	}

	out, code := run("head -n 2 lines.txt")
	if code != 0 || strings.TrimSpace(out) != "line01\nline02" {
		t.Fatalf("head -n: code=%d out=%q", code, out)
	}
	out, code = run("tail -n 2 lines.txt")
	if code != 0 || strings.TrimSpace(out) != "line19\nline20" {
		t.Fatalf("tail -n: code=%d out=%q", code, out)
	}
	out, code = run("printf 'a\\nb\\nc\\n' | head -n 2")
	if code != 0 || strings.TrimSpace(out) != "a\nb" {
		t.Fatalf("head stdin: code=%d out=%q", code, out)
	}
	out, code = run("wc -l lines.txt")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "20 ") {
		t.Fatalf("wc -l: code=%d out=%q", code, out)
	}

	for _, cmd := range []string{"head -n 1 .ssh/secret.txt", "tail -n 1 .ssh/secret.txt", "wc -l .ssh/secret.txt"} {
		out, code := run(cmd)
		if code == 0 || strings.Contains(out, "TOPSECRET") || strings.Contains(out, "line2") {
			t.Fatalf("expected sandbox denial for %q: code=%d out=%q", cmd, code, out)
		}
	}
}

func TestEditUniformIndentationShiftAndPreviewParity(t *testing.T) {
	dir := t.TempDir()
	orig := "package demo\n\nfunc render() {\n\tif ready {\n\t\trow := buildRow()\n\t\tapplyPadding(row, 62)\n\t}\n}\n"
	p := filepath.Join(dir, "view.go")
	if err := os.WriteFile(p, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	edit := Builtins(Options{})["edit"]

	extraTabRaw := `{"path":"view.go","edits":[{"oldText":"\t\tif ready {\n\t\t\trow := buildRow()\n\t\t\tapplyPadding(row, 62)\n\t\t}","newText":"\t\tif ready {\n\t\t\trow := buildRow()\n\t\t\tapplyPadding(row, 85)\n\t\t}"}]}`
	planned, err := PreviewEdit(orig, extraTabRaw)
	if err != nil {
		t.Fatalf("PreviewEdit should align unique uniform extra-tab hunk: %v", err)
	}
	want := "package demo\n\nfunc render() {\n\tif ready {\n\t\trow := buildRow()\n\t\tapplyPadding(row, 85)\n\t}\n}\n"
	if planned != want {
		t.Fatalf("unexpected re-indented preview:\ngot:  %q\nwant: %q", planned, want)
	}
	if res, err := edit.Execute(t.Context(), dir, extraTabRaw, nil); err != nil || res.IsError {
		t.Fatalf("edit Execute failed: %v %+v", err, res)
	}
	disk, _ := os.ReadFile(p)
	if string(disk) != want {
		t.Fatalf("disk != preview:\ngot:  %q\nwant: %q", string(disk), want)
	}

	missingTabRaw := `{"path":"view.go","edits":[{"oldText":"if ready {\n\trow := buildRow()\n\tapplyPadding(row, 85)\n}","newText":"if ready {\n\trow := buildRow()\n\tapplyPadding(row, 64)\n}"}]}`
	planned2, err := PreviewEdit(string(disk), missingTabRaw)
	if err != nil {
		t.Fatalf("PreviewEdit should align unique under-indented hunk: %v", err)
	}
	if !strings.Contains(planned2, "\tif ready {\n\t\trow := buildRow()\n\t\tapplyPadding(row, 64)\n\t}") {
		t.Fatalf("under-indented hunk not aligned properly:\n%s", planned2)
	}

	dupSrc := orig + "\nfunc renderCopy() {\n\tif ready {\n\t\trow := buildRow()\n\t\tapplyPadding(row, 62)\n\t}\n}\n"
	if _, err := PreviewEdit(dupSrc, extraTabRaw); err == nil {
		t.Fatal("expected ambiguous shifted hunk to fail")
	}
}

func TestGoPackageDiagnosticsCatchesExternalTestAndArityMismatch(t *testing.T) {
	dir := t.TempDir()
	libSrc := "package store\n\ntype Config struct {\n\tPath string\n}\n\nfunc Open(cfg Config) error {\n\t_ = cfg\n\treturn nil\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "store.go"), []byte(libSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	w := Builtins(Options{})["write"]
	execWrite := func(path, content string) string {
		res := w.ExecuteCall(t.Context(), dir, fmt.Sprintf(`{"path":%q,"content":%q}`, path, content), nil)
		if res.IsError {
			t.Fatalf("write failed: %+v", res)
		}
		return res.Content
	}

	resExt := execWrite("ext_test.go", "package store_test\n\nimport \"testing\"\n\nfunc TestExt(t *testing.T) {\n\t_ = Open(Config{Path: \":memory:\"})\n}\n")
	if !strings.Contains(resExt, "diagnostics: package store_test references unqualified") || !strings.Contains(resExt, "Open") {
		t.Fatalf("expected external package unqualified symbol diagnostic, got %q", resExt)
	}
	_ = os.Remove(filepath.Join(dir, "ext_test.go"))

	resArity := execWrite("arity_test.go", "package store\n\nimport (\n\t\"context\"\n\t\"testing\"\n)\n\nfunc TestArity(t *testing.T) {\n\t_ = Open(context.Background(), Config{Path: \":memory:\"})\n}\n")
	if !strings.Contains(resArity, "diagnostics: call Open(...) has 2 arg(s), want 1") {
		t.Fatalf("expected arity mismatch diagnostic, got %q", resArity)
	}
	_ = os.Remove(filepath.Join(dir, "arity_test.go"))

	resGood := execWrite("good_test.go", "package store\n\nimport \"testing\"\n\nfunc TestGood(t *testing.T) {\n\tif err := Open(Config{Path: \":memory:\"}); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n")
	if strings.Contains(resGood, "diagnostics:") {
		t.Fatalf("unexpected diagnostic on valid test file: %q", resGood)
	}
}

func TestPersistentSandboxGoCacheAndHints(t *testing.T) {
	c1 := sandboxGoCacheDir()
	c2 := sandboxGoCacheDir()
	if c1 == "" || c1 != c2 {
		t.Fatalf("expected stable persistent sandbox GOCACHE, got %q and %q", c1, c2)
	}
	env := safeShellEnv("/tmp/h", "/tmp/t")
	foundGoCache := false
	for _, kv := range env {
		if kv == "GOCACHE="+c1 {
			foundGoCache = true
		}
	}
	if !foundGoCache {
		t.Fatalf("expected GOCACHE=%s in safeShellEnv: %v", c1, env)
	}
}
