package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"strings"
	"time"
)

type Document struct {
	Namespace, Key, Value string
	Version               int
}

func (r *Runtime) Get(ctx context.Context, namespace, key string) (d Document, e error) {
	d.Namespace = namespace
	d.Key = key
	e = r.db.QueryRowContext(ctx, "SELECT version,value FROM document WHERE namespace=? AND key=?", namespace, key).Scan(&d.Version, &d.Value)
	return
}

// Put uses optimistic concurrency. Version zero creates a new document.
func (r *Runtime) Put(ctx context.Context, d Document) (int, error) {
	if d.Namespace == "" || d.Key == "" || d.Version < 0 {
		return 0, errors.New("invalid document")
	}
	e := r.tx(ctx, func(t *sql.Tx) error {
		if d.Version == 0 {
			_, e := t.Exec("INSERT INTO document VALUES(?,?,1,?)", d.Namespace, d.Key, d.Value)
			return e
		}
		res, e := t.Exec("UPDATE document SET value=?,version=version+1 WHERE namespace=? AND key=? AND version=?", d.Value, d.Namespace, d.Key, d.Version)
		if e != nil {
			return e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return e
		}
		if n != 1 {
			return errors.New("document conflict")
		}
		return nil
	})
	if e != nil {
		return 0, e
	}
	return d.Version + 1, nil
}

type Task struct {
	ID, Kind, State, Policy, Child, Path string
	Attempt                              int
	Wake                                 int64
	CallID                               string `json:",omitempty"`
	Output                               string `json:",omitempty"`
	Created                              int64  `json:",omitempty"`
	Finished                             int64  `json:",omitempty"`
}
type Change struct {
	Task, Path, Original, Proposed string
	Existed                        bool
}
type SubmissionProfile struct {
	Model, Effort, Mode string
}

type Submission struct {
	Key, Prompt string
	Wake        int64
	Steer       bool
	// Profile, when non-nil, updates the session model, effort and mode in
	// the same transaction as an immediately starting turn. Empty Effort
	// restores default reasoning and empty Mode restores the default mode.
	Profile *SubmissionProfile `json:",omitempty"`
	// Delivery, when non-nil, activates autonomous shipping mode with optional
	// worktree isolation, verification command, and completion gate.
	Delivery *DeliverySpec `json:",omitempty"`
}

func (r *Runtime) Submit(ctx context.Context, id, key, prompt string) (string, error) {
	return r.Schedule(ctx, id, Submission{Key: key, Prompt: prompt})
}
func (r *Runtime) Schedule(ctx context.Context, id string, v Submission) (string, error) {
	if v.Key == "" || len(v.Key) > 256 || strings.TrimSpace(v.Prompt) == "" || len(v.Prompt) > 128<<10 {
		return "", errors.New("invalid key or prompt")
	}
	j := job{Run: rand.Text(), Session: id}
	e := r.tx(ctx, func(t *sql.Tx) error {
		var prev, prompt string
		err := t.QueryRow("SELECT id,prompt FROM run WHERE session=? AND key=? UNION ALL SELECT id,prompt FROM inbox WHERE session=? AND key=? UNION ALL SELECT run,prompt FROM steering WHERE session=? AND key=?", id, v.Key, id, v.Key, id, v.Key).Scan(&prev, &prompt)
		if err == nil {
			if prompt != v.Prompt {
				return errors.New("key reused with different prompt")
			}
			j.Run = prev
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		var active, n int
		if err = t.QueryRow("SELECT count(*) FROM run WHERE session=? AND finished IS NULL", id).Scan(&active); err != nil {
			return err
		}
		if err = t.QueryRow("SELECT count(*) FROM inbox WHERE session=?", id).Scan(&n); err != nil {
			return err
		}
		if n >= 128 {
			return errors.New("session queue full")
		}
		if active > 0 && v.Steer && v.Wake <= time.Now().Unix() {
			if err = t.QueryRow("SELECT id FROM run WHERE session=? AND finished IS NULL", id).Scan(&j.Run); err != nil {
				return err
			}
			var pending int
			if err = t.QueryRow("SELECT count(*) FROM steering WHERE run=? AND consumed=0", j.Run).Scan(&pending); err != nil {
				return err
			}
			if pending >= 32 {
				return errors.New("steering queue full")
			}
			if _, err = t.Exec("INSERT INTO steering(session,key,run,prompt) VALUES(?,?,?,?)", id, v.Key, j.Run, v.Prompt); err != nil {
				return err
			}
			return j.event(t, "submission.steered", v.Prompt)
		}
		if err = j.event(t, "submission.accepted", v.Prompt); err != nil {
			return err
		}
		if active == 0 && v.Wake <= time.Now().Unix() && n == 0 {
			if p := v.Profile; p != nil {
				if err := r.applySubmissionProfile(t, j, id, p); err != nil {
					return err
				}
			}
			if v.Delivery != nil {
				spec, err := normalizeDeliverySpec(v.Delivery)
				if err != nil {
					return err
				}
				return j.beginWithDelivery(t, v.Key, v.Prompt, spec)
			}
			return j.begin(t, v.Key, v.Prompt)
		}
		if _, err = t.Exec("INSERT INTO inbox VALUES(?,?,?,?,?,?)", j.Run, id, v.Key, v.Prompt, v.Wake, v.Steer); err != nil {
			return err
		}
		return j.event(t, "submission.queued", v.Prompt)
	})
	if e == nil {
		r.notify()
	}
	return j.Run, e
}
func (j job) begin(t *sql.Tx, key, prompt string) error {
	if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?,'running')", j.Run, j.Session, key, prompt); e != nil {
		return e
	}
	if e := j.entry(t, ai.Message{Role: "user", Content: prompt}, 0, ""); e != nil {
		return e
	}
	if e := j.event(t, "run.started", ""); e != nil {
		return e
	}
	return j.queue(t, "model", "", agent.Safe)
}

