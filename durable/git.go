package durable

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	gitBlobMaxBytes         = 1 << 20
	gitTreeMaxEntries       = 5000
	gitStatusUntrackedLimit = 200
)

const (
	GitStatusModified  = "M"
	GitStatusAdded     = "A"
	GitStatusDeleted   = "D"
	GitStatusUntracked = "U"
	GitStatusRenamed   = "R"
)

// GitFileChange describes one working-tree change relative to HEAD (or an
// untracked file) together with optional diff text fetched on demand.
type GitFileChange struct {
	Path      string `json:"path"`
	OrigPath  string `json:"origPath,omitempty"`
	Status    string `json:"status"`
	Added     int    `json:"added"`
	Deleted   int    `json:"deleted"`
	Original  string `json:"original,omitempty"`
	Proposed  string `json:"proposed,omitempty"`
	Loaded    bool   `json:"loaded,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Binary    bool   `json:"binary,omitempty"`
}

// WorkspaceFile carries bounded file content read safely from a workspace root.
type WorkspaceFile struct {
	Path      string `json:"path"`
	Content   string `json:"content,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Binary    bool   `json:"binary,omitempty"`
	Size      int64  `json:"size,omitempty"`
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

type limitedBuffer struct {
	buf []byte
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	total := len(p)
	if rem := l.max - len(l.buf); rem > 0 {
		if len(p) > rem {
			p = p[:rem]
		}
		l.buf = append(l.buf, p...)
	}
	return total, nil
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

func gitShowBlob(ctx context.Context, dir, spec string, limit int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := gitCmd(ctx, dir, "--no-pager", "-c", "core.quotepath=false", "show", spec)
	stdout := &limitedBuffer{max: limit}
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return stdout.buf, nil
}

func gitFileContentOK(b []byte) bool {
	n := min(len(b), 8000)
	return !bytes.Contains(b[:n], []byte{0})
}

func utf8Prefix(b []byte, maxBytes int) string {
	if len(b) <= maxBytes {
		return string(b)
	}
	cut := b[:maxBytes]
	for len(cut) > 0 && !utf8.Valid(cut) {
		cut = cut[:len(cut)-1]
	}
	return string(cut)
}

func cleanWorkspacePath(raw string) (string, error) {
	p := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if p == "" || strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("invalid workspace path %q", raw)
	}
	if strings.HasPrefix(p, "/") || filepath.IsAbs(raw) || filepath.VolumeName(raw) != "" {
		return "", fmt.Errorf("invalid workspace path %q", raw)
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || clean == ".git" || strings.HasPrefix(clean, ".git/") {
		return "", fmt.Errorf("invalid workspace path %q", raw)
	}
	return clean, nil
}

func readRootBytes(rootFS *os.Root, relPath string, limit int) ([]byte, fs.FileInfo, error) {
	f, err := rootFS.Open(filepath.FromSlash(relPath))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, info, fmt.Errorf("%s is not a regular file", relPath)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)))
	if err != nil {
		return nil, info, err
	}
	return data, info, nil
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

// WorkspaceGitStatus runs read-only metadata git commands outside any database
// transaction. Diff bodies are fetched lazily via WorkspaceGitDiff.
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
	} else if b, err := gitRun(ctx, root, "symbolic-ref", "--short", "HEAD"); err == nil {
		status.Branch = strings.TrimSpace(string(b))
	}
	files, missingOnDisk := gitChangedFiles(ctx, root)
	tree := gitWorkspaceTree(ctx, root, root)
	if len(missingOnDisk) > 0 {
		live := tree[:0]
		for _, p := range tree {
			if !missingOnDisk[p] {
				live = append(live, p)
			}
		}
		tree = live
	}
	status.Tree = tree
	status.Files = files
	return status, nil
}

