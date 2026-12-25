package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

// DeliverySpec configures autonomous shipping behavior for a submission.
type DeliverySpec struct {
	Autonomy        string `json:"autonomy,omitempty"`        // "", "local", "pr", "autopilot"
	VerifyCmd       string `json:"verifyCmd,omitempty"`       // optional shell verification command
	RequireVerifier bool   `json:"requireVerifier,omitempty"` // require fresh verifier child PASS
	Worktree        bool   `json:"worktree,omitempty"`        // isolate run in git worktree
	BaseBranch      string `json:"baseBranch,omitempty"`
	Branch          string `json:"branch,omitempty"`
	MaxGateRetries  int    `json:"maxGateRetries,omitempty"` // default 3
}

// PlanStep is one structured step tracked by update_plan.
type PlanStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"` // "pending", "in_progress", "done", "blocked"
	Note   string `json:"note,omitempty"`
}

// RunPlan stores the active run's playbook plan and exit criteria.
type RunPlan struct {
	RunID        string     `json:"runId,omitempty"`
	Playbook     string     `json:"playbook,omitempty"`
	Goal         string     `json:"goal,omitempty"`
	ExitCriteria []string   `json:"exitCriteria,omitempty"`
	Steps        []PlanStep `json:"steps,omitempty"`
	Updated      int64      `json:"updated,omitempty"`
}

// VerificationCheck records one discrete check from a verifier or completion gate.
type VerificationCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

// VerificationVerdict is the structured outcome emitted by a verifier or gate.
type VerificationVerdict struct {
	Verdict        string              `json:"verdict"` // "pass" or "fail"
	Summary        string              `json:"summary,omitempty"`
	Checks         []VerificationCheck `json:"checks,omitempty"`
	BlockingIssues []string            `json:"blocking_issues,omitempty"`
	Fingerprint    string              `json:"fingerprint,omitempty"`
}

// DeliveryView exposes the persisted autonomous delivery state of a run.
type DeliveryView struct {
	RunID           string               `json:"runId"`
	SessionID       string               `json:"sessionId"`
	Autonomy        string               `json:"autonomy"`
	Status          string               `json:"status"` // "initializing", "active", "ready", "shipped", "blocked", "discarded"
	VerifyCmd       string               `json:"verifyCmd,omitempty"`
	RequireVerifier bool                 `json:"requireVerifier,omitempty"`
	BaseBranch      string               `json:"baseBranch,omitempty"`
	Branch          string               `json:"branch,omitempty"`
	Workdir         string               `json:"workdir,omitempty"`
	CommitSHA       string               `json:"commitSha,omitempty"`
	PRURL           string               `json:"prUrl,omitempty"`
	PRNumber        int                  `json:"prNumber,omitempty"`
	CIStatus        string               `json:"ciStatus,omitempty"`
	Verdict         string               `json:"verdict,omitempty"`
	VerdictDetail   *VerificationVerdict `json:"verdictDetail,omitempty"`
	GateAttempts    int                  `json:"gateAttempts,omitempty"`
	MaxGateRetries  int                  `json:"maxGateRetries,omitempty"`
	Error           string               `json:"error,omitempty"`
	Updated         int64                `json:"updated,omitempty"`
}

func normalizeDeliverySpec(in *DeliverySpec) (DeliverySpec, error) {
	var out DeliverySpec
	if in == nil {
		return out, nil
	}
	out = *in
	out.Autonomy = strings.ToLower(strings.TrimSpace(out.Autonomy))
	switch out.Autonomy {
	case "":
		out.Autonomy = "autopilot"
	case "local", "pr", "autopilot":
	default:
		return out, errors.New("invalid delivery autonomy: use autopilot, pr, or local")
	}
	out.VerifyCmd = strings.TrimSpace(out.VerifyCmd)
	out.BaseBranch = strings.TrimSpace(out.BaseBranch)
	out.Branch = strings.TrimSpace(out.Branch)
	if out.MaxGateRetries <= 0 {
		out.MaxGateRetries = 3
	}
	if out.MaxGateRetries > 10 {
		out.MaxGateRetries = 10
	}
	return out, nil
}

