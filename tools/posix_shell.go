package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/interp"
	"mvdan.cc/sh/v3/syntax"
)

type shellSessionCtxKey struct{}

// WithShellSession attaches a logical session key so consecutive bash/shell
// calls preserve working-directory changes (clamped to the workspace root)
// without maintaining a fragile long-lived interactive PTY.
func WithShellSession(ctx context.Context, sessionKey string) context.Context {
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return ctx
	}
	return context.WithValue(ctx, shellSessionCtxKey{}, sessionKey)
}

func shellSessionFromContext(ctx context.Context) string {
	v, _ := ctx.Value(shellSessionCtxKey{}).(string)
	return v
}

var (
	shellCwdMu sync.RWMutex
	shellCwds  = map[string]string{}

	posixShellMu     sync.Mutex
	cachedPOSIXShell string
	cachedPOSIXEnv   string
)

// ResetShellSession clears any saved logical working directory for sessionKey.
func ResetShellSession(sessionKey string) {
	prefix := sessionKey + "|"
	shellCwdMu.Lock()
	for k := range shellCwds {
		if k == sessionKey || strings.HasPrefix(k, prefix) {
			delete(shellCwds, k)
		}
	}
	shellCwdMu.Unlock()
}

func savedSessionWorkdir(sessionKey, realRoot string) string {
	if sessionKey == "" {
		return realRoot
	}
	shellCwdMu.RLock()
	saved := shellCwds[sessionKey+"|"+realRoot]
	shellCwdMu.RUnlock()
	if saved == "" {
		return realRoot
	}
	if !isWithinRoot(realRoot, saved) {
		return realRoot
	}
	st, err := os.Stat(saved)
	if err != nil || !st.IsDir() {
		return realRoot
	}
	return saved
}

func updateSessionWorkdir(sessionKey, realRoot, candidate string) (resetNotice string) {
	if sessionKey == "" || strings.TrimSpace(candidate) == "" {
		return ""
	}
	key := sessionKey + "|" + realRoot
	cand := filepath.Clean(strings.TrimSpace(candidate))
	if resolved, err := filepath.EvalSymlinks(cand); err == nil {
		cand = resolved
	}
	if !isWithinRoot(realRoot, cand) {
		shellCwdMu.Lock()
		shellCwds[key] = realRoot
		shellCwdMu.Unlock()
		return fmt.Sprintf("[Shell cwd was reset to %s]", filepath.ToSlash(realRoot))
	}
	if st, err := os.Stat(cand); err == nil && st.IsDir() {
		shellCwdMu.Lock()
		shellCwds[key] = cand
		shellCwdMu.Unlock()
	}
	return ""
}

// isWindowsWSLStubBash detects C:\Windows\System32\bash.exe, Sysnative\bash.exe,
// and WindowsApps\bash.exe which fail when no WSL distribution is installed.
func isWindowsWSLStubBash(p string) bool {
	lower := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"))
	for strings.Contains(lower, "//") {
		lower = strings.ReplaceAll(lower, "//", "/")
	}
	return strings.HasSuffix(lower, "/windows/system32/bash.exe") ||
		strings.HasSuffix(lower, "/windows/sysnative/bash.exe") ||
		strings.Contains(lower, "/microsoft/windowsapps/bash.exe")
}

