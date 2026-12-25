package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"io"
	"io/fs"
	"os"
	"strings"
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
	type editHunk struct {
		Old        *string `json:"old"`
		OldText    *string `json:"oldText"`
		Content    *string `json:"content"`
		NewText    *string `json:"newText"`
		ReplaceAll bool    `json:"replace_all"`
	}
	var a struct {
		Path       string          `json:"path"`
		Old        *string         `json:"old"`
		OldText    *string         `json:"oldText"`
		Content    *string         `json:"content"`
		NewText    *string         `json:"newText"`
		ReplaceAll bool            `json:"replace_all"`
		Edits      json.RawMessage `json:"edits"`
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
		var hunks []editHunk
		trimmed := strings.TrimSpace(string(a.Edits))
		if trimmed != "" && trimmed != "null" {
			rawEdits := []byte(trimmed)
			if rawEdits[0] == '"' {
				var inner string
				if err := json.Unmarshal(rawEdits, &inner); err != nil {
					return d, err
				}
				rawEdits = []byte(strings.TrimSpace(inner))
			}
			if len(rawEdits) > 0 && rawEdits[0] == '[' {
				if err := json.Unmarshal(rawEdits, &hunks); err != nil {
					return d, err
				}
			} else if len(rawEdits) > 0 && rawEdits[0] == '{' {
				var single editHunk
				if err := json.Unmarshal(rawEdits, &single); err != nil {
					return d, err
				}
				hunks = []editHunk{single}
			}
		}
		if a.Old != nil || a.OldText != nil || a.Content != nil || a.NewText != nil {
			hunks = append(hunks, editHunk{
				Old: a.Old, OldText: a.OldText, Content: a.Content, NewText: a.NewText, ReplaceAll: a.ReplaceAll,
			})
		}
		if len(hunks) == 0 {
			return d, errors.New("edit 1: missing old text")
		}
		bom, body := "", d.Original
		if strings.HasPrefix(body, "\ufeff") {
			bom, body = "\ufeff", body[len("\ufeff"):]
		}
		eol := "\n"
		if strings.Contains(body, "\r\n") {
			eol = "\r\n"
		}
		norm := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n") }
		updated := norm(body)
		for i, h := range hunks {
			oldPtr := h.Old
			if oldPtr == nil {
				oldPtr = h.OldText
			}
			newPtr := h.Content
			if newPtr == nil {
				newPtr = h.NewText
			}
			if oldPtr == nil || *oldPtr == "" {
				return d, fmt.Errorf("edit %d: missing old text", i+1)
			}
			if newPtr == nil {
				return d, fmt.Errorf("edit %d: invalid content", i+1)
			}
			oldNorm := norm(*oldPtr)
			newNorm := norm(*newPtr)
			n := strings.Count(updated, oldNorm)
			if n == 0 {
				if len(hunks) > 1 {
					return d, fmt.Errorf("edit %d: old text not found", i+1)
				}
				return d, errors.New("old text not found")
			}
			if !h.ReplaceAll && n != 1 {
				return d, fmt.Errorf("expected 1 match, found %d", n)
			}
			if h.ReplaceAll {
				updated = strings.ReplaceAll(updated, oldNorm, newNorm)
			} else {
				updated = strings.Replace(updated, oldNorm, newNorm, 1)
			}
		}
		if eol == "\r\n" {
			updated = strings.ReplaceAll(updated, "\n", "\r\n")
		}
		updated = bom + updated
		if len(updated) > maxEditableBytes {
			return d, errors.New("content exceeds 1 MiB")
		}
		d.Proposed = updated
		return d, nil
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
	if (call.Function.Name == "ship_pr" || call.Function.Name == "ship_merge") && s.deliveryActive && gateRes.Decision != agent.GateBlock {
		var delivery *DeliveryView
		var verFP string
		_ = r.tx(ctx, func(t *sql.Tx) error {
			delivery, verFP, _ = loadDeliveryTx(t, s.Run)
			return nil
		})
		if delivery != nil {
			if call.Function.Name == "ship_merge" && delivery.Autonomy != "autopilot" {
				hasGate = true
				gateRes = agent.ToolGateResult{
					Decision: agent.GateBlock,
					Reason:   "ship_merge is allowed only in autopilot autonomy mode",
					Source:   "delivery-guard",
				}
			} else if call.Function.Name == "ship_pr" && delivery.Autonomy != "pr" && delivery.Autonomy != "autopilot" {
				hasGate = true
				gateRes = agent.ToolGateResult{
					Decision: agent.GateBlock,
					Reason:   "ship_pr is disabled for local autonomy mode",
					Source:   "delivery-guard",
				}
			} else if delivery.RequireVerifier {
				curFP := workspaceFingerprint(ctx, r.effectiveWorkdir(s.workspace, delivery.Workdir))
				if delivery.Verdict != "pass" || verFP == "" || verFP != curFP {
					hasGate = true
					gateRes = agent.ToolGateResult{
						Decision: agent.GateBlock,
						Reason:   call.Function.Name + " requires a fresh verifier PASS matching the current workspace",
						Source:   "delivery-guard",
					}
				}
			}
		}
	}
	needPreview := s.policy == agent.Verify && (call.Function.Name == "write" || call.Function.Name == "edit") && gateRes.Decision != agent.GateBlock && s.mode != "read"
	var d Change
	var err error
	if needPreview {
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
			if _, e := t.Exec("INSERT INTO checkpoint VALUES(?,?,?,?,?)", s.ID, d.Path, d.Original, d.Proposed, d.Existed); e != nil {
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
	rows, e := r.db.Query("SELECT k.task,k.path,k.proposed,s.workspace,coalesce(r.workdir,'') FROM checkpoint k JOIN task t ON t.id=k.task JOIN run r ON r.id=t.run JOIN session s ON s.id=r.session WHERE t.state='unknown' AND t.policy='verify'")
	if e != nil {
		return e
	}
	defer rows.Close()
	var matches []string
	for rows.Next() {
		var id, path, want, w, runDir string
		if e = rows.Scan(&id, &path, &want, &w, &runDir); e != nil {
			return e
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
