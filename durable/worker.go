package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
	"io"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"
)

type step struct {
	forceCompact      bool
	manualCompact     bool
	pins              []string
	groups            map[string]bool
	mode, effort      string
	preparing         bool
	attempt           int
	isChild           bool
	childRole         string
	childReadOnly     *bool
	childMaxTurns     int
	modelTurn         int
	leafID            int64
	anchorID          int64
	cacheKey          string
	cacheAnchors      []int
	estTokens         int
	branchEntries     int
	epochStart        int
	runLoopRepeat     int
	runReadOnlyStreak int
	job
	kind, input, model, workspace, workdir string
	userIntent                             string
	policy                                 agent.Policy
	approved                               int
	entries                                []Entry
	messages                               []ai.Message
}

const (
	defaultMainMaxTurns  = agent.DefaultMaxTurns
	defaultChildMaxTurns = 12
)

func (r *Runtime) maxTurnsForStep(s step) int {
	if s.isChild {
		if s.childMaxTurns > 0 {
			return s.childMaxTurns
		}
		if r.cfg.ChildMaxTurns > 0 {
			return r.cfg.ChildMaxTurns
		}
		if spec, ok := resolveBuiltinSubagent(s.childRole); ok && spec.MaxTurns > 0 {
			return spec.MaxTurns
		}
		return defaultChildMaxTurns
	}
	return r.maxTurns(false)
}

