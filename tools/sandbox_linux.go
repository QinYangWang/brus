//go:build linux

package tools

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

func sandboxAvailable() bool {
	_, err := exec.LookPath("bwrap")
	return err == nil
}

func buildSandboxedCmd(ctx context.Context, realRoot, realWorkdir, command string) (*exec.Cmd, func(), error) {
	exe, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, nil, errors.New("bubblewrap required")
	}
	rel, err := filepath.Rel(realRoot, realWorkdir)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, nil, errors.New("workdir escapes workspace")
	}
	workTarget := "/work"
	if rel != "." && rel != "" {
		workTarget = filepath.ToSlash(filepath.Join("/work", rel))
	}
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/home/user"}
	for _, dir := range []string{"/usr", "/bin", "/lib", "/lib64", "/sbin"} {
		if _, e := os.Stat(dir); e == nil {
			args = append(args, "--ro-bind", dir, dir)
		}
	}
	args = append(args, "--bind", realRoot, "/work")
	if wtGitDir := resolveWorktreeGitDir(realRoot); wtGitDir != "" {
		args = append(args, "--bind", wtGitDir, wtGitDir)
	}
	args = append(args, "--chdir", workTarget, "--", "/bin/sh", "-c", command)
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = safeShellEnv("/home/user", "/tmp")
	return cmd, func() {}, nil
}
