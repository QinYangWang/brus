package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"golang.org/x/image/bmp"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPiBuiltinsRegistryAndPolicies(t *testing.T) {
	pi := PiBuiltins(CoreOptions{})
	if len(pi) != 7 {
		t.Fatalf("expected 7 Pi built-in tools, got %d: %v", len(pi), keysOf(pi))
	}
	for _, name := range []string{"read", "write", "edit", "grep", "find", "ls", "bash"} {
		tool, ok := pi[name]
		if !ok || tool.Schema.Name != name {
			t.Fatalf("missing or mismatched tool %q: ok=%v", name, ok)
		}
	}
	for _, name := range []string{"read", "grep", "find", "ls"} {
		if p := pi[name].PolicyFor(`{"path":"."}`); p != agent.Safe {
			t.Fatalf("%s expected Safe policy, got %s", name, p)
		}
	}
	for _, name := range []string{"write", "edit"} {
		if p := pi[name].PolicyFor(`{"path":"a"}`); p != agent.Verify {
			t.Fatalf("%s expected Verify policy, got %s", name, p)
		}
	}
	if p := pi["bash"].PolicyFor(`{"command":"pwd"}`); p != agent.Safe {
		t.Fatalf("read-only bash should be Safe, got %s", p)
	}
	if p := pi["bash"].PolicyFor(`{"command":"rm -rf out"}`); p != agent.Never {
		t.Fatalf("mutating bash should be Never, got %s", p)
	}

	aliases := SafeAliases()
	for name, tool := range aliases {
		if tool.Schema.Name != name {
			t.Fatalf("alias %q has schema name %q", name, tool.Schema.Name)
		}
	}
	if aliases["list"].PolicyFor(`{}`) != agent.Safe || aliases["glob"].PolicyFor(`{}`) != agent.Safe {
		t.Fatal("list and glob aliases must be Safe")
	}
	if aliases["shell"].PolicyFor(`{"command":"ls"}`) != agent.Safe ||
		aliases["shell"].PolicyFor(`{"command":"touch x"}`) != agent.Never {
		t.Fatal("shell alias must preserve Brus shell classification policy")
	}
}

func TestCoreDefaultAndPiBuiltinsModes(t *testing.T) {
	t.Setenv("BRUS_SHELL", "1")
	core := Core(CoreOptions{})
	if len(core) != 5 {
		t.Fatalf("default Core must stay 5 tools, got %d", len(core))
	}
	expanded := Core(CoreOptions{PiBuiltins: true})
	if len(expanded) != 8 {
		t.Fatalf("Core with PiBuiltins expected 8 tools, got %d: %v", len(expanded), keysOf(expanded))
	}
	for _, name := range []string{"grep", "find", "ls"} {
		if expanded[name].Schema.Name != name || expanded[name].PolicyFor(`{}`) != agent.Safe {
			t.Fatalf("expanded %s not wired correctly", name)
		}
	}

	t.Setenv("BRUS_SHELL", "0")
	noShell := Core(CoreOptions{})
	for _, name := range []string{"read", "write", "edit", "web_fetch", "grep", "find", "ls", "list", "glob"} {
		if _, ok := noShell[name]; !ok {
			t.Fatalf("BRUS_SHELL=0 missing %q", name)
		}
	}
	if _, ok := noShell["bash"]; ok {
		t.Fatal("BRUS_SHELL=0 must not expose bash")
	}
}

