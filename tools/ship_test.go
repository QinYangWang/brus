package tools

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
)

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "initial")
	return dir
}

func TestShipToolsPoliciesAndGuardrails(t *testing.T) {
	ship := ShipTools()
	if ship["ship_commit"].Replay != agent.Never {
		t.Fatalf("ship_commit must be Replay=Never")
	}
	if ship["ship_pr"].Replay != agent.Never {
		t.Fatalf("ship_pr must be Replay=Never")
	}
	if ship["ship_ci_status"].Replay != agent.Safe {
		t.Fatalf("ship_ci_status must be Replay=Safe")
	}
	if ship["ship_babysit"].Replay != agent.Safe {
		t.Fatalf("ship_babysit must be Replay=Safe")
	}

	repo := initTestGitRepo(t)
	ctx := context.Background()

	// Refuse committing directly on main.
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("data\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ship["ship_commit"].Execute(ctx, repo, `{"message":"direct on main"}`); err == nil || !strings.Contains(err.Error(), "protected branch") {
		t.Fatalf("expected protected branch error on main, got %v", err)
	}

	// Refuse PR from main.
	if _, err := ship["ship_pr"].Execute(ctx, repo, `{"title":"bad pr"}`); err == nil || !strings.Contains(err.Error(), "protected branch") {
		t.Fatalf("expected protected branch error for ship_pr on main, got %v", err)
	}

	// Switch to task branch.
	cmd := exec.Command("git", "checkout", "-b", "brus/test-ship")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("checkout failed: %v %s", err, out)
	}

	// Refuse protected secret files.
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("SECRET=123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ship["ship_commit"].Execute(ctx, repo, `{"message":"oops","paths":[".env"]}`); err == nil || !strings.Contains(err.Error(), "protected file") {
		t.Fatalf("expected protected file error for .env, got %v", err)
	}
	if _, err := ship["ship_commit"].Execute(ctx, repo, `{"message":"oops all"}`); err == nil || !strings.Contains(err.Error(), "protected file") {
		t.Fatalf("expected protected file error for add -A with .env, got %v", err)
	}
	_ = os.Remove(filepath.Join(repo, ".env"))

	// Commit succeeds cleanly on task branch.
	out, err := ship["ship_commit"].Execute(ctx, repo, `{"message":"add a.txt"}`)
	if err != nil {
		t.Fatalf("ship_commit failed: %v", err)
	}
	var res struct {
		SHA    string `json:"sha"`
		Branch string `json:"branch"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.SHA) < 7 || res.Branch != "brus/test-ship" {
		t.Fatalf("unexpected ship_commit output: %s (err=%v)", out, err)
	}

	// Beagle still hard-blocks git push --force in bash.
	beagle := NewBeagleGate(nil, BeagleGateOptions{Enabled: true, BlockDangerous: true})
	gr := beagle(ctx, agent.ToolGateInput{ToolName: "bash", Arguments: `{"command":"git push --force origin main"}`})
	if gr.Decision != agent.GateBlock {
		t.Fatalf("expected beagle GateBlock for git push --force, got %+v", gr)
	}

	// Secret redaction works.
	redacted := redactSecrets("token=supersecret ghp_1234567890abcdefghij123456 Bearer abcdefghijklmnopqrstuvwx")
	if strings.Contains(redacted, "supersecret") || strings.Contains(redacted, "ghp_") || strings.Contains(redacted, "Bearer ") {
		t.Fatalf("secrets were not redacted: %s", redacted)
	}
}

func TestGHCLIWrappersCIStatusLogsAndMerge(t *testing.T) {
	ship := ShipTools()
	if ship["ship_ci_logs"].Replay != agent.Safe {
		t.Fatalf("ship_ci_logs must be Replay=Safe")
	}
	if ship["ship_merge"].Replay != agent.Never {
		t.Fatalf("ship_merge must be Replay=Never")
	}

	orig := shipCmdFn
	defer func() {
		shipCmdMu.Lock()
		shipCmdFn = orig
		shipCmdMu.Unlock()
	}()
	setStub := func(fn func(context.Context, string, string, ...string) (string, error)) {
		shipCmdMu.Lock()
		shipCmdFn = fn
		shipCmdMu.Unlock()
	}

	ctx := context.Background()
	ws := t.TempDir()

	// Auth failure returns clear gh auth login guidance.
	setStub(func(_ context.Context, _, bin string, args ...string) (string, error) {
		if bin == "gh" && len(args) >= 2 && args[0] == "auth" {
			return "", os.ErrNotExist
		}
		return "", nil
	})
	if _, err := ship["ship_ci_status"].Execute(ctx, ws, `{}`); err == nil || !strings.Contains(err.Error(), "gh auth login") {
		t.Fatalf("expected gh auth login guidance, got %v", err)
	}

	// Failing CI status extracts Actions run_id cleanly.
	setStub(func(_ context.Context, _, bin string, args ...string) (string, error) {
		if bin == "gh" && args[0] == "auth" {
			return "ok", nil
		}
		if bin == "gh" && args[0] == "pr" && args[1] == "view" {
			return `{"url":"https://github.com/o/r/pull/42","number":42,"state":"OPEN","isDraft":false,"mergeable":"MERGEABLE","reviewDecision":"APPROVED","headRefName":"brus/feat","baseRefName":"main","statusCheckRollup":[{"name":"test","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://github.com/o/r/actions/runs/987654321/job/1"},{"name":"lint","status":"IN_PROGRESS","conclusion":""}]}`, nil
		}
		return "", nil
	})
	out, err := ship["ship_ci_status"].Execute(ctx, ws, `{}`)
	if err != nil {
		t.Fatalf("ship_ci_status failed: %v", err)
	}
	var st struct {
		CIState       string            `json:"ci_state"`
		FailedChecks  []shipFailedCheck `json:"failed_checks"`
		PendingChecks []string          `json:"pending_checks"`
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("invalid status json: %v (%s)", err, out)
	}
	if st.CIState != "failing" || len(st.FailedChecks) != 1 || st.FailedChecks[0].RunID != "987654321" || len(st.PendingChecks) != 1 {
		t.Fatalf("unexpected ci status summary: %+v", st)
	}

	// ship_ci_logs rejects non-numeric run_id and redacts tokens in logs.
	if _, err := ship["ship_ci_logs"].Execute(ctx, ws, `{"run_id":"abc;rm -rf /"}`); err == nil {
		t.Fatalf("expected invalid run_id error")
	}
	setStub(func(_ context.Context, _, bin string, args ...string) (string, error) {
		if bin == "gh" && args[0] == "auth" {
			return "ok", nil
		}
		if bin == "gh" && args[0] == "run" && args[1] == "view" {
			return "FAIL step\ntoken=ghp_1234567890abcdefghij123456", nil
		}
		return "", nil
	})
	logs, err := ship["ship_ci_logs"].Execute(ctx, ws, `{"run_id":"987654321"}`)
	if err != nil || !strings.Contains(logs, "FAIL step") || strings.Contains(logs, "ghp_") {
		t.Fatalf("unexpected redacted logs: err=%v logs=%q", err, logs)
	}

	// ship_merge blocks draft, conflicting, changes requested, failing/pending CI.
	blockedCases := []struct {
		name string
		json string
	}{
		{"draft", `{"number":42,"state":"OPEN","isDraft":true,"mergeable":"MERGEABLE","headRefName":"brus/x","statusCheckRollup":[{"name":"t","conclusion":"SUCCESS"}]}`},
		{"conflict", `{"number":42,"state":"OPEN","isDraft":false,"mergeable":"CONFLICTING","headRefName":"brus/x","statusCheckRollup":[{"name":"t","conclusion":"SUCCESS"}]}`},
		{"changes_requested", `{"number":42,"state":"OPEN","isDraft":false,"mergeable":"MERGEABLE","reviewDecision":"CHANGES_REQUESTED","headRefName":"brus/x","statusCheckRollup":[{"name":"t","conclusion":"SUCCESS"}]}`},
		{"failing_ci", `{"number":42,"state":"OPEN","isDraft":false,"mergeable":"MERGEABLE","headRefName":"brus/x","statusCheckRollup":[{"name":"t","conclusion":"FAILURE"}]}`},
		{"pending_ci", `{"number":42,"state":"OPEN","isDraft":false,"mergeable":"MERGEABLE","headRefName":"brus/x","statusCheckRollup":[{"name":"t","status":"IN_PROGRESS"}]}`},
	}
	for _, tc := range blockedCases {
		setStub(func(_ context.Context, _, bin string, args ...string) (string, error) {
			if bin == "gh" && args[0] == "auth" {
				return "ok", nil
			}
			if bin == "gh" && args[0] == "pr" && args[1] == "view" {
				return tc.json, nil
			}
			t.Fatalf("unexpected merge call for blocked case %s: %s %v", tc.name, bin, args)
			return "", nil
		})
		if _, err := ship["ship_merge"].Execute(ctx, ws, `{}`); err == nil {
			t.Fatalf("expected ship_merge to refuse %s", tc.name)
		}
	}

	// ship_merge succeeds with --squash --delete-branch and never --admin.
	var mergeArgs []string
	setStub(func(_ context.Context, _, bin string, args ...string) (string, error) {
		if bin == "gh" && args[0] == "auth" {
			return "ok", nil
		}
		if bin == "gh" && args[0] == "pr" && args[1] == "view" {
			return `{"url":"https://github.com/o/r/pull/42","number":42,"state":"OPEN","isDraft":false,"mergeable":"MERGEABLE","reviewDecision":"APPROVED","headRefName":"brus/feat","statusCheckRollup":[{"name":"test","conclusion":"SUCCESS"}]}`, nil
		}
		if bin == "gh" && args[0] == "pr" && args[1] == "merge" {
			mergeArgs = append([]string(nil), args...)
			return "", nil
		}
		return "", nil
	})
	mergedOut, err := ship["ship_merge"].Execute(ctx, ws, `{}`)
	if err != nil {
		t.Fatalf("ship_merge failed: %v", err)
	}
	joined := strings.Join(mergeArgs, " ")
	if !strings.Contains(joined, "--squash") || !strings.Contains(joined, "--delete-branch") || strings.Contains(joined, "--admin") {
		t.Fatalf("unexpected gh pr merge args: %v", mergeArgs)
	}
	if !strings.Contains(mergedOut, `"merged":true`) {
		t.Fatalf("unexpected ship_merge output: %s", mergedOut)
	}
}

func TestOpenSkillFileBuiltinAndWorkspaceOverride(t *testing.T) {
	ws := t.TempDir()
	core := Core(CoreOptions{})

	// Builtin nested playbook resolves via read tool without external skillsDirs.
	out, err := core["read"].Execute(context.Background(), ws, `{"path":"@skills/brus-ship/playbooks/shipping.md"}`)
	if err != nil || !strings.Contains(out, "Shipping Playbook") {
		t.Fatalf("expected builtin playbook, got err=%v out=%q", err, out)
	}

	// Traversal blocked.
	if _, err := core["read"].Execute(context.Background(), ws, `{"path":"@skills/../go.mod"}`); err == nil {
		t.Fatalf("expected traversal error")
	}

	// Workspace .brus/skills overrides builtin.
	overrideDir := filepath.Join(ws, ".brus", "skills", "verify")
	if err := os.MkdirAll(overrideDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overrideDir, "SKILL.md"), []byte("---\nname: verify\ndescription: Custom verify\n---\ncustom override body\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := core["read"].Execute(context.Background(), ws, `{"path":"@skills/verify/SKILL.md"}`)
	if err != nil || !strings.Contains(got, "custom override body") {
		t.Fatalf("expected workspace override, got err=%v out=%q", err, got)
	}
}
