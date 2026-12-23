package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/QinYangWang/brus/ai"
	"io"
	"io/fs"
	"os"
	"strings"
)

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
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if len(b) > 65536 {
		return "", false, errors.New("preview exceeds 64 KiB")
	}
	return string(b), true, e
}
func preview(root string, c ai.Call) (Change, error) {
	var a map[string]string
	var d Change
	if e := json.Unmarshal([]byte(c.Function.Arguments), &a); e != nil {
		return d, e
	}
	d.Path = a["path"]
	var e error
	d.Original, d.Existed, e = readCurrent(root, d.Path)
	if e != nil {
		return d, e
	}
	var ok bool
	d.Proposed, ok = a["content"]
	if !ok || len(d.Proposed) > 65536 {
		return d, errors.New("invalid content")
	}
	if c.Function.Name == "edit" {
		if a["old"] == "" || strings.Count(d.Original, a["old"]) != 1 {
			return d, errors.New("expected one match")
		}
		d.Proposed = strings.Replace(d.Original, a["old"], d.Proposed, 1)
	}
	return d, nil
}

// Prepare outside SQLite. An interrupted preview has not executed the tool.
func (r *Runtime) prepare(ctx context.Context, s step) error {
	var call ai.Call
	if e := json.Unmarshal([]byte(s.input), &call); e != nil {
		return e
	}
	d, err := preview(r.workspaceRoot(s.workspace), call)
	return r.tx(ctx, func(t *sql.Tx) error {
		var state string
		if e := t.QueryRow("SELECT state FROM task WHERE id=?", s.ID).Scan(&state); e != nil || state != "preparing" {
			return e
		}
		if err != nil {
			return s.finish(t, "failed", err.Error())
		}
		if _, e := t.Exec("INSERT INTO checkpoint VALUES(?,?,?,?,?)", s.ID, d.Path, d.Original, d.Proposed, d.Existed); e != nil {
			return e
		}
		if s.mode == "write" {
			_, e := t.Exec("UPDATE task SET state='pending',approved=1 WHERE id=?", s.ID)
			return e
		}
		return s.pause(t, "waiting", "approval.requested", s.input)
	})
}
func (r *Runtime) unchanged(ctx context.Context, s step) bool {
	var p, old string
	var exists bool
	if r.db.QueryRowContext(ctx, "SELECT path,original,existed FROM checkpoint WHERE task=?", s.ID).Scan(&p, &old, &exists) != nil {
		return false
	}
	v, ok, e := readCurrent(r.workspaceRoot(s.workspace), p)
	return e == nil && v == old && ok == exists
}
func (r *Runtime) verify() error {
	rows, e := r.db.Query("SELECT k.task,k.path,k.proposed,s.workspace FROM checkpoint k JOIN task t ON t.id=k.task JOIN run r ON r.id=t.run JOIN session s ON s.id=r.session WHERE t.state='unknown' AND t.policy='verify'")
	if e != nil {
		return e
	}
	defer rows.Close()
	var matches []string
	for rows.Next() {
		var id, path, want, w string
		if e = rows.Scan(&id, &path, &want, &w); e != nil {
			return e
		}
		if got, ok, err := readCurrent(r.workspaceRoot(w), path); err == nil && ok && got == want {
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
