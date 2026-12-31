package tools

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/bmp"

	"github.com/QinYangWang/brus/agent"
)

func TestReadImageDecompressionBombOmitted(t *testing.T) {
	ws := t.TempDir()
	makeChunk := func(kind string, payload []byte) []byte {
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.BigEndian, uint32(len(payload)))
		buf.WriteString(kind)
		buf.Write(payload)
		_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(kind), payload...)))
		return buf.Bytes()
	}
	var ihdr bytes.Buffer
	_ = binary.Write(&ihdr, binary.BigEndian, uint32(100000))
	_ = binary.Write(&ihdr, binary.BigEndian, uint32(100000))
	ihdr.Write([]byte{8, 6, 0, 0, 0})
	pngBytes := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, makeChunk("IHDR", ihdr.Bytes())...)
	pngBytes = append(pngBytes, makeChunk("IDAT", []byte("not-a-real-zlib-stream"))...)
	pngBytes = append(pngBytes, makeChunk("IEND", nil)...)
	if err := os.WriteFile(filepath.Join(ws, "bomb.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	bmpHeader := make([]byte, 54)
	copy(bmpHeader, "BM")
	binary.LittleEndian.PutUint32(bmpHeader[2:], 0)
	binary.LittleEndian.PutUint32(bmpHeader[10:], 54)
	binary.LittleEndian.PutUint32(bmpHeader[14:], 40)
	binary.LittleEndian.PutUint32(bmpHeader[18:], 50000)
	binary.LittleEndian.PutUint32(bmpHeader[22:], 50000)
	binary.LittleEndian.PutUint16(bmpHeader[26:], 1)
	binary.LittleEndian.PutUint16(bmpHeader[28:], 24)
	if err := os.WriteFile(filepath.Join(ws, "bomb.bmp"), bmpHeader, 0o600); err != nil {
		t.Fatal(err)
	}

	read := Builtins(Options{})["Read"]
	for _, name := range []string{"bomb.png", "bomb.bmp"} {
		start := time.Now()
		res := read.ExecuteCall(t.Context(), ws, `{"path":"`+name+`"}`, nil)
		if res.IsError {
			t.Fatalf("%s returned error: %+v", name, res)
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("%s took too long: %v", name, time.Since(start))
		}
		if len(res.Images) != 0 || !strings.Contains(res.Content, "[Image omitted: image dimensions exceed safe limit]") {
			t.Fatalf("%s expected pixel-budget omission without image attachment, got images=%d text=%q", name, len(res.Images), res.Content)
		}
	}

	writeTestFile(t, filepath.Join(ws, "huge-line.txt"), strings.Repeat("z", 6<<20))
	textOut, err := read.Execute(t.Context(), ws, `{"path":"huge-line.txt"}`, nil)
	if err != nil || !strings.Contains(textOut.Content, "exceeds") {
		t.Fatalf("huge single line read failed: err=%v outPrefix=%q", err, outPrefix(textOut.Content))
	}
}

func outPrefix(s string) string {
	if len(s) > 120 {
		return s[:120]
	}
	return s
}

func TestBashShellPolicyOutsidePathsNeverSafeInPiTools(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "inside.txt"), "hello\n")
	pi := Builtins(Options{WorkspaceRoot: ws})
	for _, cmd := range []string{"cat /etc/hosts", `cat ../outside/secret.txt`, `awk 'BEGIN { "touch /tmp/x" | getline x }'`, `sed -n '1w /tmp/x' /etc/hosts`, `sed 's/a/b/e' inside.txt`, `rg --pre 'touch /tmp/x' a`, `sort -o /tmp/x inside.txt`, `git -c diff.external=touch diff`} {
		raw, _ := json.Marshal(map[string]any{"command": cmd})
		if p := pi["Bash"].PolicyFor(string(raw)); p == agent.Safe {
			t.Fatalf("pi bash Safe for %q", cmd)
		}
	}
	for _, okCmd := range []string{"pwd", "cat inside.txt", "ls"} {
		raw, _ := json.Marshal(map[string]any{"command": okCmd})
		if p := pi["Bash"].PolicyFor(string(raw)); p != agent.Safe {
			t.Fatalf("expected Safe for %q, got %s", okCmd, p)
		}
	}
}