func (r *Runtime) effectiveWorkdir(workspace, runWorkdir string) string {
	if strings.TrimSpace(runWorkdir) != "" {
		return runWorkdir
	}
	return r.workspaceRoot(workspace)
}

func (s *step) savePlan(t *sql.Tx, c ai.Call) error {
	var in struct {
		Playbook     string     `json:"playbook"`
		Goal         string     `json:"goal"`
		ExitCriteria []string   `json:"exit_criteria"`
		Steps        []PlanStep `json:"steps"`
	}
	if err := json.Unmarshal([]byte(c.Function.Arguments), &in); err != nil {
		return s.toolErrorDone(t, c.ID, "error: invalid update_plan arguments: "+err.Error())
	}
	if len(in.Steps) == 0 {
		return s.toolErrorDone(t, c.ID, "error: update_plan requires at least one step")
	}
	doneCount := 0
	for i := range in.Steps {
		st := &in.Steps[i]
		st.ID = strings.TrimSpace(st.ID)
		st.Title = strings.TrimSpace(st.Title)
		st.Status = strings.ToLower(strings.TrimSpace(st.Status))
		if st.ID == "" || st.Title == "" {
			return s.toolErrorDone(t, c.ID, fmt.Sprintf("error: step %d requires id and title", i+1))
		}
		switch st.Status {
		case "pending", "in_progress", "done", "blocked":
		default:
			return s.toolErrorDone(t, c.ID, fmt.Sprintf("error: invalid status %q for step %s", st.Status, st.ID))
		}
		if st.Status == "done" {
			doneCount++
		}
	}
	criteriaB, _ := json.Marshal(in.ExitCriteria)
	stepsB, _ := json.Marshal(in.Steps)
	if _, err := t.Exec(`INSERT INTO run_plan(run, playbook, goal, criteria_json, steps_json, updated)
		VALUES(?,?,?,?,?,unixepoch())
		ON CONFLICT(run) DO UPDATE SET playbook=excluded.playbook, goal=excluded.goal, criteria_json=excluded.criteria_json, steps_json=excluded.steps_json, updated=unixepoch()`,
		s.Run, strings.TrimSpace(in.Playbook), strings.TrimSpace(in.Goal), string(criteriaB), string(stepsB)); err != nil {
		return err
	}
	planPayload, _ := json.Marshal(RunPlan{
		RunID:        s.Run,
		Playbook:     strings.TrimSpace(in.Playbook),
		Goal:         strings.TrimSpace(in.Goal),
		ExitCriteria: in.ExitCriteria,
		Steps:        in.Steps,
		Updated:      time.Now().Unix(),
	})
	if err := s.event(t, string(PlanUpdated), string(planPayload)); err != nil {
		return err
	}
	msg := fmt.Sprintf("plan updated: %d/%d steps done", doneCount, len(in.Steps))
	if _, err := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); err != nil {
		return err
	}
	if err := s.entry(t, ai.Message{Role: "tool", CallID: c.ID, Content: msg}, 0, ""); err != nil {
		return err
	}
	if err := s.event(t, "tool.completed", msg); err != nil {
		return err
	}
	return s.event(t, "task.completed", "tool")
}

func (s *step) scheduleBabysit(t *sql.Tx, c ai.Call) error {
	var in struct {
		IntervalSec int    `json:"interval_sec"`
		Prompt      string `json:"prompt"`
	}
	_ = json.Unmarshal([]byte(c.Function.Arguments), &in)
	interval := in.IntervalSec
	if interval <= 0 {
		interval = 300
	}
	if interval < 60 {
		interval = 60
	}
	if interval > 1800 {
		interval = 1800
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		prompt = "Run ship_ci_status to check the PR CI status and review feedback. Follow @skills/babysit/SKILL.md."
	}
	wake := time.Now().Unix() + int64(interval)
	id := rand.Text()
	key := "babysit-" + id
	if _, err := t.Exec("INSERT INTO inbox(id,session,key,prompt,wake,steer) VALUES(?,?,?,?,?,0)", id, s.Session, key, prompt, wake); err != nil {
		return err
	}
	if err := s.event(t, "submission.queued", prompt); err != nil {
		return err
	}
	msg := fmt.Sprintf("scheduled babysit check in %ds", interval)
	if _, err := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); err != nil {
		return err
	}
	if err := s.entry(t, ai.Message{Role: "tool", CallID: c.ID, Content: msg}, 0, ""); err != nil {
		return err
	}
	if err := s.event(t, "tool.completed", msg); err != nil {
		return err
	}
	return s.event(t, "task.completed", "tool")
}

