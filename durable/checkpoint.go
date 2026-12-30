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
	"io/fs"
	"os"
)

const maxEditableBytes = 1 << 20

func readCurrent(root, path string) (string, bool, error) {
	r, e := os.OpenRoot(root)
	if e != nil {
		return "", false, e
	}
	defer r.Close()
	st, e := r.Lstat(path)
	if errors.Is(e, fs.ErrNotExist) {
		return "", false, nil
	}
	if e != nil {
		return "", false, e
	}
	if !st.Mode().IsRegular() {
		return "", false, errors.New("regular file required")
	}
	f, e := r.Open(path)
	if e != nil {
		return "", false, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, maxEditableBytes+1))
	if len(b) > maxEditableBytes {
		return "", false, errors.New("preview exceeds 1 MiB")
	}
	return string(b), true, e
}
func preview(root string, c ai.Call) (Change, error) {
	var a struct {
		Path    string
		Content *string
	}
	var d Change
	if e := json.Unmarshal([]byte(c.Function.Arguments), &a); e != nil {
		return d, e
	}
	d.Path = a.Path
	var e error
	d.Original, d.Existed, e = readCurrent(root, d.Path)
	if e != nil {
		return d, e
	}
	if c.Function.Name == "edit" {
		if !d.Existed {
			return d, fs.ErrNotExist
		}
		d.Proposed, e = tools.PreviewEdit(d.Original, c.Function.Arguments)
		return d, e
	}
	contentPtr := a.Content
	if contentPtr == nil || len(*contentPtr) > maxEditableBytes {
		return d, errors.New("invalid content")
	}
	d.Proposed = *contentPtr
	return d, nil
}

