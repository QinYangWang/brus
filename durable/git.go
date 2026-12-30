package durable

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	gitStatusContentBudget = 4 << 20 // 4 MiB total diff text per status snapshot
	gitBlobMaxBytes        = 512 << 10
	gitTreeMaxEntries      = 5000
)

// GitFileChange describes one working-tree change relative to HEAD (or an
// untracked file) together with the text needed to render its diff.
type GitFileChange struct {
	Path      string `json:"path"`
	OrigPath  string `json:"origPath,omitempty"`
	Status    string `json:"status"` // M, A, D, U, R
	Added     int    `json:"added"`
	Deleted   int    `json:"deleted"`
	Original  string `json:"original,omitempty"`
	Proposed  string `json:"proposed,omitempty"`
	Truncated bool   `json:"truncated,omitempty"` // diff body omitted (large or binary file)
}

// GitStatus is the git working-tree snapshot and workspace file listing for a
// workspace root. All paths are slash-separated and relative to Root.
type GitStatus struct {
	IsRepo bool            `json:"isRepo"`
	Branch string          `json:"branch,omitempty"`
	Files  []GitFileChange `json:"files,omitempty"`
	Tree   []string        `json:"tree,omitempty"`
}

// GitCommitRequest commits the given workspace-relative paths, or all current
// working-tree changes when Paths is empty.
type GitCommitRequest struct {
	Message string   `json:"message"`
	Paths   []string `json:"paths,omitempty"`
}

type GitCommitResult struct {
	CommitSHA string `json:"commitSha"`
	Branch    string `json:"branch,omitempty"`
}

func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_MERGE_AUTOEDIT=no")
	return cmd
}

func gitRun(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	full := append([]string{"--no-pager", "-c", "core.quotepath=false"}, args...)
	cmd := gitCmd(ctx, dir, full...)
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
		return nil, errors.New(msg)
	}
	return stdout.Bytes(), nil
}

func gitFileContentOK(b []byte) bool {
	n := min(len(b), 8000)
	return !bytes.Contains(b[:n], []byte{0})
}

func utf8Prefix(b []byte, max int) string {
	if len(b) <= max {
		return string(b)
	}
	cut := b[:max]
	for len(cut) > 0 && !utf8.Valid(cut) {
		cut = cut[:len(cut)-1]
	}
	return string(cut)
}

func (r *Runtime) gitWorkspaceRoot(workspace string) (string, error) {
	root := strings.TrimSpace(r.workspaceRoot(workspace))
	if root == "" {
		return "", fmt.Errorf("unknown workspace %q", workspace)
	}
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("workspace directory unavailable")
	}
	return root, nil
}

// WorkspaceGitStatus runs read-only git commands outside any database
// transaction. It is safe for concurrent desktop refreshes.
func (r *Runtime) WorkspaceGitStatus(ctx context.Context, workspace string) (GitStatus, error) {
	root, err := r.gitWorkspaceRoot(workspace)
	if err != nil {
		return GitStatus{}, err
	}
	if out, err := gitRun(ctx, root, "rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(string(out)) != "true" {
		return GitStatus{IsRepo: false, Tree: walkWorkspaceTree(root)}, nil
	}
	status := GitStatus{IsRepo: true}
	if b, err := gitRun(ctx, root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		status.Branch = strings.TrimSpace(string(b))
	}
	status.Tree = gitWorkspaceTree(ctx, root, root)
	status.Files = gitChangedFiles(ctx, root, status.Tree)
	return status, nil
}

