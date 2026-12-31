package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBoundary(t *testing.T) {
	d := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("private"), 0o600)
	if e := os.Symlink(outside, filepath.Join(d, "link")); e != nil {
		t.Skip(e)
	}
	b := Builtins(Options{})
	cases := map[string]string{
		"Read":  `{"path":%q}`,
		"Write": `{"path":%q,"content":"changed"}`,
		"Edit":  `{"path":%q,"edits":[{"oldText":"private","newText":"changed"}]}`,
	}
	for _, name := range []string{"Read", "Write", "Edit"} {
		for _, p := range []string{"link", "../secret"} {
			raw := fmt.Sprintf(cases[name], p)
			res := b[name].ExecuteCall(t.Context(), d, raw, nil)
			if !res.IsError {
				t.Fatalf("%s should reject escaping path %q: %+v", name, p, res)
			}
		}
	}
}

func TestWorkspaceAbsolutePathsAndSymlinkEscape(t *testing.T) {
	ws := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(ws, "escape.txt")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Skip(err)
	}

	b := Builtins(Options{})
	absTarget := filepath.Join(ws, "sub", "note.txt")
	if res := b["Write"].ExecuteCall(t.Context(), ws, fmt.Sprintf(`{"path":%q,"content":"alpha"}`, absTarget), nil); res.IsError {
		t.Fatalf("write abs in workspace failed: %+v", res)
	}
	if res := b["Edit"].ExecuteCall(t.Context(), ws, fmt.Sprintf(`{"path":%q,"edits":[{"oldText":"alpha","newText":"beta"}]}`, absTarget), nil); res.IsError {
		t.Fatalf("edit abs in workspace failed: %+v", res)
	}
	got := b["Read"].ExecuteCall(t.Context(), ws, fmt.Sprintf(`{"path":%q}`, absTarget), nil)
	if got.IsError || got.Content != "beta" {
		t.Fatalf("read abs in workspace = %q, isError=%v", got.Content, got.IsError)
	}

	for _, name := range []string{"Read", "Write", "Edit"} {
		var rawTmpl string
		switch name {
		case "Read":
			rawTmpl = `{"path":%q}`
		case "Write":
			rawTmpl = `{"path":%q,"content":"x"}`
		case "Edit":
			rawTmpl = `{"path":%q,"edits":[{"oldText":"secret","newText":"x"}]}`
		}
		for _, bad := range []string{outsideFile, linkPath} {
			res := b[name].ExecuteCall(t.Context(), ws, fmt.Sprintf(rawTmpl, bad), nil)
			if !res.IsError {
				t.Fatalf("%s allowed outside absolute/escaping path %q", name, bad)
			}
		}
	}
}

func TestSkillsReadAndMultiEdit(t *testing.T) {
	d := t.TempDir()
	skills := t.TempDir()
	os.MkdirAll(filepath.Join(skills, "demo"), 0o700)
	os.WriteFile(filepath.Join(skills, "demo", "SKILL.md"), []byte("# Demo Skill\nfollow steps\n"), 0o600)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("secret"), 0o600)
	_ = os.Symlink(outside, filepath.Join(skills, "demo", "escape.md"))

	os.MkdirAll(filepath.Join(d, "sub"), 0o700)
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("alpha\nbeta\ngamma\n"), 0o600)

	b := Builtins(Options{SkillsDirs: []string{skills}})
	lsRes := b["Read"].ExecuteCall(t.Context(), d, `{"path":"."}`, nil)
	if lsRes.IsError || !strings.Contains(lsRes.Content, "sub/") || !strings.Contains(lsRes.Content, "a.txt") {
		t.Fatalf("read dir = %+v", lsRes)
	}
	skOut := b["Read"].ExecuteCall(t.Context(), d, `{"path":"@skills/demo/SKILL.md"}`, nil)
	if skOut.IsError || !strings.Contains(skOut.Content, "Demo Skill") {
		t.Fatalf("skill read = %+v", skOut)
	}
	for _, bad := range []string{"@skills/demo/escape.md", "@skills/../secret.txt"} {
		if res := b["Read"].ExecuteCall(t.Context(), d, fmt.Sprintf(`{"path":%q}`, bad), nil); !res.IsError {
			t.Fatalf("expected rejection for %s", bad)
		}
	}

	ed := b["Edit"].ExecuteCall(t.Context(), d, `{"path":"a.txt","edits":[{"oldText":"alpha","newText":"ALPHA"},{"oldText":"gamma","newText":"GAMMA"}]}`, nil)
	if ed.IsError {
		t.Fatalf("multi edit failed: %+v", ed)
	}
	got, _ := os.ReadFile(filepath.Join(d, "a.txt"))
	if string(got) != "ALPHA\nbeta\nGAMMA\n" {
		t.Fatalf("multi edit result = %q", got)
	}
}

