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
	os.WriteFile(outside, []byte("private"), 0600)
	if e := os.Symlink(outside, d+"/link"); e != nil {
		t.Skip(e)
	}
	for _, name := range []string{"read", "write", "edit"} {
		for _, path := range []string{"link", "../secret"} {
			if _, e := Files()[name].Execute(t.Context(), d, `{"path":"`+path+`","old":"private","content":"changed"}`); e == nil {
				t.Fatal(name, path)
			}
		}
	}
}

func TestReadPaginationAndBinary(t *testing.T) {
	d := t.TempDir()
	fs := Files()

	// Small file returns raw content without line numbers when no pagination requested.
	small := filepath.Join(d, "small.txt")
	os.WriteFile(small, []byte("hello\nworld"), 0o600)
	got, err := fs["read"].Execute(t.Context(), d, `{"path":"small.txt"}`)
	if err != nil || got != "hello\nworld" {
		t.Fatalf("small read = %q, err=%v", got, err)
	}

	// Large file (>24 KiB, >200 lines) supports pagination via offset/limit.
	var sb strings.Builder
	for i := 1; i <= 900; i++ {
		fmt.Fprintf(&sb, "line-%04d %s\n", i, strings.Repeat("x", 90))
	}
	os.WriteFile(filepath.Join(d, "big.txt"), []byte(sb.String()), 0o600)
	page1, err := fs["read"].Execute(t.Context(), d, `{"path":"big.txt"}`)
	if err != nil || !strings.Contains(page1, "1: line-0001") || !strings.Contains(page1, "use offset/limit") {
		t.Fatalf("big read page1 unexpected: err=%v len=%d", err, len(page1))
	}
	page2, err := fs["read"].Execute(t.Context(), d, `{"path":"big.txt","offset":500,"limit":10}`)
	if err != nil || !strings.Contains(page2, "500: line-0500") || !strings.Contains(page2, "509: line-0509") || strings.Contains(page2, "510: line-0510") {
		t.Fatalf("big read page2 unexpected: %q (err=%v)", page2, err)
	}

	// File with 250 short lines paginates at default 200 lines.
	var medium strings.Builder
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&medium, "m-%03d\n", i)
	}
	os.WriteFile(filepath.Join(d, "medium.txt"), []byte(medium.String()), 0o600)
	mPage, err := fs["read"].Execute(t.Context(), d, `{"path":"medium.txt"}`)
	if err != nil || !strings.Contains(mPage, "200: m-200") || strings.Contains(mPage, "201: m-201") || !strings.Contains(mPage, "lines 1-200 of 251") {
		t.Fatalf("medium read default pagination unexpected: err=%v got tail=%q", err, mPage[max(0, len(mPage)-120):])
	}

	// Binary file rejected cleanly.
	os.WriteFile(filepath.Join(d, "bin.dat"), []byte{'a', 'b', 0, 'c'}, 0o600)
	if _, err := fs["read"].Execute(t.Context(), d, `{"path":"bin.dat"}`); err == nil {
		t.Fatal("expected binary file rejection")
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

	fs := Files()
	absTarget := filepath.Join(ws, "sub", "note.txt")
	if _, err := fs["write"].Execute(t.Context(), ws, fmt.Sprintf(`{"path":%q,"content":"alpha"}`, absTarget)); err != nil {
		t.Fatalf("write abs in workspace failed: %v", err)
	}
	if _, err := fs["edit"].Execute(t.Context(), ws, fmt.Sprintf(`{"path":%q,"old":"alpha","content":"beta"}`, absTarget)); err != nil {
		t.Fatalf("edit abs in workspace failed: %v", err)
	}
	got, err := fs["read"].Execute(t.Context(), ws, fmt.Sprintf(`{"path":%q}`, absTarget))
	if err != nil || got != "beta" {
		t.Fatalf("read abs in workspace = %q, err=%v", got, err)
	}

	for _, name := range []string{"read", "write", "edit"} {
		if _, err := fs[name].Execute(t.Context(), ws, fmt.Sprintf(`{"path":%q,"old":"secret","content":"x"}`, outsideFile)); err == nil {
			t.Fatalf("%s allowed outside absolute path", name)
		}
		if _, err := fs[name].Execute(t.Context(), ws, fmt.Sprintf(`{"path":%q,"old":"secret","content":"x"}`, linkPath)); err == nil {
			t.Fatalf("%s allowed escaping symlink via absolute path", name)
		}
	}
}

