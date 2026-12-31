package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolvePOSIXShellIgnoresNonPOSIXLoginShellAndWSLStub(t *testing.T) {
	t.Setenv("SHELL", "/opt/homebrew/bin/fish")
	if !isWindowsWSLStubBash(`C:\Windows\System32\bash.exe`) ||
		!isWindowsWSLStubBash(`C:/Users/alice/AppData/Local/Microsoft/WindowsApps/bash.exe`) {
		t.Fatal("expected Windows WSL stub bash paths to be detected")
	}
	if isWindowsWSLStubBash(`C:\Program Files\Git\bin\bash.exe`) {
		t.Fatal("Git for Windows bash.exe must not be treated as a WSL stub")
	}

	sh, ok := ResolvePOSIXShell()
	if ok && strings.Contains(strings.ToLower(sh), "fish") {
		t.Fatalf("ResolvePOSIXShell returned non-POSIX shell %q", sh)
	}
}

func TestEmbeddedPOSIXShellSandboxAndCoreutils(t *testing.T) {
	ws := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(ws); err == nil {
		ws = resolved
	}
	tmpDir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(tmpDir); err == nil {
		tmpDir = resolved
	}
	outsideDir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(outsideDir); err == nil {
		outsideDir = resolved
	}

	// Empty PATH forces pure-Go portable coreutil fallbacks (mkdir, touch, cat, ls, rm, sleep).
	env := []string{"PATH=", "HOME=" + tmpDir, "TMPDIR=" + tmpDir, "LANG=C.UTF-8"}

	// 1. POSIX builtins + portable coreutils + /dev/null redirection work without external binaries.
	var buf bytes.Buffer
	script := "mkdir -p sub/nested && cd sub && printf 'hello-posix' > nested/msg.txt && cat nested/msg.txt && echo '' && ls nested > /dev/null"
	out, err := runEmbeddedPOSIXShell(context.Background(), ws, ws, tmpDir, script, env, true, &buf)
	if err != nil || out.exitCode != 0 {
		t.Fatalf("embedded POSIX run failed: code=%d err=%v out=%q", out.exitCode, err, buf.String())
	}
	if strings.TrimSpace(buf.String()) != "hello-posix" {
		t.Fatalf("unexpected stdout: %q", buf.String())
	}
	if out.finalDir != filepath.Join(ws, "sub") {
		t.Fatalf("expected finalDir=%s, got %s", filepath.Join(ws, "sub"), out.finalDir)
	}

	// 2. Writing outside workspace is blocked in restricted mode.
	buf.Reset()
	outsideFile := filepath.ToSlash(filepath.Join(outsideDir, "escaped.txt"))
	out, err = runEmbeddedPOSIXShell(context.Background(), ws, ws, tmpDir, `printf bad > "`+outsideFile+`"`, env, true, &buf)
	if err == nil && out.exitCode == 0 {
		t.Fatal("expected restricted embedded shell to block outside write")
	}
	if _, statErr := os.Stat(filepath.Join(outsideDir, "escaped.txt")); statErr == nil {
		t.Fatal("file escaped outside workspace")
	}

	// 3. Writing to .git/hooks and .git/config is blocked inside restricted mode.
	if err := os.MkdirAll(filepath.Join(ws, ".git", "hooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".git", "config"), []byte("[core]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, badCmd := range []string{
		`printf pwn > .git/hooks/pre-commit`,
		`touch .git/hooks/post-checkout`,
		`printf pwn >> .git/config`,
		`mkdir -p .brus && printf x > .brus/config.json`,
	} {
		buf.Reset()
		res, rerr := runEmbeddedPOSIXShell(context.Background(), ws, ws, tmpDir, badCmd, env, true, &buf)
		if rerr == nil && res.exitCode == 0 {
			t.Fatalf("expected protected write %q to fail, out=%q", badCmd, buf.String())
		}
	}

	// 4. Dangerous external commands (e.g. curl) are blocked by ExecHandler even before binary lookup.
	buf.Reset()
	res, _ := runEmbeddedPOSIXShell(context.Background(), ws, ws, tmpDir, "curl https://example.com", env, true, &buf)
	if res.exitCode == 0 || !strings.Contains(buf.String(), "blocked in restricted mode") {
		t.Fatalf("expected curl blocked in restricted mode, code=%d out=%q", res.exitCode, buf.String())
	}

	// 5. Timeout cancels portable sleep promptly.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	buf.Reset()
	_, terr := runEmbeddedPOSIXShell(ctx, ws, ws, tmpDir, "sleep 5", env, true, &buf)
	if terr == nil {
		t.Fatal("expected context deadline cancellation on sleep")
	}
}

func TestSessionLogicalCwdContinuityAndBoundaryReset(t *testing.T) {
	ws := t.TempDir()
	realWS, err := filepath.EvalSymlinks(ws)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(realWS, "pkg", "api")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()

	b := Builtins(Options{})["Bash"]
	ctx := WithShellSession(t.Context(), "sess-cwd-test")
	t.Cleanup(func() { ResetShellSession("sess-cwd-test") })

	// 1. cd persists across calls (including trailing comment).
	out1, err := b.Execute(ctx, realWS, `{"command":"cd pkg/api # move into subdir"}`, nil)
	if err != nil || strings.HasPrefix(out1.Content, "error:") {
		t.Fatalf("cd failed: out=%q err=%v", out1.Content, err)
	}
	out2, err := b.Execute(ctx, realWS, `{"command":"pwd -P"}`, nil)
	if err != nil || strings.TrimSpace(out2.Content) != sub {
		t.Fatalf("expected persisted cwd %q, got %q (err=%v)", sub, out2.Content, err)
	}

	// 2. Non-zero exit after cd preserves both exact exit code and updated cwd.
	out3, err := b.Execute(ctx, realWS, `{"command":"cd .. && exit 7"}`, nil)
	if err != nil || !strings.HasPrefix(out3.Content, "error: Command exited with code 7") || !out3.IsError {
		t.Fatalf("expected exit code 7, got %+v (err=%v)", out3, err)
	}
	out4, err := b.Execute(ctx, realWS, `{"command":"pwd -P"}`, nil)
	if err != nil || strings.TrimSpace(out4.Content) != filepath.Join(realWS, "pkg") {
		t.Fatalf("expected cwd %q after exit 7, got %q", filepath.Join(realWS, "pkg"), out4.Content)
	}

	// 3. Escaping outside workspace resets cwd back to workspace root and appends notice.
	cdOutsideJSON, _ := json.Marshal(map[string]any{
		"command": `cd "` + filepath.ToSlash(outside) + `"`,
	})
	out5, err := b.Execute(ctx, realWS, string(cdOutsideJSON), nil)
	if err != nil || !strings.Contains(out5.Content, "[Shell cwd was reset to ") {
		t.Fatalf("expected cwd reset notice, got %q (err=%v)", out5.Content, err)
	}
	out6, err := b.Execute(ctx, realWS, `{"command":"pwd -P"}`, nil)
	if err != nil || strings.TrimSpace(out6.Content) != realWS {
		t.Fatalf("expected cwd reset to %q, got %q", realWS, out6.Content)
	}
}