func TestPiStyleEditToleranceBOMCRLFFuzzyAndOverlap(t *testing.T) {
	d := t.TempDir()
	b := Builtins(Options{})
	edit := b["Edit"]

	p := filepath.Join(d, "win.txt")
	orig := "\ufefffirst line\r\nsecond \"quoted\" line   \r\nthird line\r\n"
	if err := os.WriteFile(p, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	res := edit.ExecuteCall(t.Context(), d, `{"path":"win.txt","edits":[{"oldText":"first line","newText":"FIRST"},{"oldText":"third line","newText":"THIRD"}]}`, nil)
	if res.IsError || !strings.Contains(res.Content, "edited win.txt") || !strings.Contains(res.Content, "2 replacement(s)") {
		t.Fatalf("pi edit failed: %+v", res)
	}
	got, _ := os.ReadFile(p)
	want := "\ufeffFIRST\r\nsecond \"quoted\" line   \r\nTHIRD\r\n"
	if string(got) != want {
		t.Fatalf("BOM/CRLF not preserved:\ngot:  %q\nwant: %q", string(got), want)
	}

	rawFuzzy := `{"path":"win.txt","edits":[{"oldText":"second \u201cquoted\u201d line","newText":"SECOND"}]}`
	if out, err := edit.Execute(t.Context(), d, rawFuzzy, nil); err != nil || out.IsError {
		t.Fatalf("fuzzy edit failed: %+v %v", out, err)
	}
	got, _ = os.ReadFile(p)
	if !strings.Contains(string(got), "SECOND\r\n") {
		t.Fatalf("fuzzy replacement missing: %q", string(got))
	}

	overlap := `{"path":"win.txt","edits":[{"oldText":"FIRST\r\nSECOND","newText":"X"},{"oldText":"SECOND\r\nTHIRD","newText":"Y"}]}`
	if _, err := edit.Execute(t.Context(), d, overlap, nil); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected overlap rejection, got %v", err)
	}
}

func TestBuiltinsEditLimitCaps(t *testing.T) {
	d := t.TempDir()
	b := Builtins(Options{})
	big := strings.Repeat("a", maxWriteBytes+1)
	if _, err := b["Write"].Execute(t.Context(), d, fmt.Sprintf(`{"path":"big.txt","content":%q}`, big), nil); err == nil {
		t.Fatal("write over 1 MiB should fail")
	}
	os.WriteFile(filepath.Join(d, "big.txt"), []byte(big), 0o600)
	if _, err := b["Edit"].Execute(t.Context(), d, `{"path":"big.txt","edits":[{"oldText":"a","newText":"b"}]}`, nil); err == nil {
		t.Fatal("edit on >1 MiB file should fail")
	}
}

func TestPreviewEditMatchesExecute(t *testing.T) {
	d := t.TempDir()
	original := "one\r\nnext\r\nnext\r\n"
	if e := os.WriteFile(filepath.Join(d, "f"), []byte(original), 0o600); e != nil {
		t.Fatal(e)
	}
	raw := `{"path":"f","edits":[{"oldText":"one","newText":"first"}]}`
	planned, e := PreviewEdit(original, raw)
	if e != nil || planned != "first\r\nnext\r\nnext\r\n" {
		t.Fatal(planned, e)
	}
	res := Builtins(Options{})["Edit"].ExecuteCall(t.Context(), d, raw, nil)
	if res.IsError {
		t.Fatalf("edit failed: %+v", res)
	}
	disk, _ := os.ReadFile(filepath.Join(d, "f"))
	if string(disk) != planned {
		t.Fatalf("disk=%q planned=%q", disk, planned)
	}
	if _, err := PreviewEdit(planned, `{"path":"f","edits":[{"oldText":"next","newText":"x"}]}`); err == nil || !strings.Contains(err.Error(), "[2 3]") {
		t.Fatalf("expected ambiguous error listing lines [2 3], got %v", err)
	}
}