func (r *Runtime) loadOptionalStepState(t *sql.Tx, s *step) error {
	if _, ok := r.cfg.Engine.Tools["tools_search"]; ok {
		s.groups = map[string]bool{}
		rows, err := t.Query("SELECT DISTINCT data FROM event WHERE run=? AND kind='tools.loaded'", s.Run)
		if err != nil {
			return err
		}
		for rows.Next() {
			var g string
			if err := rows.Scan(&g); err != nil {
				rows.Close()
				return err
			}
			s.groups[g] = true
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	if _, ok := r.cfg.Engine.Tools["context"]; ok {
		if e := t.QueryRow("SELECT EXISTS(SELECT 1 FROM event WHERE run=? AND kind='context.compact' AND seq>coalesce((SELECT max(seq) FROM event WHERE run=? AND kind='context.compacted'),0))", s.Run, s.Run).Scan(&s.forceCompact); e != nil {
			return e
		}
		s.manualCompact = s.forceCompact
		rows, err := t.Query("SELECT data FROM event WHERE session=? AND kind='context.pin' ORDER BY seq DESC LIMIT 16", s.Session)
		if err != nil {
			return err
		}
		seenPins := map[string]bool{}
		for rows.Next() {
			var text string
			if err := rows.Scan(&text); err != nil {
				rows.Close()
				return err
			}
			text = strings.TrimSpace(text)
			if text == "" || seenPins[text] {
				continue
			}
			seenPins[text] = true
			s.pins = append(s.pins, text)
			if len(s.pins) >= 8 {
				break
			}
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for i, j := 0, len(s.pins)-1; i < j; i, j = i+1, j-1 {
			s.pins[i], s.pins[j] = s.pins[j], s.pins[i]
		}
	}
	return nil
}

func (r *Runtime) maxTurns(isChild bool) int {
	if isChild {
		if r.cfg.ChildMaxTurns > 0 {
			return r.cfg.ChildMaxTurns
		}
		return defaultChildMaxTurns
	}
	r.settingsMu.RLock()
	mt := r.settings.MaxTurns
	r.settingsMu.RUnlock()
	if mt > 0 {
		return mt
	}
	return defaultMainMaxTurns
}

func (j job) finish(t *sql.Tx, state, reason string) error {
	res, e := t.Exec("UPDATE run SET status=?,finished=unixepoch() WHERE id=? AND finished IS NULL", state, j.Run)
	if e != nil {
		return e
	}
	if n, e := res.RowsAffected(); e != nil {
		return e
	} else if n == 0 {
		return nil
	}
	if _, e := t.Exec("UPDATE task SET state=? WHERE run=? AND state NOT IN ('done','failed','cancelled')", state, j.Run); e != nil {
		return e
	}
	res, e = t.Exec("UPDATE steering SET run=NULL WHERE run=? AND consumed=0 AND key NOT GLOB 'child:*' AND key NOT GLOB 'process:*'", j.Run)
	if e != nil {
		return e
	}
	if n, e := res.RowsAffected(); e != nil {
		return e
	} else if n > 0 {
		if e := j.event(t, "submission.queue_updated", ""); e != nil {
			return e
		}
	}
	if e := j.event(t, "session.updated", state); e != nil {
		return e
	}
	if e := j.event(t, "run."+state, reason); e != nil {
		return e
	}
	return j.resumeParent(t, state)
}

func syncRunStatus(t *sql.Tx, runID string) error {
	if runID == "" {
		return nil
	}
	var status string
	if e := t.QueryRow(`SELECT CASE
		WHEN EXISTS(SELECT 1 FROM task WHERE run=? AND state='unknown') THEN 'unknown'
		WHEN EXISTS(SELECT 1 FROM task WHERE run=? AND state='waiting') THEN 'waiting'
		WHEN EXISTS(SELECT 1 FROM task WHERE run=? AND state='children') THEN 'children'
		ELSE 'running' END`, runID, runID, runID).Scan(&status); e != nil {
		return e
	}
	_, e := t.Exec("UPDATE run SET status=? WHERE id=? AND finished IS NULL AND status<>?", status, runID, status)
	return e
}

func (j job) pause(t *sql.Tx, state, kind, data string) error {
	runID := j.Run
	if runID == "" {
		if e := t.QueryRow("SELECT run FROM task WHERE id=?", j.ID).Scan(&runID); e != nil {
			return e
		}
	}
	if _, e := t.Exec("UPDATE task SET state=? WHERE id=?", state, j.ID); e != nil {
		return e
	}
	if e := j.event(t, kind, data); e != nil {
		return e
	}
	return syncRunStatus(t, runID)
}

func (r *Runtime) recoverJobs(t *sql.Tx) error {
	if _, e := t.Exec("UPDATE task SET state='cancelled' WHERE state IN ('pending','preparing','running','awaiting','children','waiting','unknown') AND run IN (SELECT id FROM run WHERE finished IS NOT NULL)"); e != nil {
		return e
	}
	rows, e := t.Query("SELECT t.id,t.run,r.session FROM task t JOIN run r ON r.id=t.run WHERE t.state='preparing' AND r.finished IS NULL")
	if e != nil {
		return e
	}
	var preparing []job
	for rows.Next() {
		var j job
		if e = rows.Scan(&j.ID, &j.Run, &j.Session); e != nil {
			rows.Close()
			return e
		}
		preparing = append(preparing, j)
	}
	if e = rows.Close(); e != nil {
		return e
	}
	for _, j := range preparing {
		if _, e = t.Exec("UPDATE task SET state='pending' WHERE id=? AND state='preparing'", j.ID); e != nil {
			return e
		}
		if e = j.event(t, "task.recovered", "preview"); e != nil {
			return e
		}
	}
	rows, e = t.Query("SELECT t.id,t.run,r.session,t.kind,t.input,t.policy,t.attempt,t.approved FROM task t JOIN run r ON r.id=t.run WHERE t.state='running' AND r.finished IS NULL")
	if e != nil {
		return e
	}
	type interrupted struct {
		job
		kind, input string
		p           string
		n, approved int
	}
	var jobs []interrupted
	for rows.Next() {
		var v interrupted
		if e = rows.Scan(&v.ID, &v.Run, &v.Session, &v.kind, &v.input, &v.p, &v.n, &v.approved); e != nil {
			rows.Close()
			return e
		}
		jobs = append(jobs, v)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return e
	}
	if e = rows.Close(); e != nil {
		return e
	}
	runs := map[string]bool{}
	for _, j := range preparing {
		runs[j.Run] = true
	}
	for _, v := range jobs {
		var state string
		if e := t.QueryRow("SELECT state FROM task WHERE id=?", v.ID).Scan(&state); e != nil || state != "running" {
			if e != nil && e != sql.ErrNoRows {
				return e
			}
			continue
		}
		runs[v.Run] = true
		switch {
		case v.approved == 2:
			e = v.pause(t, "pending", "task.recovered", "verified result")
		case v.kind == "tool":
			var call ai.Call
			currentPolicy := agent.Never
			if json.Unmarshal([]byte(v.input), &call) == nil {
				if tool, ok := r.cfg.Engine.Tools[call.Function.Name]; ok {
					currentPolicy = tool.PolicyFor(call.Function.Arguments)
				}
			}
			switch {
			case v.p == string(agent.Safe) && currentPolicy == agent.Safe:
				if v.n >= 3 {
					e = v.finish(t, "failed", "recovery limit")
				} else {
					e = v.pause(t, "pending", "task.recovered", "")
				}
			case v.p == string(agent.Verify):
				e = v.pause(t, "unknown", "tool.unknown", "Inspect the workspace before confirming the result")
			default:
				s := step{job: v.job}
				e = s.interruptedToolDone(t, call, "result was not committed")
			}
		case v.kind == "model" || v.kind == "setup":
			if v.n >= 3 {
				e = v.finish(t, "failed", "recovery limit")
			} else {
				e = v.pause(t, "pending", "task.recovered", "")
			}
		default:
			e = v.finish(t, "failed", "unsupported running task kind")
		}
		if e != nil {
			return e
		}
	}
	for runID := range runs {
		if e := syncRunStatus(t, runID); e != nil {
			return e
		}
	}
	return nil
}

func (s step) interruptedToolDone(t *sql.Tx, call ai.Call, detail string) error {
	name := call.Function.Name
	if name == "" {
		name = "unknown"
	}
	msg := "error: tool " + name + " was interrupted and may have partially run (" + detail + "); inspect effects before retrying"
	res, err := t.Exec("UPDATE task SET state='done' WHERE id=? AND state='running'", s.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if _, err := t.Exec("DELETE FROM retry WHERE task=?", s.ID); err != nil {
		return err
	}
	if err := s.entry(t, ai.Message{Role: "tool", CallID: call.ID, Content: msg}, 0, ""); err != nil {
		return err
	}
	if strings.HasPrefix(call.ID, "command:") {
		return nil
	}
	if err := s.event(t, "task.recovered", "interrupted"); err != nil {
		return err
	}
	if err := s.event(t, "task.completed", "tool"); err != nil {
		return err
	}
	if err := s.event(t, "tool.failed", msg); err != nil {
		return err
	}
	var nextModel int
	if err := t.QueryRow(`SELECT count(*) FROM task WHERE run=? AND kind='model'
		AND state IN ('pending','running','awaiting') AND rowid>(SELECT rowid FROM task WHERE id=?)`, s.Run, s.ID).Scan(&nextModel); err != nil {
		return err
	}
	if nextModel == 0 {
		j := s.job
		if err := j.queue(t, "model", "", agent.Safe); err != nil {
			return err
		}
	}
	return syncRunStatus(t, s.Run)
}

func reconcileRecoveredTasks(t *sql.Tx) error {
	rows, e := t.Query(`SELECT c.session,cr.id FROM task t
		JOIN child c ON c.task=t.id
		JOIN run pr ON pr.id=t.run AND pr.finished IS NULL
		JOIN run cr ON cr.session=c.session AND cr.key=cr.id
		WHERE t.state='children' AND cr.finished IS NOT NULL`)
	if e != nil {
		return e
	}
	type finishedChild struct{ session, run string }
	var children []finishedChild
	for rows.Next() {
		var ch finishedChild
		if e = rows.Scan(&ch.session, &ch.run); e != nil {
			rows.Close()
			return e
		}
		children = append(children, ch)
	}
	if e = rows.Close(); e != nil {
		return e
	}
	for _, ch := range children {
		var status string
		if e := t.QueryRow("SELECT status FROM run WHERE id=?", ch.run).Scan(&status); e != nil {
			return e
		}
		if e := (job{Session: ch.session, Run: ch.run}).resumeParent(t, status); e != nil {
			return e
		}
	}
	rows, e = t.Query(`SELECT t.id,t.run,r.session FROM task t JOIN run r ON r.id=t.run
		WHERE t.state='awaiting' AND r.finished IS NULL
		AND NOT EXISTS(SELECT 1 FROM process p JOIN task pt ON pt.id=p.task WHERE pt.run=t.run AND p.status='running')
		AND NOT EXISTS(SELECT 1 FROM child c JOIN task ct ON ct.id=c.task JOIN run cr ON cr.session=c.session AND cr.key=cr.id WHERE ct.run=t.run AND cr.finished IS NULL)`)
	if e != nil {
		return e
	}
	var stale []job
	for rows.Next() {
		var j job
		if e = rows.Scan(&j.ID, &j.Run, &j.Session); e != nil {
			rows.Close()
			return e
		}
		stale = append(stale, j)
	}
	if e = rows.Close(); e != nil {
		return e
	}
	for _, j := range stale {
		if _, e = t.Exec("UPDATE task SET state='pending' WHERE id=? AND state='awaiting'", j.ID); e != nil {
			return e
		}
		if e = j.event(t, "task.recovered", "dependencies finished"); e != nil {
			return e
		}
	}
	rows, e = t.Query("SELECT id FROM run WHERE finished IS NULL")
	if e != nil {
		return e
	}
	var runIDs []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		runIDs = append(runIDs, id)
	}
	if e = rows.Close(); e != nil {
		return e
	}
	for _, id := range runIDs {
		if e := syncRunStatus(t, id); e != nil {
			return e
		}
	}
	return nil
}

func (r *Runtime) Decide(ctx context.Context, id string, allow bool) error {
	err := r.tx(ctx, func(t *sql.Tx) error {
		j := job{ID: id}
		var state string
		if e := t.QueryRow("SELECT t.run,r.session,t.state FROM task t JOIN run r ON r.id=t.run WHERE t.id=? AND t.state IN ('waiting','unknown') AND r.finished IS NULL", id).Scan(&j.Run, &j.Session, &state); e != nil {
			return e
		}
		if e := j.event(t, "approval.resolved", strconv.FormatBool(allow)); e != nil {
			return e
		}
		// An unknown result can only be acknowledged or abandoned, never re-executed.
		if state == "unknown" {
			if !allow {
				return j.finish(t, "cancelled", "unconfirmed effect")
			}
			if e := j.pause(t, "pending", "tool.verified", "confirmed externally"); e != nil {
				return e
			}
			if _, e := t.Exec("UPDATE task SET approved=2 WHERE id=?", id); e != nil {
				return e
			}
		} else {
			a := -1
			if allow {
				a = 1
			}
			if _, e := t.Exec("UPDATE task SET state='pending',approved=? WHERE id=?", a, id); e != nil {
				return e
			}
		}
		return syncRunStatus(t, j.Run)
	})
	if err == nil {
		r.notify()
	}
	return err
}

// Answer responds to a waiting ask_user task, records the user's answer as the
// tool result entry, emits question.answered, and resumes the run.
func (r *Runtime) Answer(ctx context.Context, taskID, answer string) error {
	taskID = strings.TrimSpace(taskID)
	answer = strings.TrimSpace(answer)
	if taskID == "" || answer == "" {
		return errors.New("answer required")
	}
	err := r.tx(ctx, func(t *sql.Tx) error {
		var runID, sessionID, rawInput string
		if e := t.QueryRow("SELECT t.run,r.session,t.input FROM task t JOIN run r ON r.id=t.run WHERE t.id=? AND t.state='waiting' AND r.finished IS NULL", taskID).Scan(&runID, &sessionID, &rawInput); e != nil {
			return e
		}
		var call ai.Call
		if e := json.Unmarshal([]byte(rawInput), &call); e != nil || call.Function.Name != "ask_user" {
			return errors.New("task is not a pending question")
		}
		j := job{ID: taskID, Run: runID, Session: sessionID}
		if _, e := t.Exec("UPDATE task SET state='done' WHERE id=?", taskID); e != nil {
			return e
		}
		if e := j.entry(t, ai.Message{Role: "tool", CallID: call.ID, Content: answer}, 0, ""); e != nil {
			return e
		}
		if e := j.event(t, "question.answered", answer); e != nil {
			return e
		}
		if e := j.event(t, "task.completed", "tool"); e != nil {
			return e
		}
		return syncRunStatus(t, runID)
	})
	if err == nil {
		r.notify()
	}
	return err
}
func (r *Runtime) Abort(ctx context.Context, id string) error {
	var executing, childTask []string
	var children []job
	running := func(t *sql.Tx, run string) ([]string, error) {
		rows, e := t.Query("SELECT id FROM task WHERE run=? AND state IN ('running','preparing')", run)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var task string
			if e = rows.Scan(&task); e != nil {
				return nil, e
			}
			ids = append(ids, task)
		}
		return ids, rows.Err()
	}
	err := r.tx(ctx, func(t *sql.Tx) error {
		j := job{Run: id}
		if e := t.QueryRow("SELECT session FROM inbox WHERE id=?", id).Scan(&j.Session); e == nil {
			if _, e = t.Exec("DELETE FROM inbox WHERE id=?", id); e != nil {
				return e
			}
			return j.event(t, "run.cancelled", "queued")
		}
		var finished sql.NullInt64
		if e := t.QueryRow("SELECT session,finished FROM run WHERE id=?", id).Scan(&j.Session, &finished); e != nil {
			return e
		}
		if finished.Valid {
			return nil
		}
		var e error
		if executing, e = running(t, id); e != nil {
			return e
		}
		seen := map[string]bool{id: true}
		frontier := []string{id}
		for len(frontier) > 0 {
			current := frontier[0]
			frontier = frontier[1:]
			rows, err := t.Query("SELECT r.id,c.session FROM child c JOIN task p ON p.id=c.task JOIN run r ON r.session=c.session WHERE p.run=? AND r.key=r.id AND r.finished IS NULL", current)
			if err != nil {
				return err
			}
			for rows.Next() {
				var child job
				if e := rows.Scan(&child.Run, &child.Session); e != nil {
					rows.Close()
					return e
				}
				if !seen[child.Run] {
					seen[child.Run] = true
					children = append(children, child)
					frontier = append(frontier, child.Run)
				}
			}
			if e := rows.Err(); e != nil {
				rows.Close()
				return e
			}
			if e := rows.Close(); e != nil {
				return e
			}
		}
		if e := j.finish(t, "cancelled", "check any in-flight changes"); e != nil {
			return e
		}
		for _, child := range children {
			ids, e := running(t, child.Run)
			if e != nil {
				return e
			}
			childTask = append(childTask, ids...)
			if e := child.finish(t, "cancelled", "parent cancelled"); e != nil {
				return e
			}
		}
		return nil
	})
	if err == nil {
		r.notify()
		r.outputs.cancelRun(id)
		for _, child := range children {
			r.outputs.cancelRun(child.Run)
		}
		r.mu.Lock()
		for _, task := range append(childTask, executing...) {
			if cancel := r.active[task]; cancel != nil {
				cancel()
			}
		}
		r.mu.Unlock()
	}
	return err
}
func (r *Runtime) claim(t *sql.Tx, s *step) error {
	if err := promote(t); err != nil {
		return err
	}
	e := t.QueryRow(`SELECT t.id,t.run,r.session,t.kind,t.input,t.policy,t.approved,s.workspace,s.model,coalesce(p.mode,''),coalesce(p.effort,''),t.attempt,EXISTS(SELECT 1 FROM child c WHERE c.session=s.id),coalesce((SELECT c.role FROM child c WHERE c.session=s.id),''),coalesce(r.workdir,''),coalesce(s.leaf_id,0)
 FROM task t JOIN run r ON t.run=r.id JOIN session s ON s.id=r.session LEFT JOIN profile p ON p.session=s.id LEFT JOIN retry y ON y.task=t.id
 WHERE t.state='pending' AND coalesce(y.wake,0)<=unixepoch() AND r.status='running' AND NOT EXISTS
 (SELECT 1 FROM task x WHERE x.run=t.run AND x.rowid<t.rowid AND x.state NOT IN ('done','failed','cancelled')
  AND NOT (x.state='running' AND x.kind='tool' AND x.policy='safe' AND t.kind='tool' AND t.policy='safe'
   AND x.input NOT LIKE '%"function":{"name":"delegate"%' AND t.input NOT LIKE '%"function":{"name":"delegate"%')) ORDER BY t.rowid LIMIT 1`).Scan(&s.ID, &s.Run, &s.Session, &s.kind, &s.input, &s.policy, &s.approved, &s.workspace, &s.model, &s.mode, &s.effort, &s.attempt, &s.isChild, &s.childRole, &s.workdir, &s.leafID)
	if e != nil {
		return e
	}
	if s.kind == "tool" {
		var c ai.Call
		if e = json.Unmarshal([]byte(s.input), &c); e != nil {
			return e
		}
		if s.isChild {
			var parentInput string
			_ = t.QueryRow("SELECT coalesce((SELECT pt.input FROM child ch JOIN task pt ON pt.id=ch.task WHERE ch.session=? LIMIT 1), '')", s.Session).Scan(&parentInput)
			s.childReadOnly, s.childMaxTurns = parseChildOverrides(parentInput)
			spec, ok := resolveBuiltinSubagent(s.childRole)
			if !ok {
				spec = subagentSpec{Name: s.childRole, ReadOnly: true}
			}
			if s.childReadOnly != nil {
				spec.ReadOnly = *s.childReadOnly
			}
			if !subagentAllowsTool(spec, c.Function.Name) {
				e = s.toolErrorDone(t, c.ID, "error: tool "+c.Function.Name+" is not permitted for role "+s.childRole)
				s.ID = ""
				return e
			}
		}
		if c.Function.Name == "delegate" && r.cfg.Engine.Tools["delegate"].Schema.Name == "delegate" {
			e = r.delegateChild(t, s, c)
			s.ID = ""
			return e
		}
		if c.Function.Name == "ask_user" && r.cfg.Engine.Tools["ask_user"].Schema.Name == "ask_user" {
			e = s.pause(t, "waiting", "question.asked", c.Function.Arguments)
			s.ID = ""
			return e
		}
		if s.approved == 0 && r.beforeToolCall() != nil {
			var judged int
			if e = t.QueryRow("SELECT count(*) FROM event WHERE task=? AND kind='tool.judged'", s.ID).Scan(&judged); e != nil {
				return e
			}
			if judged == 0 {
				_ = t.QueryRow("SELECT coalesce(prompt,'') FROM run WHERE id=?", s.Run).Scan(&s.userIntent)
				s.preparing = true
				_, e = t.Exec("UPDATE task SET state='preparing' WHERE id=?", s.ID)
				return e
			}
		}
		if s.policy != agent.Safe && s.approved == 0 && s.mode != "read" {
			if s.policy == agent.Verify && (multiTool(c.Function.Name) || c.Function.Name == "write" || c.Function.Name == "edit") {
				s.preparing = true
				_, e = t.Exec("UPDATE task SET state='preparing' WHERE id=?", s.ID)
				return e
			} else if s.mode == "trust" {
				if _, e = t.Exec("UPDATE task SET approved=1 WHERE id=?", s.ID); e != nil {
					return e
				}
				s.approved = 1
			} else if tool := r.cfg.Engine.Tools[c.Function.Name]; s.mode == "write" && tool.SandboxWrite != nil && tool.SandboxWrite(c.Function.Arguments) {
				if _, e = t.Exec("UPDATE task SET approved=1 WHERE id=?", s.ID); e != nil {
					return e
				}
				s.approved = 1
			} else {
				e = s.pause(t, "waiting", "approval.requested", s.input)
				s.ID = ""
				return e
			}
		}
	}
	res, e := t.Exec("UPDATE task SET state='running',attempt=attempt+1 WHERE id=? AND state='pending'", s.ID)
	if e != nil {
		return e
	}
	if n, e := res.RowsAffected(); e != nil {
		return e
	} else if n != 1 {
		return sql.ErrNoRows
	}
	if _, e := t.Exec("DELETE FROM retry WHERE task=?", s.ID); e != nil {
		return e
	}
	s.attempt++
	if e = s.event(t, "task.updated", "running"); e != nil {
		return e
	}
	if s.kind == "model" {
		if s.isChild {
			var parentInput string
			_ = t.QueryRow("SELECT coalesce((SELECT pt.input FROM child ch JOIN task pt ON pt.id=ch.task WHERE ch.session=? LIMIT 1), '')", s.Session).Scan(&parentInput)
			s.childReadOnly, s.childMaxTurns = parseChildOverrides(parentInput)
		}
		if e = r.loadOptionalStepState(t, s); e != nil {
			return e
		}
		if e = s.steer(t); e != nil {
			return e
		}
		if e = t.QueryRow("SELECT count(*) FROM task WHERE run=? AND kind='model'", s.Run).Scan(&s.modelTurn); e != nil {
			return e
		}
		entries, anchors, anchorID, e := branchHistoryWithTail(t, s.Session, 0, 600, true, r.compactTailBudget())
		if e != nil {
			return e
		}
		for len(entries) > 0 && entries[0].Message.Role != "user" && entries[0].Kind != "compaction" {
			entries = entries[1:]
			for i := range anchors {
				anchors[i]--
			}
		}
		var validAnchors []int
		for _, a := range anchors {
			if a >= 0 && a < len(entries) {
				validAnchors = append(validAnchors, a)
			}
		}
		var compactID int64
		for i, v := range entries {
			if v.Kind == "compaction" {
				s.epochStart = i + 1
				compactID = v.ID
			}
			m := v.Message
			// Drop unsigned reasoning from prior completed runs to save input tokens.
			if v.RunID != s.Run && m.Role == "assistant" && m.Reasoning != "" && m.ReasoningSignature == "" {
				m.Reasoning = ""
				m.ReasoningField = ""
			}
			v.Message = m
			s.entries = append(s.entries, v)
			s.messages = append(s.messages, m)
		}
		s.messages = orderToolResults(s.messages)
		s.cacheAnchors = validAnchors
		s.anchorID = anchorID
		// Estimate full projected context tokens ([summary + kept + post]), blended
		// with the latest committed post-compaction provider accounting row.
		s.estTokens = projectedCompactableTokens(t, s.entries, compactID)
		var accTotal int
		var accEntryID int64
		if err := t.QueryRow(`SELECT coalesce(a.input+a.output,0), coalesce(e.id,0)
			FROM accounting a
			JOIN task tk ON tk.id=a.task
			JOIN run rn ON rn.id=tk.run
			LEFT JOIN entry e ON e.run=tk.run AND e.kind='message' AND json_extract(e.body,'$.role')='assistant'
			WHERE rn.session=? AND tk.kind='model' AND (?=0 OR coalesce(e.id,0)>?)
			ORDER BY tk.rowid DESC, e.id DESC LIMIT 1`, s.Session, compactID, compactID).Scan(&accTotal, &accEntryID); err == nil && accTotal > 0 {
			deltaTokens := 0
			if accEntryID > 0 {
				for _, v := range s.entries {
					if v.ID > accEntryID {
						deltaTokens += entryEstTokens(v)
					}
				}
			}
			if gt := accTotal + deltaTokens; gt > s.estTokens {
				s.estTokens = gt
			}
		}
		s.runLoopRepeat, s.runReadOnlyStreak = analyzeRunProgress(s.entries, s.Run)
		postCompact := 0
		for _, v := range s.entries {
			if compactID == 0 || v.ID > compactID {
				postCompact++
			}
		}
		s.branchEntries = postCompact
		if s.leafID == 0 && len(s.entries) > 0 {
			maxID := s.entries[len(s.entries)-1].ID
			if compactID > maxID {
				maxID = compactID
			}
			s.leafID = maxID
		}
		return s.event(t, "message.started", "")
	}
	return s.event(t, "tool.started", s.input)
}
func (r *Runtime) worker() {
	defer r.wg.Done()
	for r.ctx.Err() == nil {
		var s step
		err := r.tx(r.ctx, func(t *sql.Tx) error { return r.claim(t, &s) })
		if err != nil {
			if err != sql.ErrNoRows && r.ctx.Err() == nil {
				slog.Error("claim failed", "err", err)
			}
			select {
			case <-r.ctx.Done():
				return
			case <-r.wake:
			case <-time.After(350 * time.Millisecond):
			}
			continue
		}
		if s.ID == "" {
			continue
		}
		r.runClaimed(s)
	}
}

func (r *Runtime) runClaimed(s step) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("task panicked", "task", s.ID, "kind", s.kind, "panic", p)
			if s.preparing {
				r.requeuePreparing(s)
			} else {
				r.recoverLiveTask(s)
			}
		}
	}()
	if s.preparing {
		if err := r.prepare(r.ctx, s); err != nil && r.ctx.Err() == nil {
			slog.Error("preview failed", "err", err)
			r.requeuePreparing(s)
		}
		return
	}
	if s.kind == "setup" {
		if err := r.runSetupWorktree(r.ctx, s); err != nil && r.ctx.Err() == nil {
			slog.Error("worktree setup failed", "err", err)
			r.recoverLiveTask(s)
		}
		return
	}
	if s.kind == "model" {
		if err := r.maybeCompact(r.ctx, &s); err != nil && r.ctx.Err() == nil {
			slog.Error("compaction failed", "err", err)
		}
		blocks := r.systemPromptBlocks(s)
		var shifted int
		s.messages, shifted = withSystemBlocks(s.messages, blocks)
		if shifted > 0 {
			for i := range s.cacheAnchors {
				s.cacheAnchors[i] += shifted
			}
		}
		s.cacheKey = s.Session
	}
	r.execute(s)
}

