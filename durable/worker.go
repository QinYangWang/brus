package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

type step struct {
	mode, effort   string
	preparing      bool
	attempt        int
	isChild        bool
	childRole      string
	deliveryActive bool
	modelTurn      int
	leafID         int64
	anchorID       int64
	cacheKey       string
	cacheAnchors   []int
	estTokens      int
	branchEntries  int
	job
	kind, input, model, workspace, workdir string
	userIntent                             string
	policy                                 agent.Policy
	approved                               int
	messages                               []ai.Message
}

const (
	defaultMainMaxTurns  = 40
	defaultChildMaxTurns = 12
)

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
	return j.finishWithFingerprint(t, state, reason, "")
}
func (j job) finishWithFingerprint(t *sql.Tx, state, reason, fp string) error {
	if _, e := t.Exec("UPDATE run SET status=?,finished=unixepoch() WHERE id=? AND finished IS NULL", state, j.Run); e != nil {
		return e
	}
	if _, e := t.Exec("UPDATE task SET state=? WHERE run=? AND state NOT IN ('done','failed')", state, j.Run); e != nil {
		return e
	}
	if e := j.event(t, "session.updated", state); e != nil {
		return e
	}
	if e := j.event(t, "run."+state, reason); e != nil {
		return e
	}
	return j.resumeParentWithFingerprint(t, state, fp)
}
func (j job) pause(t *sql.Tx, state, kind, data string) error {
	if _, e := t.Exec("UPDATE run SET status=? WHERE id=?", state, j.Run); e != nil {
		return e
	}
	if _, e := t.Exec("UPDATE task SET state=? WHERE id=?", state, j.ID); e != nil {
		return e
	}
	return j.event(t, kind, data)
}
func recoverJobs(t *sql.Tx) error {
	if _, e := t.Exec("UPDATE task SET state='pending' WHERE state='preparing'"); e != nil {
		return e
	}
	rows, e := t.Query("SELECT t.id,t.run,r.session,t.policy,t.attempt FROM task t JOIN run r ON r.id=t.run WHERE t.state='running'")
	if e != nil {
		return e
	}
	defer rows.Close()
	type interrupted struct {
		job
		p string
		n int
	}
	var jobs []interrupted
	for rows.Next() {
		var v interrupted
		if e = rows.Scan(&v.ID, &v.Run, &v.Session, &v.p, &v.n); e != nil {
			return e
		}
		jobs = append(jobs, v)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for _, v := range jobs {
		switch {
		case v.p != "safe":
			e = v.pause(t, "unknown", "tool.unknown", "Inspect the workspace before confirming the result")
		case v.n >= 3:
			e = v.finish(t, "failed", "recovery limit")
		default:
			e = v.pause(t, "pending", "task.recovered", "")
			if e == nil {
				_, e = t.Exec("UPDATE run SET status='running' WHERE id=?", v.Run)
			}
		}
		if e != nil {
			return e
		}
	}
	return nil
}
func (r *Runtime) Decide(ctx context.Context, id string, allow bool) error {
	err := r.tx(ctx, func(t *sql.Tx) error {
		j := job{ID: id}
		var state string
		if e := t.QueryRow("SELECT t.run,r.session,t.state FROM task t JOIN run r ON r.id=t.run WHERE t.id=? AND t.state IN ('waiting','unknown') AND r.status=t.state", id).Scan(&j.Run, &j.Session, &state); e != nil {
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
		_, e := t.Exec("UPDATE run SET status='running' WHERE id=?", j.Run)
		return e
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
		if e := t.QueryRow("SELECT t.run,r.session,t.input FROM task t JOIN run r ON r.id=t.run WHERE t.id=? AND t.state='waiting' AND r.status='waiting'", taskID).Scan(&runID, &sessionID, &rawInput); e != nil {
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
		_, e := t.Exec("UPDATE run SET status='running' WHERE id=?", runID)
		return e
	})
	if err == nil {
		r.notify()
	}
	return err
}
func (r *Runtime) Abort(ctx context.Context, id string) error {
	var executing, childTask []string
	running := func(t *sql.Tx, run string) ([]string, error) {
		rows, e := t.Query("SELECT id FROM task WHERE run=? AND state='running'", run)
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
		if e := t.QueryRow("SELECT session FROM run WHERE id=? AND finished IS NULL", id).Scan(&j.Session); e != nil {
			return e
		}
		var e error
		if executing, e = running(t, id); e != nil {
			return e
		}
		// Only cancel the original delegated run. Later activity in the child session is independent.
		var child job
		err := t.QueryRow("SELECT r.id,c.session FROM child c JOIN task p ON p.id=c.task JOIN run r ON r.session=c.session WHERE p.run=? AND p.state='children' AND r.key=r.id AND r.finished IS NULL", id).Scan(&child.Run, &child.Session)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if e := j.finish(t, "cancelled", "check any in-flight changes"); e != nil {
			return e
		}
		if err == nil {
			if childTask, e = running(t, child.Run); e != nil {
				return e
			}
			return child.finish(t, "cancelled", "parent cancelled")
		}
		return nil
	})
	if err == nil {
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
	e := t.QueryRow(`SELECT t.id,t.run,r.session,t.kind,t.input,t.policy,t.approved,s.workspace,s.model,coalesce(p.mode,''),coalesce(p.effort,''),t.attempt,EXISTS(SELECT 1 FROM child c WHERE c.session=s.id),coalesce((SELECT c.role FROM child c WHERE c.session=s.id),''),EXISTS(SELECT 1 FROM run_delivery d WHERE d.run=r.id),coalesce(r.workdir,''),coalesce(s.leaf_id,0)
 FROM task t JOIN run r ON t.run=r.id JOIN session s ON s.id=r.session LEFT JOIN profile p ON p.session=s.id LEFT JOIN retry y ON y.task=t.id
 WHERE t.state='pending' AND coalesce(y.wake,0)<=unixepoch() AND r.status='running' AND NOT EXISTS
 (SELECT 1 FROM task x WHERE x.run=t.run AND x.rowid<t.rowid AND x.state NOT IN ('done','failed','cancelled')
  AND NOT (x.state='running' AND x.kind='tool' AND x.policy='safe' AND t.kind='tool' AND t.policy='safe'
   AND x.input NOT LIKE '%"function":{"name":"delegate"%' AND t.input NOT LIKE '%"function":{"name":"delegate"%')) ORDER BY t.rowid LIMIT 1`).Scan(&s.ID, &s.Run, &s.Session, &s.kind, &s.input, &s.policy, &s.approved, &s.workspace, &s.model, &s.mode, &s.effort, &s.attempt, &s.isChild, &s.childRole, &s.deliveryActive, &s.workdir, &s.leafID)
	if e != nil {
		return e
	}
	if s.kind == "tool" {
		var c ai.Call
		if e = json.Unmarshal([]byte(s.input), &c); e != nil {
			return e
		}
		if s.isChild && !roleAllowsTool(s.childRole, c.Function.Name) {
			e = s.toolErrorDone(t, c.ID, "error: tool "+c.Function.Name+" is not permitted for role "+s.childRole)
			s.ID = ""
			return e
		}
		if c.Function.Name == "delegate" && (r.cfg.Engine.Tools["delegate"].Schema.Name == "delegate" || s.deliveryActive) {
			e = r.delegateChild(t, s, c)
			s.ID = ""
			return e
		}
		if c.Function.Name == "update_plan" {
			e = s.savePlan(t, c)
			s.ID = ""
			return e
		}
		if c.Function.Name == "ship_babysit" {
			e = s.scheduleBabysit(t, c)
			s.ID = ""
			return e
		}
		if c.Function.Name == "ask_user" && r.cfg.Engine.Tools["ask_user"].Schema.Name == "ask_user" {
			e = s.pause(t, "waiting", "question.asked", c.Function.Arguments)
			s.ID = ""
			return e
		}
		if s.approved == 0 && (r.beforeToolCall() != nil || ((c.Function.Name == "ship_pr" || c.Function.Name == "ship_merge") && s.deliveryActive)) {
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
			if s.policy == agent.Verify && (c.Function.Name == "write" || c.Function.Name == "edit") {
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
	if _, e = t.Exec("UPDATE task SET state='running',attempt=attempt+1 WHERE id=?", s.ID); e != nil {
		return e
	}
	if e = s.event(t, "task.updated", "running"); e != nil {
		return e
	}
	if s.kind == "model" {
		if e = s.steer(t); e != nil {
			return e
		}
		if e = t.QueryRow("SELECT count(*) FROM task WHERE run=? AND kind='model'", s.Run).Scan(&s.modelTurn); e != nil {
			return e
		}
		entries, anchors, anchorID, e := branchHistory(t, s.Session, 0, 600, true)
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
		for _, v := range entries {
			s.messages = append(s.messages, v.Message)
		}
		s.messages = orderToolResults(s.messages)
		s.cacheAnchors = validAnchors
		s.anchorID = anchorID
		s.estTokens = estimateTokens(entries)
		s.branchEntries = len(entries)
		if len(entries) > 0 {
			s.leafID = entries[len(entries)-1].ID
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
		if s.preparing {
			if err := r.prepare(r.ctx, s); err != nil && r.ctx.Err() == nil {
				slog.Error("preview failed", "err", err)
			}
			continue
		}
		if s.kind == "setup" {
			if err := r.runSetupWorktree(r.ctx, s); err != nil && r.ctx.Err() == nil {
				slog.Error("worktree setup failed", "err", err)
			}
			continue
		}
		if s.kind == "gate" {
			if err := r.runCompletionGate(r.ctx, s); err != nil && r.ctx.Err() == nil {
				slog.Error("completion gate failed", "err", err)
			}
			continue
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
		maxTurns := r.maxTurns(s.isChild)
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
		if s.isChild {
			req.Tools = r.childToolsForRole(s.childRole)
		} else if s.deliveryActive {
			req.Tools = r.deliveryTools()
		}
		if s.modelTurn >= maxTurns {
			req.DisableTools = true
			req.Tools = nil
			req.Messages = append(append([]ai.Message(nil), req.Messages...), ai.Message{
				Role:    "user",
				Content: "[Turn budget reached. Tools are disabled for this final turn. Summarize what is done, what remains, and any key risks based on what you already observed.]",
			})
		} else if maxTurns > 3 && s.modelTurn == maxTurns-2 {
			req.Messages = append(append([]ai.Message(nil), req.Messages...), ai.Message{
				Role:    "user",
				Content: "[Turn budget: 2 turns left. Finish verification or prepare your final summary.]",
			})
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
				if s.policy != agent.Safe {
					r.writes.Lock()
				}
				if ctx.Err() == nil {
					if s.approved == 1 && s.policy == agent.Verify && (c.Function.Name == "write" || c.Function.Name == "edit") && !r.unchanged(ctx, s) {
						failure = errors.New("file changed after preview")
					} else {
						eng := r.cfg.Engine
						// BeforeToolCall already ran outside transaction in prepare().
						eng.BeforeToolCall = nil
						result.Message = eng.InvokeStream(ctx, r.effectiveWorkdir(s.workspace, s.workdir), c, s.approved == 1 && s.mode != "read", func(chunk string) error {
							return r.tx(ctx, func(t *sql.Tx) error { return s.event(t, "tool.output", chunk) })
						})
					}
				}
				if s.policy != agent.Safe {
					r.writes.Unlock()
				}
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	var childFP string
	if s.kind == "model" && s.isChild && s.childRole == "verifier" && failure == nil && len(result.Message.Calls) == 0 {
		childFP = workspaceFingerprint(ctx, r.effectiveWorkdir(s.workspace, s.workdir))
	}
	runCompleted := false
	err := r.tx(ctx, func(t *sql.Tx) error {
		if e := t.QueryRow("SELECT state FROM task WHERE id=?", s.ID).Scan(&state); e != nil || state != "running" {
			return e
		}
		if failure != nil {
			if s.kind == "model" && s.attempt < 2 && (strings.Contains(failure.Error(), "connection failed") || errors.Is(failure, context.DeadlineExceeded)) {
				if _, e := t.Exec("INSERT OR REPLACE INTO retry VALUES(?,unixepoch()+?)", s.ID, 1<<s.attempt); e != nil {
					return e
				}
				if _, e := t.Exec("UPDATE task SET state='pending' WHERE id=?", s.ID); e != nil {
					return e
				}
				return s.event(t, "task.retrying", failure.Error())
			}
			return s.finishWithFingerprint(t, "failed", failure.Error(), childFP)
		}
		if e := r.completeWithFingerprint(t, s, result, childFP); e != nil {
			return e
		}
		autoTitle, _ := r.autoTitleConfig()
		if s.kind == "model" && autoTitle {
			var status string
			if e := t.QueryRow("SELECT status FROM run WHERE id=?", s.Run).Scan(&status); e == nil && status == "completed" {
				runCompleted = true
			}
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		slog.Error("commit failed; restart for recovery", "err", err)
	}
	if err == nil && runCompleted {
		r.maybeAutoTitle(s.Session, s.model)
	}
}
func (r *Runtime) complete(t *sql.Tx, s step, v ai.Result) error {
	return r.completeWithFingerprint(t, s, v, "")
}
func (r *Runtime) completeWithFingerprint(t *sql.Tx, s step, v ai.Result, fp string) error {
	if _, e := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); e != nil {
		return e
	}
	if e := s.entry(t, v.Message, v.Tokens, v.Stop); e != nil {
		return e
	}
	if e := s.event(t, "task.completed", s.kind); e != nil {
		return e
	}
	if s.kind == "model" {
		if _, e := t.Exec("INSERT INTO accounting(task,input,output,cost,cached_input) VALUES(?,?,?,?,?)", s.ID, v.Usage.Input, v.Usage.Output, v.Usage.CostUSD, v.Usage.CachedInput); e != nil {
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
			if !s.isChild {
				var activeDelivery int
				if e := t.QueryRow("SELECT count(*) FROM run_delivery WHERE run=? AND status='active'", s.Run).Scan(&activeDelivery); e == nil && activeDelivery > 0 {
					return s.queue(t, "gate", "", agent.Safe)
				}
			}
			return s.finishWithFingerprint(t, "completed", "", fp)
		}
		var n int
		if e := t.QueryRow("SELECT count(*) FROM task WHERE run=? AND kind='model'", s.Run).Scan(&n); e != nil {
			return e
		}
		maxTurns := r.maxTurns(s.isChild)
		if n >= maxTurns && len(v.Message.Calls) > 0 {
			// Final wind-down turn should not execute further tools; finish cleanly.
			return s.finishWithFingerprint(t, "completed", "turn budget reached", fp)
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
	var c ai.Call
	if json.Unmarshal([]byte(s.input), &c) == nil && strings.HasPrefix(c.Function.Name, "ship_") {
		r.recordShipResultTx(t, s, c.Function.Name, v.Message.Content)
	}
	kind := "tool.completed"
	if strings.HasPrefix(v.Message.Content, "error:") {
		kind = "tool.failed"
	}
	return s.event(t, kind, v.Message.Content)
}