// WorkspaceGitDiff loads bounded Original/Proposed text for a single workspace path.
func (r *Runtime) WorkspaceGitDiff(ctx context.Context, workspace, rawPath string) (GitFileChange, error) {
	root, err := r.gitWorkspaceRoot(workspace)
	if err != nil {
		return GitFileChange{}, err
	}
	cleanPath, err := cleanWorkspacePath(rawPath)
	if err != nil {
		return GitFileChange{}, err
	}
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		return GitFileChange{}, err
	}
	defer rootFS.Close()

	repo := isGitRepo(ctx, root)
	fc := GitFileChange{Path: cleanPath, Loaded: true}
	if repo {
		if entry, ok := gitFilePorcelainStatus(ctx, root, cleanPath); ok {
			fc.Status = entry.status
			fc.OrigPath = entry.orig
		}
	}

	if fc.Status == "" {
		data, _, err := readRootBytes(rootFS, cleanPath, gitBlobMaxBytes+1)
		if err != nil {
			return GitFileChange{}, err
		}
		if !gitFileContentOK(data) {
			fc.Binary = true
			return fc, nil
		}
		if len(data) > gitBlobMaxBytes {
			fc.Truncated = true
		}
		text := utf8Prefix(data, gitBlobMaxBytes)
		fc.Original = text
		fc.Proposed = text
		return fc, nil
	}

	var workBytes []byte
	if fc.Status != "D" {
		data, _, rerr := readRootBytes(rootFS, cleanPath, gitBlobMaxBytes+1)
		if rerr == nil {
			workBytes = data
		} else if !errors.Is(rerr, fs.ErrNotExist) {
			return GitFileChange{}, rerr
		}
	}

	var origBytes []byte
	if repo && fc.Status != "U" && fc.Status != "A" {
		origRel := cleanPath
		if fc.OrigPath != "" {
			origRel = fc.OrigPath
		}
		if b, herr := gitShowBlob(ctx, root, "HEAD:"+origRel, gitBlobMaxBytes+1); herr == nil {
			origBytes = b
		}
	}

	if !gitFileContentOK(origBytes) || !gitFileContentOK(workBytes) {
		fc.Binary = true
		return fc, nil
	}
	if len(origBytes) > gitBlobMaxBytes || len(workBytes) > gitBlobMaxBytes {
		fc.Truncated = true
	}
	fc.Original = utf8Prefix(origBytes, gitBlobMaxBytes)
	fc.Proposed = utf8Prefix(workBytes, gitBlobMaxBytes)

	if fc.Status != "U" {
		if st, ok := gitFileNumstat(ctx, root, fc.Path, fc.OrigPath); ok && !st.binary {
			fc.Added, fc.Deleted = st.added, st.deleted
			return fc, nil
		}
	}
	switch fc.Status {
	case "U", "A":
		fc.Added = countTextLines([]byte(fc.Proposed))
	case "D":
		fc.Deleted = countTextLines([]byte(fc.Original))
	default:
		fc.Added, fc.Deleted = lineChangeStats(fc.Original, fc.Proposed)
	}
	return fc, nil
}

