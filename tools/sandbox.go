package tools

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// SandboxAvailable reports whether this host provides an OS-native command sandbox
// (macOS Seatbelt via sandbox-exec, or Linux Bubblewrap via bwrap).
func SandboxAvailable() bool {
	return sandboxAvailable()
}

var sensitivePathSegments = []string{"/.ssh", "/.aws", "/.gnupg", "/.kube", "/.brus", "/.config/gh"}

func isSensitivePathDir(dir string) bool {
	slash := filepath.ToSlash(dir)
	for _, seg := range sensitivePathSegments {
		if strings.HasSuffix(slash, seg) || strings.Contains(slash, seg+"/") {
			return true
		}
	}
	return false
}

func buildSafePATH(hostPATH string) string {
	base := []string{"/usr/local/go/bin", "/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	seen := make(map[string]bool, len(base))
	out := make([]string, 0, len(base)+8)
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || !filepath.IsAbs(dir) || seen[dir] || isSensitivePathDir(dir) {
			return
		}
		seen[dir] = true
		out = append(out, dir)
	}
	for _, d := range base {
		add(d)
	}
	for _, d := range filepath.SplitList(hostPATH) {
		add(d)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

func safeShellEnv(home, tmpDir string) []string {
	env := []string{
		"PATH=" + buildSafePATH(os.Getenv("PATH")),
		"HOME=" + home,
		"TMPDIR=" + tmpDir,
		"LANG=C.UTF-8",
		"GOCACHE=" + filepath.Join(tmpDir, "go-cache"),
	}
	if modCache := os.Getenv("GOMODCACHE"); modCache != "" && filepath.IsAbs(modCache) {
		env = append(env, "GOMODCACHE="+modCache)
	} else if realHome, err := os.UserHomeDir(); err == nil {
		cand := filepath.Join(realHome, "go", "pkg", "mod")
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			env = append(env, "GOMODCACHE="+cand)
		}
	}
	return env
}

func resolveShellWorkdir(root, rel string) (realRoot, realWorkdir string, err error) {
	if root == "/" || !filepath.IsAbs(root) {
		return "", "", errors.New("invalid shell workspace")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	realRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", err
	}
	st, err := os.Stat(realRoot)
	if err != nil || !st.IsDir() {
		return "", "", errors.New("invalid shell workspace")
	}
	if rel == "" || rel == "." {
		return realRoot, realRoot, nil
	}
	var cand string
	switch {
	case filepath.IsAbs(rel):
		cand = filepath.Clean(rel)
	case filepath.IsLocal(rel):
		cand = filepath.Join(realRoot, rel)
	default:
		return "", "", errors.New("workdir must stay within workspace")
	}
	realWorkdir, err = filepath.EvalSymlinks(cand)
	if err != nil {
		return "", "", err
	}
	relCheck, err := filepath.Rel(realRoot, realWorkdir)
	if err != nil || (relCheck != "." && !filepath.IsLocal(relCheck)) {
		return "", "", errors.New("workdir escapes workspace")
	}
	wst, err := os.Stat(realWorkdir)
	if err != nil || !wst.IsDir() {
		return "", "", errors.New("workdir is not a directory")
	}
	return realRoot, realWorkdir, nil
}

// resolveWorktreeGitDir returns the resolved .git/worktrees/<name> directory when
// realRoot is a git worktree checkout so sandboxed git commands can update metadata.
func resolveWorktreeGitDir(realRoot string) string {
	gitFile := filepath.Join(realRoot, ".git")
	st, err := os.Lstat(gitFile)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
		return ""
	}
	raw, err := os.ReadFile(gitFile)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(raw))
	dir, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return ""
	}
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(realRoot, dir)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	if !strings.Contains(filepath.ToSlash(resolved), "/.git/worktrees/") {
		return ""
	}
	return resolved
}
