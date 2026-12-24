package tools

import (
	"errors"
	"os"
	"path/filepath"
)

// SandboxAvailable reports whether this host provides an OS-native command sandbox
// (macOS Seatbelt via sandbox-exec, or Linux Bubblewrap via bwrap).
func SandboxAvailable() bool {
	return sandboxAvailable()
}

func safeShellEnv(home, tmpDir string) []string {
	env := []string{
		"PATH=/usr/local/go/bin:/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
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
	if !filepath.IsLocal(rel) {
		return "", "", errors.New("workdir must stay within workspace")
	}
	cand := filepath.Join(realRoot, rel)
	realWorkdir, err = filepath.EvalSymlinks(cand)
	if err != nil {
		return "", "", err
	}
	relCheck, err := filepath.Rel(realRoot, realWorkdir)
	if err != nil || !filepath.IsLocal(relCheck) {
		return "", "", errors.New("workdir escapes workspace")
	}
	wst, err := os.Stat(realWorkdir)
	if err != nil || !wst.IsDir() {
		return "", "", errors.New("workdir is not a directory")
	}
	return realRoot, realWorkdir, nil
}