// WorkspaceReadFile reads bounded UTF-8 file content from a workspace root.
func (r *Runtime) WorkspaceReadFile(_ context.Context, workspace, rawPath string) (WorkspaceFile, error) {
	root, err := r.gitWorkspaceRoot(workspace)
	if err != nil {
		return WorkspaceFile{}, err
	}
	cleanPath, err := cleanWorkspacePath(rawPath)
	if err != nil {
		return WorkspaceFile{}, err
	}
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		return WorkspaceFile{}, err
	}
	defer rootFS.Close()

	data, info, err := readRootBytes(rootFS, cleanPath, gitBlobMaxBytes+1)
	if err != nil {
		return WorkspaceFile{}, err
	}
	wf := WorkspaceFile{Path: cleanPath, Size: info.Size()}
	if !gitFileContentOK(data) {
		wf.Binary = true
		return wf, nil
	}
	if len(data) > gitBlobMaxBytes {
		wf.Content = utf8Prefix(data, gitBlobMaxBytes)
		wf.Truncated = true
		return wf, nil
	}
	wf.Content = string(data)
	return wf, nil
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
		if strings.TrimSpace(p) == "" {
			continue
		}
		clean, err := cleanWorkspacePath(p)
		if err != nil {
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
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= gitTreeMaxEntries {
			if len(out) >= gitTreeMaxEntries {
				return filepath.SkipAll
			}
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if p != root && (skipDirs[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

type gitPorcelainEntry struct {
	xy     string
	status string
	path   string
	orig   string
}

func parseGitPorcelainZ(out []byte) []gitPorcelainEntry {
	tokens := strings.Split(string(out), "\x00")
	var raws []gitPorcelainEntry
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		if len(t) < 4 {
			continue
		}
		xy, p := t[:2], t[3:]
		ch := gitPorcelainEntry{xy: xy, status: gitStatusLetter(xy), path: filepath.ToSlash(p)}
		if strings.ContainsAny(xy, "RC") && i+1 < len(tokens) {
			ch.orig = filepath.ToSlash(tokens[i+1])
			i++
		}
		raws = append(raws, ch)
	}
	return raws
}

func gitFilePorcelainStatus(ctx context.Context, root, cleanPath string) (gitPorcelainEntry, bool) {
	out, err := gitRun(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", cleanPath)
	if err != nil {
		return gitPorcelainEntry{}, false
	}
	for _, entry := range parseGitPorcelainZ(out) {
		if entry.path != cleanPath {
			continue
		}
		if strings.Contains(entry.xy, "A") {
			if fullOut, ferr := gitRun(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=no"); ferr == nil {
				for _, fe := range parseGitPorcelainZ(fullOut) {
					if fe.path == cleanPath {
						return fe, true
					}
				}
			}
		}
		return entry, true
	}
	return gitPorcelainEntry{}, false
}

func gitChangedFiles(ctx context.Context, root string) ([]GitFileChange, map[string]bool) {
	out, err := gitRun(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, nil
	}
	raws := parseGitPorcelainZ(out)
	if len(raws) == 0 {
		return nil, nil
	}
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		rootFS = nil
	} else {
		defer rootFS.Close()
	}
	hasTracked := false
	for _, raw := range raws {
		if raw.status != "U" {
			hasTracked = true
			break
		}
	}
	var numstat map[string]gitNumstatEntry
	if hasTracked {
		numstat = gitNumstat(ctx, root)
	}
	missing := map[string]bool{}
	changes := make([]GitFileChange, 0, len(raws))
	untrackedRead := 0
	for _, raw := range raws {
		fc := GitFileChange{Path: raw.path, OrigPath: raw.orig, Status: raw.status}
		if fc.Status == "U" {
			fc.Truncated = true
			if rootFS != nil && untrackedRead < gitStatusUntrackedLimit {
				untrackedRead++
				if data, _, rerr := readRootBytes(rootFS, fc.Path, gitBlobMaxBytes+1); rerr == nil {
					fc.Truncated = false
					applyBlobLineMeta(&fc, data)
				} else if _, serr := rootFS.Stat(filepath.FromSlash(fc.Path)); serr != nil {
					missing[fc.Path] = true
				}
			} else if rootFS != nil {
				if _, serr := rootFS.Stat(filepath.FromSlash(fc.Path)); serr != nil {
					missing[fc.Path] = true
				}
			}
		} else {
			existsOnDisk := false
			if rootFS != nil {
				if _, serr := rootFS.Stat(filepath.FromSlash(raw.path)); serr == nil {
					existsOnDisk = true
				} else {
					missing[raw.path] = true
				}
				if raw.orig != "" {
					if _, serr := rootFS.Stat(filepath.FromSlash(raw.orig)); serr != nil {
						missing[raw.orig] = true
					}
				}
			}
			if st, ok := numstat[raw.path]; ok {
				if st.binary {
					fc.Binary = true
				} else {
					fc.Added, fc.Deleted = st.added, st.deleted
				}
			}
			if fc.Status == "A" && !fc.Binary && fc.Added == 0 && fc.Deleted == 0 && rootFS != nil && existsOnDisk {
				if data, _, rerr := readRootBytes(rootFS, fc.Path, gitBlobMaxBytes+1); rerr == nil {
					applyBlobLineMeta(&fc, data)
				}
			}
		}
		changes = append(changes, fc)
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, missing
}

func applyBlobLineMeta(fc *GitFileChange, data []byte) {
	if !gitFileContentOK(data) {
		fc.Binary = true
		return
	}
	if len(data) > gitBlobMaxBytes {
		fc.Truncated = true
		fc.Added = countTextLines([]byte(utf8Prefix(data, gitBlobMaxBytes)))
		return
	}
	fc.Added = countTextLines(data)
}

func gitStatusLetter(xy string) string {
	if xy == "??" || xy == "!!" {
		return GitStatusUntracked
	}
	if strings.Contains(xy, "A") {
		return GitStatusAdded
	}
	if strings.Contains(xy, "D") {
		return GitStatusDeleted
	}
	if strings.Contains(xy, "R") {
		return GitStatusRenamed
	}
	return GitStatusModified
}

type gitNumstatEntry struct {
	added   int
	deleted int
	binary  bool
}

func gitNumstat(ctx context.Context, root string) map[string]gitNumstatEntry {
	b, err := gitRun(ctx, root, "diff", "--numstat", "-z", "HEAD")
	if err != nil {
		b, err = gitRun(ctx, root, "diff", "--numstat", "-z", "--cached")
		if err != nil {
			return map[string]gitNumstatEntry{}
		}
	}
	return parseGitNumstatZ(b)
}

func gitFileNumstat(ctx context.Context, root, cleanPath, origPath string) (gitNumstatEntry, bool) {
	args := []string{"diff", "--numstat", "-z", "HEAD", "--"}
	if origPath != "" && origPath != cleanPath {
		args = append(args, origPath, cleanPath)
	} else {
		args = append(args, cleanPath)
	}
	b, err := gitRun(ctx, root, args...)
	if err != nil {
		return gitNumstatEntry{}, false
	}
	st, ok := parseGitNumstatZ(b)[cleanPath]
	return st, ok
}

func parseGitNumstatZ(b []byte) map[string]gitNumstatEntry {
	out := map[string]gitNumstatEntry{}
	parts := strings.Split(string(b), "\x00")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		fields := strings.SplitN(p, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		filePath := fields[2]
		if filePath == "" {
			if i+2 < len(parts) {
				filePath = parts[i+2]
				i += 2
			} else {
				continue
			}
		}
		key := filepath.ToSlash(filePath)
		if fields[0] == "-" && fields[1] == "-" {
			out[key] = gitNumstatEntry{binary: true}
			continue
		}
		add, e1 := strconv.Atoi(fields[0])
		del, e2 := strconv.Atoi(fields[1])
		if e1 == nil && e2 == nil {
			out[key] = gitNumstatEntry{added: add, deleted: del}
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
