package tools

import (
	"os"
	"path/filepath"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ShellClass rates the static risk level of a shell command string.
type ShellClass int

const (
	// ShellReadOnly covers side-effect-free inspection commands safe to auto-run inside a sandbox.
	ShellReadOnly ShellClass = iota
	// ShellWorkspaceWrite covers build/test/dev commands scoped to the workspace inside a sandbox.
	ShellWorkspaceWrite
	// ShellDangerous covers destructive, network, privilege-escalation, out-of-workspace,
	// unparseable, or unsandboxed commands that always require explicit approval.
	ShellDangerous
)

var dangerousShellCommands = map[string]bool{
	"sudo": true, "su": true, "doas": true,
	"eval": true, "exec": true, "source": true, ".": true,
	"ssh": true, "scp": true, "sftp": true, "rsync": true,
	"curl": true, "wget": true, "nc": true, "ncat": true, "netcat": true, "telnet": true, "ftp": true,
	"chmod": true, "chown": true, "chgrp": true,
	"kill": true, "pkill": true, "killall": true,
	"launchctl": true, "systemctl": true, "service": true,
	"dd": true, "mkfs": true, "fdisk": true, "diskutil": true, "mount": true, "umount": true,
	"shutdown": true, "reboot": true, "halt": true,
	"osascript": true, "open": true, "pbcopy": true, "pbpaste": true,
	"env": true, "printenv": true,
}

var readOnlyShellCommands = map[string]bool{
	"ls": true, "pwd": true, "cat": true, "head": true, "tail": true, "wc": true,
	"sort": true, "uniq": true, "cut": true, "tr": true, "grep": true, "egrep": true, "fgrep": true, "rg": true,
	"stat": true, "file": true, "du": true, "df": true, "which": true, "type": true,
	"uname": true, "date": true, "sleep": true, "printf": true, "echo": true, "true": true, "false": true,
	"test": true, "[": true, "basename": true, "dirname": true, "realpath": true, "readlink": true,
	"diff": true, "cmp": true, "tree": true, "jq": true,
}

var shellPathCheckCommands = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "wc": true,
	"sort": true, "uniq": true, "cut": true, "grep": true, "egrep": true, "fgrep": true, "rg": true,
	"stat": true, "file": true, "du": true, "tree": true, "diff": true, "cmp": true,
	"realpath": true, "readlink": true, "less": true, "more": true,
}

var workspaceWriteCommands = map[string]bool{
	"gofmt": true, "make": true,
	"npm": true, "npx": true, "pnpm": true, "yarn": true, "bun": true, "node": true, "deno": true,
	"python": true, "python3": true, "pytest": true, "uv": true, "ruff": true, "mypy": true,
	"cargo": true, "rustc": true,
	"mkdir": true, "touch": true, "cp": true, "mv": true, "rm": true,
	"sed": true, "tee": true, "ln": true, "tar": true, "zip": true, "unzip": true,
	"less": true, "more": true,
}

var sensitivePathMarkers = []string{
	".ssh", ".aws", ".gnupg", ".kube", ".brus", ".secrets",
	".netrc", ".npmrc", ".pypirc", "/etc/shadow", "/etc/passwd",
}

type shellPolicyContext struct {
	root string
	cwd  string
}

// ClassifyShellCommand parses command using Bash AST rules and returns its risk class.
// Any bypass request, parse failure, dynamic command name, or unsafe construct fails closed
// to ShellDangerous.
func ClassifyShellCommand(command string, bypassSandbox bool) ShellClass {
	return ClassifyShellCommandInDir(command, bypassSandbox, "", "")
}

