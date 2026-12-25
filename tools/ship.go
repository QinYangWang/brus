package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

var secretTokenPatterns = []*regexp.Regexp{
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]{16,}`),
	regexp.MustCompile(`(?i)(token|password|secret|api[_-]?key)\s*[:=]\s*[^\s"']+`),
}

var (
	ghRunIDFromURL = regexp.MustCompile(`/actions/runs/([0-9]+)`)
	numericIDRegex = regexp.MustCompile(`^[0-9]{1,20}$`)
	shipCmdMu      sync.RWMutex
	shipCmdFn      = execDirect
)

func shipRunCmd(ctx context.Context, dir, bin string, args ...string) (string, error) {
	shipCmdMu.RLock()
	fn := shipCmdFn
	shipCmdMu.RUnlock()
	return fn(ctx, dir, bin, args...)
}

func redactSecrets(s string) string {
	out := s
	for _, re := range secretTokenPatterns {
		out = re.ReplaceAllString(out, "[REDACTED]")
	}
	return out
}

func execDirect(ctx context.Context, dir, bin string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := redactSecrets(strings.TrimSpace(stdout.String()))
	errOut := redactSecrets(strings.TrimSpace(stderr.String()))
	if err != nil {
		msg := errOut
		if msg == "" {
			msg = out
		}
		if msg == "" {
			msg = err.Error()
		}
		return out, errors.New(msg)
	}
	return out, nil
}

func ensureGHAuth(ctx context.Context, root string) error {
	if _, err := shipRunCmd(ctx, root, "gh", "auth", "status"); err != nil {
		return fmt.Errorf("gh CLI is not installed or not logged in; run 'gh auth login' on the host: %s", redactSecrets(err.Error()))
	}
	return nil
}

func isProtectedShipBranch(branch string) bool {
	b := strings.ToLower(strings.TrimSpace(branch))
	return b == "" || b == "main" || b == "master" || b == "head"
}

func isProtectedShipPath(p string) bool {
	slash := strings.ToLower(filepath.ToSlash(filepath.Clean(p)))
	base := filepath.Base(slash)
	if base == ".env" || (strings.HasPrefix(base, ".env.") && base != ".env.example" && base != ".env.sample" && base != ".env.template") {
		return true
	}
	if strings.HasSuffix(base, ".secrets") || base == "id_rsa" || base == "id_ed25519" {
		return true
	}
	if strings.HasPrefix(slash, ".brus/") || slash == ".brus" || strings.HasPrefix(slash, ".git/") || slash == ".git" {
		return true
	}
	return false
}

// ShipTools returns narrow, structured shipping tools wrapping local git and
// authenticated gh CLI with explicit recovery policies and hard safety rails
// (no main/master direct commits or pushes, no --force, no --admin, redacted outputs).
func ShipTools() map[string]agent.Tool {
	return map[string]agent.Tool{
		"ship_commit":    shipCommitTool(),
		"ship_pr":        shipPRTool(),
		"ship_ci_status": shipCIStatusTool(),
		"ship_ci_logs":   shipCILogsTool(),
		"ship_merge":     shipMergeTool(),
		"ship_babysit":   shipBabysitTool(),
	}
}

type ghStatusCheck struct {
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	State      string `json:"state"`
	Conclusion string `json:"conclusion"`
	DetailsURL string `json:"detailsUrl"`
	TargetURL  string `json:"targetUrl"`
}

type ghPRView struct {
	URL               string          `json:"url"`
	Number            int             `json:"number"`
	State             string          `json:"state"`
	IsDraft           bool            `json:"isDraft"`
	Mergeable         string          `json:"mergeable"`
	MergeStateStatus  string          `json:"mergeStateStatus"`
	ReviewDecision    string          `json:"reviewDecision"`
	HeadRefName       string          `json:"headRefName"`
	BaseRefName       string          `json:"baseRefName"`
	StatusCheckRollup []ghStatusCheck `json:"statusCheckRollup"`
	Reviews           []struct {
		State string `json:"state"`
		Body  string `json:"body"`
	} `json:"reviews"`
	Comments []struct {
		Body string `json:"body"`
	} `json:"comments"`
}