func (s *step) toolErrorDone(t *sql.Tx, callID, msg string) error {
	if _, err := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); err != nil {
		return err
	}
	if err := s.entry(t, ai.Message{Role: "tool", CallID: callID, Content: msg}, 0, ""); err != nil {
		return err
	}
	if err := s.event(t, "tool.failed", msg); err != nil {
		return err
	}
	return s.event(t, "task.completed", "tool")
}

func loadRunPlanTx(t *sql.Tx, runID string) (*RunPlan, error) {
	if runID == "" {
		return nil, nil
	}
	var p RunPlan
	var criteriaRaw, stepsRaw string
	err := t.QueryRow("SELECT run, playbook, goal, criteria_json, steps_json, updated FROM run_plan WHERE run=?", runID).
		Scan(&p.RunID, &p.Playbook, &p.Goal, &criteriaRaw, &stepsRaw, &p.Updated)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(criteriaRaw), &p.ExitCriteria)
	_ = json.Unmarshal([]byte(stepsRaw), &p.Steps)
	return &p, nil
}

func loadDeliveryTx(t *sql.Tx, runID string) (*DeliveryView, string, error) {
	if runID == "" {
		return nil, "", nil
	}
	var d DeliveryView
	var reqVer int
	var verdictRaw, fp string
	err := t.QueryRow(`SELECT run, session, autonomy, status, verify_cmd, require_verifier, base_branch, branch, workdir,
		commit_sha, pr_url, pr_number, ci_status, verdict, verdict_json, verdict_fingerprint, gate_attempts, max_gate_retries, error, updated
		FROM run_delivery WHERE run=?`, runID).
		Scan(&d.RunID, &d.SessionID, &d.Autonomy, &d.Status, &d.VerifyCmd, &reqVer, &d.BaseBranch, &d.Branch, &d.Workdir,
			&d.CommitSHA, &d.PRURL, &d.PRNumber, &d.CIStatus, &d.Verdict, &verdictRaw, &fp, &d.GateAttempts, &d.MaxGateRetries, &d.Error, &d.Updated)
	if err == sql.ErrNoRows {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	d.RequireVerifier = reqVer != 0
	if verdictRaw != "" {
		var vv VerificationVerdict
		if json.Unmarshal([]byte(verdictRaw), &vv) == nil {
			d.VerdictDetail = &vv
		}
	}
	return &d, fp, nil
}

func parseVerificationVerdict(raw string) VerificationVerdict {
	trimmed := strings.TrimSpace(raw)
	candidate := trimmed
	if idx := strings.LastIndex(trimmed, "```json"); idx >= 0 {
		rest := trimmed[idx+len("```json"):]
		if end := strings.Index(rest, "```"); end >= 0 {
			candidate = strings.TrimSpace(rest[:end])
		}
	} else if start := strings.LastIndex(trimmed, "{"); start >= 0 {
		if end := strings.LastIndex(trimmed, "}"); end > start {
			candidate = strings.TrimSpace(trimmed[start : end+1])
		}
	}
	var parsed VerificationVerdict
	if err := json.Unmarshal([]byte(candidate), &parsed); err != nil {
		return VerificationVerdict{
			Verdict:        "fail",
			Summary:        "verifier did not return valid JSON verdict",
			BlockingIssues: []string{"invalid verifier verdict JSON"},
		}
	}
	parsed.Verdict = strings.ToLower(strings.TrimSpace(parsed.Verdict))
	if parsed.Verdict != "pass" {
		parsed.Verdict = "fail"
	}
	return parsed
}

func (r *Runtime) runSetupWorktree(ctx context.Context, s step) error {
	var baseBranch, branchName string
	err := r.tx(ctx, func(t *sql.Tx) error {
		return t.QueryRow("SELECT base_branch, branch FROM run_delivery WHERE run=?", s.Run).Scan(&baseBranch, &branchName)
	})
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	repoRoot := r.workspaceRoot(s.workspace)
	wtDir, branch, base, wtErr := createWorktree(ctx, repoRoot, s.Run, baseBranch, branchName)
	return r.tx(ctx, func(t *sql.Tx) error {
		var state string
		if e := t.QueryRow("SELECT state FROM task WHERE id=?", s.ID).Scan(&state); e != nil || state != "running" {
			return e
		}
		if wtErr != nil {
			_, _ = t.Exec("UPDATE run_delivery SET status='blocked', error=?, updated=unixepoch() WHERE run=?", wtErr.Error(), s.Run)
			return s.finish(t, "failed", "worktree setup failed: "+wtErr.Error())
		}
		if _, e := t.Exec("UPDATE run SET workdir=?, branch=? WHERE id=?", wtDir, branch, s.Run); e != nil {
			return e
		}
		if _, e := t.Exec("UPDATE run_delivery SET workdir=?, branch=?, base_branch=?, status='active', updated=unixepoch() WHERE run=?", wtDir, branch, base, s.Run); e != nil {
			return e
		}
		payload, _ := json.Marshal(map[string]string{"workdir": wtDir, "branch": branch, "baseBranch": base})
		if e := s.event(t, string(WorktreeCreated), string(payload)); e != nil {
			return e
		}
		if _, e := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); e != nil {
			return e
		}
		if e := s.event(t, "task.completed", "setup"); e != nil {
			return e
		}
		return s.queue(t, "model", "", agent.Safe)
	})
}