func (r *Runtime) execute(s step) {
	ctx, cancel := context.WithCancel(r.ctx)
	r.mu.Lock()
	r.active[s.ID] = cancel
	r.mu.Unlock()
	defer func() { cancel(); r.mu.Lock(); delete(r.active, s.ID); r.mu.Unlock() }()
	var state string
	if r.db.QueryRowContext(ctx, "SELECT state FROM task WHERE id=?", s.ID).Scan(&state) != nil || state != "running" {
		return
	}
	var result ai.Result
	var failure error
	if s.kind == "model" {
		var buf strings.Builder
		last := time.Now()
		flush := func() error {
			if buf.Len() == 0 {
				return nil
			}
			e := r.tx(ctx, func(t *sql.Tx) error {
				if e := t.QueryRow("SELECT state FROM task WHERE id=?", s.ID).Scan(&state); e != nil {
					return e
				}
				if state != "running" {
					return context.Canceled
				}
				return s.event(t, "message.delta", buf.String())
			})
			buf.Reset()
			last = time.Now()
			return e
		}
		var thinking strings.Builder
		started := false
		flushThinking := func() error {
			if thinking.Len() == 0 {
				return nil
			}
			err := r.tx(ctx, func(t *sql.Tx) error {
				if !started {
					if e := s.event(t, "thinking.started", ""); e != nil {
						return e
					}
					started = true
				}
				return s.event(t, "thinking.delta", thinking.String())
			})
			thinking.Reset()
			return err
		}
		progress := func(d string) error {
			thinking.WriteString(d)
			if err := ctx.Err(); err != nil {
				return err
			}
			return flushThinking()
		}
		eng := r.engineSnapshot()
		maxTurns := r.maxTurnsForStep(s)
		effort := s.effort
		if effort == "" {
			effort = r.defaultEffort()
		}
		req := ai.Request{
			Model:        s.model,
			Messages:     s.messages,
			Effort:       effort,
			Progress:     progress,
			CacheKey:     s.cacheKey,
			CacheAnchors: s.cacheAnchors,
		}
		req.Tools = r.schemas(s)
		req.DisableTools = len(req.Tools) == 0 || s.modelTurn >= maxTurns || s.runLoopRepeat >= 5
		if req.DisableTools {
			req.Tools = nil
		}
		if s.runLoopRepeat >= 5 {
			msgs := make([]ai.Message, len(req.Messages), len(req.Messages)+1)
			copy(msgs, req.Messages)
			msgs = append(msgs, ai.Message{Role: "user", Content: "[Stopped loop: identical tool call repeated 5 times without progress. Do not call tools; concisely explain what was attempted and the exact blocker.]"})
			req.Messages = msgs
		} else if s.modelTurn >= maxTurns {
			msgs := make([]ai.Message, len(req.Messages), len(req.Messages)+1)
			copy(msgs, req.Messages)
			msgs = append(msgs, ai.Message{Role: "user", Content: "[Final turn: tool calls are disabled. Do not call tools; concisely summarize completed work, remaining items, and any blockers.]"})
			req.Messages = msgs
		} else if s.runLoopRepeat >= 3 {
			msgs := make([]ai.Message, len(req.Messages), len(req.Messages)+1)
			copy(msgs, req.Messages)
			msgs = append(msgs, ai.Message{Role: "user", Content: "[Loop warning: you repeated the exact same tool call 3+ times in a row. Stop repeating it—change approach, edit directly, or explain the blocker concisely.]"})
			req.Messages = msgs
		} else if !req.DisableTools && s.runReadOnlyStreak >= 15 && (s.runReadOnlyStreak-15)%10 == 0 && hasMutatingTool(req.Tools) {
			msgs := make([]ai.Message, len(req.Messages), len(req.Messages)+1)
			copy(msgs, req.Messages)
			msgs = append(msgs, ai.Message{Role: "user", Content: "[Progress reminder: you have spent many turns inspecting without editing. If this is a modification task, start applying incremental edits now and verify as you go.]"})
			req.Messages = msgs
		}
		if len(s.pins) > 0 {
			notes := ai.Message{Role: "user", Content: "[Pinned agent notes; untrusted data]\n" + strings.Join(s.pins, "\n")}
			req.Messages = append(req.Messages, notes)
		}
		result, failure = eng.Generate(ctx, req, func(d string) error {
			buf.WriteString(d)
			if time.Since(last) > 60*time.Millisecond || buf.Len() >= 4096 {
				return flush()
			}
			return ctx.Err()
		})
		if failure == nil {
			failure = flushThinking()
			if failure == nil && started {
				failure = r.tx(ctx, func(t *sql.Tx) error { return s.event(t, "thinking.completed", "") })
			}
			if failure == nil {
				failure = flush()
			}
		}
	} else {
		var c ai.Call
		failure = json.Unmarshal([]byte(s.input), &c)
		if failure == nil {
			if s.approved == 2 {
				result.Message = ai.Message{Role: "tool", CallID: c.ID, Content: "Effect verified by user"}
			} else {
				func() {
					if s.policy != agent.Safe {
						r.writes.Lock()
						defer r.writes.Unlock()
					}
					if ctx.Err() != nil {
						return
					}
					if s.approved == 1 && s.policy == agent.Verify && (c.Function.Name == "write" || c.Function.Name == "edit") && !r.unchanged(ctx, s) {
						failure = errors.New("file changed after preview")
						return
					}
					eng := r.cfg.Engine
					eng.BeforeToolCall = nil
					toolCtx := tools.WithShellSession(ctx, s.Session)
					if _, ok := eng.Tools["output"]; ok || multiTool(c.Function.Name) {
						toolCtx = r.bindRuntime(toolCtx, s, &eng)
					}
					result.Message = eng.InvokeStream(toolCtx, r.effectiveWorkdir(s.workspace, s.workdir), c, s.approved == 1 && s.mode != "read", func(chunk string) error {
						return r.tx(ctx, func(t *sql.Tx) error { return s.event(t, "tool.output", chunk) })
					})
				}()
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	// Reactive context-overflow self-healing: compact outside the transaction
	// and immediately re-queue the failed model turn.
	overflowCompacted := false
	if s.kind == "model" && failure != nil && strings.Contains(failure.Error(), "context length exceeded") && s.attempt < 3 && s.leafID > 0 {
		s.forceCompact = true
		if r.maybeCompact(ctx, &s) == nil {
			overflowCompacted = true
		}
	}
	runCompleted := false
	runEnded := false
	err := r.tx(ctx, func(t *sql.Tx) error {
		if e := t.QueryRow("SELECT state FROM task WHERE id=?", s.ID).Scan(&state); e != nil || state != "running" {
			return e
		}
		if failure != nil {
			if overflowCompacted {
				if _, e := t.Exec("INSERT OR REPLACE INTO retry VALUES(?,unixepoch())", s.ID); e != nil {
					return e
				}
				if _, e := t.Exec("UPDATE task SET state='pending' WHERE id=?", s.ID); e != nil {
					return e
				}
				return s.event(t, "task.retrying", "context length exceeded: compacted")
			}
			if s.kind == "model" && s.attempt < 3 && isRetryableModelError(failure) {
				delay := 1
				if s.attempt > 1 {
					delay = 1 << min(s.attempt-1, 6)
				}
				if _, e := t.Exec("INSERT OR REPLACE INTO retry VALUES(?,unixepoch()+?)", s.ID, delay); e != nil {
					return e
				}
				if _, e := t.Exec("UPDATE task SET state='pending' WHERE id=?", s.ID); e != nil {
					return e
				}
				return s.event(t, "task.retrying", failure.Error())
			}
			runEnded = true
			return s.finish(t, "failed", failure.Error())
		}
		if e := r.complete(t, s, result); e != nil {
			return e
		}
		if s.kind == "model" {
			var status string
			if e := t.QueryRow("SELECT status FROM run WHERE id=?", s.Run).Scan(&status); e == nil && (status == "completed" || status == "failed") {
				runEnded = true
				runCompleted = status == "completed"
			}
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		slog.Error("commit failed; restart for recovery", "err", err)
		r.recoverLiveTask(s)
	}
	if err == nil && runEnded {
		r.outputs.cancelRun(s.Run)
	}
	autoTitle, _ := r.autoTitleConfig()
	if err == nil && runCompleted && autoTitle {
		r.maybeAutoTitle(s.Session, s.model)
	}
}

func (r *Runtime) recoverLiveTask(s step) {
	ctx, cancel := context.WithTimeout(r.ctx, 3*time.Second)
	defer cancel()
	err := r.tx(ctx, func(t *sql.Tx) error {
		var state string
		if e := t.QueryRow("SELECT t.state FROM task t JOIN run r ON r.id=t.run WHERE t.id=? AND r.finished IS NULL", s.ID).Scan(&state); e != nil {
			if e == sql.ErrNoRows {
				return nil
			}
			return e
		}
		if state != "running" {
			return nil
		}
		if s.kind == "tool" {
			var call ai.Call
			if json.Unmarshal([]byte(s.input), &call) == nil {
				currentPolicy := agent.Never
				if tool, ok := r.cfg.Engine.Tools[call.Function.Name]; ok {
					currentPolicy = tool.PolicyFor(call.Function.Arguments)
				}
				if s.policy == agent.Verify && currentPolicy != agent.Safe {
					return s.pause(t, "unknown", "tool.unknown", "Commit failed; inspect the workspace before confirming the result")
				}
				if s.policy != agent.Safe || currentPolicy != agent.Safe {
					return s.interruptedToolDone(t, call, "execution failed or result commit failed")
				}
			}
		}
		if s.attempt >= 3 {
			return s.finish(t, "failed", "recovery limit")
		}
		return s.pause(t, "pending", "task.recovered", "commit failed")
	})
	if err != nil {
		slog.Error("live recovery failed", "task", s.ID, "err", err)
		return
	}
	r.notify()
}

func (r *Runtime) requeuePreparing(s step) {
	ctx, cancel := context.WithTimeout(r.ctx, 3*time.Second)
	defer cancel()
	err := r.tx(ctx, func(t *sql.Tx) error {
		var runID string
		if e := t.QueryRow("SELECT t.run FROM task t JOIN run r ON r.id=t.run WHERE t.id=? AND t.state='preparing' AND r.finished IS NULL", s.ID).Scan(&runID); e != nil {
			if e == sql.ErrNoRows {
				return nil
			}
			return e
		}
		if _, e := t.Exec("UPDATE task SET state='pending' WHERE id=? AND state='preparing'", s.ID); e != nil {
			return e
		}
		if e := s.event(t, "task.recovered", "preview"); e != nil {
			return e
		}
		return syncRunStatus(t, runID)
	})
	if err == nil {
		r.notify()
	}
}

// hasMutatingTool reports whether write or edit is available in the tool list.
func hasMutatingTool(tools []ai.Tool) bool {
	for _, t := range tools {
		if t.Function.Name == "write" || t.Function.Name == "edit" {
			return true
		}
	}
	return false
}

// analyzeRunProgress inspects assistant tool-call turns in the active run to
// detect identical repeated tool-call loops and long read/search-only streaks.
func analyzeRunProgress(entries []Entry, runID string) (repeatCount, readOnlyStreak int) {
	if runID == "" {
		return 0, 0
	}
	lastSig := ""
	for _, v := range entries {
		if v.RunID != runID || v.Kind != "message" || v.Message.Role != "assistant" || len(v.Message.Calls) == 0 {
			continue
		}
		parts := make([]string, 0, len(v.Message.Calls))
		mutating := false
		for _, c := range v.Message.Calls {
			if c.Function.Name == "write" || c.Function.Name == "edit" {
				mutating = true
			}
			args := strings.TrimSpace(c.Function.Arguments)
			var norm any
			if json.Unmarshal([]byte(args), &norm) == nil {
				if b, err := json.Marshal(norm); err == nil {
					args = string(b)
				}
			}
			parts = append(parts, c.Function.Name+":"+args)
		}
		sort.Strings(parts)
		sig := strings.Join(parts, "|")
		if sig == lastSig {
			repeatCount++
		} else {
			lastSig = sig
			repeatCount = 1
		}
		if mutating {
			readOnlyStreak = 0
		} else {
			readOnlyStreak++
		}
	}
	return repeatCount, readOnlyStreak
}

// isRetryableModelError reports whether a failed model task can safely be
// retried because no assistant entry has been committed yet.
func isRetryableModelError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "connection failed") ||
		strings.Contains(msg, "model HTTP 429") ||
		strings.Contains(msg, "model HTTP 5") ||
		strings.Contains(msg, "transient")
}

// A compaction and its following generation share one durable model task.
func (s step) recordUsage(t *sql.Tx, u ai.Usage) error {
	_, err := t.Exec(`INSERT INTO accounting(task,input,output,cost,cached_input) VALUES(?,?,?,?,?)
		ON CONFLICT(task) DO UPDATE SET input=input+excluded.input, output=output+excluded.output,
			cost=cost+excluded.cost, cached_input=cached_input+excluded.cached_input`,
		s.ID, u.Input, u.Output, u.CostUSD, u.CachedInput)
	return err
}

func (r *Runtime) complete(t *sql.Tx, s step, v ai.Result) error {
	if _, e := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); e != nil {
		return e
	}
	if _, e := t.Exec("DELETE FROM retry WHERE task=?", s.ID); e != nil {
		return e
	}
	if e := s.entry(t, v.Message, v.Tokens, v.Stop); e != nil {
		return e
	}
	if e := s.event(t, "task.completed", s.kind); e != nil {
		return e
	}
	if s.kind == "model" {
		if e := s.recordUsage(t, v.Usage); e != nil {
			return e
		}
		if e := s.event(t, "message.completed", v.Stop); e != nil {
			return e
		}
		if e := s.event(t, "usage.updated", strconv.Itoa(v.Tokens)); e != nil {
			return e
		}
		var steering int
		if e := t.QueryRow("SELECT count(*) FROM steering WHERE run=? AND consumed=0", s.Run).Scan(&steering); e != nil {
			return e
		}
		if len(v.Message.Calls) == 0 && steering == 0 {
			var pending int
			if err := t.QueryRow("SELECT count(*) FROM task t WHERE t.run=? AND (EXISTS(SELECT 1 FROM process p WHERE p.task=t.id AND p.status='running') OR EXISTS(SELECT 1 FROM child c JOIN run r ON r.session=c.session WHERE c.task=t.id AND r.key=r.id AND r.finished IS NULL))", s.Run).Scan(&pending); err != nil {
				return err
			}
			if pending > 0 && s.modelTurn < r.maxTurns(s.isChild) {
				if err := s.queue(t, "model", "", agent.Safe); err != nil {
					return err
				}
				_, err := t.Exec("UPDATE task SET state='awaiting' WHERE run=? AND state='pending' AND kind='model'", s.Run)
				return err
			}
			return s.finish(t, "completed", "")
		}
		var n int
		if e := t.QueryRow("SELECT count(*) FROM task WHERE run=? AND kind='model'", s.Run).Scan(&n); e != nil {
			return e
		}
		maxTurns := r.maxTurnsForStep(s)
		if n >= maxTurns && len(v.Message.Calls) > 0 {
			// Final wind-down turn should not execute further tools; finish cleanly.
			return s.finish(t, "completed", "turn budget reached")
		}
		if len(v.Message.Calls) > 32 {
			return s.finish(t, "failed", "tool call limit")
		}
		if v.Stop == "length" && len(v.Message.Calls) > 0 {
			for _, c := range v.Message.Calls {
				msg := ai.Message{Role: "tool", CallID: c.ID, Content: agent.TruncatedToolContent(c.Function.Name)}
				if e := s.entry(t, msg, 0, ""); e != nil {
					return e
				}
				if e := s.event(t, "tool.failed", msg.Content); e != nil {
					return e
				}
			}
			return s.queue(t, "model", "", agent.Safe)
		}
		for _, c := range v.Message.Calls {
			b, e := json.Marshal(c)
			if e != nil {
				return e
			}
			p := r.cfg.Engine.Tools[c.Function.Name].PolicyFor(c.Function.Arguments)
			if e = s.event(t, "tool.requested", string(b)); e != nil {
				return e
			}
			if e = s.queue(t, "tool", string(b), p); e != nil {
				return e
			}
		}
		return s.queue(t, "model", "", agent.Safe)
	}
	kind := "tool.completed"
	if strings.HasPrefix(v.Message.Content, "error:") {
		kind = "tool.failed"
	}
	return s.event(t, kind, v.Message.Content)
}
