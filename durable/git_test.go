package durable

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func gitTestRun(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func writeGitFile(t testing.TB, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceGitStatusAndCommit(t *testing.T) {
	repo := t.TempDir()
	gitTestRun(t, repo, "init", "-b", "main")
	gitTestRun(t, repo, "config", "user.email", "test@example.com")
	gitTestRun(t, repo, "config", "user.name", "Test")
	writeGitFile(t, repo, "src/a.go", "line1\nline2\n")
	writeGitFile(t, repo, "README.md", "# Readme\n")
	gitTestRun(t, repo, "add", ".")
	gitTestRun(t, repo, "commit", "-m", "init")

	writeGitFile(t, repo, ".gitignore", "ignored.log\n")
	gitTestRun(t, repo, "add", ".gitignore")
	gitTestRun(t, repo, "commit", "-m", "ignore")
	writeGitFile(t, repo, "src/a.go", "line1\nchanged\nline3\n")
	writeGitFile(t, repo, "src/new.go", "package src\n")
	writeGitFile(t, repo, "ignored.log", "skip me\n")

	r := &Runtime{cfg: Config{Roots: map[string]string{"demo": repo}}}
	ctx := context.Background()
	st, err := r.WorkspaceGitStatus(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if !st.IsRepo || st.Branch != "main" {
		t.Fatalf("unexpected git status meta: %+v", st)
	}
	byPath := map[string]GitFileChange{}
	for _, f := range st.Files {
		byPath[f.Path] = f
	}
	a, ok := byPath["src/a.go"]
	if !ok || a.Status != "M" || a.Original != "" || a.Proposed != "" || a.Added == 0 || a.Deleted == 0 {
		t.Fatalf("modified file metadata entry wrong: %+v", a)
	}
	nw, ok := byPath["src/new.go"]
	if !ok || nw.Status != "U" || nw.Original != "" || nw.Proposed != "" || nw.Added != 1 || nw.Deleted != 0 {
		t.Fatalf("untracked file metadata entry wrong: %+v", nw)
	}
	if _, found := byPath["ignored.log"]; found {
		t.Fatal("gitignored file must not be reported as changed")
	}
	if !slices.Contains(st.Tree, "src/a.go") || !slices.Contains(st.Tree, "src/new.go") || slices.Contains(st.Tree, "ignored.log") {
		t.Fatalf("workspace tree wrong: %v", st.Tree)
	}

	res, err := r.WorkspaceGitCommit(ctx, "demo", GitCommitRequest{
		Message: "add new file",
		Paths:   []string{"src/new.go", "../escape.go", ".git/config"}[:1],
	})
	if err != nil {
		t.Fatalf("commit subset failed: %v", err)
	}
	if len(res.CommitSHA) < 7 {
		t.Fatalf("expected commit sha, got %+v", res)
	}
	stAfter, err := r.WorkspaceGitStatus(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	remaining := map[string]bool{}
	for _, f := range stAfter.Files {
		remaining[f.Path] = true
	}
	if !remaining["src/a.go"] || remaining["src/new.go"] {
		t.Fatalf("expected only src/a.go dirty after subset commit: %+v", stAfter.Files)
	}

	if _, err := r.WorkspaceGitCommit(ctx, "demo", GitCommitRequest{Message: "update a"}); err != nil {
		t.Fatalf("commit all failed: %v", err)
	}
	stClean, err := r.WorkspaceGitStatus(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(stClean.Files) != 0 {
		t.Fatalf("expected clean tree, got %+v", stClean.Files)
	}
	if _, err := r.WorkspaceGitCommit(ctx, "demo", GitCommitRequest{Message: "  "}); err == nil {
		t.Fatal("empty commit message must be rejected")
	}
	if _, err := r.WorkspaceGitCommit(ctx, "demo", GitCommitRequest{Message: "bad", Paths: []string{"../outside"}}); err == nil {
		t.Fatal("escaping path must be rejected")
	}
}

func TestWorkspaceGitStatusNonRepo(t *testing.T) {
	dir := t.TempDir()
	writeGitFile(t, dir, "notes.txt", "hello\n")
	writeGitFile(t, dir, ".hidden/secret", "x")
	r := &Runtime{cfg: Config{Roots: map[string]string{"plain": dir}}}
	st, err := r.WorkspaceGitStatus(context.Background(), "plain")
	if err != nil {
		t.Fatal(err)
	}
	if st.IsRepo || !slices.Contains(st.Tree, "notes.txt") || slices.Contains(st.Tree, ".hidden/secret") {
		t.Fatalf("non-git workspace tree wrong: %+v", st)
	}
}

func TestWorkspaceGitDiffVariants(t *testing.T) {
	repo := t.TempDir()
	gitTestRun(t, repo, "init", "-b", "main")
	gitTestRun(t, repo, "config", "user.email", "test@example.com")
	gitTestRun(t, repo, "config", "user.name", "Test")
	writeGitFile(t, repo, "mod.go", "package p\nold1\nold2\n")
	writeGitFile(t, repo, "del.go", "package p\ndel1\ndel2\n")
	writeGitFile(t, repo, "old_name.go", "package p\nkeep1\nbefore\nkeep2\n")
	writeGitFile(t, repo, "clean.go", "package p\n")
	gitTestRun(t, repo, "add", ".")
	gitTestRun(t, repo, "commit", "-m", "init")

	writeGitFile(t, repo, "mod.go", "package p\nnew1\nnew2\nnew3\n")
	writeGitFile(t, repo, "untracked.go", "package p\nvar U = 1\n")
	writeGitFile(t, repo, "staged.go", "package p\nvar A = 1\nvar B = 2\n")
	gitTestRun(t, repo, "add", "staged.go")
	if err := os.Remove(filepath.Join(repo, "del.go")); err != nil {
		t.Fatal(err)
	}
	gitTestRun(t, repo, "mv", "old_name.go", "renamed.go")
	writeGitFile(t, repo, "renamed.go", "package p\nkeep1\nafter\nkeep2\n")
	if err := os.WriteFile(filepath.Join(repo, "img.bin"), []byte{0x89, 0x50, 0x00, 0x0a, 0x1a}, 0o644); err != nil {
		t.Fatal(err)
	}
	hugeChunk := "a你好世界-0123456789\n"
	hugeText := strings.Repeat(hugeChunk, (gitBlobMaxBytes/len(hugeChunk))+64)
	writeGitFile(t, repo, "huge.txt", hugeText)

	r := &Runtime{cfg: Config{Roots: map[string]string{"demo": repo}}}
	ctx := context.Background()

	st, err := r.WorkspaceGitStatus(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(st.Tree, "del.go") || slices.Contains(st.Tree, "old_name.go") {
		t.Fatalf("deleted/renamed-away files must be excluded from Tree: %v", st.Tree)
	}
	if !slices.Contains(st.Tree, "renamed.go") || !slices.Contains(st.Tree, "staged.go") || !slices.Contains(st.Tree, "untracked.go") {
		t.Fatalf("expected live files in Tree: %v", st.Tree)
	}
	meta := map[string]GitFileChange{}
	for _, f := range st.Files {
		if f.Original != "" || f.Proposed != "" {
			t.Fatalf("status entry %s must omit Original/Proposed, got %+v", f.Path, f)
		}
		meta[f.Path] = f
	}
	if !meta["img.bin"].Binary {
		t.Fatalf("expected untracked binary flag in status: %+v", meta["img.bin"])
	}
	if !meta["huge.txt"].Truncated || meta["huge.txt"].Binary || meta["huge.txt"].Added == 0 {
		t.Fatalf("expected untracked >1 MiB metadata in status: %+v", meta["huge.txt"])
	}

	modDiff, err := r.WorkspaceGitDiff(ctx, "demo", "mod.go")
	if err != nil || !modDiff.Loaded || modDiff.Status != "M" || modDiff.Original != "package p\nold1\nold2\n" || modDiff.Proposed != "package p\nnew1\nnew2\nnew3\n" || modDiff.Added != 3 || modDiff.Deleted != 2 {
		t.Fatalf("modified diff wrong: %+v err=%v", modDiff, err)
	}

	uDiff, err := r.WorkspaceGitDiff(ctx, "demo", "untracked.go")
	if err != nil || !uDiff.Loaded || uDiff.Status != "U" || uDiff.Original != "" || uDiff.Proposed != "package p\nvar U = 1\n" || uDiff.Added != 2 || uDiff.Deleted != 0 {
		t.Fatalf("untracked diff wrong: %+v err=%v", uDiff, err)
	}

	aDiff, err := r.WorkspaceGitDiff(ctx, "demo", "staged.go")
	if err != nil || !aDiff.Loaded || aDiff.Status != "A" || aDiff.Original != "" || aDiff.Proposed != "package p\nvar A = 1\nvar B = 2\n" || aDiff.Added != 3 || aDiff.Deleted != 0 {
		t.Fatalf("staged new diff wrong: %+v err=%v", aDiff, err)
	}

	dDiff, err := r.WorkspaceGitDiff(ctx, "demo", "del.go")
	if err != nil || !dDiff.Loaded || dDiff.Status != "D" || dDiff.Original != "package p\ndel1\ndel2\n" || dDiff.Proposed != "" || dDiff.Added != 0 || dDiff.Deleted != 3 {
		t.Fatalf("deleted diff wrong: %+v err=%v", dDiff, err)
	}

	rDiff, err := r.WorkspaceGitDiff(ctx, "demo", "renamed.go")
	if err != nil || !rDiff.Loaded || rDiff.Status != "R" || rDiff.OrigPath != "old_name.go" || rDiff.Original != "package p\nkeep1\nbefore\nkeep2\n" || rDiff.Proposed != "package p\nkeep1\nafter\nkeep2\n" || rDiff.Added != 1 || rDiff.Deleted != 1 {
		t.Fatalf("renamed diff wrong: %+v err=%v", rDiff, err)
	}

	cDiff, err := r.WorkspaceGitDiff(ctx, "demo", "clean.go")
	if err != nil || !cDiff.Loaded || cDiff.Status != "" || cDiff.Original != "package p\n" || cDiff.Proposed != "package p\n" || cDiff.Added != 0 || cDiff.Deleted != 0 {
		t.Fatalf("clean file diff wrong: %+v err=%v", cDiff, err)
	}

	bDiff, err := r.WorkspaceGitDiff(ctx, "demo", "img.bin")
	if err != nil || !bDiff.Loaded || !bDiff.Binary || bDiff.Original != "" || bDiff.Proposed != "" {
		t.Fatalf("binary diff wrong: %+v err=%v", bDiff, err)
	}

	hDiff, err := r.WorkspaceGitDiff(ctx, "demo", "huge.txt")
	if err != nil || !hDiff.Truncated || hDiff.Binary || hDiff.Proposed == "" {
		t.Fatalf("huge diff wrong: truncated=%v binary=%v len=%d err=%v", hDiff.Truncated, hDiff.Binary, len(hDiff.Proposed), err)
	}
	if !utf8.ValidString(hDiff.Proposed) || len(hDiff.Proposed) > gitBlobMaxBytes || len(hDiff.Proposed) < gitBlobMaxBytes-3 || !strings.HasPrefix(hugeText, hDiff.Proposed) {
		t.Fatalf("huge diff prefix invalid: len=%d valid=%v", len(hDiff.Proposed), utf8.ValidString(hDiff.Proposed))
	}
}

func TestWorkspaceGitUnbornRepo(t *testing.T) {
	repo := t.TempDir()
	gitTestRun(t, repo, "init", "-b", "trunk")
	writeGitFile(t, repo, "first.go", "package main\nfunc main() {}\n")
	writeGitFile(t, repo, "draft.txt", "hello\nworld\n\n")
	gitTestRun(t, repo, "add", "first.go")

	r := &Runtime{cfg: Config{Roots: map[string]string{"unborn": repo}}}
	ctx := context.Background()

	st, err := r.WorkspaceGitStatus(ctx, "unborn")
	if err != nil {
		t.Fatal(err)
	}
	if !st.IsRepo || st.Branch != "trunk" {
		t.Fatalf("unborn repo branch/meta wrong: %+v", st)
	}
	byPath := map[string]GitFileChange{}
	for _, f := range st.Files {
		byPath[f.Path] = f
	}
	if f := byPath["first.go"]; f.Status != "A" || f.Added != 2 || f.Original != "" || f.Proposed != "" {
		t.Fatalf("unborn staged file status wrong: %+v", f)
	}
	if f := byPath["draft.txt"]; f.Status != "U" || f.Added != 3 || f.Original != "" || f.Proposed != "" {
		t.Fatalf("unborn untracked file status wrong: %+v", f)
	}

	dFirst, err := r.WorkspaceGitDiff(ctx, "unborn", "first.go")
	if err != nil || dFirst.Status != "A" || dFirst.Original != "" || dFirst.Proposed != "package main\nfunc main() {}\n" || dFirst.Added != 2 {
		t.Fatalf("unborn staged diff wrong: %+v err=%v", dFirst, err)
	}
	dDraft, err := r.WorkspaceGitDiff(ctx, "unborn", "draft.txt")
	if err != nil || dDraft.Status != "U" || dDraft.Original != "" || dDraft.Proposed != "hello\nworld\n\n" || dDraft.Added != 3 {
		t.Fatalf("unborn untracked diff wrong: %+v err=%v", dDraft, err)
	}
}

func TestWorkspaceReadFileAndPathRejection(t *testing.T) {
	outside := t.TempDir()
	writeGitFile(t, outside, "secret.txt", "outside secret\n")

	repo := t.TempDir()
	gitTestRun(t, repo, "init", "-b", "main")
	writeGitFile(t, repo, "dir/hello.txt", "hello world\n")
	if err := os.WriteFile(filepath.Join(repo, "raw.bin"), []byte{0x00, 0x01, 0x02, 0x03}, 0o644); err != nil {
		t.Fatal(err)
	}
	hugeUnit := "x日本語テスト12345\n"
	hugeBody := strings.Repeat(hugeUnit, (gitBlobMaxBytes/len(hugeUnit))+50)
	writeGitFile(t, repo, "big.txt", hugeBody)
	_ = os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(repo, "escape_link.txt"))

	r := &Runtime{cfg: Config{Roots: map[string]string{"demo": repo}}}
	ctx := context.Background()

	wf, err := r.WorkspaceReadFile(ctx, "demo", "dir/hello.txt")
	if err != nil || wf.Path != "dir/hello.txt" || wf.Content != "hello world\n" || wf.Binary || wf.Truncated || wf.Size != 12 {
		t.Fatalf("normal read wrong: %+v err=%v", wf, err)
	}

	bf, err := r.WorkspaceReadFile(ctx, "demo", "raw.bin")
	if err != nil || !bf.Binary || bf.Content != "" || bf.Truncated || bf.Size != 4 {
		t.Fatalf("binary read wrong: %+v err=%v", bf, err)
	}

	tf, err := r.WorkspaceReadFile(ctx, "demo", "big.txt")
	if err != nil || !tf.Truncated || tf.Binary || tf.Size != int64(len(hugeBody)) {
		t.Fatalf("truncated read wrong: %+v err=%v", tf, err)
	}
	if !utf8.ValidString(tf.Content) || len(tf.Content) > gitBlobMaxBytes || len(tf.Content) < gitBlobMaxBytes-3 || !strings.HasPrefix(hugeBody, tf.Content) {
		t.Fatalf("truncated read prefix invalid: len=%d valid=%v", len(tf.Content), utf8.ValidString(tf.Content))
	}

	badPaths := []string{
		"",
		"   ",
		".",
		"..",
		"../secret.txt",
		"dir/../../secret.txt",
		`..\secret.txt`,
		"/etc/passwd",
		".git",
		".git/HEAD",
		".git/config",
		"dir",
		"missing.txt",
		"escape_link.txt",
	}
	for _, bad := range badPaths {
		if _, err := r.WorkspaceReadFile(ctx, "demo", bad); err == nil {
			t.Fatalf("WorkspaceReadFile accepted invalid path %q", bad)
		}
		if _, err := r.WorkspaceGitDiff(ctx, "demo", bad); err == nil {
			t.Fatalf("WorkspaceGitDiff accepted invalid path %q", bad)
		}
	}
	if _, err := r.WorkspaceReadFile(ctx, "unknown", "dir/hello.txt"); err == nil {
		t.Fatal("expected unknown workspace error")
	}
	if _, err := r.WorkspaceGitDiff(ctx, "unknown", "dir/hello.txt"); err == nil {
		t.Fatal("expected unknown workspace error")
	}
}

func BenchmarkWorkspaceGitStatus(b *testing.B) {
	repo := b.TempDir()
	gitTestRun(b, repo, "init", "-b", "main")
	gitTestRun(b, repo, "config", "user.email", "bench@example.com")
	gitTestRun(b, repo, "config", "user.name", "Bench")
	baseBody := strings.Repeat("package bench\nfunc f() int { return 42 }\n", 40)
	for i := range 60 {
		writeGitFile(b, repo, fmt.Sprintf("pkg/mod_%02d.go", i), baseBody)
	}
	gitTestRun(b, repo, "add", ".")
	gitTestRun(b, repo, "commit", "-m", "seed")

	modBody := baseBody + "// modified line\n"
	for i := range 60 {
		writeGitFile(b, repo, fmt.Sprintf("pkg/mod_%02d.go", i), modBody)
	}
	for i := range 20 {
		writeGitFile(b, repo, fmt.Sprintf("pkg/new_%02d.go", i), baseBody)
	}

	r := &Runtime{cfg: Config{Roots: map[string]string{"bench": repo}}}
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st, err := r.WorkspaceGitStatus(ctx, "bench")
		if err != nil {
			b.Fatal(err)
		}
		if len(st.Files) != 80 {
			b.Fatalf("files=%d, want 80", len(st.Files))
		}
	}
}