type shipFailedCheck struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	DetailsURL string `json:"details_url,omitempty"`
	RunID      string `json:"run_id,omitempty"`
}

func summarizeCI(checks []ghStatusCheck) (ciState string, failed []shipFailedCheck, pending []string) {
	if len(checks) == 0 {
		return "none", nil, nil
	}
	for _, c := range checks {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = strings.TrimSpace(c.Context)
		}
		conclusion := strings.ToUpper(strings.TrimSpace(c.Conclusion))
		status := strings.ToUpper(strings.TrimSpace(c.Status))
		state := strings.ToUpper(strings.TrimSpace(c.State))
		if conclusion == "" {
			conclusion = state
		}
		switch conclusion {
		case "FAILURE", "ERROR", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
			details := strings.TrimSpace(c.DetailsURL)
			if details == "" {
				details = strings.TrimSpace(c.TargetURL)
			}
			runID := ""
			if m := ghRunIDFromURL.FindStringSubmatch(details); len(m) == 2 {
				runID = m[1]
			}
			failed = append(failed, shipFailedCheck{
				Name:       name,
				Conclusion: conclusion,
				DetailsURL: details,
				RunID:      runID,
			})
			continue
		}
		if status == "PENDING" || status == "IN_PROGRESS" || status == "QUEUED" || status == "WAITING" || status == "REQUESTED" ||
			state == "PENDING" || state == "EXPECTED" {
			pending = append(pending, name)
		}
	}
	switch {
	case len(failed) > 0:
		return "failing", failed, pending
	case len(pending) > 0:
		return "pending", nil, pending
	default:
		return "passing", nil, nil
	}
}

func shipCommitTool() agent.Tool {
	schema := ai.Schema{
		Name:        "ship_commit",
		Description: "Create a clean git commit on the current non-default task branch (refuses main/master and protected secret files)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"message": map[string]any{"type": "string", "description": "Concise commit message"},
				"paths":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional explicit relative paths to stage (omit to stage tracked/untracked workspace changes)"},
			},
			"required":             []string{"message"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema:  schema,
		Replay:  agent.Never,
		Timeout: 60 * time.Second,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				Message string   `json:"message"`
				Paths   []string `json:"paths"`
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			msg := strings.TrimSpace(a.Message)
			if msg == "" {
				return "", errors.New("commit message required")
			}
			branch, err := shipRunCmd(ctx, root, "git", "rev-parse", "--abbrev-ref", "HEAD")
			if err != nil {
				return "", err
			}
			if isProtectedShipBranch(branch) {
				return "", fmt.Errorf("refusing to commit directly to protected branch %q; use a task branch or worktree", branch)
			}
			if len(a.Paths) > 0 {
				args := []string{"add", "--"}
				for _, p := range a.Paths {
					p = strings.TrimSpace(p)
					if p == "" || !filepath.IsLocal(filepath.FromSlash(p)) {
						return "", fmt.Errorf("invalid path %q", p)
					}
					if isProtectedShipPath(p) {
						return "", fmt.Errorf("refusing to stage protected file %q", p)
					}
					args = append(args, p)
				}
				if _, err := shipRunCmd(ctx, root, "git", args...); err != nil {
					return "", err
				}
			} else {
				if _, err := shipRunCmd(ctx, root, "git", "add", "-A"); err != nil {
					return "", err
				}
				staged, err := shipRunCmd(ctx, root, "git", "diff", "--cached", "--name-only")
				if err != nil {
					return "", err
				}
				for _, f := range strings.Split(staged, "\n") {
					f = strings.TrimSpace(f)
					if f != "" && isProtectedShipPath(f) {
						_, _ = shipRunCmd(ctx, root, "git", "reset", "HEAD", "--", f)
						return "", fmt.Errorf("refusing to commit protected file %q", f)
					}
				}
			}
			staged, err := shipRunCmd(ctx, root, "git", "diff", "--cached", "--name-only")
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(staged) == "" {
				return "", errors.New("nothing staged to commit")
			}
			if _, err := shipRunCmd(ctx, root, "git", "commit", "-m", msg); err != nil {
				return "", err
			}
			sha, err := shipRunCmd(ctx, root, "git", "rev-parse", "HEAD")
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(map[string]any{
				"sha":     sha,
				"branch":  branch,
				"summary": msg,
			})
			return string(b), nil
		},
	}
}