func TestPiReadImagesThroughEngine(t *testing.T) {
	ws := t.TempDir()
	eng := agent.Engine{Tools: PiBuiltins(CoreOptions{})}

	// PNG stays PNG and is returned as an image attachment.
	pngPath := filepath.Join(ws, "pic.png")
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pngPath, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	m := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "read", Arguments: `{"path":"pic.png"}`}}, false)
	if len(m.Images) != 1 || m.Images[0].MediaType != "image/png" {
		t.Fatalf("expected one PNG attachment, got images=%d content=%s", len(m.Images), m.Content)
	}
	if !strings.Contains(m.Content, "pic.png") || !strings.Contains(m.Content, "image/png") {
		t.Fatalf("image note missing path/mime: %q", m.Content)
	}
	raw, err := base64.StdEncoding.DecodeString(m.Images[0].Base64)
	if err != nil || !bytes.Equal(raw, pngBuf.Bytes()) {
		t.Fatalf("PNG bytes should round-trip unmodified when small: err=%v", err)
	}

	// JPEG stays JPEG.
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "pic.jpg"), jpgBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	m = eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "read", Arguments: `{"path":"pic.jpg"}`}}, false)
	if len(m.Images) != 1 || m.Images[0].MediaType != "image/jpeg" {
		t.Fatalf("expected JPEG attachment, got %+v content=%s", m.Images, m.Content)
	}

	// BMP is converted to PNG or JPEG.
	var bmpBuf bytes.Buffer
	if err := bmp.Encode(&bmpBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "pic.bmp"), bmpBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	m = eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "read", Arguments: `{"path":"pic.bmp"}`}}, false)
	if len(m.Images) != 1 || (m.Images[0].MediaType != "image/png" && m.Images[0].MediaType != "image/jpeg") {
		t.Fatalf("BMP should convert to PNG/JPEG attachment, got %d images content=%s", len(m.Images), m.Content)
	}
	if !strings.Contains(m.Content, "Image converted from image/bmp") {
		t.Fatalf("BMP conversion hint missing: %q", m.Content)
	}

	// Oversized dimensions are resized within 2000x2000 and include a coordinate mapping note.
	wide := image.NewRGBA(image.Rect(0, 0, 2400, 800))
	var wideBuf bytes.Buffer
	if err := png.Encode(&wideBuf, wide); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "wide.png"), wideBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	m = eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "read", Arguments: `{"path":"wide.png"}`}}, false)
	if len(m.Images) != 1 {
		t.Fatalf("expected resized image attachment, got %d content=%q", len(m.Images), m.Content)
	}
	resizedBytes, err := base64.StdEncoding.DecodeString(m.Images[0].Base64)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(resizedBytes))
	if err != nil || cfg.Width > piMaxImageDim || cfg.Height > piMaxImageDim {
		t.Fatalf("resized dimensions out of bounds: cfg=%+v err=%v", cfg, err)
	}
	if !strings.Contains(m.Content, "original 2400x800") || !strings.Contains(m.Content, "Multiply coordinates") {
		t.Fatalf("dimension note missing: %q", m.Content)
	}

	// Direct Execute also succeeds (text note fallback) and binary non-images stay rejected.
	tool := piReadTool(false, nil)
	if txt, err := tool.Execute(t.Context(), ws, `{"path":"pic.png"}`); err != nil || !strings.Contains(txt, "Read image file") {
		t.Fatalf("Execute image fallback failed: %q %v", txt, err)
	}
	writeTestFile(t, filepath.Join(ws, "data.bin"), "abc\x00def")
	if _, err := tool.Execute(t.Context(), ws, `{"path":"data.bin"}`); err == nil {
		t.Fatal("binary non-image should be rejected")
	}

	// Symlink to image outside workspace is blocked.
	outsideImg := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outsideImg, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideImg, filepath.Join(ws, "link.png")); err != nil {
		t.Skip(err)
	}
	if m := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "read", Arguments: `{"path":"link.png"}`}}, false); len(m.Images) != 0 || !strings.HasPrefix(m.Content, "error:") {
		t.Fatalf("escaping image symlink should fail: %+v", m)
	}
}