// ClassifyShellCommandInDir classifies command using workspace root and working directory for path checks.
func ClassifyShellCommandInDir(command string, bypassSandbox bool, root, workdir string) ShellClass {
	if bypassSandbox || strings.TrimSpace(command) == "" {
		return ShellDangerous
	}
	absRoot := root
	if absRoot == "" {
		if workdir != "" && filepath.IsAbs(workdir) {
			absRoot = filepath.Clean(workdir)
		} else {
			wd, err := os.Getwd()
			if err != nil {
				return ShellDangerous
			}
			absRoot = wd
		}
	}
	if abs, err := filepath.Abs(absRoot); err == nil {
		absRoot = abs
	}
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = resolved
	}
	cwd := absRoot
	if workdir != "" {
		if filepath.IsAbs(workdir) {
			cwd = filepath.Clean(workdir)
		} else {
			cwd = filepath.Clean(filepath.Join(absRoot, workdir))
		}
		if root == "" {
			if fi, err := os.Lstat(cwd); err != nil || fi.Mode()&os.ModeSymlink != 0 {
				if !filepath.IsAbs(workdir) || err == nil {
					return ShellDangerous
				}
			}
			if wfi, err := os.Lstat(workdir); err == nil && wfi.Mode()&os.ModeSymlink != 0 {
				return ShellDangerous
			}
		}
		if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
			cwd = resolved
		}
		if !isWithinRoot(absRoot, cwd) {
			return ShellDangerous
		}
	}
	return classifyScript(command, 0, shellPolicyContext{root: absRoot, cwd: cwd})
}

func classifyScript(script string, depth int, ctx shellPolicyContext) ShellClass {
	if depth > 4 || strings.TrimSpace(script) == "" {
		return ShellDangerous
	}
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	file, err := parser.Parse(strings.NewReader(script), "")
	if err != nil {
		return ShellDangerous
	}
	worst := ShellReadOnly
	seenCmd := false
	escalate := func(c ShellClass) {
		if c > worst {
			worst = c
		}
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		if worst == ShellDangerous || node == nil {
			return false
		}
		switch n := node.(type) {
		case *syntax.Redirect:
			escalate(classifyRedirect(n, ctx))
		case *syntax.CallExpr:
			for _, asg := range n.Assigns {
				if asg.Name != nil && isCommandEnvVar(asg.Name.Value) {
					escalate(ShellDangerous)
					return false
				}
			}
			if len(n.Args) == 0 {
				return true
			}
			seenCmd = true
			name, ok := literalWord(n.Args[0])
			if !ok || name == "" {
				escalate(ShellDangerous)
				return false
			}
			args := make([]string, len(n.Args)-1)
			argsLit := make([]bool, len(n.Args)-1)
			for i, w := range n.Args[1:] {
				lit, isLit := literalWord(w)
				args[i] = lit
				argsLit[i] = isLit
				if isLit && hasSensitiveMarker(lit) {
					escalate(ShellDangerous)
					return false
				}
			}
			escalate(classifyCall(name, args, argsLit, depth, ctx))
		}
		return worst != ShellDangerous
	})
	if !seenCmd && worst == ShellReadOnly {
		return ShellDangerous
	}
	return worst
}

func classifyRedirect(r *syntax.Redirect, ctx shellPolicyContext) ShellClass {
	switch r.Op {
	case syntax.DplOut, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
		return ShellReadOnly
	case syntax.RdrIn, syntax.RdrInOut:
		if r.Word == nil {
			return ShellDangerous
		}
		target, ok := literalWord(r.Word)
		if !ok || hasSensitiveMarker(target) {
			return ShellDangerous
		}
		if r.Op == syntax.RdrInOut {
			return classifyWriteTarget(target, ctx)
		}
		if target == "/dev/null" {
			return ShellReadOnly
		}
		if !isShellPathWithinWorkspace(target, ctx) {
			return ShellDangerous
		}
		return ShellReadOnly
	case syntax.RdrOut, syntax.AppOut, syntax.RdrAll, syntax.AppAll, syntax.RdrClob:
		if r.Word == nil {
			return ShellDangerous
		}
		target, ok := literalWord(r.Word)
		if !ok {
			return ShellDangerous
		}
		return classifyWriteTarget(target, ctx)
	default:
		return ShellDangerous
	}
}

func classifyWriteTarget(target string, ctx shellPolicyContext) ShellClass {
	if target == "/dev/null" || target == "/dev/stdout" || target == "/dev/stderr" {
		return ShellReadOnly
	}
	if !isShellPathWithinWorkspace(target, ctx) {
		return ShellDangerous
	}
	return ShellWorkspaceWrite
}