func (r *Runtime) runCompletionGate(ctx context.Context, s step) error {
	var (
		delivery *DeliveryView
		plan     *RunPlan
		verFP    string
	)
	err := r.tx(ctx, func(t *sql.Tx) error {
		var e error
		delivery, verFP, e = loadDeliveryTx(t, s.Run)
		if e != nil {
			return e
		}
		plan, e = loadRunPlanTx(t, s.Run)
		if e != nil {
			return e
		}
		return s.event(t, string(VerifyStarted), "completion gate")
	})
	if err != nil {
		return err
	}
	if delivery == nil {
		return r.tx(ctx, func(t *sql.Tx) error {
			if _, e := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); e != nil {
				return e
			}
			return s.finish(t, "completed", "")
		})
	}

	workdir := r.effectiveWorkdir(s.workspace, delivery.Workdir)
	if workdir == "" {
		workdir = r.effectiveWorkdir(s.workspace, s.workdir)
	}
	var checks []VerificationCheck
	var failures []string

	if plan != nil && len(plan.Steps) > 0 {
		var incomplete []string
		for _, st := range plan.Steps {
			if st.Status != "done" {
				incomplete = append(incomplete, fmt.Sprintf("%s (%s)", st.ID, st.Status))
			}
		}
		if len(incomplete) > 0 {
			msg := "incomplete plan steps: " + strings.Join(incomplete, ", ")
			checks = append(checks, VerificationCheck{Name: "plan", Passed: false, Detail: msg})
			failures = append(failures, msg)
		} else {
			checks = append(checks, VerificationCheck{Name: "plan", Passed: true, Detail: fmt.Sprintf("%d/%d steps done", len(plan.Steps), len(plan.Steps))})
		}
	}

	if delivery.VerifyCmd != "" {
		bash := tools.Bash()
		args, _ := json.Marshal(map[string]any{"command": delivery.VerifyCmd, "timeout": 120})
		out, execErr := bash.Stream(ctx, workdir, string(args), nil)
		if execErr != nil {
			msg := "verify command error: " + execErr.Error()
			checks = append(checks, VerificationCheck{Name: delivery.VerifyCmd, Passed: false, Detail: msg})
			failures = append(failures, msg)
		} else if strings.HasPrefix(out, "error:") {
			if len(out) > 1500 {
				out = out[len(out)-1500:]
			}
			checks = append(checks, VerificationCheck{Name: delivery.VerifyCmd, Passed: false, Detail: out})
			failures = append(failures, "verify command failed: "+out)
		} else {
			detail := strings.TrimSpace(out)
			if len(detail) > 300 {
				detail = detail[len(detail)-300:]
			}
			checks = append(checks, VerificationCheck{Name: delivery.VerifyCmd, Passed: true, Detail: detail})
		}
	}

	curFP := workspaceFingerprint(ctx, workdir)
	if delivery.RequireVerifier {
		switch {
		case delivery.Verdict == "":
			msg := `independent verifier pass required; call delegate with role="verifier" before completing`
			checks = append(checks, VerificationCheck{Name: "verifier", Passed: false, Detail: msg})
			failures = append(failures, msg)
		case delivery.Verdict != "pass":
			msg := "latest independent verifier verdict is fail"
			checks = append(checks, VerificationCheck{Name: "verifier", Passed: false, Detail: msg})
			failures = append(failures, msg)
		case verFP == "" || verFP != curFP:
			msg := "workspace changed after last verifier PASS; re-run delegate with role=\"verifier\""
			checks = append(checks, VerificationCheck{Name: "verifier", Passed: false, Detail: msg})
			failures = append(failures, msg)
		default:
			checks = append(checks, VerificationCheck{Name: "verifier", Passed: true, Detail: "fresh verifier PASS matches current workspace"})
		}
	}

	if delivery.Autonomy == "pr" && delivery.PRURL == "" {
		msg := "autonomy=pr requires pushing the branch and opening a PR with ship_pr after verification"
		checks = append(checks, VerificationCheck{Name: "pr", Passed: false, Detail: msg})
		failures = append(failures, msg)
	}
	if delivery.Autonomy == "autopilot" && delivery.Status != "shipped" && delivery.CIStatus != "merged" {
		if delivery.PRURL == "" {
			msg := "autonomy=autopilot requires pushing the branch and opening a PR with ship_pr after verification"
			checks = append(checks, VerificationCheck{Name: "pr", Passed: false, Detail: msg})
			failures = append(failures, msg)
		} else {
			var pendingBabysit int
			_ = r.tx(ctx, func(t *sql.Tx) error {
				return t.QueryRow("SELECT count(*) FROM inbox WHERE session=? AND key LIKE 'babysit-%'", s.Session).Scan(&pendingBabysit)
			})
			if pendingBabysit == 0 {
				msg := "autonomy=autopilot requires checking CI with ship_ci_status and either merging via ship_merge (when green) or scheduling a follow-up check via ship_babysit (while checks are pending)"
				checks = append(checks, VerificationCheck{Name: "autopilot", Passed: false, Detail: msg})
				failures = append(failures, msg)
			} else {
				checks = append(checks, VerificationCheck{Name: "autopilot", Passed: true, Detail: "babysit wakeup scheduled"})
			}
		}
	}

	passed := len(failures) == 0
	verdictStr := "pass"
	summary := "all completion gate checks passed"
	if !passed {
		verdictStr = "fail"
		summary = strings.Join(failures, "; ")
	}
	vv := VerificationVerdict{
		Verdict:        verdictStr,
		Summary:        summary,
		Checks:         checks,
		BlockingIssues: failures,
		Fingerprint:    curFP,
	}
	vvJSON, _ := json.Marshal(vv)

	return r.tx(ctx, func(t *sql.Tx) error {
		var state string
		if e := t.QueryRow("SELECT state FROM task WHERE id=?", s.ID).Scan(&state); e != nil || state != "running" {
			return e
		}
		if e := s.event(t, string(VerifyVerdict), string(vvJSON)); e != nil {
			return e
		}
		if _, e := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); e != nil {
			return e
		}
		if e := s.event(t, "task.completed", "gate"); e != nil {
			return e
		}
		if passed {
			nextStatus := delivery.Status
			if nextStatus != "shipped" {
				nextStatus = "ready"
			}
			if _, e := t.Exec("UPDATE run_delivery SET status=?, verdict='pass', verdict_json=?, verdict_fingerprint=?, error='', updated=unixepoch() WHERE run=?", nextStatus, string(vvJSON), curFP, s.Run); e != nil {
				return e
			}
			if e := s.event(t, string(DeliveryReady), string(vvJSON)); e != nil {
				return e
			}
			return s.finish(t, "completed", "")
		}
		nextAttempts := delivery.GateAttempts + 1
		var turns int
		_ = t.QueryRow("SELECT count(*) FROM task WHERE run=? AND kind='model'", s.Run).Scan(&turns)
		if nextAttempts > delivery.MaxGateRetries || turns >= r.maxTurns(s.isChild) {
			errMsg := "completion gate blocked: " + summary
			if len(errMsg) > 1000 {
				errMsg = errMsg[:1000]
			}
			_, _ = t.Exec("UPDATE run_delivery SET status='blocked', gate_attempts=?, verdict='fail', verdict_json=?, verdict_fingerprint=?, error=?, updated=unixepoch() WHERE run=?", nextAttempts, string(vvJSON), curFP, errMsg, s.Run)
			return s.finish(t, "failed", errMsg)
		}
		if _, e := t.Exec("UPDATE run_delivery SET gate_attempts=?, updated=unixepoch() WHERE run=?", nextAttempts, s.Run); e != nil {
			return e
		}
		feedback := fmt.Sprintf("[Completion Gate %d/%d FAILED — do not claim completion yet]\nFix every blocking issue below and verify again:\n- %s",
			nextAttempts, delivery.MaxGateRetries, strings.Join(failures, "\n- "))
		if e := s.entry(t, ai.Message{Role: "user", Content: feedback}, 0, ""); e != nil {
			return e
		}
		return s.queue(t, "model", "", agent.Safe)
	})
}

