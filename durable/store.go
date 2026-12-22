// Package durable owns one SQLite database and a bounded set of workers.
package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed schema.sql
var schema string

type Config struct {
	Path     string
	Roots    map[string]string
	Engine   agent.Engine
	Workers  int
	ReadOnly bool
}
type Runtime struct {
	cfg      Config
	db, lock *sql.DB
	ctx      context.Context
	stop     context.CancelFunc
	wg       sync.WaitGroup
	mu       sync.Mutex
	active   map[string]context.CancelFunc
	writes   sync.Mutex
	wake     chan struct{}
}
type Info struct {
	Workspaces, Models []string
	ReadOnly           bool
}
type Session struct{ ID, Workspace, Title, Model, Run, Status string }
type Entry struct {
	ID      int64
	Message ai.Message
	Tokens  int
	Stop    string
}
type Snapshot struct {
	Session                      Session
	Sequence                     int64
	Entries                      []Entry
	Approval, Arguments, Partial string
}
type Event struct {
	Sequence                       int64
	Session, Run, Task, Type, Data string
}
type job struct{ ID, Run, Session string }

func Open(cfg Config) (r *Runtime, err error) {
	if cfg.Workers <= 0 {
		cfg.Workers = 3
	}
	if cfg.Workers > 64 {
		return nil, errors.New("too many workers")
	}
	if cfg.Path == "" || len(cfg.Roots) == 0 {
		return nil, errors.New("database and workspace required")
	}
	x := &Runtime{cfg: cfg, active: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	x.ctx, x.stop = context.WithCancel(context.Background())
	defer func() {
		if err != nil {
			x.Close()
		}
	}()
	if cfg.Path != ":memory:" {
		path, e := filepath.Abs(cfg.Path)
		if e != nil {
			return nil, e
		}
		if strings.ContainsAny(path, "?#") {
			return nil, errors.New("invalid database path")
		}
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return nil, e
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return nil, e
		}
		f.Close()
		path, e = filepath.EvalSymlinks(path)
		if e != nil {
			return nil, e
		}
		x.cfg.Path = path
		// A separate exclusive SQLite lease survives transactions and is released by process exit.
		x.lock, e = sql.Open("sqlite", path+".lock")
		if e != nil {
			return nil, e
		}
		x.lock.SetMaxOpenConns(1)
		if _, e = x.lock.Exec("BEGIN EXCLUSIVE"); e != nil {
			return nil, errors.New("database already owned or inaccessible")
		}
	}
	x.db, err = sql.Open("sqlite", x.cfg.Path)
	if err != nil {
		return nil, err
	}
	x.db.SetMaxOpenConns(1)
	if _, err = x.db.Exec("PRAGMA busy_timeout=3000; PRAGMA foreign_keys=ON; PRAGMA journal_mode=WAL;"); err != nil {
		return nil, err
	}
	var v int
	if err = x.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return nil, err
	}
	if v > 1 {
		return nil, errors.New("newer database version")
	}
	x.cfg.Roots = map[string]string{}
	err = x.tx(x.ctx, func(t *sql.Tx) error {
		if _, e := t.Exec(schema); e != nil {
			return e
		}
		for id, dir := range cfg.Roots {
			path, e := filepath.Abs(dir)
			if e != nil {
				return e
			}
			path, e = filepath.EvalSymlinks(path)
			if e != nil {
				return e
			}
			st, e := os.Stat(path)
			if e != nil || !st.IsDir() || id == "" {
				return errors.New("invalid workspace")
			}
			if x.cfg.Path != ":memory:" {
				rel, _ := filepath.Rel(path, x.cfg.Path)
				if filepath.IsLocal(rel) {
					return errors.New("store the database outside the workspace")
				}
			}
			if _, e = t.Exec("INSERT OR IGNORE INTO workspace VALUES(?,?)", id, path); e != nil {
				return e
			}
			var old string
			if e = t.QueryRow("SELECT root FROM workspace WHERE id=?", id).Scan(&old); e != nil || old != path {
				return errors.New("workspace identity changed")
			}
			x.cfg.Roots[id] = path
		}
		rows, e := t.Query("SELECT id,root FROM workspace")
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id, path string
			if e = rows.Scan(&id, &path); e != nil {
				return e
			}
			if x.cfg.Roots[id] != path {
				return errors.New("missing previously registered workspace: " + id)
			}
		}
		if e = rows.Err(); e != nil {
			return e
		}
		return recoverJobs(t)
	})
	if err != nil {
		return nil, err
	}
	for range cfg.Workers {
		x.wg.Add(1)
		go x.worker()
	}
	return x, nil
}
func (r *Runtime) Close() error {
	r.stop()
	r.wg.Wait()
	if r.lock != nil {
		defer r.lock.Close()
	}
	if r.db != nil {
		return r.db.Close()
	}
	return nil
}
func (r *Runtime) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	t, e := r.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer t.Rollback()
	if e = fn(t); e != nil {
		return e
	}
	return t.Commit()
}
func (r *Runtime) notify() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}
func (j job) event(t *sql.Tx, k, d string) error {
	_, e := t.Exec("INSERT INTO event(session,run,task,kind,data) VALUES(?,?,?,?,?)", j.Session, j.Run, j.ID, k, d)
	return e
}
func (j job) entry(t *sql.Tx, m ai.Message, tokens int, stop string) error {
	b, e := json.Marshal(m)
	if e != nil {
		return e
	}
	_, e = t.Exec("INSERT INTO entry(session,run,body,tokens,stop) VALUES(?,?,?,?,?)", j.Session, j.Run, string(b), tokens, stop)
	return e
}
func (j job) queue(t *sql.Tx, kind, raw string, p agent.Policy) error {
	j.ID = rand.Text()
	if _, e := t.Exec("INSERT INTO task(id,run,kind,input,policy,state) VALUES(?,?,?,?,?,'pending')", j.ID, j.Run, kind, raw, p); e != nil {
		return e
	}
	return j.event(t, "task.created", kind)
}
func (r *Runtime) Info(context.Context) (Info, error) {
	i := Info{ReadOnly: r.cfg.ReadOnly}
	for w := range r.cfg.Roots {
		i.Workspaces = append(i.Workspaces, w)
	}
	for m := range r.cfg.Engine.Providers {
		i.Models = append(i.Models, m)
	}
	sort.Strings(i.Workspaces)
	sort.Strings(i.Models)
	return i, nil
}
func (r *Runtime) Create(ctx context.Context, s Session) (string, error) {
	if r.cfg.Roots[s.Workspace] == "" || r.cfg.Engine.Providers[s.Model] == nil {
		return "", errors.New("unknown workspace or model")
	}
	j := job{Session: rand.Text()}
	return j.Session, r.tx(ctx, func(t *sql.Tx) error {
		if _, e := t.Exec("INSERT INTO session(id,workspace,title,model) VALUES(?,?,?,?)", j.Session, s.Workspace, s.Title, s.Model); e != nil {
			return e
		}
		return j.event(t, "session.created", s.Title)
	})
}
func (r *Runtime) Submit(ctx context.Context, id, key, prompt string) (string, error) {
	if key == "" || strings.TrimSpace(prompt) == "" || len(prompt) > 128<<10 {
		return "", errors.New("key and prompt required (128 KiB max)")
	}
	j := job{Session: id, Run: rand.Text()}
	err := r.tx(ctx, func(t *sql.Tx) error {
		var prev, input string
		e := t.QueryRow("SELECT id,prompt FROM run WHERE session=? AND key=?", id, key).Scan(&prev, &input)
		if e == nil {
			if input != prompt {
				return errors.New("key reused with different prompt")
			}
			j.Run = prev
			return nil
		}
		if e != sql.ErrNoRows {
			return e
		}
		if _, e = t.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?,'running')", j.Run, id, key, prompt); e != nil {
			return errors.New("invalid session or run already active")
		}
		if e = j.entry(t, ai.Message{Role: "user", Content: prompt}, 0, ""); e != nil {
			return e
		}
		if e = j.event(t, "submission.accepted", prompt); e != nil {
			return e
		}
		if e = j.event(t, "run.started", ""); e != nil {
			return e
		}
		return j.queue(t, "model", "", agent.Safe)
	})
	if err == nil {
		r.notify()
	}
	return j.Run, err
}