func classifyCall(name string, args []string, argsLit []bool, depth int, ctx shellPolicyContext) ShellClass {
	base := filepath.Base(name)
	switch base {
	case "env":
		i := 0
		for i < len(args) {
			if !argsLit[i] {
				return ShellDangerous
			}
			a := args[i]
			if a == "--" {
				i++
				break
			}
			if strings.HasPrefix(a, "-") {
				if a == "-S" || a == "--split-string" || strings.HasPrefix(a, "--split-string=") {
					return ShellDangerous
				}
				if a == "-C" || a == "--chdir" {
					if i+1 >= len(args) || !argsLit[i+1] || !isShellPathWithinWorkspace(args[i+1], ctx) {
						return ShellDangerous
					}
					i += 2
					continue
				}
				if strings.HasPrefix(a, "--chdir=") {
					if !isShellPathWithinWorkspace(strings.TrimPrefix(a, "--chdir="), ctx) {
						return ShellDangerous
					}
					i++
					continue
				}
				if a == "-u" || a == "--unset" {
					i += 2
					continue
				}
				i++
				continue
			}
			if strings.Contains(a, "=") {
				key := a[:strings.IndexByte(a, '=')]
				if isCommandEnvVar(key) {
					return ShellDangerous
				}
				i++
				continue
			}
			break
		}
		if i >= len(args) {
			return ShellDangerous
		}
		return classifyCall(args[i], args[i+1:], argsLit[i+1:], depth+1, ctx)
	case "timeout":
		i := 0
		for i < len(args) && argsLit[i] && strings.HasPrefix(args[i], "-") {
			if args[i] == "--signal" || args[i] == "-s" || args[i] == "--kill-after" || args[i] == "-k" {
				i += 2
				continue
			}
			i++
		}
		if i < len(args) {
			i++
		}
		if i >= len(args) || !argsLit[i] {
			return ShellDangerous
		}
		return classifyCall(args[i], args[i+1:], argsLit[i+1:], depth+1, ctx)
	case "nice", "nohup", "command", "builtin":
		i := 0
		for i < len(args) && argsLit[i] && strings.HasPrefix(args[i], "-") {
			if args[i] == "-n" {
				i += 2
				continue
			}
			i++
		}
		if i >= len(args) || !argsLit[i] {
			return ShellDangerous
		}
		return classifyCall(args[i], args[i+1:], argsLit[i+1:], depth+1, ctx)
	case "xargs":
		i := 0
		for i < len(args) && argsLit[i] && strings.HasPrefix(args[i], "-") {
			if args[i] == "-I" || args[i] == "-n" || args[i] == "-P" || args[i] == "-d" || args[i] == "-L" {
				i += 2
				continue
			}
			i++
		}
		if i >= len(args) || !argsLit[i] {
			return ShellDangerous
		}
		return classifyCall(args[i], args[i+1:], argsLit[i+1:], depth+1, ctx)
	case "sh", "bash", "zsh":
		for i := 0; i < len(args); i++ {
			if !argsLit[i] {
				return ShellDangerous
			}
			if args[i] == "-c" && i+1 < len(args) && argsLit[i+1] {
				return classifyScript(args[i+1], depth+1, ctx)
			}
		}
		return ShellDangerous
	}

	if dangerousShellCommands[base] {
		return ShellDangerous
	}

	switch base {
	case "sed":
		return classifySed(args, argsLit, ctx)
	case "awk":
		for i, a := range args {
			if !argsLit[i] {
				return ShellDangerous
			}
			if strings.Contains(a, "system") || strings.Contains(a, "|") || strings.Contains(a, "getline") || strings.Contains(a, ">") || strings.Contains(a, "<") {
				return ShellDangerous
			}
		}
		return ShellWorkspaceWrite
	case "find":
		for i, a := range args {
			if !argsLit[i] {
				return ShellDangerous
			}
			switch a {
			case "-exec", "-execdir", "-ok", "-okdir", "-delete", "-fprint", "-fprint0", "-fprintf", "-fls":
				return ShellDangerous
			}
		}
		if !shellPathArgsContained(args, argsLit, ctx) {
			return ShellDangerous
		}
		return ShellReadOnly
	case "git":
		return classifyGit(args, argsLit, ctx)
	case "go":
		return classifyGo(args, argsLit)
	case "sort":
		return classifySort(args, argsLit, ctx)
	case "rg":
		afterDash := false
		for i := 0; i < len(args); i++ {
			if !argsLit[i] {
				return ShellWorkspaceWrite
			}
			a := args[i]
			if afterDash {
				continue
			}
			if a == "--" {
				afterDash = true
				continue
			}
			if a == "-e" || a == "--regexp" {
				if i+1 >= len(args) || !argsLit[i+1] || strings.HasPrefix(args[i+1], "-") {
					return ShellDangerous
				}
				i++
				continue
			}
			if a == "-f" || a == "--file" || a == "-g" || a == "--glob" || a == "--iglob" || a == "-t" || a == "--type" || a == "-T" || a == "--type-not" {
				i++
				continue
			}
			if a == "--pre" || strings.HasPrefix(a, "--pre=") || a == "--pre-glob" || strings.HasPrefix(a, "--pre-glob=") {
				return ShellDangerous
			}
			if a == "--hostname-bin" || strings.HasPrefix(a, "--hostname-bin=") {
				return ShellDangerous
			}
		}
	}

	if base == "rm" || base == "mv" || base == "cp" || base == "touch" || base == "mkdir" || base == "ln" {
		for i, a := range args {
			if !argsLit[i] {
				return ShellDangerous
			}
			if a == "--" || strings.HasPrefix(a, "-") {
				continue
			}
			if !isSafeWorkspacePathArg(a) {
				return ShellDangerous
			}
		}
		return ShellWorkspaceWrite
	}

	if readOnlyShellCommands[base] {
		if shellPathCheckCommands[base] {
			if !shellPathArgsContained(args, argsLit, ctx) {
				return ShellDangerous
			}
		} else {
			for i := range args {
				if !argsLit[i] {
					return ShellWorkspaceWrite
				}
			}
		}
		return ShellReadOnly
	}
	if workspaceWriteCommands[base] {
		return ShellWorkspaceWrite
	}
	return ShellDangerous
}