// Prepare outside SQLite. An interrupted preview has not executed the tool.
func (r *Runtime) prepare(ctx context.Context, s step) error {
	var call ai.Call
	if e := json.Unmarshal([]byte(s.input), &call); e != nil {
		return e
	}
	workdir := r.effectiveWorkdir(s.workspace, s.workdir)
	var gateRes agent.ToolGateResult
	gateFn := r.beforeToolCall()
	hasGate := gateFn != nil
	if hasGate {
		gateRes = gateFn(ctx, agent.ToolGateInput{
			UserIntent: s.userIntent,
			ToolName:   call.Function.Name,
			Arguments:  call.Function.Arguments,
			Workspace:  workdir,
			Policy:     s.policy,
		})
		if gateRes.Decision == "" {
			gateRes.Decision = agent.GateAllow
		}
	}
	needPreview := s.policy == agent.Verify && (multiTool(call.Function.Name) || call.Function.Name == "write" || call.Function.Name == "edit") && gateRes.Decision != agent.GateBlock && s.mode != "read"
	var d Change
	var err error
	var batchData []byte
	if needPreview && multiTool(call.Function.Name) {
		var changes []tools.FileDelta
		changes, err = r.prepareChanges(ctx, s, call)
		if err == nil {
			gateRes = gatePaths(ctx, gateFn, s, workdir, changes, gateRes)
			batchData, err = json.Marshal(changes)
			d = batchPreview(changes)
		}
	} else if needPreview {
		d, err = preview(workdir, call)
	}
	wake := false
	txErr := r.tx(ctx, func(t *sql.Tx) error {
		var state string
		if e := t.QueryRow("SELECT state FROM task WHERE id=?", s.ID).Scan(&state); e != nil || state != "preparing" {
			return e
		}
		if hasGate {
			gb, _ := json.Marshal(gateRes)
			if e := s.event(t, "tool.judged", string(gb)); e != nil {
				return e
			}
			if gateRes.Decision == agent.GateBlock {
				reason := gateRes.Reason
				if reason == "" {
					reason = "blocked by policy"
				}
				msg := "error: blocked: " + reason
				if _, e := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); e != nil {
					return e
				}
				if e := s.entry(t, ai.Message{Role: "tool", CallID: call.ID, Content: msg}, 0, ""); e != nil {
					return e
				}
				if e := s.event(t, "tool.failed", msg); e != nil {
					return e
				}
				if e := s.event(t, "task.completed", "tool"); e != nil {
					return e
				}
				wake = true
				return nil
			}
		}
		if needPreview {
			if err != nil {
				// Return preview/match errors to the model as a tool error so it can
				// self-correct instead of killing the entire run.
				msg := "error: " + err.Error()
				if _, e := t.Exec("UPDATE task SET state='done' WHERE id=?", s.ID); e != nil {
					return e
				}
				if e := s.entry(t, ai.Message{Role: "tool", CallID: call.ID, Content: msg}, 0, ""); e != nil {
					return e
				}
				if e := s.event(t, "tool.failed", msg); e != nil {
					return e
				}
				if e := s.event(t, "task.completed", "tool"); e != nil {
					return e
				}
				wake = true
				return nil
			}
			if batchData != nil {
				if _, e := t.Exec("INSERT OR REPLACE INTO patch VALUES(?,?)", s.ID, string(batchData)); e != nil {
					return e
				}
			}
			if _, e := t.Exec("INSERT OR REPLACE INTO checkpoint VALUES(?,?,?,?,?)", s.ID, d.Path, d.Original, d.Proposed, d.Existed); e != nil {
				return e
			}
		}
		if s.mode == "trust" {
			if _, e := t.Exec("UPDATE task SET state='pending',approved=1 WHERE id=?", s.ID); e != nil {
				return e
			}
			wake = true
			return nil
		}
		if gateRes.Decision == agent.GateAsk {
			return s.pause(t, "waiting", "approval.requested", s.input)
		}
		if s.mode == "read" {
			approved := 0
			if s.policy == agent.Safe {
				approved = 1
			}
			if _, e := t.Exec("UPDATE task SET state='pending',approved=? WHERE id=?", approved, s.ID); e != nil {
				return e
			}
			wake = true
			return nil
		}
		if s.policy == agent.Safe {
			if _, e := t.Exec("UPDATE task SET state='pending',approved=1 WHERE id=?", s.ID); e != nil {
				return e
			}
			wake = true
			return nil
		}
		if s.policy == agent.Verify && s.mode == "write" {
			if _, e := t.Exec("UPDATE task SET state='pending',approved=1 WHERE id=?", s.ID); e != nil {
				return e
			}
			wake = true
			return nil
		}
		if tool := r.cfg.Engine.Tools[call.Function.Name]; s.policy == agent.Never && tool.SandboxWrite != nil && tool.SandboxWrite(call.Function.Arguments) && (s.mode == "write" || gateRes.Source == "judge" || gateRes.Source == "beagle") {
			if _, e := t.Exec("UPDATE task SET state='pending',approved=1 WHERE id=?", s.ID); e != nil {
				return e
			}
			wake = true
			return nil
		}
		return s.pause(t, "waiting", "approval.requested", s.input)
	})
	if txErr == nil && wake {
		r.notify()
	}
	return txErr
}
func (r *Runtime) unchanged(ctx context.Context, s step) bool {
	var p, old string
	var exists bool
	if r.db.QueryRowContext(ctx, "SELECT path,original,existed FROM checkpoint WHERE task=?", s.ID).Scan(&p, &old, &exists) != nil {
		return false
	}
	v, ok, e := readCurrent(r.effectiveWorkdir(s.workspace, s.workdir), p)
	return e == nil && v == old && ok == exists
}
func (r *Runtime) verify() error {
	rows, e := r.db.Query("SELECT k.task,k.path,k.proposed,s.workspace,coalesce(r.workdir,''),coalesce(b.body,'') FROM checkpoint k LEFT JOIN patch b ON b.task=k.task JOIN task t ON t.id=k.task JOIN run r ON r.id=t.run JOIN session s ON s.id=r.session WHERE t.state='unknown' AND t.policy='verify'")
	if e != nil {
		return e
	}
	defer rows.Close()
	var matches []string
	for rows.Next() {
		var id, path, want, w, runDir, batch string
		if e = rows.Scan(&id, &path, &want, &w, &runDir, &batch); e != nil {
			return e
		}
		if batch != "" {
			var changes []tools.FileDelta
			if err := json.Unmarshal([]byte(batch), &changes); err != nil {
				return err
			}
			if tools.ChangesMatch(r.effectiveWorkdir(w, runDir), changes) {
				matches = append(matches, id)
			}
			continue
		}
		if got, ok, err := readCurrent(r.effectiveWorkdir(w, runDir), path); err == nil && ok && got == want {
			matches = append(matches, id)
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for _, id := range matches {
		if e = r.Decide(r.ctx, id, true); e != nil {
			return e
		}
	}
	return nil
}
