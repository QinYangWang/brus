package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

var sensitivePathSegments = []string{"/.ssh", "/.aws", "/.gnupg", "/.kube", "/.brus", "/.config/gh"}

func isSensitivePathDir(dir string) bool {
	slash := strings.ToLower(filepath.ToSlash(dir))
	for _, seg := range sensitivePathSegments {
		if strings.HasSuffix(slash, seg) || strings.Contains(slash, seg+"/") {
			return true
		}
	}
	return false
}

func buildSafePATH(hostPATH string) string {
	var base []string
	if runtime.GOOS == "windows" {
		if sysRoot := strings.TrimSpace(os.Getenv("SystemRoot")); sysRoot != "" {
			base = append(base, filepath.Join(sysRoot, "System32"), sysRoot)
		}
	} else {
		base = []string{"/usr/local/go/bin", "/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	}
	seen := make(map[string]bool, len(base)+8)
	out := make([]string, 0, len(base)+8)
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || !filepath.IsAbs(dir) || isSensitivePathDir(dir) {
			return
		}
		key := dir
		if runtime.GOOS == "windows" {
			key = strings.ToLower(filepath.Clean(dir))
		}
		if seen[key] {
			return
		}
		seen[key] = true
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

var (
	goCacheOnce sync.Once
	goCachePath string
)

// sandboxGoCacheDir returns a dedicated Brus-owned persistent Go build cache directory
// under os.TempDir() so consecutive sandboxed `go test` / `go build` invocations reuse
// compiled packages (<1s warm) instead of cold-compiling from an ephemeral temp dir.
func sandboxGoCacheDir() string {
	goCacheOnce.Do(func() {
		name := "brus-gocache"
		if uid := os.Getuid(); uid >= 0 {
			name = fmt.Sprintf("brus-gocache-%d", uid)
		}
		cand := filepath.Join(os.TempDir(), name)
		if isSensitivePathDir(cand) {
			return
		}
		if err := os.MkdirAll(cand, 0o700); err != nil {
			return
		}
		if resolved, err := filepath.EvalSymlinks(cand); err == nil {
			cand = resolved
		}
		goCachePath = cand
	})
	return goCachePath
}

func safeShellEnv(home, tmpDir string) []string {
	goCache := sandboxGoCacheDir()
	if goCache == "" {
		goCache = filepath.Join(tmpDir, "go-cache")
	}
	env := []string{
		"PATH=" + buildSafePATH(os.Getenv("PATH")),
		"HOME=" + home,
		"TMPDIR=" + tmpDir,
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_PAGER=cat",
		"PAGER=cat",
		"GCM_INTERACTIVE=never",
		"CI=1",
		"MSYS_NO_PATHCONV=1",
		"MSYS2_ARG_CONV_EXCL=*",
		"GOCACHE=" + goCache,
	}
	if runtime.GOOS == "windows" {
		env = append(env,
			"TEMP="+tmpDir,
			"TMP="+tmpDir,
			"USERPROFILE="+home,
		)
		for _, k := range []string{"SystemRoot", "WINDIR", "PATHEXT", "COMSPEC", "SYSTEMDRIVE", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)"} {
			if v := strings.TrimSpace(os.Getenv(k)); v != "" {
				env = append(env, k+"="+v)
			}
		}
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

func isFilesystemRoot(p string) bool {
	clean := filepath.Clean(p)
	if clean == "/" || clean == string(filepath.Separator) {
		return true
	}
	if vol := filepath.VolumeName(clean); vol != "" && clean == vol+string(filepath.Separator) {
		return true
	}
	return false
}

func resolveShellWorkdir(root, rel string) (realRoot, realWorkdir string, err error) {
	if isFilesystemRoot(root) || !filepath.IsAbs(root) {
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
	if isFilesystemRoot(realRoot) {
		return "", "", errors.New("invalid shell workspace")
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