func shellPathArgsContained(args []string, argsLit []bool, ctx shellPolicyContext) bool {
	afterDash := false
	for i := 0; i < len(args); i++ {
		if !argsLit[i] {
			return false
		}
		a := args[i]
		if afterDash {
			if !isShellPathWithinWorkspace(a, ctx) {
				return false
			}
			continue
		}
		if a == "--" {
			afterDash = true
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			continue
		}
		if !isShellPathWithinWorkspace(a, ctx) {
			return false
		}
	}
	return true
}

func isShellPathWithinWorkspace(p string, ctx shellPolicyContext) bool {
	if p == "" || strings.HasPrefix(p, "~") || hasSensitiveMarker(p) {
		return false
	}
	clean := filepath.Clean(filepath.FromSlash(p))
	var resolved string
	if filepath.IsAbs(clean) {
		resolved = clean
	} else {
		resolved = filepath.Clean(filepath.Join(ctx.cwd, clean))
	}
	if realResolved, err := filepath.EvalSymlinks(resolved); err == nil {
		rootReal := ctx.root
		if rr, err := filepath.EvalSymlinks(ctx.root); err == nil {
			rootReal = rr
		}
		return isWithinRoot(rootReal, realResolved)
	}
	if realDir, err := filepath.EvalSymlinks(filepath.Dir(resolved)); err == nil {
		rootReal := ctx.root
		if rr, err := filepath.EvalSymlinks(ctx.root); err == nil {
			rootReal = rr
		}
		return isWithinRoot(rootReal, filepath.Join(realDir, filepath.Base(resolved)))
	}
	return isWithinRoot(ctx.root, resolved)
}