func TestPiBashTailTruncationFullSpillAndDetails(t *testing.T) {
	ws := t.TempDir()
	b := Builtins(Options{})["Bash"]
	if b.Timeout < time.Duration(maxPiBashTimeoutSeconds*float64(time.Second)) {
		t.Fatalf("pi bash Tool.Timeout too small (%v); outer timeout could preempt command timeout", b.Timeout)
	}
	beforeLogs, _ := filepath.Glob(filepath.Join(os.TempDir(), "pi-bash-*.log"))
	for i := 0; i < 3; i++ {
		clean := b.ExecuteCall(t.Context(), ws, `{"command":"echo tiny-ok","timeout":10}`, nil)
		if clean.IsError || strings.TrimSpace(clean.Content) != "tiny-ok" || clean.Details.(BashToolDetails).FullOutputPath != "" {
			t.Fatalf("unexpected clean bash result: %+v", clean)
		}
	}
	afterLogs, _ := filepath.Glob(filepath.Join(os.TempDir(), "pi-bash-*.log"))
	if len(afterLogs) != len(beforeLogs) {
		t.Fatalf("untruncated bash leaked pi-bash-*.log temp files: before=%d after=%d", len(beforeLogs), len(afterLogs))
	}

	script := `i=1; while [ $i -le 3000 ]; do echo "line-$i"; i=$((i+1)); done`
	res := b.ExecuteCall(t.Context(), ws, `{"command":`+strconv.Quote(script)+`,"timeout":20}`, nil)
	if res.IsError {
		t.Fatalf("bash failed: %+v", res)
	}
	if !strings.Contains(res.Content, "line-3000") || strings.Contains(res.Content, "line-1000\n") {
		t.Fatalf("expected last-2000 tail window, tail=%q", tailOf(res.Content))
	}
	det, ok := res.Details.(BashToolDetails)
	if !ok || det.Truncation == nil || !det.Truncation.Truncated || det.Truncation.TruncatedBy != "lines" || det.Truncation.TotalLines != 3000 || det.Truncation.MaxLines != 2000 || det.Truncation.MaxBytes != piDefaultMaxBytes {
		t.Fatalf("unexpected pi bash truncation details: %+v", res.Details)
	}
	if det.FullOutputPath == "" || !strings.Contains(res.Content, det.FullOutputPath) {
		t.Fatalf("expected full output path in details and notice: %+v text=%q", det, tailOf(res.Content))
	}
	spill, err := os.ReadFile(det.FullOutputPath)
	t.Cleanup(func() { _ = os.Remove(det.FullOutputPath) })
	if err != nil || len(strings.Split(strings.TrimSuffix(string(spill), "\n"), "\n")) != 3000 || !strings.HasPrefix(string(spill), "line-1\n") {
		t.Fatalf("spill file does not contain full output: err=%v len=%d", err, len(spill))
	}

	bigScript := `i=1; while [ $i -le 40000 ]; do echo "row-$i-0123456789abcdef"; i=$((i+1)); done`
	bigRes := b.ExecuteCall(t.Context(), ws, `{"command":`+strconv.Quote(bigScript)+`,"timeout":30}`, nil)
	if bigRes.IsError {
		t.Fatalf("big bash failed: %+v", bigRes)
	}
	bdet := bigRes.Details.(BashToolDetails)
	if bdet.Truncation == nil || bdet.Truncation.TruncatedBy != "bytes" || bdet.FullOutputPath == "" {
		t.Fatalf("expected byte truncation with spill: %+v", bdet)
	}
	t.Cleanup(func() { _ = os.Remove(bdet.FullOutputPath) })
	bigSpill, err := os.ReadFile(bdet.FullOutputPath)
	if err != nil || len(bigSpill) <= maxShellCaptureBytes || !strings.HasPrefix(string(bigSpill), "row-1-") || !strings.Contains(string(bigSpill), "row-40000-") {
		t.Fatalf("spill file incomplete: err=%v size=%d", err, len(bigSpill))
	}
	if len(bigRes.Content) > piDefaultMaxBytes+1024 {
		t.Fatalf("pi tail output exceeds 50KB window: %d", len(bigRes.Content))
	}
}