const sessions = "SELECT s.id,s.workspace,s.title,s.model,coalesce(r.id,''),coalesce(r.status,'idle') FROM session s LEFT JOIN run r ON r.rowid=(SELECT max(rowid) FROM run WHERE session=s.id)"

func (r *Runtime) List(ctx context.Context) (out []Session, err error) {
	rows, e := r.db.QueryContext(ctx, sessions+" ORDER BY s.rowid DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var s Session
		if e = rows.Scan(&s.ID, &s.Workspace, &s.Title, &s.Model, &s.Run, &s.Status); e != nil {
			return nil, e
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
func history(t *sql.Tx, id string, before int64, limit int, model bool) (out []Entry, err error) {
	q := "SELECT e.id,body,tokens,stop FROM entry e JOIN run r ON r.id=e.run WHERE e.session=? AND (?=0 OR e.id<?)"
	if model {
		q += " AND r.status IN ('completed','running')"
	}
	rows, e := t.Query(q+" ORDER BY e.id DESC LIMIT ?", id, before, before, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var v Entry
		var raw string
		if e = rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &v.Message); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}
func (r *Runtime) Snapshot(ctx context.Context, id string, before int64) (v Snapshot, err error) {
	err = r.tx(ctx, func(t *sql.Tx) error {
		s := &v.Session
		if e := t.QueryRow(sessions+" WHERE s.id=?", id).Scan(&s.ID, &s.Workspace, &s.Title, &s.Model, &s.Run, &s.Status); e != nil {
			return e
		}
		if e := t.QueryRow("SELECT coalesce(max(seq),0) FROM event WHERE session=?", id).Scan(&v.Sequence); e != nil {
			return e
		}
		if s.Status == "waiting" || s.Status == "unknown" {
			if e := t.QueryRow("SELECT id,input FROM task WHERE run=? AND state=?", s.Run, s.Status).Scan(&v.Approval, &v.Arguments); e != nil {
				return e
			}
		}
		if s.Status == "running" {
			if e := t.QueryRow("SELECT coalesce(group_concat(data,'' ORDER BY seq),'') FROM event WHERE session=? AND kind='message.delta' AND seq>(SELECT coalesce(max(seq),0) FROM event WHERE session=? AND kind IN ('message.started','message.completed','run.started'))", id, id).Scan(&v.Partial); e != nil {
				return e
			}
		}
		var e error
		v.Entries, e = history(t, id, before, 100, false)
		return e
	})
	return
}

// Events reads committed pages. A slow reader holds no connection between pages.
func (r *Runtime) Events(ctx context.Context, id string, after int64) (out []Event, err error) {
	rows, e := r.db.QueryContext(ctx, "SELECT seq,session,run,task,kind,data FROM event WHERE session=? AND seq>? ORDER BY seq LIMIT 64", id, after)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var v Event
		if e = rows.Scan(&v.Sequence, &v.Session, &v.Run, &v.Task, &v.Type, &v.Data); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (r *Runtime) Watch(ctx context.Context, id string, after int64, send func(Event) error) error {
	for {
		events, e := r.Events(ctx, id, after)
		if e != nil {
			return e
		}
		for _, v := range events {
			if e = send(v); e != nil {
				return e
			}
			after = v.Sequence
		}
		if len(events) < 64 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-r.ctx.Done():
				return r.ctx.Err()
			case <-time.After(75 * time.Millisecond):
			}
		}
	}
}