// WorkspaceGitCommit stages and commits changes on the server host outside
// SQLite transactions. Commit messages and git output are never written to logs.
func (r *Runtime) WorkspaceGitCommit(ctx context.Context, workspace string, req GitCommitRequest) (GitCommitResult, error) {
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		return GitCommitResult{}, errors.New("commit message is required")
	}
	root, err := r.gitWorkspaceRoot(workspace)
	if err != nil {
		return GitCommitResult{}, err
	}
	if !isGitRepo(ctx, root) {
		return GitCommitResult{}, errors.New("workspace is not a git repository")
	}
	var cleanPaths []string
	for _, p := range req.Paths {
		p = strings.TrimSpace(filepath.ToSlash(p))
		if p == "" {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(p))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".git/") || clean == ".git" {
			return GitCommitResult{}, fmt.Errorf("invalid commit path %q", p)
		}
		cleanPaths = append(cleanPaths, clean)
	}
	sort.Strings(cleanPaths)
	cleanPaths = slicesCompact(cleanPaths)
	if len(cleanPaths) == 0 {
		if _, err := gitRun(ctx, root, "add", "-A"); err != nil {
			return GitCommitResult{}, err
		}
		if _, err := gitRun(ctx, root, "commit", "-m", msg); err != nil {
			return GitCommitResult{}, err
		}
	} else {
		addArgs := append([]string{"add", "-A", "--"}, cleanPaths...)
		if _, err := gitRun(ctx, root, addArgs...); err != nil {
			return GitCommitResult{}, err
		}
		commitArgs := append([]string{"commit", "--only", "-m", msg, "--"}, cleanPaths...)
		if _, err := gitRun(ctx, root, commitArgs...); err != nil {
			return GitCommitResult{}, err
		}
	}
	shaOut, err := gitRun(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return GitCommitResult{}, err
	}
	res := GitCommitResult{CommitSHA: strings.TrimSpace(string(shaOut))}
	if b, err := gitRun(ctx, root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		res.Branch = strings.TrimSpace(string(b))
	}
	return res, nil
}