func TestListGlobGrepWriteEditUpgrades(t *testing.T) {
	d := t.TempDir()
	fs := Files()

	// write creates parent directories inside workspace.
	if _, err := fs["write"].Execute(t.Context(), d, `{"path":"pkg/sub/hello.go","content":"package sub\n// needle alpha\n// needle beta\n"}`); err != nil {
		t.Fatalf("write nested failed: %v", err)
	}
	os.WriteFile(filepath.Join(d, ".gitignore"), []byte("ignored/\n*.log\n"), 0o600)
	os.MkdirAll(filepath.Join(d, "ignored"), 0o700)
	os.WriteFile(filepath.Join(d, "ignored", "skip.go"), []byte("package ignored\n// needle skip\n"), 0o600)
	os.WriteFile(filepath.Join(d, "app.log"), []byte("needle log\n"), 0o600)
	os.WriteFile(filepath.Join(d, "binary.bin"), []byte("needle\x00bin"), 0o600)

	// list returns sorted entries with trailing / for directories.
	listed, err := fs["list"].Execute(t.Context(), d, `{"path":"."}`)
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if !strings.Contains(listed, "ignored/\n") || !strings.Contains(listed, "pkg/") {
		t.Fatalf("list missing dir slash markers: %q", listed)
	}

	// glob supports ** and respects .gitignore.
	globOut, err := fs["glob"].Execute(t.Context(), d, `{"path":"**/*.go"}`)
	if err != nil {
		t.Fatalf("glob failed: %v", err)
	}
	if globOut != "pkg/sub/hello.go" {
		t.Fatalf("glob = %q, want pkg/sub/hello.go", globOut)
	}

	// grep single-file mode keeps `line: text`.
	single, err := fs["grep"].Execute(t.Context(), d, `{"path":"pkg/sub/hello.go","query":"needle"}`)
	if err != nil || !strings.Contains(single, "2: // needle alpha") || !strings.Contains(single, "3: // needle beta") {
		t.Fatalf("single grep = %q, err=%v", single, err)
	}

	// grep recursive directory mode respects .gitignore, skips binary, supports regex and include.
	dirGrep, err := fs["grep"].Execute(t.Context(), d, `{"query":"needle (alpha|skip|log)","regex":true,"include":"*.go"}`)
	if err != nil {
		t.Fatalf("dir grep failed: %v", err)
	}
	if !strings.Contains(dirGrep, "pkg/sub/hello.go:2: // needle alpha") || strings.Contains(dirGrep, "ignored/") || strings.Contains(dirGrep, "app.log") || strings.Contains(dirGrep, "binary.bin") {
		t.Fatalf("dir grep unexpected: %q", dirGrep)
	}

	// edit reports match count and supports replace_all.
	if _, err := fs["edit"].Execute(t.Context(), d, `{"path":"pkg/sub/hello.go","old":"needle","content":"target"}`); err == nil || !strings.Contains(err.Error(), "found 2") {
		t.Fatalf("expected match count error, got %v", err)
	}
	if _, err := fs["edit"].Execute(t.Context(), d, `{"path":"pkg/sub/hello.go","old":"needle","content":"target","replace_all":true}`); err != nil {
		t.Fatalf("edit replace_all failed: %v", err)
	}
	updated, _ := os.ReadFile(filepath.Join(d, "pkg/sub/hello.go"))
	if strings.Contains(string(updated), "needle") || strings.Count(string(updated), "target") != 2 {
		t.Fatalf("edit replace_all content unexpected: %q", updated)
	}
}