func (r *Runtime) recordShipResultTx(t *sql.Tx, s step, toolName, content string) {
	if strings.HasPrefix(content, "error:") {
		return
	}
	var res struct {
		SHA     string `json:"sha"`
		Branch  string `json:"branch"`
		URL     string `json:"url"`
		Number  int    `json:"number"`
		State   string `json:"state"`
		CIState string `json:"ci_state"`
		Merged  bool   `json:"merged"`
	}
	if json.Unmarshal([]byte(content), &res) != nil {
		return
	}
	switch toolName {
	case "ship_commit":
		if res.SHA != "" {
			_, _ = t.Exec("UPDATE run_delivery SET commit_sha=?, branch=CASE WHEN ?!='' THEN ? ELSE branch END, updated=unixepoch() WHERE run=?", res.SHA, res.Branch, res.Branch, s.Run)
		}
	case "ship_pr":
		if res.URL != "" {
			_, _ = t.Exec("UPDATE run_delivery SET pr_url=?, pr_number=?, commit_sha=CASE WHEN ?!='' THEN ? ELSE commit_sha END, updated=unixepoch() WHERE run=?", res.URL, res.Number, res.SHA, res.SHA, s.Run)
			_ = s.event(t, string(DeliveryShipped), content)
		}
	case "ship_ci_status":
		ci := res.CIState
		if ci == "" {
			ci = res.State
		}
		if ci != "" {
			_, _ = t.Exec("UPDATE run_delivery SET ci_status=?, updated=unixepoch() WHERE run=?", ci, s.Run)
		}
	case "ship_merge":
		if res.Merged {
			_, _ = t.Exec("UPDATE run_delivery SET status='shipped', ci_status='merged', updated=unixepoch() WHERE run=?", s.Run)
			_ = s.event(t, string(DeliveryShipped), content)
		}
	}
}