func slicesCompact(in []string) []string {
	if len(in) < 2 {
		return in
	}
	out := in[:1]
	for _, s := range in[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}

func gitWorkspaceTree(ctx context.Context, root, dir string) []string {
	out, err := gitRun(ctx, dir, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return walkWorkspaceTree(root)
	}
	parts := strings.Split(string(out), "\x00")
	files := make([]string, 0, min(len(parts), gitTreeMaxEntries))
	seen := map[string]bool{}
	for _, p := range parts {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		files = append(files, p)
		if len(files) >= gitTreeMaxEntries {
			break
		}
	}
	sort.Strings(files)
	return files
}

func walkWorkspaceTree(root string) []string {
	skipDirs := map[string]bool{
		".git": true, ".hg": true, ".svn": true, "node_modules": true,
		".build": true, "vendor": true, "dist": true, ".cache": true, ".brus": true,
	}
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= gitTreeMaxEntries {
			if len(out) >= gitTreeMaxEntries {
				return filepath.SkipAll
			}
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (skipDirs[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func gitChangedFiles(ctx context.Context, root string, tree []string) []GitFileChange {
	out, err := gitRun(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil
	}
	tokens := strings.Split(string(out), "\x00")
	type rawChange struct {
		status, path, orig string
	}
	var raws []rawChange
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		if len(t) < 4 {
			continue
		}
		xy, p := t[:2], t[3:]
		ch := rawChange{status: gitStatusLetter(xy), path: filepath.ToSlash(p)}
		if strings.ContainsAny(xy, "RC") && i+1 < len(tokens) {
			ch.orig = filepath.ToSlash(tokens[i+1])
			i++
		}
		raws = append(raws, ch)
	}
	numstat := gitNumstat(ctx, root)
	budget := gitStatusContentBudget
	changes := make([]GitFileChange, 0, len(raws))
	for _, raw := range raws {
		fc := GitFileChange{Path: raw.path, OrigPath: raw.orig, Status: raw.status}
		origRel := raw.path
		if raw.orig != "" {
			origRel = raw.orig
		}
		if st, ok := numstat[raw.path]; ok {
			fc.Added, fc.Deleted = st[0], st[1]
		}
		// Deleted files still present on disk (e.g. unstaged deletion vs staged)
		fullPath := filepath.Join(root, filepath.FromSlash(raw.path))
		var workBytes []byte
		if raw.status != "D" {
			if info, err := os.Stat(fullPath); err == nil && info.Mode().IsRegular() {
				if info.Size() > gitBlobMaxBytes {
					fc.Truncated = true
				} else if b, err := os.ReadFile(fullPath); err == nil {
					workBytes = b
				}
			}
		}
		if fc.Status == "U" {
			fc.Original = ""
			if !fc.Truncated {
				fc.Proposed = string(workBytes)
				fc.Deleted = 0
				fc.Added = countTextLines(workBytes)
			}
		} else {
			// Read HEAD version of the file (before change).
			origBytes, headErr := gitRun(ctx, root, "show", "HEAD:"+origRel)
			if headErr != nil {
				// Newly added file staged in index: no HEAD blob.
				origBytes = nil
			}
			if len(origBytes) > gitBlobMaxBytes {
				fc.Truncated = true
			}
			if !fc.Truncated {
				if workBytes == nil && raw.status != "D" {
					// Working tree missing (deleted on disk).
					workBytes = nil
				}
				if !gitFileContentOK(origBytes) || !gitFileContentOK(workBytes) {
					fc.Truncated = true
				} else {
					fc.Original = string(origBytes)
					fc.Proposed = string(workBytes)
					if fc.Added == 0 && fc.Deleted == 0 {
						a, d := lineChangeStats(fc.Original, fc.Proposed)
						fc.Added, fc.Deleted = a, d
					}
				}
			}
		}
		if fc.Truncated {
			fc.Original, fc.Proposed = "", ""
		} else {
			budget -= len(fc.Original) + len(fc.Proposed)
			if budget < 0 {
				fc.Original, fc.Proposed, fc.Truncated = "", "", true
			}
		}
		changes = append(changes, fc)
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes
}

func gitStatusLetter(xy string) string {
	if xy == "??" || xy == "!!" {
		return "U"
	}
	if strings.Contains(xy, "A") {
		return "A"
	}
	if strings.Contains(xy, "D") {
		return "D"
	}
	if strings.Contains(xy, "R") {
		return "R"
	}
	return "M"
}

func gitNumstat(ctx context.Context, root string) map[string][2]int {
	out := map[string][2]int{}
	b, err := gitRun(ctx, root, "diff", "--numstat", "-z", "HEAD")
	if err != nil {
		// Unborn branch (no HEAD yet): diff staged changes instead.
		b, err = gitRun(ctx, root, "diff", "--numstat", "-z", "--cached")
		if err != nil {
			return out
		}
	}
	parts := strings.Split(string(b), "\x00")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		fields := strings.SplitN(p, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		add, e1 := strconv.Atoi(fields[0])
		del, e2 := strconv.Atoi(fields[1])
		path := fields[2]
		if path == "" {
			// Rename record: next two NUL tokens are src and dst.
			if i+2 < len(parts) {
				path = parts[i+2]
				i += 2
			} else {
				continue
			}
		}
		if e1 == nil && e2 == nil {
			out[filepath.ToSlash(path)] = [2]int{add, del}
		}
	}
	return out
}

func countTextLines(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	n := bytes.Count(b, []byte("\n"))
	if b[len(b)-1] != '\n' {
		n++
	}
	return n
}

func lineChangeStats(orig, proposed string) (int, int) {
	if orig == proposed {
		return 0, 0
	}
	oldLines := strings.Split(orig, "\n")
	newLines := strings.Split(proposed, "\n")
	p := 0
	for p < len(oldLines) && p < len(newLines) && oldLines[p] == newLines[p] {
		p++
	}
	q := 0
	for len(oldLines)-q > p && len(newLines)-q > p && oldLines[len(oldLines)-1-q] == newLines[len(newLines)-1-q] {
		q++
	}
	return max(0, len(newLines)-p-q), max(0, len(oldLines)-p-q)
}