func shipPRTool() agent.Tool {
	schema := ai.Schema{
		Name:        "ship_pr",
		Description: "Safely push the current non-default branch (never --force) and create or look up a pull request via local authenticated gh CLI",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title": map[string]any{"type": "string"},
				"body":  map[string]any{"type": "string"},
				"draft": map[string]any{"type": "boolean"},
				"base":  map[string]any{"type": "string"},
			},
			"required":             []string{"title"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema:  schema,
		Replay:  agent.Never,
		Timeout: 120 * time.Second,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				Title string `json:"title"`
				Body  string `json:"body"`
				Draft bool   `json:"draft"`
				Base  string `json:"base"`
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			title := strings.TrimSpace(a.Title)
			if title == "" {
				return "", errors.New("PR title required")
			}
			branch, err := shipRunCmd(ctx, root, "git", "rev-parse", "--abbrev-ref", "HEAD")
			if err != nil {
				return "", err
			}
			if isProtectedShipBranch(branch) {
				return "", fmt.Errorf("refusing to push or open PR from protected branch %q", branch)
			}
			status, err := shipRunCmd(ctx, root, "git", "status", "--porcelain")
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(status) != "" {
				return "", errors.New("working tree has uncommitted changes; commit them first")
			}
			if err := ensureGHAuth(ctx, root); err != nil {
				return "", err
			}
			sha, err := shipRunCmd(ctx, root, "git", "rev-parse", "HEAD")
			if err != nil {
				return "", err
			}
			if _, err := shipRunCmd(ctx, root, "git", "push", "-u", "origin", branch); err != nil {
				return "", err
			}
			if existing, err := shipRunCmd(ctx, root, "gh", "pr", "view", branch, "--json", "url,number"); err == nil && existing != "" {
				var info struct {
					URL    string `json:"url"`
					Number int    `json:"number"`
				}
				if json.Unmarshal([]byte(existing), &info) == nil && info.URL != "" {
					b, _ := json.Marshal(map[string]any{
						"url":    info.URL,
						"number": info.Number,
						"branch": branch,
						"sha":    sha,
					})
					return string(b), nil
				}
			}
			args := []string{"pr", "create", "--title", title, "--body", a.Body}
			if a.Draft {
				args = append(args, "--draft")
			}
			if base := strings.TrimSpace(a.Base); base != "" {
				args = append(args, "--base", base)
			}
			prOut, err := shipRunCmd(ctx, root, "gh", args...)
			if err != nil {
				return "", err
			}
			url := strings.TrimSpace(prOut)
			var number int
			if viewOut, verr := shipRunCmd(ctx, root, "gh", "pr", "view", "--json", "url,number"); verr == nil {
				var info struct {
					URL    string `json:"url"`
					Number int    `json:"number"`
				}
				if json.Unmarshal([]byte(viewOut), &info) == nil {
					if info.URL != "" {
						url = info.URL
					}
					number = info.Number
				}
			}
			b, _ := json.Marshal(map[string]any{
				"url":    url,
				"number": number,
				"branch": branch,
				"sha":    sha,
			})
			return string(b), nil
		},
	}
}