// ResolvePOSIXShell locates a deterministic POSIX bash/sh binary while ignoring
// user interactive login shells ($SHELL such as fish or nushell) and Windows WSL stubs.
func ResolvePOSIXShell() (string, bool) {
	override := strings.TrimSpace(os.Getenv("BRUS_BASH_PATH"))
	posixShellMu.Lock()
	defer posixShellMu.Unlock()

	if cachedPOSIXShell != "" && cachedPOSIXEnv == override {
		if st, err := os.Stat(cachedPOSIXShell); err == nil && !st.IsDir() {
			return cachedPOSIXShell, true
		}
		cachedPOSIXShell = ""
	}

	if override != "" {
		if st, err := os.Stat(override); err == nil && !st.IsDir() {
			if runtime.GOOS != "windows" || !isWindowsWSLStubBash(override) {
				cachedPOSIXShell = override
				cachedPOSIXEnv = override
				return override, true
			}
		}
	}

	var candidates []string
	if runtime.GOOS == "windows" {
		for _, envKey := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			base := strings.TrimSpace(os.Getenv(envKey))
			if base == "" {
				continue
			}
			if envKey == "LocalAppData" {
				candidates = append(candidates,
					filepath.Join(base, "Programs", "Git", "bin", "bash.exe"),
					filepath.Join(base, "Programs", "Git", "usr", "bin", "bash.exe"),
				)
			} else {
				candidates = append(candidates,
					filepath.Join(base, "Git", "bin", "bash.exe"),
					filepath.Join(base, "Git", "usr", "bin", "bash.exe"),
				)
			}
		}
		candidates = append(candidates, `C:\Program Files\Git\bin\bash.exe`, `C:\msys64\usr\bin\bash.exe`)
		if lp, err := exec.LookPath("bash.exe"); err == nil && !isWindowsWSLStubBash(lp) {
			candidates = append(candidates, lp)
		}
	} else {
		candidates = []string{"/bin/bash", "/usr/bin/bash", "/bin/sh", "/usr/bin/sh"}
		if lp, err := exec.LookPath("bash"); err == nil {
			candidates = append(candidates, lp)
		}
	}

	for _, c := range candidates {
		if c == "" {
			continue
		}
		if runtime.GOOS == "windows" && isWindowsWSLStubBash(c) {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			cachedPOSIXShell = c
			cachedPOSIXEnv = override
			return c, true
		}
	}
	return "", false
}

// wrapCommandWithCwdTrap wraps a POSIX script with an EXIT trap that writes the
// final physical working directory to sentinelPath while preserving the exact
// exit status, stdout/stderr bytes, trailing comments, and heredocs.
func wrapCommandWithCwdTrap(command, sentinelPath string) string {
	if sentinelPath == "" {
		return command
	}
	escaped := strings.ReplaceAll(sentinelPath, `'`, `'\''`)
	var b strings.Builder
	b.WriteString("__brus_cwd_out='")
	b.WriteString(escaped)
	b.WriteString("'\n")
	b.WriteString(`trap '__brus_ec=$?; pwd -P > "$__brus_cwd_out" 2>/dev/null || pwd > "$__brus_cwd_out" 2>/dev/null || true; exit $__brus_ec' EXIT` + "\n")
	b.WriteString(command)
	if !strings.HasSuffix(command, "\n") {
		b.WriteByte('\n')
	}
	return b.String()
}

func isWithinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || filepath.IsLocal(rel)
}

// isProtectedWorkspaceSubpath reports paths inside the workspace that must stay
// read-only inside sandboxes to prevent git-hook or config sandbox escapes.
func isProtectedWorkspaceSubpath(realRoot, target string) bool {
	rel, err := filepath.Rel(realRoot, target)
	if err != nil || (rel != "." && !filepath.IsLocal(rel)) {
		return false
	}
	slash := strings.ToLower(filepath.ToSlash(rel))
	return slash == ".git/config" ||
		slash == ".git/hooks" || strings.HasPrefix(slash, ".git/hooks/") ||
		slash == ".brus" || strings.HasPrefix(slash, ".brus/")
}

func resolveInterpPath(cwd, p string) string {
	if p == "/dev/null" {
		return os.DevNull
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, filepath.FromSlash(p))
	}
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved
	}
	if resolvedDir, err := filepath.EvalSymlinks(filepath.Dir(clean)); err == nil {
		return filepath.Join(resolvedDir, filepath.Base(clean))
	}
	return clean
}

func checkInterpWriteAllowed(realRoot, realTmp, wtGitDir, target string) error {
	if target == os.DevNull || target == "/dev/null" {
		return nil
	}
	if isSensitivePathDir(target) || hasSensitiveMarker(target) {
		return fmt.Errorf("sandbox: write denied to sensitive path %s", filepath.ToSlash(target))
	}
	if isProtectedWorkspaceSubpath(realRoot, target) {
		return fmt.Errorf("sandbox: write denied to protected repository metadata %s", filepath.ToSlash(target))
	}
	if wtGitDir != "" {
		slash := strings.ToLower(filepath.ToSlash(target))
		if strings.Contains(slash, "/hooks/") || strings.HasSuffix(slash, "/hooks") || strings.HasSuffix(slash, "/config") {
			return fmt.Errorf("sandbox: write denied to protected git path %s", filepath.ToSlash(target))
		}
		if isWithinRoot(wtGitDir, target) {
			return nil
		}
	}
	if isWithinRoot(realRoot, target) || (realTmp != "" && isWithinRoot(realTmp, target)) {
		return nil
	}
	if goCache := sandboxGoCacheDir(); goCache != "" && isWithinRoot(goCache, target) {
		return nil
	}
	return fmt.Errorf("sandbox: write outside workspace denied (%s)", filepath.ToSlash(target))
}