// Delivery returns the latest delivery view for a session.
func (r *Runtime) Delivery(ctx context.Context, sessionID string) (DeliveryView, error) {
	var out DeliveryView
	err := r.tx(ctx, func(t *sql.Tx) error {
		var runID string
		if e := t.QueryRow("SELECT run FROM run_delivery WHERE session=? ORDER BY updated DESC, rowid DESC LIMIT 1", sessionID).Scan(&runID); e != nil {
			return e
		}
		d, _, e := loadDeliveryTx(t, runID)
		if e != nil {
			return e
		}
		if d == nil {
			return sql.ErrNoRows
		}
		out = *d
		return nil
	})
	return out, err
}

// LandDelivery merges the session's latest isolated worktree branch back into its
// base branch and cleans up the worktree (git operations run strictly outside SQLite tx).
func (r *Runtime) LandDelivery(ctx context.Context, sessionID string) (DeliveryView, error) {
	var (
		d         DeliveryView
		workspace string
	)
	err := r.tx(ctx, func(t *sql.Tx) error {
		var runID string
		if e := t.QueryRow("SELECT run FROM run_delivery WHERE session=? ORDER BY updated DESC, rowid DESC LIMIT 1", sessionID).Scan(&runID); e != nil {
			return e
		}
		view, _, e := loadDeliveryTx(t, runID)
		if e != nil {
			return e
		}
		if view == nil {
			return sql.ErrNoRows
		}
		d = *view
		return t.QueryRow("SELECT workspace FROM session WHERE id=?", sessionID).Scan(&workspace)
	})
	if err != nil {
		return DeliveryView{}, err
	}
	if d.Workdir == "" || d.Branch == "" {
		return DeliveryView{}, errors.New("no isolated worktree to land")
	}
	repoRoot := r.workspaceRoot(workspace)
	sha, err := landWorktree(ctx, repoRoot, d.Workdir, d.Branch, d.BaseBranch)
	if err != nil {
		return DeliveryView{}, err
	}
	j := job{Session: sessionID, Run: d.RunID}
	err = r.tx(ctx, func(t *sql.Tx) error {
		if _, e := t.Exec("UPDATE run_delivery SET status='shipped', commit_sha=?, workdir='', error='', updated=unixepoch() WHERE run=?", sha, d.RunID); e != nil {
			return e
		}
		_ = j.event(t, string(WorktreeCleaned), d.Branch)
		_ = j.event(t, string(DeliveryShipped), sha)
		d.Status = "shipped"
		d.CommitSHA = sha
		d.Workdir = ""
		return nil
	})
	return d, err
}

