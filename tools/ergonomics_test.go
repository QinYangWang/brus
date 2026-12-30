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

func TestGrepMergesOverlappingContext(t *testing.T) {
	dir := t.TempDir()
	content := "alpha\nhit one\nhit two\nbeta\ngamma\ndelta\nhit three\nomega\n"
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	g := Files()["grep"]

	out, err := g.Execute(t.Context(), dir, `{"path":"a.txt","query":"hit","context":1}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1- alpha", "2: hit one", "3: hit two", "4- beta", "6- delta", "7: hit three", "8- omega", "--"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "gamma") {
		t.Fatalf("expected gap line gamma omitted:\n%s", out)
	}
	for _, once := range []string{"hit one", "hit two", "beta"} {
		if strings.Count(out, once) != 1 {
			t.Fatalf("expected %q once in output:\n%s", once, out)
		}
	}

	dirOut, err := g.Execute(t.Context(), dir, `{"query":"hit","context":1,"path":"."}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dirOut, "a.txt:2: hit one") || !strings.Contains(dirOut, "a.txt:4- beta") {
		t.Fatalf("unexpected directory grep output:\n%s", dirOut)
	}

	paged := "hit\nctx\nhit\nctx2\nhit\n"
	if err := os.WriteFile(filepath.Join(dir, "p.txt"), []byte(paged), 0o600); err != nil {
		t.Fatal(err)
	}
	pageOut, err := g.Execute(t.Context(), dir, `{"path":"p.txt","query":"hit","context":1,"offset":1,"limit":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pageOut, "3: hit") || strings.Contains(pageOut, "1- hit") || strings.Contains(pageOut, "5: hit") {
		t.Fatalf("page leaked out-of-limit matches:\n%s", pageOut)
	}
}

func TestEditMissRichCandidateBlocks(t *testing.T) {
	src := "package demo\n\nfunc processOrder(id string, total int) (int, error) {\n\tif total < 0 {\n\t\treturn 0, ErrInvalid\n\t}\n\treturn total * 2, nil\n}\n\nfunc main() {}\n"
	_, err := PreviewEdit(src, `{"old":"func processOrder(id string, total int) (int, error) {\n\tif total < 0 {\n\t\treturn 0, ErrInvalidOrder\n\t}\n\treturn total * 3, nil\n}","content":"x"}`)
	if err == nil {
		t.Fatal("expected miss")
	}
	msg := err.Error()
	for _, want := range []string{"old text not found", "candidate 1", "processOrder"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected %q in %q", want, msg)
		}
	}
	// Context block with line numbers and multiple surrounding lines, not just one clipped line.
	if !strings.Contains(msg, "\n") || len(msg) > 2200 {
		t.Fatalf("candidate block missing context or too verbose (%d bytes): %q", len(msg), msg)
	}
}

func TestEditFormatGoPreviewParity(t *testing.T) {
	dir := t.TempDir()
	orig := "package demo\n\nfunc add( a,b int )int{return a+b}\n"
	if err := os.WriteFile(filepath.Join(dir, "m.go"), []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := `{"path":"m.go","old":"return a+b","content":"return a+b","format":true}`
	planned, err := PreviewEdit(orig, raw)
	if err != nil {
		t.Fatalf("PreviewEdit failed: %v", err)
	}
	out, err := Files()["edit"].Execute(t.Context(), dir, raw)
	if err != nil {
		t.Fatalf("edit failed: %v (%s)", err, out)
	}
	disk, _ := os.ReadFile(filepath.Join(dir, "m.go"))
	if string(disk) != planned {
		t.Fatalf("disk != preview:\ndisk=%q\npreview=%q", string(disk), planned)
	}
	if !strings.Contains(string(disk), "func add(a, b int) int { return a + b }") {
		t.Fatalf("expected gofmt output, got %q", string(disk))
	}
	if strings.Contains(out, "gofmt: formatting differs") {
		t.Fatalf("formatted edit should not warn about gofmt: %s", out)
	}

	// Without format:true, keep content as edited and give actionable hint.
	orig2 := "package demo\nfunc f( x int )int{return x}\n"
	planned2, err := PreviewEdit(orig2, `{"path":"m2.go","old":"return x","content":"return x+1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if planned2 != "package demo\nfunc f( x int )int{return x+1}\n" {
		t.Fatalf("unexpected default edit formatting: %q", planned2)
	}
	_ = orig
	if err := os.WriteFile(filepath.Join(dir, "m2.go"), []byte(orig2), 0o600); err != nil {
		t.Fatal(err)
	}
	out2, err := Files()["edit"].Execute(t.Context(), dir, `{"path":"m2.go","old":"return x","content":"return x+1"}`)
	if err != nil || !strings.Contains(out2, "gofmt: formatting differs") || !strings.Contains(out2, "format:true") {
		t.Fatalf("expected advisory with format:true hint, got %q (%v)", out2, err)
	}

	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello world\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Files()["edit"].Execute(t.Context(), dir, `{"path":"note.txt","old":"hello","content":"hi","format":true}`); err == nil {
		t.Fatal("expected error for format:true on non-Go file")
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

	// Extra tab level in both old and content (exact failure pattern from multi-file UI edits).
	extraTabRaw := `{"path":"view.go","old":"\t\tif ready {\n\t\t\trow := buildRow()\n\t\t\tapplyPadding(row, 62)\n\t\t}","content":"\t\tif ready {\n\t\t\trow := buildRow()\n\t\t\tapplyPadding(row, 85)\n\t\t}"}`
	planned, err := PreviewEdit(orig, extraTabRaw)
	if err != nil {
		t.Fatalf("PreviewEdit should align unique uniform extra-tab hunk: %v", err)
	}
	want := "package demo\n\nfunc render() {\n\tif ready {\n\t\trow := buildRow()\n\t\tapplyPadding(row, 85)\n\t}\n}\n"
	if planned != want {
		t.Fatalf("unexpected re-indented preview:\ngot:  %q\nwant: %q", planned, want)
	}
	if _, err := Files()["edit"].Execute(t.Context(), dir, extraTabRaw); err != nil {
		t.Fatalf("edit Execute failed: %v", err)
	}
	disk, _ := os.ReadFile(p)
	if string(disk) != want {
		t.Fatalf("disk != preview:\ngot:  %q\nwant: %q", string(disk), want)
	}

	// Missing tab level in old and content -> automatically indents to match file.
	missingTabRaw := `{"path":"view.go","old":"if ready {\n\trow := buildRow()\n\tapplyPadding(row, 85)\n}","content":"if ready {\n\trow := buildRow()\n\tapplyPadding(row, 64)\n}"}`
	planned2, err := PreviewEdit(string(disk), missingTabRaw)
	if err != nil {
		t.Fatalf("PreviewEdit should align unique under-indented hunk: %v", err)
	}
	if !strings.Contains(planned2, "\tif ready {\n\t\trow := buildRow()\n\t\tapplyPadding(row, 64)\n\t}") {
		t.Fatalf("under-indented hunk not aligned properly:\n%s", planned2)
	}

	// Ambiguous duplicate shifted blocks must be rejected safely.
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
	w := Files()["write"]

	// 1. External package `store_test` referencing bare `Open` and `Config`.
	extTest := "package store_test\n\nimport \"testing\"\n\nfunc TestExt(t *testing.T) {\n\t_ = Open(Config{Path: \":memory:\"})\n}\n"
	resExt, err := w.Execute(t.Context(), dir, fmt.Sprintf(`{"path":"ext_test.go","content":%q}`, extTest))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resExt, "diagnostics: package store_test references unqualified") || !strings.Contains(resExt, "Open") {
		t.Fatalf("expected external package unqualified symbol diagnostic, got %q", resExt)
	}
	_ = os.Remove(filepath.Join(dir, "ext_test.go"))

	// 2. Same-package `store` calling `Open(ctx, cfg)` with wrong arity (2 args instead of 1).
	arityTest := "package store\n\nimport (\n\t\"context\"\n\t\"testing\"\n)\n\nfunc TestArity(t *testing.T) {\n\t_ = Open(context.Background(), Config{Path: \":memory:\"})\n}\n"
	resArity, err := w.Execute(t.Context(), dir, fmt.Sprintf(`{"path":"arity_test.go","content":%q}`, arityTest))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resArity, "diagnostics: call Open(...) has 2 arg(s), want 1") {
		t.Fatalf("expected arity mismatch diagnostic, got %q", resArity)
	}
	_ = os.Remove(filepath.Join(dir, "arity_test.go"))

	// 3. Valid same-package test produces no spurious package diagnostics.
	goodTest := "package store\n\nimport \"testing\"\n\nfunc TestGood(t *testing.T) {\n\tif err := Open(Config{Path: \":memory:\"}); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n"
	resGood, err := w.Execute(t.Context(), dir, fmt.Sprintf(`{"path":"good_test.go","content":%q}`, goodTest))
	if err != nil {
		t.Fatal(err)
	}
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