func checkInterpReadAllowed(target string) error {
	if target == os.DevNull || target == "/dev/null" {
		return nil
	}
	if isSensitivePathDir(target) {
		return fmt.Errorf("sandbox: read denied for sensitive path %s", filepath.ToSlash(target))
	}
	return nil
}

type shellExecOutcome struct {
	exitCode int
	finalDir string
}

const osWaitDelay = time.Second

type interpExitError struct {
	code int
}

func (e interpExitError) Error() string {
	return fmt.Sprintf("exit status %d", e.code)
}

// runEmbeddedPOSIXShell executes a Bash/POSIX script in-process via mvdan.cc/sh/v3/interp.
// When restricted is true, file opens, directory reads, and spawned subprocesses are
// confined to realRoot/realTmp with .git/hooks and .git/config write-protected.
func runEmbeddedPOSIXShell(ctx context.Context, realRoot, realWorkdir, realTmp, command string, env []string, restricted bool, out io.Writer) (shellExecOutcome, error) {
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	prog, err := parser.Parse(strings.NewReader(command), "")
	if err != nil {
		return shellExecOutcome{exitCode: 2}, err
	}
	wtGitDir := resolveWorktreeGitDir(realRoot)

	openHandler := func(ctx context.Context, path string, flag int, perm os.FileMode) (io.ReadWriteCloser, error) {
		hc := interp.HandlerCtx(ctx)
		target := resolveInterpPath(hc.Dir, path)
		if target == os.DevNull {
			return os.OpenFile(os.DevNull, flag, perm)
		}
		isWrite := flag&(os.O_WRONLY|os.O_RDWR|os.O_APPEND|os.O_CREATE|os.O_TRUNC) != 0
		if restricted {
			if err := checkInterpReadAllowed(target); err != nil {
				return nil, err
			}
			if isWrite {
				if err := checkInterpWriteAllowed(realRoot, realTmp, wtGitDir, target); err != nil {
					return nil, err
				}
			}
		}
		return os.OpenFile(target, flag, perm)
	}

	statHandler := func(ctx context.Context, name string, followSymlinks bool) (fs.FileInfo, error) {
		hc := interp.HandlerCtx(ctx)
		target := resolveInterpPath(hc.Dir, name)
		if restricted {
			if err := checkInterpReadAllowed(target); err != nil {
				return nil, err
			}
		}
		if followSymlinks {
			return os.Stat(target)
		}
		return os.Lstat(target)
	}

	readDirHandler := func(ctx context.Context, path string) ([]fs.DirEntry, error) {
		hc := interp.HandlerCtx(ctx)
		target := resolveInterpPath(hc.Dir, path)
		if restricted {
			if err := checkInterpReadAllowed(target); err != nil {
				return nil, err
			}
		}
		return os.ReadDir(target)
	}

	execHandler := func(ctx context.Context, args []string) error {
		if len(args) == 0 {
			return nil
		}
		hc := interp.HandlerCtx(ctx)
		if restricted {
			litFlags := make([]bool, max(0, len(args)-1))
			for i := range litFlags {
				litFlags[i] = true
			}
			for _, arg := range args[1:] {
				if hasSensitiveMarker(arg) {
					fmt.Fprintf(hc.Stderr, "sandbox: access to sensitive path denied: %s\n", arg)
					return interp.ExitStatus(1)
				}
			}
			if classifyCall(args[0], args[1:], litFlags, 0, shellPolicyContext{root: realRoot, cwd: hc.Dir}) == ShellDangerous {
				fmt.Fprintf(hc.Stderr, "sandbox: command blocked in restricted mode: %s\n", args[0])
				return interp.ExitStatus(126)
			}
		}

		exePath, lookErr := interp.LookPathDir(hc.Dir, hc.Env, args[0])
		if lookErr != nil {
			if handled, herr := runPortableCoreutil(ctx, hc, realRoot, realTmp, wtGitDir, restricted, args); handled {
				return herr
			}
			fmt.Fprintf(hc.Stderr, "%s: command not found\n", args[0])
			return interp.ExitStatus(127)
		}

		cmd := exec.CommandContext(ctx, exePath, args[1:]...)
		cmd.Dir = hc.Dir
		var childEnv []string
		hc.Env.Each(func(name string, vr expand.Variable) bool {
			if vr.Exported && vr.IsSet() {
				childEnv = append(childEnv, name+"="+vr.String())
			}
			return true
		})
		cmd.Env = childEnv
		cmd.Stdin = hc.Stdin
		cmd.Stdout = hc.Stdout
		cmd.Stderr = hc.Stderr
		runErr := runManagedCmd(ctx, cmd)
		if runErr != nil {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) {
				code := exitErr.ExitCode()
				if code < 0 {
					code = 137
				}
				return interp.ExitStatus(uint8(min(code, 255)))
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			fmt.Fprintln(hc.Stderr, runErr.Error())
			return interp.ExitStatus(1)
		}
		return nil
	}

	runner, err := interp.New(
		interp.Dir(realWorkdir),
		interp.Env(expand.ListEnviron(env...)),
		interp.StdIO(nil, out, out),
		interp.OpenHandler(openHandler),
		interp.StatHandler(statHandler),
		interp.ReadDirHandler2(readDirHandler),
		interp.ExecHandler(execHandler),
	)
	if err != nil {
		return shellExecOutcome{exitCode: 1}, err
	}

	runErr := runner.Run(ctx, prog)
	finalDir := runner.Dir
	if runErr == nil {
		return shellExecOutcome{exitCode: 0, finalDir: finalDir}, nil
	}
	if code, ok := interp.IsExitStatus(runErr); ok {
		return shellExecOutcome{exitCode: int(code), finalDir: finalDir}, nil
	}
	if ctx.Err() != nil {
		return shellExecOutcome{exitCode: 124, finalDir: finalDir}, ctx.Err()
	}
	return shellExecOutcome{exitCode: 1, finalDir: finalDir}, runErr
}