// DiscardDelivery removes the session's isolated worktree and branch without merging.
func (r *Runtime) DiscardDelivery(ctx context.Context, sessionID string) error {
	var (
		d         DeliveryView
		workspace string
	)
	err := r.tx(ctx, func(t *sql.Tx) error {
		var runID string
		if e := t.QueryRow("SELECT run FROM run_delivery WHERE session=? ORDER BY updated DESC, rowid DESC LIMIT 1", sessionID).Scan(&runID); e != nil {
			return e
		}
		view, _, e := loadDeliveryTx(t, runID)
		if e != nil {
			return e
		}
		if view == nil {
			return sql.ErrNoRows
		}
		d = *view
		return t.QueryRow("SELECT workspace FROM session WHERE id=?", sessionID).Scan(&workspace)
	})
	if err != nil {
		return err
	}
	if d.Workdir != "" || d.Branch != "" {
		if err := discardWorktree(ctx, r.workspaceRoot(workspace), d.Workdir, d.Branch); err != nil {
			return err
		}
	}
	j := job{Session: sessionID, Run: d.RunID}
	return r.tx(ctx, func(t *sql.Tx) error {
		if _, e := t.Exec("UPDATE run_delivery SET status='discarded', workdir='', updated=unixepoch() WHERE run=?", d.RunID); e != nil {
			return e
		}
		return j.event(t, string(WorktreeCleaned), "discarded:"+d.Branch)
	})
}

func isMutatingTool(name string) bool {
	return name == "write" || name == "edit" || (strings.HasPrefix(name, "ship_") && name != "ship_ci_status" && name != "ship_ci_logs")
}

func roleAllowsTool(role, toolName string) bool {
	switch role {
	case "", "researcher", "reviewer":
		if toolName == "delegate" || toolName == "update_plan" {
			return false
		}
		return !isMutatingTool(toolName)
	case "verifier":
		if toolName == "delegate" || toolName == "update_plan" {
			return false
		}
		return !isMutatingTool(toolName)
	case "implementer":
		if toolName == "delegate" || toolName == "update_plan" || strings.HasPrefix(toolName, "ship_") {
			return false
		}
		return true
	default:
		return false
	}
}