func TestCoreToolsDirectorySkillReadAndMultiEdit(t *testing.T) {
	d := t.TempDir()
	skills := t.TempDir()
	os.MkdirAll(filepath.Join(skills, "demo"), 0o700)
	os.WriteFile(filepath.Join(skills, "demo", "SKILL.md"), []byte("# Demo Skill\nfollow steps\n"), 0o600)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("secret"), 0o600)
	_ = os.Symlink(outside, filepath.Join(skills, "demo", "escape.md"))

	os.MkdirAll(filepath.Join(d, "sub"), 0o700)
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("alpha\nbeta\ngamma\n"), 0o600)

	t.Setenv("BRUS_SHELL", "1")
	core := Core(CoreOptions{SkillsDirs: []string{skills}})
	if len(core) != 5 {
		t.Fatalf("expected 5 core tools, got %d: %v", len(core), core)
	}
	for _, want := range []string{"read", "write", "edit", "bash", "web_fetch"} {
		if _, ok := core[want]; !ok {
			t.Fatalf("missing core tool %q", want)
		}
	}

	// Directory read returns sorted entries with trailing /.
	dirOut, err := core["read"].Execute(t.Context(), d, `{"path":"."}`)
	if err != nil || !strings.Contains(dirOut, "sub/") || !strings.Contains(dirOut, "a.txt") {
		t.Fatalf("core read dir = %q, err=%v", dirOut, err)
	}

	// @skills/ read loads valid skill and rejects symlink escapes / traversal.
	skOut, err := core["read"].Execute(t.Context(), d, `{"path":"@skills/demo/SKILL.md"}`)
	if err != nil || !strings.Contains(skOut, "Demo Skill") {
		t.Fatalf("skill read = %q, err=%v", skOut, err)
	}
	if _, err := core["read"].Execute(t.Context(), d, `{"path":"@skills/demo/escape.md"}`); err == nil {
		t.Fatal("expected symlink escape rejection for @skills/")
	}
	if _, err := core["read"].Execute(t.Context(), d, `{"path":"@skills/../secret.txt"}`); err == nil {
		t.Fatal("expected traversal rejection for @skills/")
	}

	// Multi-hunk edit applies sequentially and atomically.
	if _, err := core["edit"].Execute(t.Context(), d, `{"path":"a.txt","edits":[{"old":"alpha","content":"ALPHA"},{"old":"gamma","content":"GAMMA"}]}`); err != nil {
		t.Fatalf("multi edit failed: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(d, "a.txt"))
	if string(got) != "ALPHA\nbeta\nGAMMA\n" {
		t.Fatalf("multi edit result = %q", got)
	}
}

func TestPiStyleEditToleranceBOMCRLFAndFuzzy(t *testing.T) {
	d := t.TempDir()
	fs := Files()

	// 1. BOM + CRLF preservation + oldText/newText aliases + JSON-string edits + disjoint snapshot matching.
	p := filepath.Join(d, "win.txt")
	orig := "\ufefffirst line\r\nsecond \"quoted\" line   \r\nthird line\r\n"
	if err := os.WriteFile(p, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := `{"path":"win.txt","edits":"[{\"oldText\":\"first line\",\"newText\":\"FIRST\"},{\"oldText\":\"third line\",\"newText\":\"THIRD\"}]"}`
	res, err := fs["edit"].Execute(t.Context(), d, raw)
	if err != nil || !strings.Contains(res, "edited win.txt") || !strings.Contains(res, "2 replacement(s)") {
		t.Fatalf("pi edit failed: res=%q err=%v", res, err)
	}
	got, _ := os.ReadFile(p)
	want := "\ufeffFIRST\r\nsecond \"quoted\" line   \r\nTHIRD\r\n"
	if string(got) != want {
		t.Fatalf("BOM/CRLF not preserved:\ngot:  %q\nwant: %q", string(got), want)
	}

	// 2. Fuzzy match fallback (smart quotes + omitted trailing whitespace).
	rawFuzzy := `{"path":"win.txt","oldText":"second \u201cquoted\u201d line","content":"SECOND"}`
	if _, err := fs["edit"].Execute(t.Context(), d, rawFuzzy); err != nil {
		t.Fatalf("fuzzy edit failed: %v", err)
	}
	got, _ = os.ReadFile(p)
	if !strings.Contains(string(got), "SECOND\r\n") {
		t.Fatalf("fuzzy replacement missing: %q", string(got))
	}

	// 3. Overlapping edits in the same edits[] batch are rejected cleanly.
	overlap := `{"path":"win.txt","edits":[{"old":"FIRST\r\nSECOND","content":"X"},{"old":"SECOND\r\nTHIRD","content":"Y"}]}`
	if _, err := fs["edit"].Execute(t.Context(), d, overlap); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected overlap rejection, got %v", err)
	}
}

func TestCoreToolSchemasAreMinimal(t *testing.T) {
	t.Setenv("BRUS_SHELL", "1")
	core := Core(CoreOptions{})
	bashDesc := core["bash"].Schema.Description
	if strings.Contains(strings.ToLower(bashDesc), "grep") {
		t.Fatalf("core bash description references removed grep tool: %q", bashDesc)
	}
	bashProps := core["bash"].Schema.Parameters["properties"].(map[string]any)
	if _, ok := bashProps["background"]; ok {
		t.Fatal("core bash schema should omit background field")
	}
	editProps := core["edit"].Schema.Parameters["properties"].(map[string]any)
	for _, hidden := range []string{"start_line", "format"} {
		if _, ok := editProps[hidden]; ok {
			t.Fatalf("core edit schema should omit low-frequency field %q", hidden)
		}
	}
}