// runPortableCoreutil provides pure-Go fallbacks for essential POSIX utilities
// on bare Windows hosts where external Unix coreutils are not installed on PATH.
func runPortableCoreutil(ctx context.Context, hc interp.HandlerContext, realRoot, realTmp, wtGitDir string, restricted bool, args []string) (bool, error) {
	switch args[0] {
	case "sleep":
		if len(args) < 2 {
			return true, nil
		}
		secStr := strings.TrimSuffix(args[1], "s")
		sec, err := strconv.ParseFloat(secStr, 64)
		if err != nil || sec < 0 {
			fmt.Fprintf(hc.Stderr, "sleep: invalid interval %q\n", args[1])
			return true, interp.ExitStatus(1)
		}
		select {
		case <-ctx.Done():
			return true, ctx.Err()
		case <-time.After(time.Duration(sec * float64(time.Second))):
			return true, nil
		}
	case "mkdir":
		parents := false
		var dirs []string
		for _, a := range args[1:] {
			if a == "-p" || a == "--parents" {
				parents = true
				continue
			}
			if strings.HasPrefix(a, "-") {
				continue
			}
			dirs = append(dirs, a)
		}
		for _, d := range dirs {
			target := resolveInterpPath(hc.Dir, d)
			if restricted {
				if err := checkInterpWriteAllowed(realRoot, realTmp, wtGitDir, target); err != nil {
					fmt.Fprintln(hc.Stderr, err.Error())
					return true, interp.ExitStatus(1)
				}
			}
			var err error
			if parents {
				err = os.MkdirAll(target, 0o755)
			} else {
				err = os.Mkdir(target, 0o755)
			}
			if err != nil {
				fmt.Fprintln(hc.Stderr, err.Error())
				return true, interp.ExitStatus(1)
			}
		}
		return true, nil
	case "touch":
		for _, a := range args[1:] {
			if strings.HasPrefix(a, "-") {
				continue
			}
			target := resolveInterpPath(hc.Dir, a)
			if restricted {
				if err := checkInterpWriteAllowed(realRoot, realTmp, wtGitDir, target); err != nil {
					fmt.Fprintln(hc.Stderr, err.Error())
					return true, interp.ExitStatus(1)
				}
			}
			now := time.Now()
			if err := os.Chtimes(target, now, now); err != nil {
				f, cerr := os.OpenFile(target, os.O_CREATE|os.O_WRONLY, 0o644)
				if cerr != nil {
					fmt.Fprintln(hc.Stderr, cerr.Error())
					return true, interp.ExitStatus(1)
				}
				f.Close()
			}
		}
		return true, nil
	case "cat":
		files := args[1:]
		if len(files) == 0 {
			if hc.Stdin != nil {
				_, _ = io.Copy(hc.Stdout, hc.Stdin)
			}
			return true, nil
		}
		for _, p := range files {
			if strings.HasPrefix(p, "-") {
				continue
			}
			target := resolveInterpPath(hc.Dir, p)
			if restricted {
				if err := checkInterpReadAllowed(target); err != nil {
					fmt.Fprintln(hc.Stderr, err.Error())
					return true, interp.ExitStatus(1)
				}
			}
			b, err := os.ReadFile(target)
			if err != nil {
				fmt.Fprintln(hc.Stderr, err.Error())
				return true, interp.ExitStatus(1)
			}
			_, _ = hc.Stdout.Write(b)
		}
		return true, nil
	case "ls":
		var targets []string
		for _, a := range args[1:] {
			if !strings.HasPrefix(a, "-") {
				targets = append(targets, a)
			}
		}
		if len(targets) == 0 {
			targets = []string{"."}
		}
		for _, p := range targets {
			target := resolveInterpPath(hc.Dir, p)
			if restricted {
				if err := checkInterpReadAllowed(target); err != nil {
					fmt.Fprintln(hc.Stderr, err.Error())
					return true, interp.ExitStatus(1)
				}
			}
			st, err := os.Stat(target)
			if err != nil {
				fmt.Fprintln(hc.Stderr, err.Error())
				return true, interp.ExitStatus(1)
			}
			if !st.IsDir() {
				fmt.Fprintln(hc.Stdout, filepath.Base(target))
				continue
			}
			entries, err := os.ReadDir(target)
			if err != nil {
				fmt.Fprintln(hc.Stderr, err.Error())
				return true, interp.ExitStatus(1)
			}
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			sort.Strings(names)
			for _, n := range names {
				fmt.Fprintln(hc.Stdout, n)
			}
		}
		return true, nil
	case "head":
		n, files := parseLineCountArgs(args[1:])
		return runHeadCoreutil(hc, restricted, n, files)
	case "tail":
		n, files := parseLineCountArgs(args[1:])
		return runTailCoreutil(hc, restricted, n, files)
	case "wc":
		mode, files := parseWCArgs(args[1:])
		return runWCCoreutil(hc, restricted, mode, files)
	case "rm":
		recursive := false
		force := false
		var targets []string
		for _, a := range args[1:] {
			if strings.HasPrefix(a, "-") && a != "--" {
				if strings.ContainsAny(a, "rR") {
					recursive = true
				}
				if strings.Contains(a, "f") {
					force = true
				}
				continue
			}
			if a != "--" {
				targets = append(targets, a)
			}
		}
		for _, p := range targets {
			target := resolveInterpPath(hc.Dir, p)
			if target == realRoot {
				fmt.Fprintln(hc.Stderr, "rm: refusing to remove workspace root")
				return true, interp.ExitStatus(1)
			}
			if restricted {
				if err := checkInterpWriteAllowed(realRoot, realTmp, wtGitDir, target); err != nil {
					fmt.Fprintln(hc.Stderr, err.Error())
					return true, interp.ExitStatus(1)
				}
			}
			var err error
			if recursive {
				err = os.RemoveAll(target)
			} else {
				err = os.Remove(target)
			}
			if err != nil && !(force && errors.Is(err, os.ErrNotExist)) {
				fmt.Fprintln(hc.Stderr, err.Error())
				return true, interp.ExitStatus(1)
			}
		}
		return true, nil
	}
	return false, nil
}