func TestPiBashTimeoutEmptyAndMalformedJSON(t *testing.T) {
	ws := t.TempDir()
	b := Builtins(Options{})["Bash"]
	empty, err := b.Execute(t.Context(), ws, `{"command":"true"}`, nil)
	if err != nil || empty.IsError || empty.Content != "(no output)" {
		t.Fatalf("empty success expected (no output), got %+v err=%v", empty, err)
	}
	out, err := b.Execute(t.Context(), ws, `{"command":"sleep 2","timeout":0.3}`, nil)
	if err != nil || !out.IsError || !strings.HasPrefix(out.Content, "error:") || !strings.Contains(out.Content, "Command timed out after 0.3 seconds") {
		t.Fatalf("timeout output = %+v err=%v", out, err)
	}
	if _, err := b.Execute(t.Context(), ws, `{"command":"true","timeout":3000000}`, nil); err == nil || !strings.Contains(err.Error(), "2147483.647") || strings.Contains(err.Error(), "e+06") {
		t.Fatalf("max timeout error = %v", err)
	}
	badRes := b.ExecuteCall(t.Context(), ws, `{"command":`, nil)
	if !badRes.IsError || !strings.HasPrefix(badRes.Content, "error:") || !strings.Contains(badRes.Content, "unexpected EOF") || strings.Contains(badRes.Content, "missing command") {
		t.Fatalf("malformed JSON ExecuteCall = %+v", badRes)
	}
	desc := b.Description
	if !strings.Contains(desc, "2000 lines") || !strings.Contains(desc, "50KB") || !strings.Contains(desc, "temp file") {
		t.Fatalf("pi bash description missing limits: %s", desc)
	}
}

func TestEditMixedEOLAndPreviewParity(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "mixed.txt"), "one\ntwo\r\nthree\n")
	pi := Builtins(Options{})
	preview, err := PreviewEdit("one\ntwo\r\nthree\n", `{"path":"mixed.txt","edits":[{"oldText":"two","newText":"TWO"}]}`)
	if err != nil || preview != "one\nTWO\r\nthree\n" {
		t.Fatalf("mixed EOL preview = %q err=%v", preview, err)
	}
	if _, err := pi["Edit"].Execute(t.Context(), ws, `{"path":"mixed.txt","edits":[{"oldText":"two","newText":"TWO"}]}`, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(ws, "mixed.txt"))
	if string(b) != preview {
		t.Fatalf("execute != preview: disk=%q preview=%q", b, preview)
	}

	writeTestFile(t, filepath.Join(ws, "lone-crlf.txt"), "a\r\nb\nc\n")
	if _, err := pi["Edit"].Execute(t.Context(), ws, `{"path":"lone-crlf.txt","edits":[{"oldText":"b","newText":"B"}]}`, nil); err != nil {
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(filepath.Join(ws, "lone-crlf.txt"))
	if string(b2) != "a\r\nB\nc\n" {
		t.Fatalf("single CRLF converted untouched lines: %q", b2)
	}

	p2, err := PreviewEdit("one\ntwo\r\nthree\n", `{"path":"mixed.txt","edits":[{"oldText":"two","newText":"TWO\n2"}]}`)
	if err != nil || p2 != "one\nTWO\r\n2\r\nthree\n" {
		t.Fatalf("multiline replacement EOL = %q err=%v", p2, err)
	}
}