func shipCIStatusTool() agent.Tool {
	schema := ai.Schema{
		Name:        "ship_ci_status",
		Description: "Read normalized PR CI state, failing check run IDs, mergeability, and review decision via local gh CLI (read-only)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pr": map[string]any{"type": "string", "description": "Optional PR number or branch name"},
			},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema:  schema,
		Replay:  agent.Safe,
		Timeout: 60 * time.Second,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				PR string `json:"pr"`
			}
			_ = json.Unmarshal([]byte(raw), &a)
			if err := ensureGHAuth(ctx, root); err != nil {
				return "", err
			}
			args := []string{"pr", "view"}
			if pr := strings.TrimSpace(a.PR); pr != "" {
				args = append(args, pr)
			}
			args = append(args, "--json", "url,number,state,isDraft,mergeable,mergeStateStatus,reviewDecision,headRefName,baseRefName,statusCheckRollup,reviews,comments")
			out, err := shipRunCmd(ctx, root, "gh", args...)
			if err != nil {
				return "", err
			}
			var pr ghPRView
			if json.Unmarshal([]byte(out), &pr) != nil {
				return out, nil
			}
			ciState, failed, pending := summarizeCI(pr.StatusCheckRollup)
			reviewCounts := map[string]int{}
			for _, rv := range pr.Reviews {
				if st := strings.ToUpper(strings.TrimSpace(rv.State)); st != "" {
					reviewCounts[st]++
				}
			}
			summary := map[string]any{
				"url":                 pr.URL,
				"number":              pr.Number,
				"state":               pr.State,
				"is_draft":            pr.IsDraft,
				"mergeable":           pr.Mergeable,
				"merge_state_status":  pr.MergeStateStatus,
				"review_decision":     pr.ReviewDecision,
				"head_branch":         pr.HeadRefName,
				"base_branch":         pr.BaseRefName,
				"ci_state":            ciState,
				"failed_checks":       failed,
				"pending_checks":      pending,
				"comments_count":      len(pr.Comments),
				"reviews_summary":     reviewCounts,
				"status_check_rollup": pr.StatusCheckRollup,
			}
			b, _ := json.Marshal(summary)
			return string(b), nil
		},
	}
}

func shipCILogsTool() agent.Tool {
	schema := ai.Schema{
		Name:        "ship_ci_logs",
		Description: "Fetch redacted failed GitHub Actions logs for a workflow run ID or the latest failed run on a branch via local gh CLI (read-only)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"run_id": map[string]any{"type": "string", "description": "Optional numeric GitHub Actions workflow run ID"},
				"branch": map[string]any{"type": "string", "description": "Optional branch name to look up the latest failed run"},
			},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema:  schema,
		Replay:  agent.Safe,
		Timeout: 60 * time.Second,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				RunID  string `json:"run_id"`
				Branch string `json:"branch"`
			}
			if strings.TrimSpace(raw) != "" && strings.TrimSpace(raw) != "{}" {
				if err := json.Unmarshal([]byte(raw), &a); err != nil {
					return "", err
				}
			}
			if err := ensureGHAuth(ctx, root); err != nil {
				return "", err
			}
			runID := strings.TrimSpace(a.RunID)
			if runID != "" {
				if !numericIDRegex.MatchString(runID) {
					return "", fmt.Errorf("invalid run_id %q; expected numeric GitHub Actions run ID", runID)
				}
			} else {
				branch := strings.TrimSpace(a.Branch)
				if branch == "" {
					var err error
					branch, err = shipRunCmd(ctx, root, "git", "rev-parse", "--abbrev-ref", "HEAD")
					if err != nil {
						return "", err
					}
				}
				listOut, err := shipRunCmd(ctx, root, "gh", "run", "list", "--branch", branch, "--status", "failure", "--limit", "1", "--json", "databaseId,name,conclusion")
				if err != nil {
					return "", err
				}
				var runs []struct {
					DatabaseID int64 `json:"databaseId"`
				}
				if err := json.Unmarshal([]byte(listOut), &runs); err != nil || len(runs) == 0 || runs[0].DatabaseID <= 0 {
					return "", fmt.Errorf("no failed workflow runs found for branch %q", branch)
				}
				runID = strconv.FormatInt(runs[0].DatabaseID, 10)
			}
			logs, err := shipRunCmd(ctx, root, "gh", "run", "view", runID, "--log-failed")
			if err != nil {
				return "", err
			}
			return formatShellOutput(redactSecrets(logs), 0), nil
		},
	}
}