func classifySed(args []string, argsLit []bool, ctx shellPolicyContext) ShellClass {
	var scripts []string
	inPlace := false
	sawScriptArg := false
	afterDash := false
	var files []string
	for i := 0; i < len(args); i++ {
		if !argsLit[i] {
			return ShellWorkspaceWrite
		}
		a := args[i]
		if afterDash {
			if !sawScriptArg && len(scripts) == 0 {
				scripts = append(scripts, a)
				sawScriptArg = true
			} else {
				files = append(files, a)
			}
			continue
		}
		if a == "--" {
			afterDash = true
			continue
		}
		if strings.HasPrefix(a, "--") {
			switch {
			case a == "--in-place" || strings.HasPrefix(a, "--in-place="):
				inPlace = true
			case a == "--expression":
				if i+1 >= len(args) || !argsLit[i+1] {
					return ShellWorkspaceWrite
				}
				scripts = append(scripts, args[i+1])
				i++
			case strings.HasPrefix(a, "--expression="):
				scripts = append(scripts, strings.TrimPrefix(a, "--expression="))
			case a == "--file" || strings.HasPrefix(a, "--file="):
				return ShellWorkspaceWrite
			case a == "--quiet" || a == "--silent" || a == "--regexp-extended" || a == "--posix" || a == "--null-data" || a == "--separate" || a == "--unbuffered" || a == "--debug":
			default:
				return ShellWorkspaceWrite
			}
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			for j := 1; j < len(a); j++ {
				ch := a[j]
				switch ch {
				case 'i':
					inPlace = true
				case 'e':
					rest := a[j+1:]
					if rest != "" {
						scripts = append(scripts, rest)
					} else {
						if i+1 >= len(args) || !argsLit[i+1] {
							return ShellWorkspaceWrite
						}
						scripts = append(scripts, args[i+1])
						i++
					}
					j = len(a)
				case 'f', 'l':
					return ShellWorkspaceWrite
				case 'n', 'r', 'E', 'z', 's', 'u':
				default:
					return ShellWorkspaceWrite
				}
			}
			continue
		}
		if !sawScriptArg && len(scripts) == 0 {
			scripts = append(scripts, a)
			sawScriptArg = true
		} else {
			files = append(files, a)
		}
	}
	for _, f := range files {
		if !isShellPathWithinWorkspace(f, ctx) {
			return ShellDangerous
		}
	}
	if inPlace {
		return ShellWorkspaceWrite
	}
	for _, s := range scripts {
		if !isSafeSedScript(s) {
			return ShellDangerous
		}
	}
	return ShellReadOnly
}

func isSafeSedScript(s string) bool {
	i := 0
	skipSep := func() {
		for i < len(s) {
			c := s[i]
			if c == ' ' || c == '\t' || c == ';' || c == '\n' || c == '\r' {
				i++
			} else {
				break
			}
		}
	}
	scanAddr := func() bool {
		skipSep()
		if i >= len(s) {
			return true
		}
		switch {
		case s[i] >= '0' && s[i] <= '9':
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
			return true
		case s[i] == '$':
			i++
			return true
		case s[i] == '/' || s[i] == '\\':
			delim := s[i]
			i++
			for i < len(s) {
				if s[i] == '\\' {
					i += 2
					continue
				}
				if s[i] == delim {
					i++
					return true
				}
				i++
			}
			return false
		}
		return true
	}
	sawCmd := false
	for {
		skipSep()
		if i >= len(s) {
			return sawCmd
		}
		if !scanAddr() {
			return false
		}
		skipSep()
		if i < len(s) && s[i] == ',' {
			i++
			if !scanAddr() {
				return false
			}
		}
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			return false
		}
		cmd := s[i]
		switch cmd {
		case 'p', '=', 'l':
			i++
			sawCmd = true
		case 's':
			i++
			if i >= len(s) {
				return false
			}
			delim := s[i]
			if delim == '\\' || delim == '\n' {
				return false
			}
			i++
			for part := 0; part < 2; part++ {
				closed := false
				for i < len(s) {
					if s[i] == '\\' {
						i += 2
						continue
					}
					if s[i] == delim {
						i++
						closed = true
						break
					}
					if s[i] == '\n' {
						return false
					}
					i++
				}
				if !closed {
					return false
				}
			}
			for i < len(s) {
				fc := s[i]
				if fc == ';' || fc == '\n' || fc == ' ' || fc == '\t' {
					break
				}
				if !strings.ContainsRune("0123456789gpiImM", rune(fc)) {
					return false
				}
				i++
			}
			sawCmd = true
		default:
			return false
		}
	}
}

func classifySort(args []string, argsLit []bool, ctx shellPolicyContext) ShellClass {
	for i := 0; i < len(args); i++ {
		if !argsLit[i] {
			return ShellWorkspaceWrite
		}
		a := args[i]
		if a == "--compress-program" || strings.HasPrefix(a, "--compress-program=") {
			return ShellDangerous
		}
		if a == "-o" || a == "--output" {
			if i+1 >= len(args) || !argsLit[i+1] || !isShellPathWithinWorkspace(args[i+1], ctx) {
				return ShellDangerous
			}
			return ShellWorkspaceWrite
		}
		if strings.HasPrefix(a, "--output=") {
			if !isShellPathWithinWorkspace(strings.TrimPrefix(a, "--output="), ctx) {
				return ShellDangerous
			}
			return ShellWorkspaceWrite
		}
		if strings.HasPrefix(a, "-o") && len(a) > 2 {
			if !isShellPathWithinWorkspace(a[2:], ctx) {
				return ShellDangerous
			}
			return ShellWorkspaceWrite
		}
	}
	if !shellPathArgsContained(args, argsLit, ctx) {
		return ShellDangerous
	}
	return ShellReadOnly
}