func (j job) beginWithDelivery(t *sql.Tx, key, prompt string, spec DeliverySpec) error {
	if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?,'running')", j.Run, j.Session, key, prompt); e != nil {
		return e
	}
	status := "active"
	if spec.Worktree {
		status = "initializing"
	}
	reqVer := 0
	if spec.RequireVerifier {
		reqVer = 1
	}
	if _, e := t.Exec(`INSERT INTO run_delivery(run, session, autonomy, status, verify_cmd, require_verifier, base_branch, branch, max_gate_retries)
		VALUES(?,?,?,?,?,?,?,?,?)`, j.Run, j.Session, spec.Autonomy, status, spec.VerifyCmd, reqVer, spec.BaseBranch, spec.Branch, spec.MaxGateRetries); e != nil {
		return e
	}
	if e := j.entry(t, ai.Message{Role: "user", Content: prompt}, 0, ""); e != nil {
		return e
	}
	if e := j.event(t, "run.started", ""); e != nil {
		return e
	}
	if spec.Worktree {
		return j.queue(t, "setup", "", agent.Safe)
	}
	return j.queue(t, "model", "", agent.Safe)
}

func (r *Runtime) applySubmissionProfile(t *sql.Tx, j job, id string, p *SubmissionProfile) error {
	var workspace, curModel string
	var curEffort, curMode string
	if err := t.QueryRow("SELECT s.workspace,s.model,coalesce(p.effort,''),coalesce(p.mode,'') FROM session s LEFT JOIN profile p ON p.session=s.id WHERE s.id=?", id).Scan(&workspace, &curModel, &curEffort, &curMode); err != nil {
		return err
	}
	model, effort, mode := p.Model, p.Effort, p.Mode
	if model == "" {
		model = curModel
	}
	if r.workspaceRoot(workspace) == "" || !r.hasModel(model) {
		return errors.New("unknown model")
	}
	switch effort {
	case "", "low", "medium", "high":
	default:
		return errors.New("invalid effort")
	}
	switch mode {
	case "":
		mode = "ask"
	case "ask", "read", "write", "trust":
	default:
		return errors.New("invalid profile mode")
	}
	if model == curModel && effort == curEffort && mode == curMode {
		return nil
	}
	if _, err := t.Exec("UPDATE profile SET effort=?,mode=? WHERE session=?", effort, mode, id); err != nil {
		return err
	}
	if model != curModel {
		if _, err := t.Exec("UPDATE session SET model=? WHERE id=?", model, id); err != nil {
			return err
		}
	}
	return j.event(t, "session.profile", model+"/"+effort+"/"+mode)
}