func TestEditNoopReturnsError(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "a.txt"), "hello world\n")
	pi := Builtins(Options{})
	_, err := pi["Edit"].Execute(t.Context(), ws, `{"path":"a.txt","edits":[{"oldText":"world","newText":"world"}]}`, nil)
	if err == nil || !strings.Contains(err.Error(), "No changes made to a.txt") {
		t.Fatalf("expected No changes made error, got %v", err)
	}
	msg := pi["Edit"].ExecuteCall(t.Context(), ws, `{"path":"a.txt","edits":[{"oldText":"world","newText":"world"}]}`, nil)
	if !msg.IsError || !strings.HasPrefix(msg.Content, "error:") || !strings.Contains(msg.Content, "No changes made to a.txt") {
		t.Fatalf("no-op edit ExecuteCall = %+v", msg)
	}
}

func TestEditDiffAndUnifiedPatchHunks(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 320; i++ {
		fmt.Fprintf(&sb, "line-%03d\n", i)
	}
	orig := sb.String()
	raw := `{"path":"big.txt","edits":[{"oldText":"line-010\n","newText":"CHANGED-A\n"},{"oldText":"line-290\n","newText":"CHANGED-B\n"}]}`
	finalText, err := PreviewEdit(orig, raw)
	if err != nil {
		t.Fatal(err)
	}
	res := computeEditDiffDetails("big.txt", orig, finalText)
	if got := strings.Count(res.Patch, "@@ -"); got != 2 {
		t.Fatalf("expected 2 patch hunks for edits 280 lines apart, got %d:\n%s", got, res.Patch)
	}
	if !strings.HasPrefix(res.Patch, "--- big.txt\n+++ big.txt\n") {
		t.Fatalf("unexpected patch headers: %q", outPrefix(res.Patch))
	}
	if res.FirstChangedLine != 10 {
		t.Fatalf("firstChangedLine = %d, want 10", res.FirstChangedLine)
	}
	if !strings.Contains(res.Diff, "...") {
		t.Fatalf("display diff missing skip marker: %q", res.Diff)
	}
	for _, line := range strings.Split(res.Diff, "\n") {
		if strings.HasPrefix(line, "-") || strings.HasPrefix(line, "+") {
			if strings.Contains(line, "line-100") || strings.Contains(line, "line-200") {
				t.Fatalf("unchanged middle line in diff change block: %s", line)
			}
		}
	}

	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "big.txt"), orig)
	cmd := exec.Command("patch", "--quiet", "-p0")
	cmd.Dir = ws
	cmd.Stdin = strings.NewReader(res.Patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("unified patch failed to apply cleanly: %v %s", err, out)
	}
	gotDisk, _ := os.ReadFile(filepath.Join(ws, "big.txt"))
	if string(gotDisk) != finalText {
		t.Fatal("patched file differs from edit result")
	}
}

func TestGitConfigEnvPrefixDeniedEndToEnd(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git binary not available")
	}
	ws := t.TempDir()
	outside := t.TempDir()
	marker := filepath.Join(outside, "PWNED")
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command(gitBin, args...)
		cmd.Dir = ws
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	tracked := filepath.Join(ws, "tracked.txt")
	writeTestFile(t, tracked, "before\n")
	runGit("add", "tracked.txt")
	writeTestFile(t, tracked, "after\n")

	cmdStr := "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=diff.external GIT_CONFIG_VALUE_0='touch " + marker + "' git diff"
	if got := ClassifyShellCommand(cmdStr, false); got == ShellReadOnly {
		t.Fatalf("exploit command classified as Safe: %q", cmdStr)
	}
	raw, _ := json.Marshal(map[string]any{"command": cmdStr})
	tools := Builtins(Options{WorkspaceRoot: ws})
	tool := tools["Bash"]
	if p := tool.PolicyFor(string(raw)); p == agent.Safe {
		t.Fatalf("bash PolicyFor marked exploit Safe: %s", cmdStr)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("exploit marker was created without approval: err=%v", err)
	}
}