func classifyGit(args []string, argsLit []bool, ctx shellPolicyContext) ShellClass {
	for i := range args {
		if !argsLit[i] {
			return ShellDangerous
		}
	}
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		a := args[i]
		switch {
		case a == "-C":
			if i+1 >= len(args) || !isShellPathWithinWorkspace(args[i+1], ctx) {
				return ShellDangerous
			}
			i += 2
			continue
		case strings.HasPrefix(a, "-C") && len(a) > 2:
			if !isShellPathWithinWorkspace(a[2:], ctx) {
				return ShellDangerous
			}
			i++
			continue
		case a == "-c" || strings.HasPrefix(a, "-c") || a == "--config-env" || strings.HasPrefix(a, "--config-env="):
			return ShellDangerous
		case a == "--exec-path" || strings.HasPrefix(a, "--exec-path="):
			return ShellDangerous
		case a == "-p" || a == "--paginate":
			return ShellDangerous
		case a == "--no-pager" || a == "-P" || a == "--literal-pathspecs" || a == "--no-optional-locks" || a == "--no-replace-objects":
			i++
			continue
		case a == "--git-dir" || a == "--work-tree":
			if i+1 >= len(args) || !isShellPathWithinWorkspace(args[i+1], ctx) {
				return ShellDangerous
			}
			i += 2
			continue
		case strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree="):
			val := a[strings.IndexByte(a, '=')+1:]
			if !isShellPathWithinWorkspace(val, ctx) {
				return ShellDangerous
			}
			i++
			continue
		default:
			return ShellDangerous
		}
	}
	if i >= len(args) {
		return ShellDangerous
	}
	sub := args[i]
	rest := args[i+1:]
	for _, a := range rest {
		if a == "--ext-diff" || a == "--textconv" || a == "--filters" || a == "--exec" || strings.HasPrefix(a, "--exec=") {
			return ShellDangerous
		}
		if a == "--output" || strings.HasPrefix(a, "--output=") || a == "--paginate" || a == "--page" || a == "--show-signature" {
			return ShellDangerous
		}
		if a == "-O" || (strings.HasPrefix(a, "-O") && !strings.HasPrefix(a, "--")) || a == "--order-file" || strings.HasPrefix(a, "--order-file=") {
			return ShellDangerous
		}
	}
	switch sub {
	case "status", "log", "diff", "show", "rev-parse", "ls-files", "blame", "cat-file":
		return ShellReadOnly
	case "branch":
		return classifyGitBranch(rest)
	case "tag":
		return classifyGitTag(rest)
	case "remote":
		if len(rest) == 0 || (len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose")) || rest[0] == "get-url" {
			return ShellWorkspaceWrite
		}
		return ShellDangerous
	case "stash":
		if len(rest) > 0 && (rest[0] == "list" || rest[0] == "show") {
			return ShellReadOnly
		}
		return ShellWorkspaceWrite
	case "worktree":
		if len(rest) > 0 && rest[0] == "list" {
			for _, a := range rest[1:] {
				switch a {
				case "--porcelain", "-v", "--verbose", "-z":
				default:
					return ShellDangerous
				}
			}
			return ShellReadOnly
		}
		if len(rest) == 0 {
			return ShellWorkspaceWrite
		}
		return ShellDangerous
	case "add", "commit", "switch", "restore", "mv", "rm":
		return ShellWorkspaceWrite
	case "checkout":
		for j := 0; j < len(rest)-1; j++ {
			if rest[j] == "--" && rest[j+1] == "." {
				return ShellDangerous
			}
		}
		return ShellWorkspaceWrite
	case "push", "reset", "clean", "config", "rebase", "filter-branch":
		return ShellDangerous
	default:
		return ShellDangerous
	}
}

