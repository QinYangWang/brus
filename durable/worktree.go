package durable

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/QinYangWang/brus/agent"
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

// beginWorktreeRun starts a delegated child run that prepares an isolated git worktree first.
func (j job) beginWorktreeRun(t *sql.Tx, key, prompt, parentWorkdir string) error {
	if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status,workdir) VALUES(?,?,?,?,'running',?)", j.Run, j.Session, key, prompt, parentWorkdir); e != nil {
		return e
	}
	if e := j.entry(t, userTextMessage(prompt), 0, ""); e != nil {
		return e
	}
	if e := j.event(t, "run.started", ""); e != nil {
		return e
	}
	return j.queue(t, "setup", "", agent.Safe)
}

func (r *Runtime) runSetupWorktree(ctx context.Context, s step) error {
	ctx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	r.active[s.ID] = cancel
	r.mu.Unlock()
	defer func() {
		cancel()
		r.mu.Lock()
		delete(r.active, s.ID)
		r.mu.Unlock()
	}()
	var state string
	if err := r.db.QueryRowContext(ctx, "SELECT state FROM task WHERE id=?", s.ID).Scan(&state); err != nil || state != "running" {
		return err
	}
	repoRoot := r.workspaceRoot(s.workspace)
	workdir, branch, _, err := createWorktree(ctx, repoRoot, s.Run, "", "")
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return r.tx(ctx, func(t *sql.Tx) error {
			var current string
			if e := t.QueryRow("SELECT t.state FROM task t JOIN run r ON r.id=t.run WHERE t.id=? AND r.finished IS NULL", s.ID).Scan(&current); e != nil {
				if e == sql.ErrNoRows {
					return nil
				}
				return e
			}
			if current != "running" {
				return nil
			}
			if _, e := t.Exec("UPDATE task SET state='done' WHERE id=? AND state='running'", s.ID); e != nil {
				return e
			}
			return s.finish(t, "failed", "worktree setup: "+err.Error())
		})
	}
	return r.tx(ctx, func(t *sql.Tx) error {
		var current string
		if e := t.QueryRow("SELECT t.state FROM task t JOIN run r ON r.id=t.run WHERE t.id=? AND r.finished IS NULL", s.ID).Scan(&current); e != nil {
			if e == sql.ErrNoRows {
				return nil
			}
			return e
		}
		if current != "running" {
			return nil
		}
		if _, e := t.Exec("UPDATE task SET state='done' WHERE id=? AND state='running'", s.ID); e != nil {
			return e
		}
		if _, e := t.Exec("UPDATE run SET workdir=?, branch=? WHERE id=?", workdir, branch, s.Run); e != nil {
			return e
		}
		if _, e := t.Exec("UPDATE child SET workdir=?, branch=? WHERE session=?", workdir, branch, s.Session); e != nil {
			return e
		}
		if e := s.event(t, string(WorktreeCreated), branch); e != nil {
			return e
		}
		if e := syncRunStatus(t, s.Run); e != nil {
			return e
		}
		return s.queue(t, "model", "", agent.Safe)
	})
}

func (r *Runtime) effectiveWorkdir(workspace, runWorkdir string) string {
	if strings.TrimSpace(runWorkdir) != "" {
		return runWorkdir
	}
	return r.workspaceRoot(workspace)
}

func (s *step) toolErrorDone(t *sql.Tx, callID, msg string) error {
	if _, err := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); err != nil {
		return err
	}
	toolName := ""
	var rawInput string
	if err := t.QueryRow("SELECT input FROM task WHERE id=?", s.ID).Scan(&rawInput); err == nil {
		if c, err := parseToolCall(rawInput); err == nil {
			toolName = c.Name
		}
	}
	if err := s.entry(t, toolResultMessage(callID, toolName, msg, true), 0, ""); err != nil {
		return err
	}
	if err := s.event(t, "tool.failed", msg); err != nil {
		return err
	}
	return s.event(t, "task.completed", "tool")
}
