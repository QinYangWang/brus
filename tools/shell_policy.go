package tools

import (
	"path/filepath"
	"slices"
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
	"uname": true, "date": true, "printf": true, "echo": true, "true": true, "false": true,
	"test": true, "[": true, "basename": true, "dirname": true, "realpath": true, "readlink": true,
	"diff": true, "cmp": true, "tree": true, "jq": true,
}

var workspaceWriteCommands = map[string]bool{
	"gofmt": true, "make": true,
	"npm": true, "npx": true, "pnpm": true, "yarn": true, "bun": true, "node": true, "deno": true,
	"python": true, "python3": true, "pytest": true, "uv": true, "ruff": true, "mypy": true,
	"cargo": true, "rustc": true,
	"mkdir": true, "touch": true, "cp": true, "mv": true, "rm": true,
	"sed": true, "tee": true, "ln": true, "tar": true, "zip": true, "unzip": true,
}

var sensitivePathMarkers = []string{
	".ssh", ".aws", ".gnupg", ".kube", ".brus", ".secrets",
	".netrc", ".npmrc", ".pypirc", "/etc/shadow", "/etc/passwd",
}

// ClassifyShellCommand parses command using Bash AST rules and returns its risk class.
// Any bypass request, parse failure, dynamic command name, or unsafe construct fails closed
// to ShellDangerous.
func ClassifyShellCommand(command string, bypassSandbox bool) ShellClass {
	if bypassSandbox || strings.TrimSpace(command) == "" {
		return ShellDangerous
	}
	return classifyScript(command, 0)
}

func classifyScript(script string, depth int) ShellClass {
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
			escalate(classifyRedirect(n))
		case *syntax.CallExpr:
			for _, asg := range n.Assigns {
				if asg.Name != nil && (strings.HasPrefix(asg.Name.Value, "LD_") || strings.HasPrefix(asg.Name.Value, "DYLD_")) {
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
			escalate(classifyCall(name, args, argsLit, depth))
		}
		return worst != ShellDangerous
	})
	if !seenCmd && worst == ShellReadOnly {
		return ShellDangerous
	}
	return worst
}

func classifyRedirect(r *syntax.Redirect) ShellClass {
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
			return classifyWriteTarget(target)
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
		return classifyWriteTarget(target)
	default:
		return ShellDangerous
	}
}

func classifyWriteTarget(target string) ShellClass {
	if target == "/dev/null" || target == "/dev/stdout" || target == "/dev/stderr" {
		return ShellReadOnly
	}
	if hasSensitiveMarker(target) || strings.HasPrefix(target, "~") {
		return ShellDangerous
	}
	if strings.HasPrefix(target, "/tmp/") || strings.HasPrefix(target, "/private/tmp/") {
		return ShellWorkspaceWrite
	}
	if filepath.IsAbs(target) || escapesRelative(target) {
		return ShellDangerous
	}
	return ShellWorkspaceWrite
}

func classifyCall(name string, args []string, argsLit []bool, depth int) ShellClass {
	base := filepath.Base(name)
	// Handle bare wrappers before dangerous blocklist so e.g. `env FOO=1 go test` unwraps cleanly.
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
				if a == "-u" || a == "-C" || a == "-S" {
					i += 2
					continue
				}
				i++
				continue
			}
			if strings.Contains(a, "=") {
				key := a[:strings.IndexByte(a, '=')]
				if strings.HasPrefix(key, "LD_") || strings.HasPrefix(key, "DYLD_") {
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
		return classifyCall(args[i], args[i+1:], argsLit[i+1:], depth+1)
	case "timeout":
		i := 0
		for i < len(args) && argsLit[i] && strings.HasPrefix(args[i], "-") {
			if args[i] == "--signal" || args[i] == "-s" || args[i] == "--kill-after" || args[i] == "-k" {
				i += 2
				continue
			}
			i++
		}
		// Skip duration argument.
		if i < len(args) {
			i++
		}
		if i >= len(args) || !argsLit[i] {
			return ShellDangerous
		}
		return classifyCall(args[i], args[i+1:], argsLit[i+1:], depth+1)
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
		return classifyCall(args[i], args[i+1:], argsLit[i+1:], depth+1)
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
		return classifyCall(args[i], args[i+1:], argsLit[i+1:], depth+1)
	case "sh", "bash", "zsh":
		for i := 0; i < len(args); i++ {
			if !argsLit[i] {
				return ShellDangerous
			}
			if args[i] == "-c" && i+1 < len(args) && argsLit[i+1] {
				return classifyScript(args[i+1], depth+1)
			}
		}
		return ShellDangerous
	}

	if dangerousShellCommands[base] {
		return ShellDangerous
	}

	switch base {
	case "sed":
		for i, a := range args {
			if !argsLit[i] {
				continue
			}
			if a == "-i" || strings.HasPrefix(a, "-i") || a == "--in-place" || strings.HasPrefix(a, "--in-place=") {
				return ShellWorkspaceWrite
			}
		}
		return ShellReadOnly
	case "awk":
		for i, a := range args {
			if argsLit[i] && (strings.Contains(a, "system(") || strings.Contains(a, ">")) {
				return ShellDangerous
			}
		}
		return ShellReadOnly
	case "find":
		for i, a := range args {
			if !argsLit[i] {
				continue
			}
			switch a {
			case "-exec", "-execdir", "-ok", "-okdir", "-delete", "-fprint", "-fprint0", "-fprintf", "-fls":
				return ShellDangerous
			}
		}
		return ShellReadOnly
	case "git":
		return classifyGit(args, argsLit)
	case "go":
		return classifyGo(args, argsLit)
	case "rm", "mv", "cp", "touch", "mkdir", "ln":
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
		return ShellReadOnly
	}
	if workspaceWriteCommands[base] {
		return ShellWorkspaceWrite
	}
	return ShellDangerous
}

func classifyGit(args []string, argsLit []bool) ShellClass {
	i := 0
	for i < len(args) && argsLit[i] && strings.HasPrefix(args[i], "-") {
		if args[i] == "-C" || args[i] == "-c" || args[i] == "--git-dir" || args[i] == "--work-tree" {
			if i+1 >= len(args) || !argsLit[i+1] || !isSafeWorkspacePathArg(args[i+1]) && args[i] == "-C" {
				return ShellDangerous
			}
			i += 2
			continue
		}
		i++
	}
	if i >= len(args) || !argsLit[i] {
		return ShellDangerous
	}
	sub := args[i]
	rest := args[i+1:]
	switch sub {
	case "status", "diff", "log", "show", "rev-parse", "ls-files", "ls-tree",
		"blame", "shortlog", "describe", "grep", "cat-file", "merge-base":
		return ShellReadOnly
	case "branch":
		for _, a := range rest {
			if slices.Contains([]string{"-d", "-D", "-m", "-M", "-c", "-C", "--delete", "--move"}, a) {
				return ShellWorkspaceWrite
			}
		}
		return ShellReadOnly
	case "tag":
		for _, a := range rest {
			if a == "-d" || a == "--delete" || a == "-a" || a == "-s" {
				return ShellWorkspaceWrite
			}
		}
		return ShellReadOnly
	case "remote":
		if len(rest) == 0 || (len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose")) {
			return ShellReadOnly
		}
		return ShellDangerous
	case "add", "commit", "stash", "switch", "restore", "mv", "rm":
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
