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
	job
	kind, input, model, workspace string
	policy                        agent.Policy
	approved                      int
	messages                      []ai.Message
}

func (j job) finish(t *sql.Tx, state, reason string) error {
	if _, e := t.Exec("UPDATE run SET status=?,finished=unixepoch() WHERE id=? AND finished IS NULL", state, j.Run); e != nil {
		return e
	}
	if _, e := t.Exec("UPDATE task SET state=? WHERE run=? AND state NOT IN ('done','failed')", state, j.Run); e != nil {
		return e
	}
	return j.event(t, "run."+state, reason)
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
				if r.cfg.ReadOnly {
					return errors.New("read only")
				}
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
func (r *Runtime) Abort(ctx context.Context, id string) error {
	err := r.tx(ctx, func(t *sql.Tx) error {
		j := job{Run: id}
		if e := t.QueryRow("SELECT session FROM run WHERE id=? AND finished IS NULL", id).Scan(&j.Session); e != nil {
			return e
		}
		return j.finish(t, "cancelled", "check any in-flight changes")
	})
	if err == nil {
		r.mu.Lock()
		if cancel := r.active[id]; cancel != nil {
			cancel()
		}
		r.mu.Unlock()
	}
	return err
}
func (r *Runtime) claim(t *sql.Tx, s *step) error {
	e := t.QueryRow(`SELECT t.id,t.run,r.session,t.kind,t.input,t.policy,t.approved,s.workspace,s.model
 FROM task t JOIN run r ON t.run=r.id JOIN session s ON s.id=r.session
 WHERE t.state='pending' AND r.status='running' AND NOT EXISTS
 (SELECT 1 FROM task x WHERE x.run=t.run AND x.state='running') ORDER BY t.rowid LIMIT 1`).Scan(&s.ID, &s.Run, &s.Session, &s.kind, &s.input, &s.policy, &s.approved, &s.workspace, &s.model)
	if e != nil {
		return e
	}
	if s.kind == "tool" && s.policy != agent.Safe && s.approved == 0 && !r.cfg.ReadOnly {
		e = s.pause(t, "waiting", "approval.requested", s.input)
		s.ID = ""
		return e
	}
	if _, e = t.Exec("UPDATE task SET state='running',attempt=attempt+1 WHERE id=?", s.ID); e != nil {
		return e
	}
	if s.kind == "model" {
		entries, e := history(t, s.Session, 0, 600, true)
		if e != nil {
			return e
		}
		for len(entries) > 0 && entries[0].Message.Role != "user" {
			entries = entries[1:]
		}
		for _, v := range entries {
			s.messages = append(s.messages, v.Message)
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
		r.execute(s)
	}
}
func (r *Runtime) execute(s step) {
	ctx, cancel := context.WithCancel(r.ctx)
	r.mu.Lock()
	r.active[s.Run] = cancel
	r.mu.Unlock()
	defer func() { cancel(); r.mu.Lock(); delete(r.active, s.Run); r.mu.Unlock() }()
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
		result, failure = r.cfg.Engine.Step(ctx, s.model, s.messages, func(d string) error {
			buf.WriteString(d)
			if time.Since(last) > 60*time.Millisecond || buf.Len() >= 4096 {
				return flush()
			}
			return ctx.Err()
		})
		if failure == nil {
			failure = flush()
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
					result.Message = r.cfg.Engine.Invoke(ctx, r.cfg.Roots[s.workspace], c, s.approved == 1 && !r.cfg.ReadOnly)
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
	err := r.tx(ctx, func(t *sql.Tx) error {
		if e := t.QueryRow("SELECT state FROM task WHERE id=?", s.ID).Scan(&state); e != nil || state != "running" {
			return e
		}
		if failure != nil {
			return s.finish(t, "failed", failure.Error())
		}
		return r.complete(t, s, result)
	})
	if err != nil && ctx.Err() == nil {
		slog.Error("commit failed; restart for recovery", "err", err)
	}
}
func (r *Runtime) complete(t *sql.Tx, s step, v ai.Result) error {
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
		if e := s.event(t, "message.completed", v.Stop); e != nil {
			return e
		}
		if e := s.event(t, "usage.updated", strconv.Itoa(v.Tokens)); e != nil {
			return e
		}
		if len(v.Message.Calls) == 0 {
			return s.finish(t, "completed", "")
		}
		var n int
		if e := t.QueryRow("SELECT count(*) FROM task WHERE run=? AND kind='model'", s.Run).Scan(&n); e != nil {
			return e
		}
		if n >= 16 || len(v.Message.Calls) > 32 {
			return s.finish(t, "failed", "turn limit")
		}
		for _, c := range v.Message.Calls {
			b, e := json.Marshal(c)
			if e != nil {
				return e
			}
			p := r.cfg.Engine.Tools[c.Function.Name].Replay
			if p == "" {
				p = agent.Never
			}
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