func promote(t *sql.Tx) error {
	var j job
	var key, prompt string
	e := t.QueryRow("SELECT id,session,key,prompt FROM inbox i WHERE wake<=unixepoch() AND NOT EXISTS(SELECT 1 FROM run r WHERE r.session=i.session AND finished IS NULL) ORDER BY steer DESC,rowid LIMIT 1").Scan(&j.Run, &j.Session, &key, &prompt)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	if _, e = t.Exec("DELETE FROM inbox WHERE id=?", j.Run); e != nil {
		return e
	}
	if strings.HasPrefix(key, "babysit-") {
		var prevRun string
		err := t.QueryRow("SELECT run FROM run_delivery WHERE session=? AND status NOT IN ('shipped','discarded') ORDER BY updated DESC, rowid DESC LIMIT 1", j.Session).Scan(&prevRun)
		if err == nil && prevRun != "" {
			var (
				autonomy, verifyCmd, baseBranch, branch, workdir, commitSHA, prURL, ciStatus, verdict, verdictJSON, verdictFP string
				reqVer, prNumber, maxRetries                                                                                  int
			)
			if qerr := t.QueryRow(`SELECT autonomy, verify_cmd, require_verifier, base_branch, branch, workdir, commit_sha, pr_url, pr_number, ci_status, verdict, verdict_json, verdict_fingerprint, max_gate_retries FROM run_delivery WHERE run=?`, prevRun).
				Scan(&autonomy, &verifyCmd, &reqVer, &baseBranch, &branch, &workdir, &commitSHA, &prURL, &prNumber, &ciStatus, &verdict, &verdictJSON, &verdictFP, &maxRetries); qerr == nil {
				if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status,workdir,branch) VALUES(?,?,?,?,'running',?,?)", j.Run, j.Session, key, prompt, workdir, branch); e != nil {
					return e
				}
				if _, e := t.Exec(`INSERT INTO run_delivery(run, session, autonomy, status, verify_cmd, require_verifier, base_branch, branch, workdir, commit_sha, pr_url, pr_number, ci_status, verdict, verdict_json, verdict_fingerprint, max_gate_retries)
					VALUES(?,?,?,'active',?,?,?,?,?,?,?,?,?,?,?,?,?)`, j.Run, j.Session, autonomy, verifyCmd, reqVer, baseBranch, branch, workdir, commitSHA, prURL, prNumber, ciStatus, verdict, verdictJSON, verdictFP, maxRetries); e != nil {
					return e
				}
				if e := j.entry(t, ai.Message{Role: "user", Content: prompt}, 0, ""); e != nil {
					return e
				}
				if e := j.event(t, "run.started", ""); e != nil {
					return e
				}
				return j.queue(t, "model", "", agent.Safe)
			}
		}
	}
	return j.begin(t, key, prompt)
}
func createSession(t *sql.Tx, id string, s Session) error {
	if _, e := t.Exec("INSERT INTO session(id,workspace,title,model) VALUES(?,?,?,?)", id, s.Workspace, s.Title, s.Model); e != nil {
		return e
	}
	if _, e := t.Exec("INSERT INTO profile VALUES(?,?,?,?)", id, s.Parent, s.Effort, s.Mode); e != nil {
		return e
	}
	return (job{Session: id}).event(t, "session.created", s.Title)
}
func (r *Runtime) Fork(ctx context.Context, id, title string) (string, error) {
	j := job{Session: rand.Text(), Run: rand.Text()}
	e := r.tx(ctx, func(t *sql.Tx) error {
		var s Session
		if e := t.QueryRow(sessions+" WHERE s.id=?", id).Scan(&s.ID, &s.Workspace, &s.Title, &s.Model, &s.Run, &s.Status, &s.Parent, &s.Effort, &s.Mode); e != nil {
			return e
		}
		s.Parent = id
		if s.Mode == "write" || s.Mode == "trust" {
			s.Mode = "ask"
		}
		s.Title = title
		if e := createSession(t, j.Session, s); e != nil {
			return e
		}
		if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status,finished) VALUES(?,?,'fork','','completed',unixepoch())", j.Run, j.Session); e != nil {
			return e
		}
		rows, e := t.Query(`SELECT coalesce(l.body,e.body), e.tokens, e.stop, coalesce(e.kind,'message')
			FROM entry e JOIN run r ON r.id=e.run LEFT JOIN large_output l ON l.entry=e.id
			WHERE e.session=? AND r.status='completed' ORDER BY e.id`, id)
		if e != nil {
			return e
		}
		type copied struct {
			body, stop, kind string
			tokens           int
		}
		var list []copied
		for rows.Next() {
			var c copied
			if e := rows.Scan(&c.body, &c.tokens, &c.stop, &c.kind); e != nil {
				rows.Close()
				return e
			}
			list = append(list, c)
		}
		rows.Close()
		if e := rows.Err(); e != nil {
			return e
		}
		var prevID sql.NullInt64
		prevHash := ""
		for _, c := range list {
			h := computePrefixHash(prevHash, c.kind, c.body)
			res, e := t.Exec("INSERT INTO entry(session,run,body,tokens,stop,parent_id,kind,prefix_hash) VALUES(?,?,?,?,?,?,?,?)", j.Session, j.Run, c.body, c.tokens, c.stop, prevID, c.kind, h)
			if e != nil {
				return e
			}
			newID, e := res.LastInsertId()
			if e != nil {
				return e
			}
			prevID = sql.NullInt64{Int64: newID, Valid: true}
			prevHash = h
		}
		if prevID.Valid {
			if _, e := t.Exec("UPDATE session SET leaf_id=? WHERE id=?", prevID.Int64, j.Session); e != nil {
				return e
			}
		}
		return j.event(t, "session.forked", id)
	})
	return j.Session, e
}
func (r *Runtime) delegateChild(t *sql.Tx, s *step, c ai.Call) error {
	var a struct {
		Prompt   string   `json:"prompt"`
		Role     string   `json:"role"`
		Model    string   `json:"model"`
		Effort   string   `json:"effort"`
		Worktree bool     `json:"worktree"`
		Criteria []string `json:"criteria"`
	}
	if json.Unmarshal([]byte(c.Function.Arguments), &a) != nil || strings.TrimSpace(a.Prompt) == "" || len(a.Prompt) > 128<<10 {
		return s.toolErrorDone(t, c.ID, "error: invalid child prompt")
	}
	var nested int
	if e := t.QueryRow("SELECT count(*) FROM child WHERE session=?", s.Session).Scan(&nested); e != nil {
		return e
	}
	if nested > 0 {
		return s.toolErrorDone(t, c.ID, "error: nested delegation is not allowed; investigate directly using read and bash")
	}
	role := strings.ToLower(strings.TrimSpace(a.Role))
	if role == "" {
		role = "researcher"
	}
	switch role {
	case "researcher", "implementer", "verifier", "reviewer":
	default:
		return s.toolErrorDone(t, c.ID, "error: invalid role; use researcher, implementer, verifier, or reviewer")
	}
	rc := r.roleModel(role)
	model := strings.TrimSpace(a.Model)
	if model == "" {
		model = rc.Model
	}
	if model == "" || !r.hasModel(model) {
		model = s.model
	}
	effort := strings.TrimSpace(a.Effort)
	if effort == "" {
		effort = rc.Effort
	}
	if effort == "" {
		effort = s.effort
	}
	childMode := "read"
	switch role {
	case "verifier":
		// Allows read-only checks and test/build commands in bash sandbox;
		// write/edit/ship_* tools are strictly stripped by roleAllowsTool.
		childMode = "write"
	case "implementer":
		if s.mode == "trust" || s.mode == "write" {
			childMode = "write"
		} else if s.mode == "ask" {
			childMode = "ask"
		}
	}
	prompt := a.Prompt
	if len(a.Criteria) > 0 {
		var b strings.Builder
		b.WriteString(prompt)
		b.WriteString("\n\nExit criteria:\n")
		for _, cr := range a.Criteria {
			if cr = strings.TrimSpace(cr); cr != "" {
				b.WriteString("- " + cr + "\n")
			}
		}
		prompt = b.String()
	}
	j := job{Session: rand.Text(), Run: rand.Text()}
	titlePrefix := "Child · "
	if role != "researcher" {
		titlePrefix = "Child (" + role + ") · "
	}
	runes := []rune(a.Prompt)
	if e := createSession(t, j.Session, Session{Workspace: s.workspace, Title: titlePrefix + string(runes[:min(30, len(runes))]), Parent: s.Session, Model: model, Effort: effort, Mode: childMode}); e != nil {
		return e
	}
	if _, e := t.Exec("INSERT INTO child(task,session,role,workdir,branch) VALUES(?,?,?,?,?)", s.ID, j.Session, role, s.workdir, ""); e != nil {
		return e
	}
	if role == "implementer" && a.Worktree {
		if e := j.beginWithDelivery(t, j.Run, prompt, DeliverySpec{Autonomy: "local", Worktree: true, MaxGateRetries: 1}); e != nil {
			return e
		}
	} else {
		if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status,workdir) VALUES(?,?,?,?,'running',?)", j.Run, j.Session, j.Run, prompt, s.workdir); e != nil {
			return e
		}
		if e := j.entry(t, ai.Message{Role: "user", Content: prompt}, 0, ""); e != nil {
			return e
		}
		if e := j.event(t, "run.started", ""); e != nil {
			return e
		}
		if e := j.queue(t, "model", "", agent.Safe); e != nil {
			return e
		}
	}
	if e := s.event(t, "tool.started", s.input); e != nil {
		return e
	}
	return s.pause(t, "children", "child.started", j.Session)
}
func (j job) resumeParent(t *sql.Tx, state string) error {
	return j.resumeParentWithFingerprint(t, state, "")
}
func (j job) resumeParentWithFingerprint(t *sql.Tx, state, fp string) error {
	var p job
	var raw, role string
	e := t.QueryRow("SELECT t.id,t.run,r.session,t.input,coalesce(c.role,'researcher') FROM child c JOIN task t ON c.task=t.id JOIN run r ON r.id=t.run WHERE c.session=? AND t.state='children'", j.Session).Scan(&p.ID, &p.Run, &p.Session, &raw, &role)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	var call ai.Call
	if e = json.Unmarshal([]byte(raw), &call); e != nil {
		return e
	}
	out := "child " + state
	if state == "completed" {
		if e = t.QueryRow("SELECT json_extract(body,'$.content') FROM entry WHERE run=? AND json_extract(body,'$.role')='assistant' ORDER BY id DESC LIMIT 1", j.Run).Scan(&out); e != nil {
			if e = t.QueryRow("SELECT json_extract(body,'$.content') FROM entry WHERE run=? ORDER BY id DESC LIMIT 1", j.Run).Scan(&out); e != nil {
				return e
			}
		}
	}
	if len(out) > 65536 {
		out = out[:65536]
	}
	if role == "verifier" {
		vv := parseVerificationVerdict(out)
		if state != "completed" {
			vv = VerificationVerdict{Verdict: "fail", Summary: "verifier child " + state, BlockingIssues: []string{"verifier did not complete"}}
		}
		vv.Fingerprint = fp
		vvJSON, _ := json.Marshal(vv)
		_, _ = t.Exec("UPDATE child SET verdict=?, verdict_json=?, fingerprint=? WHERE task=?", vv.Verdict, string(vvJSON), fp, p.ID)
		_, _ = t.Exec("UPDATE run_delivery SET verdict=?, verdict_json=?, verdict_fingerprint=?, updated=unixepoch() WHERE run=?", vv.Verdict, string(vvJSON), fp, p.Run)
		if e = p.event(t, string(VerifyVerdict), string(vvJSON)); e != nil {
			return e
		}
	}
	if e = p.entry(t, ai.Message{Role: "tool", CallID: call.ID, Content: out}, 0, ""); e != nil {
		return e
	}
	if _, e = t.Exec("UPDATE task SET state='done' WHERE id=?", p.ID); e != nil {
		return e
	}
	if _, e = t.Exec("UPDATE run SET status='running' WHERE id=?", p.Run); e != nil {
		return e
	}
	if e = p.event(t, "task.completed", "tool"); e != nil {
		return e
	}
	if e = p.event(t, "child.completed", j.Session); e != nil {
		return e
	}
	return p.event(t, "tool.completed", out)
}
func (v *Snapshot) details(t *sql.Tx) error {
	rows, e := t.Query(`SELECT t.id,t.kind,t.state,t.policy,t.attempt,coalesce(c.session,''),coalesce(k.path,''),coalesce(y.wake,0),CASE WHEN t.kind='tool' AND json_valid(t.input) THEN coalesce(json_extract(t.input,'$.id'),'') ELSE '' END,CASE WHEN c.session IS NOT NULL THEN coalesce((SELECT r.created FROM run r WHERE r.session=c.session ORDER BY r.rowid DESC LIMIT 1),0) ELSE 0 END,CASE WHEN c.session IS NOT NULL THEN coalesce((SELECT r.finished FROM run r WHERE r.session=c.session ORDER BY r.rowid DESC LIMIT 1),0) ELSE 0 END FROM task t LEFT JOIN child c ON c.task=t.id LEFT JOIN checkpoint k ON k.task=t.id LEFT JOIN retry y ON y.task=t.id WHERE t.run=? UNION ALL SELECT id,'submission',CASE WHEN wake>unixepoch() THEN 'sleeping' ELSE 'pending' END,'safe',0,'','',wake,'',0,0 FROM inbox WHERE session=?`, v.Session.Run, v.Session.ID)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var a Task
		if e = rows.Scan(&a.ID, &a.Kind, &a.State, &a.Policy, &a.Attempt, &a.Child, &a.Path, &a.Wake, &a.CallID, &a.Created, &a.Finished); e != nil {
			return e
		}
		v.Tasks = append(v.Tasks, a)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for i := range v.Tasks {
		if v.Tasks[i].Kind == "tool" && v.Tasks[i].State == "running" {
			var out string
			if e = t.QueryRow("SELECT coalesce(group_concat(data,'' ORDER BY seq),'') FROM event WHERE task=? AND kind='tool.output'", v.Tasks[i].ID).Scan(&out); e != nil {
				return e
			}
			v.Tasks[i].Output = trimTailUTF8(out, 16384)
		}
	}
	if e = t.QueryRow("SELECT coalesce(sum(a.input),0),coalesce(sum(a.output),0),coalesce(sum(a.cost),0),coalesce(sum(a.cached_input),0) FROM accounting a JOIN task t ON t.id=a.task WHERE t.run=?", v.Session.Run).Scan(&v.Usage.Input, &v.Usage.Output, &v.Usage.CostUSD, &v.Usage.CachedInput); e != nil {
		return e
	}
	var d Change
	e = t.QueryRow("SELECT k.task,k.path,k.original,k.proposed,k.existed FROM checkpoint k JOIN task t ON t.id=k.task WHERE t.run=? ORDER BY t.rowid DESC LIMIT 1", v.Session.Run).Scan(&d.Task, &d.Path, &d.Original, &d.Proposed, &d.Existed)
	if v.Session.Run != "" {
		if plan, pe := loadRunPlanTx(t, v.Session.Run); pe == nil {
			v.Plan = plan
		}
		if deliv, _, de := loadDeliveryTx(t, v.Session.Run); de == nil {
			v.Delivery = deliv
		}
	}
	if e == sql.ErrNoRows {
		return nil
	}
	if e == nil {
		v.Change = &d
	}
	return e
}

func trimTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && (s[start]&0xc0) == 0x80 {
		start++
	}
	return s[start:]
}

// Insert steering only at a model boundary, after all outstanding tool results.
func (s step) steer(t *sql.Tx) error {
	rows, e := t.Query("SELECT prompt FROM steering WHERE run=? AND consumed=0 ORDER BY rowid", s.Run)
	if e != nil {
		return e
	}
	defer rows.Close()
	var messages []string
	for rows.Next() {
		var p string
		if e = rows.Scan(&p); e != nil {
			return e
		}
		messages = append(messages, p)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for _, p := range messages {
		if e = s.entry(t, ai.Message{Role: "user", Content: p}, 0, ""); e != nil {
			return e
		}
	}
	if len(messages) > 0 {
		_, e = t.Exec("UPDATE steering SET consumed=1 WHERE run=?", s.Run)
	}
	return e
}