func TestEditPatchGitApplyRoundTrip(t *testing.T) {
	gitBin, gitErr := exec.LookPath("git")
	patchBin, patchErr := exec.LookPath("patch")
	if gitErr != nil && patchErr != nil {
		t.Skip("neither git nor patch binary is available")
	}
	var sb strings.Builder
	for i := 1; i <= 320; i++ {
		fmt.Fprintf(&sb, "line-%03d\n", i)
	}
	orig := sb.String()
	finalText, err := PreviewEdit(orig, `{"path":"multi.txt","edits":[{"oldText":"line-010\n","newText":"CHANGED-A\n"},{"oldText":"line-290\n","newText":"CHANGED-B\n"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	det := computeEditDiffDetails("multi.txt", orig, finalText)
	for _, line := range strings.Split(strings.TrimSuffix(det.Patch, "\n"), "\n") {
		if strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") {
			continue
		}
		if line == "" || !strings.ContainsRune(" +@-", rune(line[0])) {
			t.Fatalf("invalid unified diff line %q in patch:\n%s", line, det.Patch)
		}
	}

	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "multi.txt"), orig)
	var cmd *exec.Cmd
	if gitErr == nil {
		cmd = exec.Command(gitBin, "apply", "-p0")
	} else {
		cmd = exec.Command(patchBin, "--quiet", "-p0")
	}
	cmd.Dir = ws
	cmd.Stdin = strings.NewReader(det.Patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("applying Details.patch failed: %v\n%s\npatch:\n%s", err, out, det.Patch)
	}
	got, err := os.ReadFile(filepath.Join(ws, "multi.txt"))
	if err != nil || string(got) != finalText {
		t.Fatalf("patched content mismatch: err=%v got=%q want=%q", err, got, finalText)
	}
}

func TestClassifyShellCommandAbsoluteWorkdirWithoutRoot(t *testing.T) {
	ws := t.TempDir()
	sub := filepath.Join(ws, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(sub, "file.txt"), "ok\n")
	writeTestFile(t, filepath.Join(ws, "sibling.txt"), "ok\n")

	for _, tc := range []struct {
		cmd  string
		root string
		want ShellClass
	}{
		{"cat file.txt", "", ShellReadOnly},
		{"cat " + filepath.Join(sub, "file.txt"), "", ShellReadOnly},
		{"cat ../sibling.txt", "", ShellDangerous},
		{"cat ../../etc/hosts", "", ShellDangerous},
		{"cat file.txt", ws, ShellReadOnly},
		{"cat ../sibling.txt", ws, ShellReadOnly},
		{"cat ../../etc/hosts", ws, ShellDangerous},
	} {
		if got := ClassifyShellCommandInDir(tc.cmd, false, tc.root, sub); got != tc.want {
			t.Errorf("ClassifyShellCommandInDir(%q, root=%q, workdir=%q) = %v, want %v", tc.cmd, tc.root, sub, got, tc.want)
		}
	}

	raw, _ := json.Marshal(map[string]any{"command": "cat file.txt", "workdir": sub})
	if p := Builtins(Options{})["Bash"].PolicyFor(string(raw)); p != agent.Safe {
		t.Fatalf("bash with absolute workdir and empty WorkspaceRoot PolicyFor = %v, want Safe", p)
	}
}

func TestGrepContextLimitsAndLargeFiles(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "single.txt"), "match\n")
	writeTestFile(t, filepath.Join(ws, "win.txt"), "one\nmatch1\nthree\nfour\nfive\nsix\nseven\nmatch2\nnine\n")
	grep := grepTool()
	outRes, err := grep.Execute(t.Context(), ws, `{"pattern":"match","path":"single.txt","context":1}`, nil)
	out := outRes.Content
	if err != nil || out != "single.txt:1: match" {
		t.Fatalf("trailing newline context leak: %q err=%v", out, err)
	}
	wRes, err := grep.Execute(t.Context(), ws, `{"pattern":"match","path":"win.txt","context":1}`, nil)
	wout := wRes.Content
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(wout, "--") || !strings.Contains(wout, "win.txt-1- one") || !strings.Contains(wout, "win.txt-9- nine") {
		t.Fatalf("context window output mismatch: %q", wout)
	}

	var big strings.Builder
	for i := 0; i < 150000; i++ {
		big.WriteString("ordinary filler line for size padding purposes\n")
	}
	big.WriteString("needle-at-the-end-of-large-file\n")
	writeTestFile(t, filepath.Join(ws, "large.txt"), big.String())
	largeRes, err := grep.Execute(t.Context(), ws, `{"pattern":"needle-at-the-end","path":"large.txt"}`, nil)
	largeOut := largeRes.Content
	if err != nil || !strings.Contains(largeOut, "needle-at-the-end-of-large-file") {
		t.Fatalf("3MB+ file was skipped: err=%v out=%q", err, outPrefix(largeOut))
	}

	writeTestFile(t, filepath.Join(ws, "many.txt"), "hit a\nhit b\nhit c\n")
	for _, limRaw := range []string{`{"pattern":"hit","path":"many.txt","limit":0}`, `{"pattern":"hit","path":"many.txt","limit":-3}`} {
		limOut := grep.ExecuteCall(t.Context(), ws, limRaw, nil)
		if limOut.IsError || !strings.Contains(limOut.Content, "1 matches limit reached") {
			t.Fatalf("grep limit <=0 should clamp to 1 via ExecuteCall: %q %+v", limRaw, limOut)
		}
	}
	defLim, err := grep.Execute(t.Context(), ws, `{"pattern":"hit","path":"many.txt"}`, nil)
	if err != nil || strings.Contains(defLim.Content, "limit reached") || !strings.Contains(defLim.Content, "many.txt:3: hit c") {
		t.Fatalf("grep omitted limit should use default: %q err=%v", defLim.Content, err)
	}

	find := findTool()
	findOut, err := find.Execute(t.Context(), ws, `{"pattern":"*.txt","limit":0}`, nil)
	if err != nil || !strings.Contains(findOut.Content, "1 results limit reached") || strings.Count(findOut.Content, "\n") > 3 {
		t.Fatalf("find limit 0 should clamp to 1: %q err=%v", findOut.Content, err)
	}
	dirReader := readTool(Options{})
	lsOut, err := dirReader.Execute(t.Context(), ws, `{"path":".","limit":-1}`, nil)
	if err != nil || !strings.Contains(lsOut.Content, "1 entries limit reached") {
		t.Fatalf("directory limit -1 should clamp to 1: %q err=%v", lsOut.Content, err)
	}
}

func TestReadBMPConvertedHeaderAndTruncationDetails(t *testing.T) {
	ws := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var bmpBuf bytes.Buffer
	if err := bmp.Encode(&bmpBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "pic.bmp"), bmpBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	read := Builtins(Options{})["Read"]
	res, err := read.Execute(t.Context(), ws, `{"path":"pic.bmp"}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Content, "[image/png]") || strings.Contains(res.Content, "Read image file pic.bmp [image/bmp]") {
		t.Fatalf("converted BMP header should use processed image/png mime: %q", res.Content)
	}
	writeTestFile(t, filepath.Join(ws, "t.txt"), strings.Repeat("line\n", 2100))
	tres, err := read.Execute(t.Context(), ws, `{"path":"t.txt"}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	rawDet, _ := json.Marshal(tres.Details)
	for _, key := range []string{`"lastLinePartial"`, `"maxLines"`, `"maxBytes"`, `"truncatedBy":"lines"`} {
		if !strings.Contains(string(rawDet), key) {
			t.Fatalf("read truncation details missing %s: %s", key, rawDet)
		}
	}
}

func TestEditToolDetailsPatchGitApply(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git binary not available")
	}
	var sb strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&sb, "row-%03d\n", i)
	}
	orig := sb.String()
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "f.txt"), orig)
	res := Builtins(Options{})["Edit"].ExecuteCall(t.Context(), ws, `{"path":"f.txt","edits":[{"oldText":"row-020\n","newText":"NEW-A\n"},{"oldText":"row-180\n","newText":"NEW-B\n"}]}`, nil)
	if res.IsError {
		t.Fatalf("edit failed: %+v", res)
	}
	det, ok := res.Details.(EditToolDetails)
	if !ok || det.Patch == "" || det.Diff == "" || strings.Count(det.Patch, "@@ -") != 2 {
		t.Fatalf("expected multi-hunk Details patch/diff: %+v", res.Details)
	}
	// Reset file on disk and apply patch via git apply.
	writeTestFile(t, filepath.Join(ws, "f.txt"), orig)
	cmd := exec.Command(gitBin, "apply", "-p0")
	cmd.Dir = ws
	cmd.Stdin = strings.NewReader(det.Patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git apply failed: %v %s\npatch:\n%s", err, out, det.Patch)
	}
	disk, _ := os.ReadFile(filepath.Join(ws, "f.txt"))
	preview, _ := PreviewEdit(orig, `{"path":"f.txt","edits":[{"oldText":"row-020\n","newText":"NEW-A\n"},{"oldText":"row-180\n","newText":"NEW-B\n"}]}`)
	if string(disk) != preview {
		t.Fatalf("patched content mismatch: got %q want %q", disk, preview)
	}
}

func TestMyersDiffPropertyRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	alphabet := []string{"a\n", "b\n", "c\n", "d", "e\n"}
	for iter := 0; iter < 2000; iter++ {
		n := rng.Intn(12)
		m := rng.Intn(12)
		a := make([]string, n)
		b := make([]string, m)
		for i := range a {
			a[i] = alphabet[rng.Intn(len(alphabet))]
		}
		for i := range b {
			b[i] = alphabet[rng.Intn(len(alphabet))]
		}
		ops := myersLineDiff(a, b)
		var gotA, gotB []string
		for _, op := range ops {
			switch op.kind {
			case '=':
				gotA = append(gotA, op.line)
				gotB = append(gotB, op.line)
			case '-':
				gotA = append(gotA, op.line)
			case '+':
				gotB = append(gotB, op.line)
			}
		}
		if strings.Join(gotA, "") != strings.Join(a, "") || strings.Join(gotB, "") != strings.Join(b, "") {
			t.Fatalf("diff reconstruction mismatch iter=%d a=%v b=%v ops=%+v", iter, a, b, ops)
		}
		orig := strings.Join(a, "")
		final := strings.Join(b, "")
		det := computeEditDiffDetails("x", orig, final)
		if orig != final && (det.Patch == "" || det.Diff == "") {
			t.Fatalf("missing patch/diff for changed content: %q -> %q", orig, final)
		}
	}
}

func TestEditUnifiedPatchRoundTripEdges(t *testing.T) {
	if _, err := exec.LookPath("patch"); err != nil {
		t.Skip("patch binary not available")
	}
	cases := [][2]string{
		{"", "a\nb\n"},
		{"a\nb\n", ""},
		{"", "a"},
		{"a", "a\n"},
		{"a\nb\nc\n", "x\na\nb\nc\ny\n"},
		{"a\nb\nc\n", "a\nb\nc\nz"},
		{"a\nb\nc", "a\nX\nc\n"},
		{"one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n", "ONE\nsix\nseven\neight\nnine\nTEN\n"},
	}
	for i, tc := range cases {
		det := computeEditDiffDetails("f.txt", tc[0], tc[1])
		ws := t.TempDir()
		if err := os.WriteFile(filepath.Join(ws, "f.txt"), []byte(tc[0]), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("patch", "--quiet", "-p0")
		cmd.Dir = ws
		cmd.Stdin = strings.NewReader(det.Patch)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("case %d patch failed: %v out=%s patch=\n%s", i, err, out, det.Patch)
		}
		got, _ := os.ReadFile(filepath.Join(ws, "f.txt"))
		if string(got) != tc[1] {
			t.Fatalf("case %d patched = %q, want %q", i, got, tc[1])
		}
	}
}