func classifyGitBranch(rest []string) ShellClass {
	listMode := false
	afterDash := false
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if afterDash {
			if !listMode {
				return ShellWorkspaceWrite
			}
			continue
		}
		if a == "--" {
			afterDash = true
			continue
		}
		if strings.HasPrefix(a, "--") {
			switch {
			case a == "--all" || a == "--remotes" || a == "--list" || a == "--verbose" || a == "--show-current" || a == "--no-abbrev" || a == "--column" || a == "--no-column" || a == "--no-color" || a == "--ignore-case":
				if a == "--list" {
					listMode = true
				}
			case a == "--format":
				if i+1 >= len(rest) {
					return ShellWorkspaceWrite
				}
				i++
			case strings.HasPrefix(a, "--sort=") || strings.HasPrefix(a, "--format=") || strings.HasPrefix(a, "--abbrev=") || strings.HasPrefix(a, "--color=") || strings.HasPrefix(a, "--contains=") || strings.HasPrefix(a, "--no-contains=") || strings.HasPrefix(a, "--merged=") || strings.HasPrefix(a, "--no-merged="):
			default:
				return ShellWorkspaceWrite
			}
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			for _, ch := range a[1:] {
				switch ch {
				case 'a', 'r', 'v', 'i':
				case 'l':
					listMode = true
				default:
					return ShellWorkspaceWrite
				}
			}
			continue
		}
		if !listMode {
			return ShellWorkspaceWrite
		}
	}
	return ShellReadOnly
}

func classifyGitTag(rest []string) ShellClass {
	if len(rest) == 0 {
		return ShellReadOnly
	}
	listMode := false
	afterDash := false
	for _, a := range rest {
		if afterDash {
			if !listMode {
				return ShellWorkspaceWrite
			}
			continue
		}
		if a == "--" {
			afterDash = true
			continue
		}
		if a == "-l" || a == "--list" {
			listMode = true
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			if listMode && (strings.HasPrefix(a, "--sort=") || strings.HasPrefix(a, "--format=")) {
				continue
			}
			return ShellWorkspaceWrite
		}
		if !listMode {
			return ShellWorkspaceWrite
		}
	}
	return ShellReadOnly
}

func classifyGo(args []string, argsLit []bool) ShellClass {
	if len(args) == 0 || !argsLit[0] {
		return ShellDangerous
	}
	switch args[0] {
	case "version", "env", "list", "doc":
		return ShellReadOnly
	case "test", "vet", "build", "fmt", "mod", "generate", "run", "tool":
		return ShellWorkspaceWrite
	default:
		return ShellDangerous
	}
}

func literalWord(w *syntax.Word) (string, bool) {
	if w == nil || len(w.Parts) == 0 {
		return "", false
	}
	var b strings.Builder
	for _, p := range w.Parts {
		switch part := p.(type) {
		case *syntax.Lit:
			b.WriteString(part.Value)
		case *syntax.SglQuoted:
			b.WriteString(part.Value)
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				lit, ok := inner.(*syntax.Lit)
				if !ok {
					return "", false
				}
				b.WriteString(lit.Value)
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

func hasSensitiveMarker(s string) bool {
	lower := strings.ToLower(s)
	for _, m := range sensitivePathMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func escapesRelative(p string) bool {
	clean := filepath.Clean(filepath.FromSlash(p))
	return clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator))
}

func isSafeWorkspacePathArg(p string) bool {
	if p == "" || strings.HasPrefix(p, "~") || hasSensitiveMarker(p) {
		return false
	}
	if filepath.IsAbs(p) {
		return false
	}
	return !escapesRelative(p)
}

func isCommandEnvVar(key string) bool {
	for _, prefix := range []string{"GIT_", "LD_", "DYLD_", "LESS", "XDG_"} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	switch key {
	case "PAGER", "MANPAGER", "SYSTEMD_PAGER", "EDITOR", "VISUAL", "BROWSER",
		"BASH_ENV", "ENV", "ZDOTDIR", "PATH", "CDPATH", "SHELL", "HOME", "IFS",
		"PROMPT_COMMAND", "RIPGREP_CONFIG_PATH", "PYTHONPATH", "PYTHONHOME", "PYTHONSTARTUP",
		"PERL5OPT", "PERL5LIB", "RUBYOPT", "RUBYLIB", "NODE_OPTIONS", "GREP_OPTIONS":
		return true
	}
	return false
}
