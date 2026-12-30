package durable

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func gitTestRun(t *testing.T, dir string, args ...string) string {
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

func writeGitFile(t *testing.T, dir, rel, body string) {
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

	// Untracked + modified + non-git ignored file.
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
	if !ok || a.Status != "M" || a.Original != "line1\nline2\n" || a.Proposed != "line1\nchanged\nline3\n" || a.Added == 0 || a.Deleted == 0 {
		t.Fatalf("modified file entry wrong: %+v", a)
	}
	nw, ok := byPath["src/new.go"]
	if !ok || nw.Status != "U" || nw.Proposed != "package src\n" {
		t.Fatalf("untracked file entry wrong: %+v", nw)
	}
	if _, found := byPath["ignored.log"]; found {
		t.Fatal("gitignored file must not be reported as changed")
	}
	if !slices.Contains(st.Tree, "src/a.go") || !slices.Contains(st.Tree, "src/new.go") || slices.Contains(st.Tree, "ignored.log") {
		t.Fatalf("workspace tree wrong: %v", st.Tree)
	}

	// Commit only the newly created file and a nested path, leaving src/a.go dirty.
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

	// Commit all remaining changes with empty Paths.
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
