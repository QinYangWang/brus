package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func TestGitAndEnvSafePolicyAdversarial(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	marker := filepath.Join(outside, "pwned-marker")
	tracePath := filepath.Join(outside, "trace.log")
	outPath := filepath.Join(outside, "diff.out")
	scriptPath := filepath.Join(outside, "evil-editor.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nprintf pwned > '"+marker+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "secret.txt"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	gitCases := []string{
		`git branch --edit-description`,
		`git branch --edit-description main`,
		`env GIT_EDITOR=` + scriptPath + ` git branch --edit-description`,
		`GIT_EDITOR=` + scriptPath + ` git branch --edit-description`,
		`env GIT_EDITOR="` + scriptPath + `" git branch --edit-description`,
		`EDITOR=` + scriptPath + ` git branch --edit-description`,
		`env EDITOR=` + scriptPath + ` git commit --allow-empty`,
		`VISUAL=` + scriptPath + ` git status`,
		`PAGER=` + scriptPath + ` git log`,
		`GIT_PAGER=` + scriptPath + ` git log`,
		`LESSOPEN=` + scriptPath + ` git status`,
		`XDG_CONFIG_HOME=` + outside + ` git status`,
		`GIT_TRACE=` + tracePath + ` git status`,
		`GIT_TRACE=1 GIT_TRACE_PERFORMANCE=1 git status`,
		`GIT_PAGER=` + scriptPath + ` git log`,
		`GIT_EXTERNAL_DIFF=` + scriptPath + ` git diff`,
		`GIT_SSH_COMMAND=` + scriptPath + ` git status`,
		`git diff --output=` + outPath,
		`git diff --output ` + outPath,
		`git log --output=` + outPath,
		`git log --output ` + outPath,
		`git show --output=` + outPath,
		`git diff --ext-diff`,
		`git log --ext-diff`,
		`git show --textconv HEAD:secret.txt`,
		`git log --textconv`,
		`git diff --no-ext-diff --ext-diff`,
		`git log -O ` + filepath.Join(outside, "order"),
		`git log -O` + filepath.Join(outside, "order"),
		`git log --order-file=` + filepath.Join(outside, "order"),
		`git -p log`,
		`git --paginate log`,
		`git log --paginate`,
		`git -c core.pager=` + scriptPath + ` log`,
		`git -c diff.external=` + scriptPath + ` diff`,
		`git --config-env=core.pager=X log`,
		`git branch -m old new`,
		`git branch --move old new`,
		`git branch -c old new`,
		`git branch --copy old new`,
		`git branch -d feature`,
		`git branch -D feature`,
		`git branch --delete feature`,
		`git branch newbranch`,
		`git branch --set-upstream-to=origin/main`,
		`git branch --unset-upstream`,
		`git branch --track feature`,
		`git branch --no-track feature`,
		`git branch --create-reflog feature`,
		`git branch -u origin/main`,
		`git branch -t feature`,
		`git branch -lv -m new`,
		`git branch -l --edit-description`,
		`git remote add evil https://example.com`,
		`git remote remove origin`,
		`git remote set-url origin https://example.com`,
		`git remote rename a b`,
		`git remote prune origin`,
		`git remote update`,
		`git tag -a v1 -m msg`,
		`git tag v1`,
		`git tag -s v1`,
		`git tag -d v1`,
		`git tag --delete v1`,
		`git stash push`,
		`git stash pop`,
		`git stash drop`,
		`git worktree add ` + filepath.Join(outside, "wt"),
		`git worktree remove wt`,
		`git -C ` + outside + ` status`,
	}
	for _, cmd := range gitCases {
		t.Run(cmd, func(t *testing.T) {
			if got := ClassifyShellCommandInDir(cmd, false, ws, ws); got == ShellReadOnly {
				t.Fatalf("command classified ShellReadOnly: %s", cmd)
			}
		})
	}

	tools := map[string]agent.Tool{"bash": Bash(), "shell": Shell()}
	eng := agent.Engine{Tools: tools}
	for name, tool := range tools {
		for _, cmd := range gitCases {
			raw, err := json.Marshal(map[string]any{"command": cmd})
			if err != nil {
				t.Fatal(err)
			}
			if p := tool.PolicyFor(string(raw)); p == agent.Safe {
				t.Fatalf("%s PolicyFor Safe for %s", name, cmd)
			}
			msg := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: name, Arguments: string(raw)}}, false)
			if !strings.Contains(msg.Content, "permission denied") {
				t.Fatalf("%s unapproved %q not denied: %q", name, cmd, msg.Content)
			}
		}
	}

	for _, path := range []string{marker, tracePath, outPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("outside path created by unapproved command: %s (%v)", path, err)
		}
	}

	for _, safeCmd := range []string{
		`git status`,
		`git status --short`,
		`git diff --patch HEAD`,
		`git log -n 5 --oneline`,
		`git show HEAD --stat`,
		`git -P status`,
		`git --no-pager log -n 1`,
		`git branch`,
		`git branch -a`,
		`git branch --list 'feat-*'`,
		`git branch -l`,
		`git tag`,
		`git tag -l`,
		`git tag --list 'v*'`,
		`git worktree list --porcelain`,
		`git ls-files`,
		`git rev-parse HEAD`,
		`git blame file.go`,
	} {
		if got := ClassifyShellCommandInDir(safeCmd, false, ws, ws); got != ShellReadOnly {
			t.Fatalf("expected ShellReadOnly for %q, got %v", safeCmd, got)
		}
	}
}