func shipMergeTool() agent.Tool {
	schema := ai.Schema{
		Name:        "ship_merge",
		Description: "Merge an open, non-draft PR via local gh CLI once CI is green and reviews have no requested changes (never uses --admin or bypasses checks)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pr":            map[string]any{"type": "string", "description": "Optional PR number or branch name"},
				"method":        map[string]any{"type": "string", "enum": []string{"squash", "merge", "rebase"}, "description": "Merge method (default squash)"},
				"delete_branch": map[string]any{"type": "boolean", "description": "Delete remote branch after merge (default true)"},
			},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema:  schema,
		Replay:  agent.Never,
		Timeout: 60 * time.Second,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				PR           string `json:"pr"`
				Method       string `json:"method"`
				DeleteBranch *bool  `json:"delete_branch"`
			}
			if strings.TrimSpace(raw) != "" && strings.TrimSpace(raw) != "{}" {
				if err := json.Unmarshal([]byte(raw), &a); err != nil {
					return "", err
				}
			}
			method := strings.ToLower(strings.TrimSpace(a.Method))
			if method == "" {
				method = "squash"
			}
			switch method {
			case "squash", "merge", "rebase":
			default:
				return "", fmt.Errorf("invalid merge method %q; use squash, merge, or rebase", method)
			}
			deleteBranch := true
			if a.DeleteBranch != nil {
				deleteBranch = *a.DeleteBranch
			}
			if err := ensureGHAuth(ctx, root); err != nil {
				return "", err
			}
			viewArgs := []string{"pr", "view"}
			if pr := strings.TrimSpace(a.PR); pr != "" {
				viewArgs = append(viewArgs, pr)
			}
			viewArgs = append(viewArgs, "--json", "url,number,state,isDraft,mergeable,mergeStateStatus,reviewDecision,headRefName,statusCheckRollup")
			out, err := shipRunCmd(ctx, root, "gh", viewArgs...)
			if err != nil {
				return "", err
			}
			var pr ghPRView
			if err := json.Unmarshal([]byte(out), &pr); err != nil {
				return "", fmt.Errorf("failed to parse gh pr view output: %w", err)
			}
			if strings.ToUpper(strings.TrimSpace(pr.State)) != "OPEN" {
				return "", fmt.Errorf("refusing to merge PR #%d with state %q", pr.Number, pr.State)
			}
			if pr.IsDraft {
				return "", fmt.Errorf("refusing to merge draft PR #%d", pr.Number)
			}
			if strings.ToUpper(strings.TrimSpace(pr.Mergeable)) == "CONFLICTING" {
				return "", fmt.Errorf("refusing to merge PR #%d: merge conflicts present", pr.Number)
			}
			if strings.ToUpper(strings.TrimSpace(pr.ReviewDecision)) == "CHANGES_REQUESTED" {
				return "", fmt.Errorf("refusing to merge PR #%d: changes requested", pr.Number)
			}
			if isProtectedShipBranch(pr.HeadRefName) {
				return "", fmt.Errorf("refusing to merge from protected head branch %q", pr.HeadRefName)
			}
			ciState, _, _ := summarizeCI(pr.StatusCheckRollup)
			if ciState == "failing" || ciState == "pending" {
				return "", fmt.Errorf("refusing to merge PR #%d: ci_state is %q", pr.Number, ciState)
			}
			mergeArgs := []string{"pr", "merge", strconv.Itoa(pr.Number), "--" + method}
			if deleteBranch {
				mergeArgs = append(mergeArgs, "--delete-branch")
			}
			if _, err := shipRunCmd(ctx, root, "gh", mergeArgs...); err != nil {
				return "", err
			}
			b, _ := json.Marshal(map[string]any{
				"merged": true,
				"url":    pr.URL,
				"number": pr.Number,
				"method": method,
				"branch": pr.HeadRefName,
			})
			return string(b), nil
		},
	}
}

func shipBabysitTool() agent.Tool {
	schema := ai.Schema{
		Name:        "ship_babysit",
		Description: "Schedule a delayed inbox wakeup on this session to poll PR CI status and review feedback",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"interval_sec": map[string]any{"type": "integer", "description": "Delay in seconds (60..1800, default 300)"},
				"prompt":       map[string]any{"type": "string", "description": "Optional follow-up instruction"},
			},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Safe,
		Execute: func(context.Context, string, string) (string, error) {
			return "", errors.New("requires durable scheduler")
		},
	}
}
