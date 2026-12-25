//go:build darwin

package tools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func sandboxAvailable() bool {
	_, err := exec.LookPath("sandbox-exec")
	return err == nil
}

func escapeSBPL(p string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return r.Replace(p)
}

func darwinDeniedReadPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	homes := []string{home}
	if realHome, err := filepath.EvalSymlinks(home); err == nil && realHome != home {
		homes = append(homes, realHome)
	}
	names := []string{
		".ssh", ".aws", ".gnupg", ".kube", ".brus",
		".config/gh", ".netrc", ".npmrc", ".pypirc",
	}
	var out []string
	for _, h := range homes {
		for _, n := range names {
			out = append(out, filepath.Join(h, n))
		}
	}
	return out
}

func buildSandboxedCmd(ctx context.Context, realRoot, realWorkdir, command string) (*exec.Cmd, func(), error) {
	exe, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return nil, nil, err
	}
	tmpDir, err := os.MkdirTemp("", "brus-sb-*")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	realTmp := tmpDir
	if resolved, err := filepath.EvalSymlinks(tmpDir); err == nil {
		realTmp = resolved
	}
	var profile strings.Builder
	profile.WriteString("(version 1)\n")
	profile.WriteString("(deny default)\n")
	profile.WriteString("(allow process-exec)\n")
	profile.WriteString("(allow process-fork)\n")
	profile.WriteString("(allow signal (target same-sandbox))\n")
	profile.WriteString("(allow sysctl-read)\n")
	profile.WriteString("(allow mach-lookup)\n")
	profile.WriteString("(allow ipc-posix-shm-read-data)\n")
	profile.WriteString("(allow file-read-metadata)\n")
	profile.WriteString("(allow file-read*)\n")
	for _, p := range darwinDeniedReadPaths() {
		profile.WriteString(`(deny file-read* (subpath "` + escapeSBPL(p) + `"))` + "\n")
	}
	profile.WriteString(`(allow file-write* (subpath "` + escapeSBPL(realRoot) + `") (subpath "` + escapeSBPL(realTmp) + `") (literal "/dev/null") (literal "/dev/zero"))` + "\n")
	if wtGitDir := resolveWorktreeGitDir(realRoot); wtGitDir != "" {
		profile.WriteString(`(allow file-write* (subpath "` + escapeSBPL(wtGitDir) + `"))` + "\n")
	}
	profile.WriteString("(deny network*)\n")

	cmd := exec.CommandContext(ctx, exe, "-p", profile.String(), "/bin/sh", "-c", command)
	cmd.Dir = realWorkdir
	cmd.Env = safeShellEnv(realTmp, realTmp)
	return cmd, cleanup, nil
}
