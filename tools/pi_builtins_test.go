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

	"github.com/QinYangWang/brus/agent"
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

func TestBuiltinsRegistryAndPolicies(t *testing.T) {
	b := Builtins(Options{})
	if len(b) != 7 {
		t.Fatalf("expected 7 built-in tools, got %d: %v", len(b), keysOf(b))
	}
	for _, name := range []string{"Read", "Write", "Edit", "Grep", "Glob", "Bash", "WebFetch"} {
		tool, ok := b[name]
		if !ok || tool.Name != name {
			t.Fatalf("missing or mismatched tool %q: ok=%v", name, ok)
		}
	}
	for _, name := range []string{"Read", "Grep", "Glob", "WebFetch"} {
		if p := b[name].PolicyFor(`{"path":"."}`); p != agent.Safe {
			t.Fatalf("%s expected Safe policy, got %s", name, p)
		}
	}
	for _, name := range []string{"Write", "Edit"} {
		if p := b[name].PolicyFor(`{"path":"a"}`); p != agent.Verify {
			t.Fatalf("%s expected Verify policy, got %s", name, p)
		}
	}
	if p := b["Bash"].PolicyFor(`{"command":"pwd"}`); p != agent.Safe {
		t.Fatalf("read-only bash should be Safe, got %s", p)
	}
	if p := b["Bash"].PolicyFor(`{"command":"rm -rf out"}`); p != agent.Never {
		t.Fatalf("mutating bash should be Never, got %s", p)
	}
}

func TestReadImagesAndResize(t *testing.T) {
	ws := t.TempDir()
	b := Builtins(Options{})
	read := b["Read"]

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
	res := read.ExecuteCall(t.Context(), ws, `{"path":"pic.png"}`, nil)
	if res.IsError || len(res.Images) != 1 || res.Images[0].MimeType != "image/png" {
		t.Fatalf("expected one PNG attachment, got images=%d content=%s", len(res.Images), res.Content)
	}
	if !strings.Contains(res.Content, "pic.png") || !strings.Contains(res.Content, "image/png") {
		t.Fatalf("image note missing path/mime: %q", res.Content)
	}
	raw, err := base64.StdEncoding.DecodeString(res.Images[0].Data)
	if err != nil || !bytes.Equal(raw, pngBuf.Bytes()) {
		t.Fatalf("PNG bytes should round-trip unmodified when small: err=%v", err)
	}

	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "pic.jpg"), jpgBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	res = read.ExecuteCall(t.Context(), ws, `{"path":"pic.jpg"}`, nil)
	if len(res.Images) != 1 || res.Images[0].MimeType != "image/jpeg" {
		t.Fatalf("expected JPEG attachment, got %+v content=%s", res.Images, res.Content)
	}

	var bmpBuf bytes.Buffer
	if err := bmp.Encode(&bmpBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "pic.bmp"), bmpBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	res = read.ExecuteCall(t.Context(), ws, `{"path":"pic.bmp"}`, nil)
	if len(res.Images) != 1 || (res.Images[0].MimeType != "image/png" && res.Images[0].MimeType != "image/jpeg") {
		t.Fatalf("BMP should convert to PNG/JPEG attachment, got %d images content=%s", len(res.Images), res.Content)
	}
	if !strings.Contains(res.Content, "Image converted from image/bmp") {
		t.Fatalf("BMP conversion hint missing: %q", res.Content)
	}

	wide := image.NewRGBA(image.Rect(0, 0, 2400, 800))
	var wideBuf bytes.Buffer
	if err := png.Encode(&wideBuf, wide); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "wide.png"), wideBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	res = read.ExecuteCall(t.Context(), ws, `{"path":"wide.png"}`, nil)
	if len(res.Images) != 1 {
		t.Fatalf("expected resized image attachment, got %d content=%q", len(res.Images), res.Content)
	}
	resizedBytes, err := base64.StdEncoding.DecodeString(res.Images[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(resizedBytes))
	if err != nil || cfg.Width > piMaxImageDim || cfg.Height > piMaxImageDim {
		t.Fatalf("resized dimensions out of bounds: cfg=%+v err=%v", cfg, err)
	}
	if !strings.Contains(res.Content, "original 2400x800") || !strings.Contains(res.Content, "Multiply coordinates") {
		t.Fatalf("dimension note missing: %q", res.Content)
	}

	imgRes, err := read.Execute(t.Context(), ws, `{"path":"pic.png"}`, nil)
	if err != nil || !strings.Contains(imgRes.Content, "Read image file") || len(imgRes.Images) != 1 {
		t.Fatalf("Execute image result failed: %+v %v", imgRes, err)
	}
	writeTestFile(t, filepath.Join(ws, "data.bin"), "abc\x00def")
	if _, err := read.Execute(t.Context(), ws, `{"path":"data.bin"}`, nil); err == nil {
		t.Fatal("binary non-image should be rejected")
	}

	outsideImg := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outsideImg, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideImg, filepath.Join(ws, "link.png")); err != nil {
		t.Skip(err)
	}
	if esc := read.ExecuteCall(t.Context(), ws, `{"path":"link.png"}`, nil); len(esc.Images) != 0 || !strings.HasPrefix(esc.Content, "error:") {
		t.Fatalf("escaping image symlink should fail: %+v", esc)
	}
}

