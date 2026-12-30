package durable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

func multiTool(name string) bool { return name == "apply_patch" || name == "workspace" }
func (r *Runtime) prepareChanges(ctx context.Context, s step, c ai.Call) ([]tools.FileDelta, error) {
	root := r.effectiveWorkdir(s.workspace, s.workdir)
	if c.Function.Name == "apply_patch" {
		return tools.PlanPatch(root, c.Function.Arguments)
	}
	var a struct{ Action, ID, Path string }
	if json.Unmarshal([]byte(c.Function.Arguments), &a) != nil || a.Action != "rollback" || a.ID == "" {
		return nil, errors.New("rollback requires checkpoint id")
	}
	var data string
	err := r.db.QueryRowContext(ctx, `SELECT coalesce(b.body,json_array(json_object('Path',k.path,'Before',CASE WHEN k.existed THEN k.original ELSE NULL END,'After',k.proposed))) FROM task t JOIN run r ON r.id=t.run
 LEFT JOIN patch b ON b.task=t.id LEFT JOIN checkpoint k ON k.task=t.id
 WHERE t.id=? AND r.session=? AND r.workdir=? AND t.state='done' AND (k.task IS NOT NULL OR b.task IS NOT NULL)
 AND EXISTS(SELECT 1 FROM event WHERE task=t.id AND kind='tool.completed')`, a.ID, s.Session, s.workdir).Scan(&data)
	if err != nil {
		return nil, errors.New("no matching completed checkpoint in this session and worktree")
	}
	var source, out []tools.FileDelta
	if err = json.Unmarshal([]byte(data), &source); err != nil {
		return nil, err
	}
	for _, d := range source {
		if a.Path != "" && d.Path != a.Path {
			continue
		}
		out = append(out, d)
	}
	if !tools.ChangesMatch(root, out) {
		return nil, errors.New("rollback conflict: path missing or changed since checkpoint")
	}
	for i, d := range out {
		out[i].Before, out[i].After = d.After, d.Before
	}
	return out, nil
}

func (r *Runtime) listChanges(ctx context.Context, s step) (string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT t.id,k.path FROM checkpoint k JOIN task t ON t.id=k.task JOIN run r ON r.id=t.run WHERE r.session=? AND r.workdir=? AND t.state='done' AND EXISTS(SELECT 1 FROM event WHERE task=t.id AND kind='tool.completed') ORDER BY t.rowid DESC LIMIT 40`, s.Session, s.workdir)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var id, path string
		if err = rows.Scan(&id, &path); err != nil {
			return "", err
		}
		fmt.Fprintln(&b, id, path)
	}
	return b.String(), rows.Err()
}

func (r *Runtime) applyApproved(ctx context.Context, s step) (string, error) {
	var data string
	if e := r.db.QueryRowContext(ctx, "SELECT body FROM patch WHERE task=?", s.ID).Scan(&data); e != nil {
		return "", e
	}
	var changes []tools.FileDelta
	if e := json.Unmarshal([]byte(data), &changes); e != nil {
		return "", e
	}
	out, e := tools.ApplyChanges(ctx, r.effectiveWorkdir(s.workspace, s.workdir), changes)
	return "checkpoint " + s.ID + "\n" + out, e
}

// The legacy preview remains readable by clients expecting a single Change.
func batchPreview(batch []tools.FileDelta) Change {
	var paths []string
	var before, after strings.Builder
	for _, d := range batch {
		paths = append(paths, d.Path)
		if d.Before != nil {
			fmt.Fprintf(&before, "--- %q\n%s\n", d.Path, *d.Before)
		}
		if d.After != nil {
			fmt.Fprintf(&after, "--- %q\n%s\n", d.Path, *d.After)
		}
	}
	return Change{Path: strings.Join(paths, ", "), Original: before.String(), Proposed: after.String(), Existed: true}
}

func gatePaths(ctx context.Context, gate agent.ToolGate, s step, root string, changes []tools.FileDelta, prior agent.ToolGateResult) agent.ToolGateResult {
	if gate == nil {
		return prior
	}
	for _, d := range changes {
		arg, _ := json.Marshal(map[string]any{"path": d.Path, "content": d.After})
		res := gate(ctx, agent.ToolGateInput{ToolName: "write", Arguments: string(arg), Workspace: root, Policy: agent.Verify, UserIntent: s.userIntent})
		switch res.Decision {
		case agent.GateBlock:
			return res
		case agent.GateAsk:
			prior = res
		}
	}
	return prior
}