func TestPiReadPaginationAndLimits(t *testing.T) {
	ws := t.TempDir()
	var sb strings.Builder
	for i := 1; i <= 2500; i++ {
		fmt.Fprintf(&sb, "line-%04d\n", i)
	}
	writeTestFile(t, filepath.Join(ws, "big.txt"), sb.String())
	read := PiBuiltins(CoreOptions{})["read"]

	// Pi raw output (no line number prefixes), default 2000 lines.
	p1, err := read.Execute(t.Context(), ws, `{"path":"big.txt"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p1, "line-0001\nline-0002\n") || !strings.Contains(p1, "\nline-2000") || strings.Contains(p1, "line-2001") {
		t.Fatalf("default 2000-line page mismatch (len=%d)", len(p1))
	}
	if !strings.Contains(p1, "Use offset=2001 to continue.") {
		t.Fatalf("missing continuation notice: %q", tailOf(p1))
	}

	// Explicit limit honored with remaining-lines notice.
	p2, err := read.Execute(t.Context(), ws, `{"path":"big.txt","offset":2490,"limit":5}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p2, "line-2490\n") || !strings.Contains(p2, "more lines in file. Use offset=2495 to continue.") {
		t.Fatalf("explicit limit page mismatch: %q", p2)
	}

	// Offset beyond EOF returns an error.
	if _, err := read.Execute(t.Context(), ws, `{"path":"big.txt","offset":99999}`); err == nil || !strings.Contains(err.Error(), "beyond end of file") {
		t.Fatalf("expected beyond-EOF error, got %v", err)
	}

	// Byte cap (>50KB in fewer than 2000 lines).
	var wide strings.Builder
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&wide, "row-%04d-%s\n", i, strings.Repeat("y", 115))
	}
	writeTestFile(t, filepath.Join(ws, "wide.txt"), wide.String())
	bPage, err := read.Execute(t.Context(), ws, `{"path":"wide.txt"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bPage, piFormatSize(piDefaultMaxBytes)+" limit)") || len(bPage) > piDefaultMaxBytes+512 {
		t.Fatalf("byte cap page unexpected len=%d tail=%q", len(bPage), tailOf(bPage))
	}

	// First line exceeding 50KB points at bash fallback.
	writeTestFile(t, filepath.Join(ws, "oneline.txt"), strings.Repeat("z", piDefaultMaxBytes+100)+"\nsecond\n")
	longLine, err := read.Execute(t.Context(), ws, `{"path":"oneline.txt"}`)
	if err != nil || !strings.Contains(longLine, "exceeds "+piFormatSize(piDefaultMaxBytes)+" limit") || !strings.Contains(longLine, "sed -n '1p' oneline.txt") {
		t.Fatalf("oversized first line notice mismatch: %q err=%v", longLine, err)
	}

	// Cancellation before/during read.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := read.Execute(ctx, ws, `{"path":"big.txt"}`); err == nil {
		t.Fatal("cancelled context must abort read")
	}
}

func TestPiEditSchemaAndOldTextNewText(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "a.txt"), "alpha beta gamma\n")
	pi := PiBuiltins(CoreOptions{})
	schemaProps := pi["edit"].Schema.Parameters["properties"].(map[string]any)
	editsSchema := schemaProps["edits"].(map[string]any)
	itemProps := editsSchema["items"].(map[string]any)["properties"].(map[string]any)
	if _, ok := itemProps["oldText"]; !ok {
		t.Fatal("edit schema items must expose oldText")
	}
	if _, ok := itemProps["newText"]; !ok {
		t.Fatal("edit schema items must expose newText")
	}

	out, err := pi["edit"].Execute(t.Context(), ws, `{"path":"a.txt","edits":[{"oldText":"alpha","newText":"ALPHA"},{"oldText":"gamma","newText":"GAMMA"}]}`)
	if err != nil || !strings.Contains(out, "2 replacement(s)") {
		t.Fatalf("Pi oldText/newText edit failed: out=%q err=%v", out, err)
	}
	b, _ := os.ReadFile(filepath.Join(ws, "a.txt"))
	if string(b) != "ALPHA beta GAMMA\n" {
		t.Fatalf("unexpected edit content %q", b)
	}
	// Top-level oldText/newText legacy alias also works.
	if _, err := pi["edit"].Execute(t.Context(), ws, `{"path":"a.txt","oldText":"beta","newText":"BETA"}`); err != nil {
		t.Fatal(err)
	}
}

func TestPiGrepParityAndBoundaries(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "sub", "a.go"), "alpha\nhit one\nhit two\nomega\naaab\na+b\n")
	writeTestFile(t, filepath.Join(ws, "sub", ".hidden.go"), "HIDDEN_HIT\n")
	writeTestFile(t, filepath.Join(ws, "other.go"), "hit other\n")
	writeTestFile(t, filepath.Join(ws, "note.txt"), "hit note\n")
	writeTestFile(t, filepath.Join(ws, ".gitignore"), "ignored/\n*.log\n")
	writeTestFile(t, filepath.Join(ws, "ignored", "x.go"), "hit ignored\n")
	writeTestFile(t, filepath.Join(ws, "skip.log"), "hit log\n")
	writeTestFile(t, filepath.Join(ws, ".git", "config.go"), "hit git\n")
	grep := PiBuiltins(CoreOptions{})["grep"]

	// Pi pattern defaults to regex; literal:true switches to literal.
	reOut, err := grep.Execute(t.Context(), ws, `{"pattern":"a+b","path":"sub/a.go"}`)
	if err != nil || !strings.Contains(reOut, "a.go:5: aaab") || strings.Contains(reOut, "a+b\n") {
		t.Fatalf("regex default mismatch: %q err=%v", reOut, err)
	}
	litOut, err := grep.Execute(t.Context(), ws, `{"pattern":"a+b","literal":true,"path":"sub/a.go"}`)
	if err != nil || !strings.Contains(litOut, "a.go:6: a+b") || strings.Contains(litOut, "aaab") {
		t.Fatalf("literal flag mismatch: %q err=%v", litOut, err)
	}

	// Directory search respects .gitignore, skips .git, includes dotfiles, filters by glob.
	dirOut, err := grep.Execute(t.Context(), ws, `{"pattern":"hit","glob":"*.go"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dirOut, "sub/a.go:2: hit one") || !strings.Contains(dirOut, "other.go:1: hit other") {
		t.Fatalf("missing expected matches: %q", dirOut)
	}
	for _, bad := range []string{"ignored/", "skip.log", "hit note", ".git/config.go", "HIDDEN_HIT"} {
		if strings.Contains(dirOut, bad) {
			t.Fatalf("unexpected %q in glob-filtered grep: %q", bad, dirOut)
		}
	}
	hiddenOut, err := grep.Execute(t.Context(), ws, `{"pattern":"HIDDEN","glob":"*.go"}`)
	if err != nil || !strings.Contains(hiddenOut, "sub/.hidden.go:1: HIDDEN_HIT") {
		t.Fatalf("hidden dotfile should be searched with --hidden parity: %q err=%v", hiddenOut, err)
	}

	// Context format and ignoreCase.
	ctxOut, err := grep.Execute(t.Context(), ws, `{"pattern":"HIT ONE","path":"sub/a.go","ignoreCase":true,"context":1}`)
	if err != nil || !strings.Contains(ctxOut, "a.go:2: hit one") || !strings.Contains(ctxOut, "a.go-1- alpha") || !strings.Contains(ctxOut, "a.go-3- hit two") {
		t.Fatalf("context/ignoreCase output mismatch: %q err=%v", ctxOut, err)
	}

	// Match limit notice and no-match message.
	limOut, err := grep.Execute(t.Context(), ws, `{"pattern":"hit","limit":2}`)
	if err != nil || !strings.Contains(limOut, "[2 matches limit reached. Use limit=4 for more, or refine pattern]") {
		t.Fatalf("limit notice missing: %q err=%v", limOut, err)
	}
	noneOut, err := grep.Execute(t.Context(), ws, `{"pattern":"does-not-exist-xyz"}`)
	if err != nil || noneOut != "No matches found" {
		t.Fatalf("no-match output = %q, err=%v", noneOut, err)
	}

	// Long lines clipped at 500 chars with notice.
	writeTestFile(t, filepath.Join(ws, "long.txt"), "needle "+strings.Repeat("q", 600)+"\n")
	longOut, err := grep.Execute(t.Context(), ws, `{"pattern":"needle","path":"long.txt"}`)
	if err != nil || !strings.Contains(longOut, "... [truncated]") || !strings.Contains(longOut, "Some lines truncated to 500 chars") {
		t.Fatalf("long line truncation missing: %q err=%v", longOut, err)
	}

	// Path boundaries: absolute inside workspace works; outside and escaping symlinks fail.
	absOut, err := grep.Execute(t.Context(), ws, fmt.Sprintf(`{"pattern":"needle","path":%q}`, filepath.Join(ws, "long.txt")))
	if err != nil || !strings.Contains(absOut, "long.txt:1:") {
		t.Fatalf("absolute in-workspace grep failed: %q %v", absOut, err)
	}
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "secret.txt"), "needle secret\n")
	for _, badPath := range []string{outside, "../", filepath.Join(outside, "secret.txt")} {
		if _, err := grep.Execute(t.Context(), ws, fmt.Sprintf(`{"pattern":"needle","path":%q}`, badPath)); err == nil {
			t.Fatalf("grep allowed outside path %q", badPath)
		}
	}
	if err := os.Symlink(outside, filepath.Join(ws, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	if _, err := grep.Execute(t.Context(), ws, `{"pattern":"needle","path":"escape-dir"}`); err == nil {
		t.Fatal("grep allowed escaping symlink directory")
	}

	// Brus Files() grep also accepts pattern alias while preserving query behavior.
	if out, err := Files()["grep"].Execute(t.Context(), ws, `{"pattern":"needle","path":"long.txt"}`); err != nil || !strings.Contains(out, "1: needle") {
		t.Fatalf("Brus grep pattern alias failed: %q %v", out, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := grep.Execute(ctx, ws, `{"pattern":"hit"}`); err == nil {
		t.Fatal("cancelled grep must fail")
	}
}

func TestPiFindAndLsParityAndBoundaries(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "src", "main.go"), "package main\n")
	writeTestFile(t, filepath.Join(ws, "src", "lib.ts"), "export {}\n")
	writeTestFile(t, filepath.Join(ws, "pkg", "src", "deep.go"), "package src\n")
	writeTestFile(t, filepath.Join(ws, "UPPER.GO"), "package up\n")
	writeTestFile(t, filepath.Join(ws, ".dotfile"), "dot\n")
	writeTestFile(t, filepath.Join(ws, ".gitignore"), "ignored/\n*.log\n")
	writeTestFile(t, filepath.Join(ws, "ignored", "skip.go"), "skip\n")
	writeTestFile(t, filepath.Join(ws, ".git", "head.go"), "git\n")

	find := PiBuiltins(CoreOptions{})["find"]
	out, err := find.Execute(t.Context(), ws, `{"pattern":"*.go"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "src/main.go") || !strings.Contains(out, "pkg/src/deep.go") || !strings.Contains(out, "UPPER.GO") {
		t.Fatalf("find smart-case basename match missing: %q", out)
	}
	if strings.Contains(out, "ignored") || strings.Contains(out, ".git") || strings.Contains(out, ".ts") {
		t.Fatalf("find leaked ignored or non-matching paths: %q", out)
	}

	// Path pattern anchored relative to search path.
	anchored, err := find.Execute(t.Context(), ws, `{"pattern":"src/*.go"}`)
	if err != nil || anchored != "src/main.go" {
		t.Fatalf("anchored find pattern = %q, err=%v", anchored, err)
	}

	// Results relative to search subdirectory, limit notice, and no-results message.
	subOut, err := find.Execute(t.Context(), ws, `{"pattern":"*.go","path":"pkg"}`)
	if err != nil || subOut != "src/deep.go" {
		t.Fatalf("subdirectory find output = %q, err=%v", subOut, err)
	}
	limOut, err := find.Execute(t.Context(), ws, `{"pattern":"*.go","limit":1}`)
	if err != nil || !strings.Contains(limOut, "[1 results limit reached. Use limit=2 for more, or refine pattern]") {
		t.Fatalf("find limit notice missing: %q err=%v", limOut, err)
	}
	noneOut, err := find.Execute(t.Context(), ws, `{"pattern":"*.zzz"}`)
	if err != nil || noneOut != "No files found matching pattern" {
		t.Fatalf("find no-results = %q err=%v", noneOut, err)
	}

	ls := PiBuiltins(CoreOptions{})["ls"]
	lsOut, err := ls.Execute(t.Context(), ws, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"src/", ".dotfile", ".gitignore", ".git/"} {
		if !strings.Contains(lsOut, want) {
			t.Fatalf("ls missing %q: %q", want, lsOut)
		}
	}
	if strings.Index(lsOut, ".dotfile") > strings.Index(lsOut, "src/") {
		t.Fatalf("ls should sort alphabetically: %q", lsOut)
	}
	if subLs, err := ls.Execute(t.Context(), ws, `{"path":"src"}`); err != nil || !strings.Contains(subLs, "main.go") {
		t.Fatalf("ls src dir failed: %q %v", subLs, err)
	}
	os.Mkdir(filepath.Join(ws, "emptydir"), 0o755)
	if emptyOut, err := ls.Execute(t.Context(), ws, `{"path":"emptydir"}`); err != nil || emptyOut != "(empty directory)" {
		t.Fatalf("empty ls = %q err=%v", emptyOut, err)
	}
	limLs, err := ls.Execute(t.Context(), ws, `{"limit":1}`)
	if err != nil || !strings.Contains(limLs, "entries limit reached") {
		t.Fatalf("ls limit notice missing: %q %v", limLs, err)
	}
	if _, err := ls.Execute(t.Context(), ws, `{"path":"src/main.go"}`); err == nil || !strings.Contains(err.Error(), "Not a directory") {
		t.Fatalf("ls on file should fail with Not a directory: %v", err)
	}
	if _, err := ls.Execute(t.Context(), ws, `{"path":"missing-dir"}`); err == nil {
		t.Fatal("ls missing dir should fail")
	}

	// Boundaries shared by find and ls.
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(ws, "outside-link")); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []agent.Tool{find, ls} {
		for _, badPath := range []string{outside, "../..", "outside-link"} {
			raw := fmt.Sprintf(`{"pattern":"*","path":%q}`, badPath)
			if tool.Schema.Name == "ls" {
				raw = fmt.Sprintf(`{"path":%q}`, badPath)
			}
			if _, err := tool.Execute(t.Context(), ws, raw); err == nil {
				t.Fatalf("%s allowed escaping path %q", tool.Schema.Name, badPath)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		raw := `{"pattern":"*"}`
		if tool.Schema.Name == "ls" {
			raw = `{}`
		}
		if _, err := tool.Execute(ctx, ws, raw); err == nil {
			t.Fatalf("%s ignored cancellation", tool.Schema.Name)
		}
	}

	// Files() exposes find and ls alongside Brus list and glob.
	files := Files()
	for _, name := range []string{"find", "ls", "list", "glob", "grep"} {
		if files[name].Schema.Name != name || files[name].PolicyFor(`{}`) != agent.Safe {
			t.Fatalf("Files() missing Safe %q", name)
		}
	}
}

func TestPiShellStreamingExecuteCancellationAndWorkdir(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "sub", "hello.txt"), "inside\n")
	b := Bash()
	if b.Execute == nil || b.Stream == nil {
		t.Fatal("Bash must support both Execute and Stream")
	}

	var streamed strings.Builder
	out, err := b.Stream(t.Context(), ws, `{"command":"printf 'one\\ntwo\\n'","cwd":"sub"}`, func(s string) error {
		streamed.WriteString(s)
		return nil
	})
	if err != nil || strings.TrimSpace(out) != "one\ntwo" || !strings.Contains(streamed.String(), "one") {
		t.Fatalf("streaming bash cwd failed: out=%q streamed=%q err=%v", out, streamed.String(), err)
	}
	execOut, err := b.Execute(t.Context(), ws, `{"command":"cat sub/hello.txt"}`)
	if err != nil || strings.TrimSpace(execOut) != "inside" {
		t.Fatalf("Bash.Execute fallback failed: %q %v", execOut, err)
	}
	if _, err := b.Execute(t.Context(), ws, fmt.Sprintf(`{"command":"pwd","cwd":%q}`, t.TempDir())); err == nil {
		t.Fatal("bash cwd outside workspace must be rejected")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
	defer cancel()
	start := time.Now()
	cancelOut, err := b.Stream(ctx, ws, `{"command":"sleep 5"}`, nil)
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Fatalf("cancelled bash took too long: %v", elapsed)
	}
	if err == nil && cancelOut == "" {
		t.Fatal("cancelled bash must report an outcome")
	}
}

func TestPiRegistryEndToEndEngineInvoke(t *testing.T) {
	t.Setenv("BRUS_SHELL", "1")
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "notes.txt"), "alpha\nbeta\nneedle here\ngamma\n")

	// Compose a registry from Core(PiBuiltins) and existing RuntimeTools plus SafeAliases.
	reg := Core(CoreOptions{PiBuiltins: true})
	for k, v := range SafeAliases() {
		if _, exists := reg[k]; !exists {
			reg[k] = v
		}
	}
	for name, tool := range reg {
		if tool.Schema.Name != name {
			t.Fatalf("registry key %q mismatches schema name %q", name, tool.Schema.Name)
		}
	}
	eng := agent.Engine{Tools: reg}
	calls := []struct {
		name    string
		raw     string
		want    string
		approve bool
	}{
		{"write", `{"path":"out/new.txt","content":"hello world\n"}`, "saved", true},
		{"edit", `{"path":"out/new.txt","edits":[{"oldText":"hello","newText":"hi"}]}`, "edited", true},
		{"read", `{"path":"out/new.txt"}`, "hi world", false},
		{"ls", `{"path":"out"}`, "new.txt", false},
		{"find", `{"pattern":"*.txt","path":"out"}`, "new.txt", false},
		{"grep", `{"pattern":"needle","path":"notes.txt"}`, "notes.txt:3: needle here", false},
		{"bash", `{"command":"printf pi-ok"}`, "pi-ok", false},
		{"list", `{"path":"out"}`, "new.txt", false},
		{"glob", `{"path":"*.txt"}`, "notes.txt", false},
	}
	for i, tc := range calls {
		msg := eng.Invoke(t.Context(), ws, ai.Call{
			ID:       fmt.Sprintf("c%d", i),
			Type:     "function",
			Function: ai.Function{Name: tc.name, Arguments: tc.raw},
		}, tc.approve)
		if !strings.Contains(msg.Content, tc.want) {
			t.Fatalf("%s returned %q, want substring %q", tc.name, msg.Content, tc.want)
		}
	}
}

func keysOf(m map[string]agent.Tool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func tailOf(s string) string {
	if len(s) > 200 {
		return s[len(s)-200:]
	}
	return s
}