func TestPiReadPaginationAndLimits(t *testing.T) {
	ws := t.TempDir()
	var sb strings.Builder
	for i := 1; i <= 2500; i++ {
		fmt.Fprintf(&sb, "line-%04d\n", i)
	}
	writeTestFile(t, filepath.Join(ws, "big.txt"), sb.String())
	read := Builtins(Options{})["Read"]

	p1, err := read.Execute(t.Context(), ws, `{"path":"big.txt"}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p1.Content, "line-0001\nline-0002\n") || !strings.Contains(p1.Content, "\nline-2000") || strings.Contains(p1.Content, "line-2001") {
		t.Fatalf("default 2000-line page mismatch (len=%d)", len(p1.Content))
	}
	if !strings.Contains(p1.Content, "Use offset=2001 to continue.") {
		t.Fatalf("missing continuation notice: %q", tailOf(p1.Content))
	}

	p2, err := read.Execute(t.Context(), ws, `{"path":"big.txt","offset":2490,"limit":5}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p2.Content, "line-2490\n") || !strings.Contains(p2.Content, "more lines in file. Use offset=2495 to continue.") {
		t.Fatalf("explicit limit page mismatch: %q", p2.Content)
	}

	if _, err := read.Execute(t.Context(), ws, `{"path":"big.txt","offset":99999}`, nil); err == nil || !strings.Contains(err.Error(), "beyond end of file") {
		t.Fatalf("expected beyond-EOF error, got %v", err)
	}

	var wide strings.Builder
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&wide, "row-%04d-%s\n", i, strings.Repeat("y", 115))
	}
	writeTestFile(t, filepath.Join(ws, "wide.txt"), wide.String())
	bPage, err := read.Execute(t.Context(), ws, `{"path":"wide.txt"}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bPage.Content, piFormatSize(piDefaultMaxBytes)+" limit)") || len(bPage.Content) > piDefaultMaxBytes+512 {
		t.Fatalf("byte cap page unexpected len=%d tail=%q", len(bPage.Content), tailOf(bPage.Content))
	}

	writeTestFile(t, filepath.Join(ws, "oneline.txt"), strings.Repeat("z", piDefaultMaxBytes+100)+"\nsecond\n")
	longLine, err := read.Execute(t.Context(), ws, `{"path":"oneline.txt"}`, nil)
	if err != nil || !strings.Contains(longLine.Content, "exceeds "+piFormatSize(piDefaultMaxBytes)+" limit") || !strings.Contains(longLine.Content, "sed -n '1p' oneline.txt") {
		t.Fatalf("oversized first line notice mismatch: %q err=%v", longLine.Content, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := read.Execute(ctx, ws, `{"path":"big.txt"}`, nil); err == nil {
		t.Fatal("cancelled context must abort read")
	}
}

func TestPiGrepFormatAndBoundaries(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "sub", "a.go"), "alpha\nhit one\nhit two\nomega\naaab\na+b\n")
	writeTestFile(t, filepath.Join(ws, "sub", ".hidden.go"), "HIDDEN_HIT\n")
	writeTestFile(t, filepath.Join(ws, "other.go"), "hit other\n")
	writeTestFile(t, filepath.Join(ws, "note.txt"), "hit note\n")
	writeTestFile(t, filepath.Join(ws, ".gitignore"), "ignored/\n*.log\n")
	writeTestFile(t, filepath.Join(ws, "ignored", "x.go"), "hit ignored\n")
	writeTestFile(t, filepath.Join(ws, "skip.log"), "hit log\n")
	writeTestFile(t, filepath.Join(ws, ".git", "config.go"), "hit git\n")
	grep := Builtins(Options{})["Grep"]

	reOut, err := grep.Execute(t.Context(), ws, `{"pattern":"a+b","path":"sub/a.go"}`, nil)
	if err != nil || !strings.Contains(reOut.Content, "a.go:5: aaab") || strings.Contains(reOut.Content, "a+b\n") {
		t.Fatalf("regex default mismatch: %q err=%v", reOut.Content, err)
	}
	litOut, err := grep.Execute(t.Context(), ws, `{"pattern":"a+b","literal":true,"path":"sub/a.go"}`, nil)
	if err != nil || !strings.Contains(litOut.Content, "a.go:6: a+b") || strings.Contains(litOut.Content, "aaab") {
		t.Fatalf("literal flag mismatch: %q err=%v", litOut.Content, err)
	}

	dirOut, err := grep.Execute(t.Context(), ws, `{"pattern":"hit","glob":"*.go"}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dirOut.Content, "sub/a.go:2: hit one") || !strings.Contains(dirOut.Content, "other.go:1: hit other") {
		t.Fatalf("missing expected matches: %q", dirOut.Content)
	}
	for _, bad := range []string{"ignored/", "skip.log", "hit note", ".git/config.go", "HIDDEN_HIT"} {
		if strings.Contains(dirOut.Content, bad) {
			t.Fatalf("unexpected %q in glob-filtered grep: %q", bad, dirOut.Content)
		}
	}
	hiddenOut, err := grep.Execute(t.Context(), ws, `{"pattern":"HIDDEN","glob":"*.go"}`, nil)
	if err != nil || !strings.Contains(hiddenOut.Content, "sub/.hidden.go:1: HIDDEN_HIT") {
		t.Fatalf("hidden dotfile should be searched: %q err=%v", hiddenOut.Content, err)
	}

	ctxOut, err := grep.Execute(t.Context(), ws, `{"pattern":"HIT ONE","path":"sub/a.go","ignoreCase":true,"context":1}`, nil)
	if err != nil || !strings.Contains(ctxOut.Content, "a.go:2: hit one") || !strings.Contains(ctxOut.Content, "a.go-1- alpha") || !strings.Contains(ctxOut.Content, "a.go-3- hit two") || strings.Contains(ctxOut.Content, "--") {
		t.Fatalf("context/ignoreCase output mismatch: %q err=%v", ctxOut.Content, err)
	}
	noCtxOut := grep.ExecuteCall(t.Context(), ws, `{"pattern":"hit","path":"sub/a.go"}`, nil)
	if noCtxOut.IsError || strings.Contains(noCtxOut.Content, "alpha") || strings.Contains(noCtxOut.Content, "--") {
		t.Fatalf("default grep must emit only path:line: text matches: %q", noCtxOut.Content)
	}

	limOut, err := grep.Execute(t.Context(), ws, `{"pattern":"hit","limit":2}`, nil)
	if err != nil || !strings.Contains(limOut.Content, "[2 matches limit reached. Use limit=4 for more, or refine pattern]") {
		t.Fatalf("limit notice missing: %q err=%v", limOut.Content, err)
	}
	noneOut, err := grep.Execute(t.Context(), ws, `{"pattern":"does-not-exist-xyz"}`, nil)
	if err != nil || noneOut.Content != "No matches found" {
		t.Fatalf("no-match output = %q, err=%v", noneOut.Content, err)
	}

	writeTestFile(t, filepath.Join(ws, "long.txt"), "needle "+strings.Repeat("q", 600)+"\n")
	longOut, err := grep.Execute(t.Context(), ws, `{"pattern":"needle","path":"long.txt"}`, nil)
	if err != nil || !strings.Contains(longOut.Content, "... [truncated]") || !strings.Contains(longOut.Content, "Some lines truncated to 500 chars") {
		t.Fatalf("long line truncation missing: %q err=%v", longOut.Content, err)
	}

	absOut, err := grep.Execute(t.Context(), ws, fmt.Sprintf(`{"pattern":"needle","path":%q}`, filepath.Join(ws, "long.txt")), nil)
	if err != nil || !strings.Contains(absOut.Content, "long.txt:1:") {
		t.Fatalf("absolute in-workspace grep failed: %q %v", absOut.Content, err)
	}
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "secret.txt"), "needle secret\n")
	for _, badPath := range []string{outside, "../", filepath.Join(outside, "secret.txt")} {
		if _, err := grep.Execute(t.Context(), ws, fmt.Sprintf(`{"pattern":"needle","path":%q}`, badPath), nil); err == nil {
			t.Fatalf("grep allowed outside path %q", badPath)
		}
	}
	if err := os.Symlink(outside, filepath.Join(ws, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	if _, err := grep.Execute(t.Context(), ws, `{"pattern":"needle","path":"escape-dir"}`, nil); err == nil {
		t.Fatal("grep allowed escaping symlink directory")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := grep.Execute(ctx, ws, `{"pattern":"hit"}`, nil); err == nil {
		t.Fatal("cancelled grep must fail")
	}
}

func TestPiFindAndDirectoryReadParityAndBoundaries(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "src", "main.go"), "package main\n")
	writeTestFile(t, filepath.Join(ws, "src", "lib.ts"), "export {}\n")
	writeTestFile(t, filepath.Join(ws, "pkg", "src", "deep.go"), "package src\n")
	writeTestFile(t, filepath.Join(ws, "UPPER.GO"), "package up\n")
	writeTestFile(t, filepath.Join(ws, ".dotfile"), "dot\n")
	writeTestFile(t, filepath.Join(ws, ".gitignore"), "ignored/\n*.log\n")
	writeTestFile(t, filepath.Join(ws, "ignored", "skip.go"), "skip\n")
	writeTestFile(t, filepath.Join(ws, ".git", "head.go"), "git\n")

	find := Builtins(Options{})["Glob"]
	out, err := find.Execute(t.Context(), ws, `{"pattern":"*.go"}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Content, "src/main.go") || !strings.Contains(out.Content, "pkg/src/deep.go") || !strings.Contains(out.Content, "UPPER.GO") {
		t.Fatalf("find smart-case basename match missing: %q", out.Content)
	}
	if strings.Contains(out.Content, "ignored") || strings.Contains(out.Content, ".git") || strings.Contains(out.Content, ".ts") {
		t.Fatalf("find leaked ignored or non-matching paths: %q", out.Content)
	}

	anchored, err := find.Execute(t.Context(), ws, `{"pattern":"src/*.go"}`, nil)
	if err != nil || anchored.Content != "src/main.go" {
		t.Fatalf("anchored find pattern = %q, err=%v", anchored.Content, err)
	}

	subOut, err := find.Execute(t.Context(), ws, `{"pattern":"*.go","path":"pkg"}`, nil)
	if err != nil || subOut.Content != "src/deep.go" {
		t.Fatalf("subdirectory find output = %q, err=%v", subOut.Content, err)
	}
	limOut, err := find.Execute(t.Context(), ws, `{"pattern":"*.go","limit":1}`, nil)
	if err != nil || !strings.Contains(limOut.Content, "[1 results limit reached. Use limit=2 for more, or refine pattern]") {
		t.Fatalf("find limit notice missing: %q err=%v", limOut.Content, err)
	}
	noneOut, err := find.Execute(t.Context(), ws, `{"pattern":"*.zzz"}`, nil)
	if err != nil || noneOut.Content != "No files found matching pattern" {
		t.Fatalf("find no-results = %q err=%v", noneOut.Content, err)
	}

	read := Builtins(Options{})["Read"]
	lsOut, err := read.Execute(t.Context(), ws, `{"path":"."}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"src/", ".dotfile", ".gitignore", ".git/"} {
		if !strings.Contains(lsOut.Content, want) {
			t.Fatalf("read missing %q: %q", want, lsOut.Content)
		}
	}
	if strings.Index(lsOut.Content, ".dotfile") > strings.Index(lsOut.Content, "src/") {
		t.Fatalf("read should sort alphabetically: %q", lsOut.Content)
	}
	if subLs, err := read.Execute(t.Context(), ws, `{"path":"src"}`, nil); err != nil || !strings.Contains(subLs.Content, "main.go") {
		t.Fatalf("read src dir failed: %q %v", subLs.Content, err)
	}
	os.Mkdir(filepath.Join(ws, "emptydir"), 0o755)
	if emptyOut, err := read.Execute(t.Context(), ws, `{"path":"emptydir"}`, nil); err != nil || emptyOut.Content != "(empty directory)" {
		t.Fatalf("empty read = %q err=%v", emptyOut.Content, err)
	}
	limLs, err := read.Execute(t.Context(), ws, `{"path":".","limit":1}`, nil)
	if err != nil || !strings.Contains(limLs.Content, "entries limit reached") {
		t.Fatalf("read limit notice missing: %q %v", limLs.Content, err)
	}
	if _, err := read.Execute(t.Context(), ws, `{"path":"src/main.go"}`, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := read.Execute(t.Context(), ws, `{"path":"missing-dir"}`, nil); err == nil {
		t.Fatal("read missing dir should fail")
	}

	outside := t.TempDir()
	for _, tool := range []agent.Tool{find, read} {
		for _, badPath := range []string{outside, "../.."} {
			raw := fmt.Sprintf(`{"pattern":"*","path":%q}`, badPath)
			if tool.Name == "Read" {
				raw = fmt.Sprintf(`{"path":%q}`, badPath)
			}
			if _, err := tool.Execute(t.Context(), ws, raw, nil); err == nil {
				t.Fatalf("%s allowed escaping path %q", tool.Name, badPath)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		raw := `{"pattern":"*"}`
		if tool.Name == "Read" {
			raw = `{"path":"."}`
		}
		if _, err := tool.Execute(ctx, ws, raw, nil); err == nil {
			t.Fatalf("%s ignored cancellation", tool.Name)
		}
	}
}

func TestFindAndReadRejectDirectorySymlinkEscape(t *testing.T) {
	ws := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(ws, "outside-link")); err != nil {
		t.Fatal(err)
	}
	b := Builtins(Options{})
	for name, raw := range map[string]string{"Glob": `{"path":"outside-link","pattern":"*"}`, "Read": `{"path":"outside-link"}`} {
		if !b[name].ExecuteCall(t.Context(), ws, raw, nil).IsError {
			t.Errorf("%s allowed symlink escape", name)
		}
	}
}