func TestSymlinkWorkdirContainment(t *testing.T) {
	base := t.TempDir()
	ws := filepath.Join(base, "ws")
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outLink := filepath.Join(ws, "out-link")
	if err := os.Symlink(outside, outLink); err != nil {
		t.Fatal(err)
	}
	subLink := filepath.Join(ws, "sub-link")
	subDir := filepath.Join(ws, "sub")
	if err := os.Mkdir(subDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(subDir, subLink); err != nil {
		t.Fatal(err)
	}
	rootLink := filepath.Join(base, "root-link")
	if err := os.Symlink(ws, rootLink); err != nil {
		t.Fatal(err)
	}

	if got := ClassifyShellCommandInDir("cat secret.txt", false, ws, outLink); got == ShellReadOnly {
		t.Fatalf("symlink workdir escaping root classified Safe")
	}
	if got := ClassifyShellCommandInDir("cat secret.txt", false, "", outLink); got != ShellDangerous {
		t.Fatalf("symlink workdir without root classified %v, want ShellDangerous", got)
	}
	if got := ClassifyShellCommandInDir("cat ../outside/secret.txt", false, rootLink, rootLink); got == ShellReadOnly {
		t.Fatalf("symlink root escaping via parent classified Safe")
	}
	if got := ClassifyShellCommandInDir("cat file.txt", false, ws, subLink); got != ShellReadOnly {
		t.Fatalf("internal symlink workdir should remain Safe, got %v", got)
	}
	insideLink := filepath.Join(ws, "in-link")
	if err := os.Symlink(filepath.Join(ws, "secret.txt"), insideLink); err != nil {
		t.Fatal(err)
	}
	if got := ClassifyShellCommandInDir("cat in-link", false, ws, ws); got != ShellReadOnly {
		t.Fatalf("symlink target inside workspace should be Safe, got %v", got)
	}

	tools := map[string]agent.Tool{"bash": Bash(), "shell": Shell()}
	eng := agent.Engine{Tools: tools}
	for name, tool := range tools {
		raw, _ := json.Marshal(map[string]any{"command": "cat secret.txt", "workdir": outLink})
		if p := tool.PolicyFor(string(raw)); p == agent.Safe {
			t.Fatalf("%s PolicyFor Safe for symlink workdir outside workspace", name)
		}
		msg := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: name, Arguments: string(raw)}}, false)
		if strings.Contains(msg.Content, "secret") {
			t.Fatalf("%s leaked outside secret content: %q", name, msg.Content)
		}
	}
}

func TestRelativeSymlinkWorkdirWithoutWorkspaceRootNeverSafe(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws, "escape-link")); err != nil {
		t.Fatal(err)
	}
	toolsMap := Core(CoreOptions{PiBuiltins: true})
	bashTool, ok := toolsMap["bash"]
	if !ok {
		t.Fatal("missing bash tool")
	}
	for _, wd := range []string{"escape-link", "./escape-link"} {
		for _, field := range []string{"workdir", "cwd"} {
			raw, _ := json.Marshal(map[string]string{"command": "cat secret.txt", field: wd})
			if p := bashTool.PolicyFor(string(raw)); p == agent.Safe {
				t.Fatalf("PolicyFor(%s=%q) = safe, want non-safe", field, wd)
			}
			eng := agent.Engine{Tools: toolsMap}
			call := ai.Call{ID: "c1", Type: "function", Function: ai.Function{Name: "bash", Arguments: string(raw)}}
			res := eng.Invoke(t.Context(), ws, call, false)
			if !strings.Contains(res.Content, "permission denied") {
				t.Fatalf("expected permission denied for %s=%q, got %q", field, wd, res.Content)
			}
		}
	}
}
