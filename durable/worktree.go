package durable

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

func isGitRepo(ctx context.Context, root string) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	out, err := runGit(ctx, root, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func currentGitBranch(ctx context.Context, root string) (string, error) {
	out, err := runGit(ctx, root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func sanitizeBranchName(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.', r == '/':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "/.-")
	s = strings.ReplaceAll(s, "..", "-")
	return s
}

func isProtectedBranch(branch string) bool {
	b := strings.ToLower(strings.TrimSpace(branch))
	return b == "main" || b == "master" || b == "head" || b == ""
}

func shortID(id string) string {
	id = sanitizeBranchName(id)
	if len(id) > 12 {
		return id[:12]
	}
	if id == "" {
		return fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000)
	}
	return id
}

// createWorktree creates an isolated git worktree under os.TempDir()/brus-worktrees
// so it stays outside ~/.brus (denied by macOS Seatbelt) and leaves the main tree clean.
func createWorktree(ctx context.Context, repoRoot, runID, baseBranch, branchName string) (workdir, branch, base string, err error) {
	if !isGitRepo(ctx, repoRoot) {
		return "", "", "", errors.New("workspace is not a git repository")
	}
	base = strings.TrimSpace(baseBranch)
	if base == "" {
		base, err = currentGitBranch(ctx, repoRoot)
		if err != nil {
			return "", "", "", err
		}
		if base == "HEAD" {
			headSHA, err := runGit(ctx, repoRoot, "rev-parse", "HEAD")
			if err != nil {
				return "", "", "", err
			}
			base = strings.TrimSpace(headSHA)
		}
	}
	sid := shortID(runID)
	branch = sanitizeBranchName(branchName)
	if branch == "" || isProtectedBranch(branch) {
		branch = "brus/" + sid
	}
	repoSum := sha256.Sum256([]byte(filepath.Clean(repoRoot)))
	wtRoot := filepath.Join(os.TempDir(), "brus-worktrees", hex.EncodeToString(repoSum[:6]))
	if err := os.MkdirAll(wtRoot, 0o700); err != nil {
		return "", "", "", err
	}
	workdir = filepath.Join(wtRoot, sid)
	if _, err := os.Stat(workdir); err == nil {
		if isGitRepo(ctx, workdir) {
			return workdir, branch, base, nil
		}
		return "", "", "", errors.New("worktree directory already exists")
	}
	if _, err := runGit(ctx, repoRoot, "worktree", "add", "-b", branch, workdir, base); err != nil {
		return "", "", "", err
	}
	if realDir, err := filepath.EvalSymlinks(workdir); err == nil {
		workdir = realDir
	}
	return workdir, branch, base, nil
}

// workspaceFingerprint hashes current HEAD, git status, and diff (or file metadata
// for non-git workspaces) so code edits invalidate prior verifier PASS verdicts.
func workspaceFingerprint(ctx context.Context, dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	h := sha256.New()
	if isGitRepo(ctx, dir) {
		head, _ := runGit(ctx, dir, "rev-parse", "HEAD")
		status, _ := runGit(ctx, dir, "status", "--porcelain", "-uall")
		diff, _ := runGit(ctx, dir, "diff", "HEAD")
		h.Write([]byte("git\n"))
		h.Write([]byte(strings.TrimSpace(head)))
		h.Write([]byte("\n"))
		h.Write([]byte(status))
		h.Write([]byte("\n"))
		h.Write([]byte(diff))
		// Also include untracked file contents' size/mtime/hash up to 256 files.
		count := 0
		for _, line := range strings.Split(status, "\n") {
			if !strings.HasPrefix(line, "?? ") || count >= 256 {
				continue
			}
			rel := strings.TrimSpace(line[3:])
			if rel == "" {
				continue
			}
			p := filepath.Join(dir, rel)
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				fmt.Fprintf(h, "\n??:%s:%d:%d", rel, st.Size(), st.ModTime().UnixNano())
				if st.Size() <= 256<<10 {
					if data, err := os.ReadFile(p); err == nil {
						fh := sha256.Sum256(data)
						h.Write(fh[:])
					}
				}
				count++
			}
		}
		return hex.EncodeToString(h.Sum(nil)[:16])
	}
	var entries []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() && (name == ".git" || name == "node_modules") {
			return filepath.SkipDir
		}
		if len(entries) >= 1000 {
			return fs.SkipAll
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		entries = append(entries, fmt.Sprintf("%s:%d:%d", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano()))
		return nil
	})
	sort.Strings(entries)
	h.Write([]byte("fs\n"))
	for _, e := range entries {
		h.Write([]byte(e))
		h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// landWorktree merges branch back into baseBranch in repoRoot and cleans up the worktree.
// Refuses when repoRoot has uncommitted changes.
func landWorktree(ctx context.Context, repoRoot, workdir, branch, baseBranch string) (string, error) {
	if !isGitRepo(ctx, repoRoot) {
		return "", errors.New("workspace is not a git repository")
	}
	if strings.TrimSpace(branch) == "" || isProtectedBranch(branch) {
		return "", errors.New("refusing to land protected branch")
	}
	status, err := runGit(ctx, repoRoot, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) != "" {
		return "", errors.New("main workspace has uncommitted changes")
	}
	if workdir != "" && isGitRepo(ctx, workdir) {
		wtStatus, err := runGit(ctx, workdir, "status", "--porcelain")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(wtStatus) != "" {
			return "", errors.New("worktree has uncommitted changes; commit them first")
		}
	}
	target := strings.TrimSpace(baseBranch)
	if target != "" {
		cur, err := currentGitBranch(ctx, repoRoot)
		if err != nil {
			return "", err
		}
		if cur != target {
			if _, err := runGit(ctx, repoRoot, "checkout", target); err != nil {
				return "", err
			}
		}
	}
	if _, err := runGit(ctx, repoRoot, "merge", "--no-edit", branch); err != nil {
		return "", err
	}
	shaOut, err := runGit(ctx, repoRoot, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if workdir != "" {
		_, _ = runGit(ctx, repoRoot, "worktree", "remove", "--force", workdir)
	}
	_, _ = runGit(ctx, repoRoot, "branch", "-d", branch)
	return strings.TrimSpace(shaOut), nil
}

// discardWorktree removes an isolated worktree and deletes its non-protected branch.
func discardWorktree(ctx context.Context, repoRoot, workdir, branch string) error {
	if !isGitRepo(ctx, repoRoot) {
		return errors.New("workspace is not a git repository")
	}
	if workdir != "" {
		_, _ = runGit(ctx, repoRoot, "worktree", "remove", "--force", workdir)
		_ = os.RemoveAll(workdir)
	}
	if strings.TrimSpace(branch) != "" && !isProtectedBranch(branch) {
		_, _ = runGit(ctx, repoRoot, "branch", "-D", branch)
	}
	return nil
}
