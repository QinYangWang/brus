// Package durable owns one SQLite database and a bounded set of workers.
package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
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

var ErrUnsupportedDatabaseVersion = errors.New("unsupported database version")

type Config struct {
	Path           string
	Roots          map[string]string
	Tools          map[string]agent.Tool
	Models         map[string]ModelEndpoint
	BeforeToolCall agent.ToolGate
	// ProviderName labels the models registered by the host.
	ProviderName string
	Workers      int
	// ProvidersPath sets the Brus provider metadata file location. When empty
	// providers are kept in memory only.
	ProvidersPath string
	// Secrets overrides encrypted local storage (memory when ProvidersPath is empty).
	Secrets SecretStore
	// Prompt customizes the system prompt. Workspace files take precedence.
	Prompt agent.PromptConfig
	// MaxTurns bounds main-session model turns per run (default 200).
	MaxTurns int
	// ChildMaxTurns bounds delegated child-session model turns per run (default 12).
	ChildMaxTurns int
	// CompactTokens sets the estimated active-branch token threshold for epoch
	// compaction (default 32000).
	CompactTokens int
	// SkillsDirs configures external read-only skill roots for progressive disclosure.
	SkillsDirs []string
	// AutoTitle generates a concise session title asynchronously after the
	// first completed run when the session has not been manually renamed.
	AutoTitle bool
	// TitleModel optionally selects a specific provider model ID for auto-titling.
	// When empty, the session's active model is reused.
	TitleModel string
	// ConfigPath points to the non-secret runtime config.json file.
	ConfigPath string
	// Settings seeds live runtime settings (when nil, derived from Config fields).
	Settings *RuntimeSettings
	// BeagleStatus reports initial Beagle guard state ("model", "rules", "disabled", or "error").
	BeagleStatus string
	// BeagleDetail provides optional status detail (for example model file path).
	BeagleDetail string
	// ApplySettings rebuilds the BeforeToolCall gate chain outside transactions
	// when UpdateSettings is called.
	ApplySettings func(RuntimeSettings) (gate agent.ToolGate, beagleStatus, beagleDetail string, err error)
}
type ModelEndpoint struct {
	Model   ai.Model
	Options ai.StreamOptions
	Resolve func(ctx context.Context, opts ai.StreamOptions) (ai.StreamOptions, error)
	Stream  ai.StreamFunc
}
type Runtime struct {
	outputs         outputCache
	cfg             Config
	db, lock        *sql.DB
	ctx             context.Context
	stop            context.CancelFunc
	wg              sync.WaitGroup
	mu              sync.Mutex
	closeOnce       sync.Once
	closeErr        error
	rootMu          sync.RWMutex
	modelMu         sync.RWMutex
	models          map[string]ModelEndpoint
	modelProviders  map[string]string
	noEffortModels  map[string]bool
	tools           map[string]agent.Tool
	settingsMu      sync.RWMutex
	settings        RuntimeSettings
	bootSettings    RuntimeSettings
	gateFn          agent.ToolGate
	beagleStatus    string
	beagleDetail    string
	restartRequired bool
	providers       *providerStore
	storedModels    map[string]bool
	logins          providerLoginManager
	active          map[string]context.CancelFunc
	writes          sync.Mutex
	wake            chan struct{}
	gate            chan struct{}
}
type Info struct {
	Workspaces, Models  []string
	ModelProviders      map[string]string `json:",omitempty"`
	ModelsWithoutEffort []string          `json:",omitempty"`
}
type Session struct {
	ID, Workspace, Title, Model, Run, Status, Parent, Effort, Mode string
	AgentRole                                                      string `json:",omitempty"`
}
type Entry struct {
	ID       int64
	ParentID int64  `json:"parent,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Message  ai.ChatMessage
	Tokens   int
	Stop     string
	RunID    string `json:"run,omitempty"`
	Status   string `json:"status,omitempty"`
	Created  int64  `json:"created,omitempty"`
	Finished int64  `json:"finished,omitempty"`
}
type Question struct {
	TaskID      string   `json:"taskId"`
	Question    string   `json:"question"`
	Options     []string `json:"options,omitempty"`
	MultiSelect bool     `json:"multiSelect,omitempty"`
}

type Process struct{ ID, Command, Status string }

type Snapshot struct {
	Processes                    []Process
	Tasks                        []Task
	Change                       *Change
	Usage                        ai.Usage
	Session                      Session
	Sequence                     int64
	LeafID                       int64 `json:"leafId,omitempty"`
	Entries                      []Entry
	Approval, Arguments, Partial string
	PartialThinking              string    `json:",omitempty"`
	ApprovalReason               string    `json:",omitempty"`
	Error                        string    `json:",omitempty"`
	Question                     *Question `json:",omitempty"`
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
	if cfg.Path == "" {
		return nil, errors.New("database required")
	}
	if cfg.Tools == nil {
		cfg.Tools = tools.Builtins(tools.Options{})
	}
	x := &Runtime{
		cfg: cfg, active: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1), gate: make(chan struct{}, 64),
		storedModels: map[string]bool{}, tools: cfg.Tools,
		models: make(map[string]ModelEndpoint, len(cfg.Models)), modelProviders: map[string]string{}, noEffortModels: map[string]bool{},
	}
	for name, ep := range cfg.Models {
		x.models[name] = ep
		if ep.Options.ThinkingLevel == ai.ThinkingOff {
			x.noEffortModels[name] = true
		}
	}
	x.initSettings()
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
	if v != 0 && v != 6 && v != 7 {
		return nil, fmt.Errorf("%w: got %d, want 7", ErrUnsupportedDatabaseVersion, v)
	}
	x.cfg.Roots = map[string]string{}
	err = x.tx(x.ctx, func(t *sql.Tx) error {
		if v == 6 {
			if e := migrateV6ToV7(t); e != nil {
				return e
			}
		}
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
			if existing, ok := x.cfg.Roots[id]; ok {
				if existing != path {
					return errors.New("workspace identity changed")
				}
				continue
			}
			if x.cfg.Path != ":memory:" {
				rel, _ := filepath.Rel(path, x.cfg.Path)
				if filepath.IsLocal(rel) {
					return errors.New("store the database outside the workspace")
				}
			}
			x.cfg.Roots[id] = path
		}
		if e = rows.Err(); e != nil {
			return e
		}
		if v != 0 {
			if err := x.migratePendingToolNames(t); err != nil {
				return err
			}
		}
		if err := x.recoverJobs(t); err != nil {
			return err
		}
		if err := recoverProcesses(t); err != nil {
			return err
		}
		return reconcileRecoveredTasks(t)
	})
	if err != nil {
		return nil, err
	}
	if err = x.verify(); err != nil {
		return nil, err
	}
	if err = x.initProviders(cfg.ProvidersPath, cfg.Secrets); err != nil {
		return nil, err
	}
	for range cfg.Workers {
		x.wg.Add(1)
		go x.worker()
	}
	return x, nil
}
func (r *Runtime) Close() error {
	r.closeOnce.Do(func() {
		if r.stop != nil {
			r.stop()
		}
		r.wg.Wait()
		if r.lock != nil {
			_ = r.lock.Close()
		}
		if r.db != nil {
			r.closeErr = r.db.Close()
		}
	})
	return r.closeErr
}
func (r *Runtime) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	select {
	case r.gate <- struct{}{}:
		defer func() { <-r.gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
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
func (j job) entry(t *sql.Tx, m ai.ChatMessage, tokens int, stop string) error {
	if tr, ok := ai.AsToolResult(m); ok && tr.ToolCallID == "command:"+j.Run {
		return j.finishCommand(t, ai.MessageText(tr))
	}
	_, err := j.entryKind(t, "message", m, tokens, stop)
	return err
}

func (j job) entryKind(t *sql.Tx, kind string, m ai.ChatMessage, tokens int, stop string) (int64, error) {
	if kind == "" {
		kind = "message"
	}
	b, e := marshalChatMessage(m)
	if e != nil {
		return 0, e
	}
	var parent sql.NullInt64
	parentHash := ""
	if e = t.QueryRow("SELECT leaf_id FROM session WHERE id=?", j.Session).Scan(&parent); e != nil {
		return 0, e
	}
	if parent.Valid {
		_ = t.QueryRow("SELECT coalesce(prefix_hash,'') FROM entry WHERE id=?", parent.Int64).Scan(&parentHash)
	}
	rawBody := string(b)
	hash := computePrefixHash(parentHash, kind, rawBody)
	var id int64
	if messageRole(m) == "toolResult" && len(b) > 8192 {
		res, err := t.Exec("INSERT INTO entry(session,run,body,tokens,stop,parent_id,kind,prefix_hash) VALUES(?,?,?,?,?,?,?,?)", j.Session, j.Run, "{}", tokens, stop, parent, kind, hash)
		if err != nil {
			return 0, err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return 0, err
		}
		if _, err = t.Exec("INSERT INTO large_output VALUES(?,?)", id, rawBody); err != nil {
			return 0, err
		}
	} else {
		res, err := t.Exec("INSERT INTO entry(session,run,body,tokens,stop,parent_id,kind,prefix_hash) VALUES(?,?,?,?,?,?,?,?)", j.Session, j.Run, rawBody, tokens, stop, parent, kind, hash)
		if err != nil {
			return 0, err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return 0, err
		}
	}
	if _, e = t.Exec("UPDATE session SET leaf_id=? WHERE id=?", id, j.Session); e != nil {
		return 0, e
	}
	return id, nil
}
func (j job) queue(t *sql.Tx, kind, raw string, p agent.Policy) error {
	j.ID = rand.Text()
	if _, e := t.Exec("INSERT INTO task(id,run,kind,input,policy,state) VALUES(?,?,?,?,?,'pending')", j.ID, j.Run, kind, raw, p); e != nil {
		return e
	}
	return j.event(t, "task.created", kind)
}
func (r *Runtime) workspaceRoot(id string) string {
	r.rootMu.RLock()
	defer r.rootMu.RUnlock()
	return r.cfg.Roots[id]
}

// WorkspaceRoots returns a copy of workspace ID to filesystem root mappings.
func (r *Runtime) WorkspaceRoots() map[string]string {
	r.rootMu.RLock()
	defer r.rootMu.RUnlock()
	out := make(map[string]string, len(r.cfg.Roots))
	for id, root := range r.cfg.Roots {
		out[id] = root
	}
	return out
}

func (r *Runtime) workspaceRootsSnapshot() []string {
	r.rootMu.RLock()
	defer r.rootMu.RUnlock()
	out := make([]string, 0, len(r.cfg.Roots))
	for _, root := range r.cfg.Roots {
		out = append(out, root)
	}
	return out
}

func (r *Runtime) Info(context.Context) (Info, error) {
	i := Info{ModelProviders: make(map[string]string)}
	r.rootMu.RLock()
	for w := range r.cfg.Roots {
		i.Workspaces = append(i.Workspaces, w)
	}
	r.rootMu.RUnlock()
	r.modelMu.RLock()
	for m := range r.models {
		i.Models = append(i.Models, m)
		name := r.modelProviders[m]
		if name == "" {
			name = r.cfg.ProviderName
		}
		if r.noEffortModels[m] {
			i.ModelsWithoutEffort = append(i.ModelsWithoutEffort, m)
		}
		if name != "" {
			i.ModelProviders[m] = name
		}
	}
	r.modelMu.RUnlock()
	sort.Strings(i.Workspaces)
	sort.Strings(i.Models)
	sort.Strings(i.ModelsWithoutEffort)
	return i, nil
}
func (r *Runtime) Create(ctx context.Context, s Session) (string, error) {
	if r.workspaceRoot(s.Workspace) == "" || !r.hasModel(s.Model) {
		return "", errors.New("unknown workspace or model")
	}
	j := job{Session: rand.Text()}
	return j.Session, r.tx(ctx, func(t *sql.Tx) error {
		if s.Parent != "" || s.Mode != "" && s.Mode != "ask" && s.Mode != "read" && s.Mode != "write" && s.Mode != "trust" {
			return errors.New("invalid profile")
		}
		switch s.Effort {
		case "", "low", "medium", "high":
		default:
			return errors.New("invalid effort")
		}
		return createSession(t, j.Session, s)
	})
}

const sessions = "SELECT s.id,s.workspace,s.title,s.model,coalesce(r.id,''),coalesce(r.status,'idle'),coalesce(p.parent,''),coalesce(p.effort,''),coalesce(p.mode,''),coalesce(c.role,'') FROM session s LEFT JOIN child c ON c.session=s.id LEFT JOIN profile p ON p.session=s.id LEFT JOIN run r ON r.rowid=(SELECT max(rowid) FROM run WHERE session=s.id)"

func scanSession(row interface{ Scan(...any) error }) (Session, error) {
	var s Session
	err := row.Scan(&s.ID, &s.Workspace, &s.Title, &s.Model, &s.Run, &s.Status, &s.Parent, &s.Effort, &s.Mode, &s.AgentRole)
	return s, err
}

func loadSessionRow(t *sql.Tx, id string) (Session, error) {
	return scanSession(t.QueryRow(sessions+" WHERE s.id=?", id))
}

func (r *Runtime) List(ctx context.Context) (out []Session, err error) {
	rows, e := r.db.QueryContext(ctx, sessions+" ORDER BY s.rowid DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		s, e := scanSession(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
func history(t *sql.Tx, id string, before int64, limit int, model bool) (out []Entry, err error) {
	q := "SELECT e.id,coalesce(l.body,e.body),tokens,stop,r.id,r.status,r.created,coalesce(r.finished,0) FROM entry e LEFT JOIN large_output l ON l.entry=e.id JOIN run r ON r.id=e.run WHERE e.session=? AND (?=0 OR e.id<?)"
	if model {
		q = "SELECT e.id,coalesce(l.body,e.body),tokens,stop FROM entry e LEFT JOIN large_output l ON l.entry=e.id JOIN run r ON r.id=e.run WHERE e.session=? AND (?=0 OR e.id<?) AND r.status IN ('completed','running')"
	}
	rows, e := t.Query(q+" ORDER BY e.id DESC LIMIT ?", id, before, before, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var v Entry
		var raw string
		if model {
			e = rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop)
		} else {
			e = rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop, &v.RunID, &v.Status, &v.Created, &v.Finished)
		}
		if e != nil {
			return nil, e
		}
		if v.Message, e = unmarshalChatMessage([]byte(raw)); e != nil {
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
		var e error
		if v.Session, e = loadSessionRow(t, id); e != nil {
			return e
		}
		s := &v.Session
		if s.Run != "" && s.Status != "completed" && s.Status != "failed" && s.Status != "cancelled" {
			var blocked string
			if e := t.QueryRow("SELECT state FROM task WHERE run=? AND state IN ('unknown','waiting') ORDER BY CASE state WHEN 'unknown' THEN 0 ELSE 1 END,rowid LIMIT 1", s.Run).Scan(&blocked); e == nil {
				s.Status = blocked
			} else if e != sql.ErrNoRows {
				return e
			}
		}
		if e := t.QueryRow("SELECT coalesce(max(seq),0) FROM event WHERE session=?", id).Scan(&v.Sequence); e != nil {
			return e
		}
		if s.Status == "waiting" || s.Status == "unknown" {
			var taskID, rawInput string
			if e := t.QueryRow("SELECT id,input FROM task WHERE run=? AND state=? ORDER BY rowid LIMIT 1", s.Run, s.Status).Scan(&taskID, &rawInput); e != nil {
				return e
			}
			var call ai.ToolCall
			if s.Status == "waiting" && json.Unmarshal([]byte(rawInput), &call) == nil && call.Name == "AskUserQuestion" {
				var q struct {
					Question    string   `json:"question"`
					Options     []string `json:"options"`
					MultiSelect bool     `json:"multi_select"`
				}
				if e := json.Unmarshal([]byte(call.RawArguments()), &q); e != nil {
					return e
				}
				v.Question = &Question{
					TaskID:      taskID,
					Question:    q.Question,
					Options:     q.Options,
					MultiSelect: q.MultiSelect,
				}
			} else {
				v.Approval = taskID
				if parsed, err := parseToolCall(rawInput); err == nil {
					v.Arguments = parsed.RawArguments()
				} else {
					v.Arguments = rawInput
				}
				var judgedRaw string
				if err := t.QueryRow("SELECT data FROM event WHERE task=? AND kind='tool.judged' ORDER BY seq DESC LIMIT 1", taskID).Scan(&judgedRaw); err == nil {
					var jr agent.ToolGateResult
					if json.Unmarshal([]byte(judgedRaw), &jr) == nil {
						v.ApprovalReason = jr.Reason
					}
				}
			}
		}
		if s.Status == "running" {
			var modelTask string
			err := t.QueryRow("SELECT id FROM task WHERE run=? AND kind='model' AND state='running' ORDER BY rowid DESC LIMIT 1", s.Run).Scan(&modelTask)
			if err == nil {
				if e := t.QueryRow("SELECT coalesce(group_concat(data,'' ORDER BY seq),'') FROM event WHERE task=? AND kind='message.delta' AND seq>coalesce((SELECT max(seq) FROM event WHERE task=? AND kind='message.started'),0)", modelTask, modelTask).Scan(&v.Partial); e != nil {
					return e
				}
				var thinking string
				if e := t.QueryRow("SELECT coalesce(group_concat(data,'' ORDER BY seq),'') FROM event WHERE task=? AND kind='thinking.delta' AND seq>coalesce((SELECT max(seq) FROM event WHERE task=? AND kind='thinking.started'),0)", modelTask, modelTask).Scan(&thinking); e != nil {
					return e
				}
				v.PartialThinking = trimTailUTF8(thinking, 32768)
			} else if err != sql.ErrNoRows {
				return err
			}
		}
		if s.Status == "failed" {
			_ = t.QueryRow("SELECT data FROM event WHERE run=? AND kind='run.failed' ORDER BY seq DESC LIMIT 1", s.Run).Scan(&v.Error)
		}
		var leaf sql.NullInt64
		_ = t.QueryRow("SELECT leaf_id FROM session WHERE id=?", id).Scan(&leaf)
		if leaf.Valid {
			v.LeafID = leaf.Int64
		}
		if e = v.details(t); e != nil {
			return e
		}
		if v.Processes, e = sessionProcesses(t, id); e != nil {
			return e
		}
		v.Entries, _, _, e = branchHistory(t, id, before, 100, false)
		return e
	})
	return
}

// Events reads committed pages. A slow reader holds no connection between pages.
func (r *Runtime) Events(ctx context.Context, id string, after int64) (out []Event, err error) {
	rows, e := r.db.QueryContext(ctx, "SELECT seq,coalesce(session,''),coalesce(run,''),coalesce(task,''),coalesce(kind,''),coalesce(data,'') FROM event WHERE session=? AND seq>? ORDER BY seq LIMIT 64", id, after)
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

// AddWorkspace validates and persists a new workspace outside transactions,
// then updates the runtime root map so subsequent sessions and restarts see it.
func (r *Runtime) AddWorkspace(ctx context.Context, name, root string) (Info, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, `/\`) {
		return Info{}, errors.New("invalid workspace name")
	}
	for _, ch := range name {
		if ch < 0x20 || ch == 0x7f {
			return Info{}, errors.New("invalid workspace name")
		}
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return Info{}, errors.New("invalid workspace path")
	}
	path, err := filepath.Abs(root)
	if err != nil {
		return Info{}, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return Info{}, err
	}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return Info{}, errors.New("workspace path is not a directory")
	}
	if r.cfg.Path != ":memory:" {
		if rel, err := filepath.Rel(path, r.cfg.Path); err == nil && filepath.IsLocal(rel) {
			return Info{}, errors.New("store the database outside the workspace")
		}
	}
	if r.cfg.ProvidersPath != "" {
		if abs, err := filepath.Abs(r.cfg.ProvidersPath); err == nil {
			if real, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
				abs = filepath.Join(real, filepath.Base(abs))
			}
			for _, candidate := range []string{abs, abs + ".secrets"} {
				if rel, err := filepath.Rel(path, candidate); err == nil && filepath.IsLocal(rel) {
					return Info{}, errors.New("store provider credentials outside the workspace")
				}
			}
		}
	}
	err = r.tx(ctx, func(t *sql.Tx) error {
		_, e := t.Exec("INSERT INTO workspace(id, root) VALUES(?, ?)", name, path)
		return e
	})
	if err != nil {
		return Info{}, err
	}
	r.rootMu.Lock()
	r.cfg.Roots[name] = path
	r.rootMu.Unlock()
	return r.Info(ctx)
}

// RenameSession updates a session title and emits session.renamed in the same transaction.
func (r *Runtime) RenameSession(ctx context.Context, id, title string) error {
	title = strings.TrimSpace(title)
	if id == "" || title == "" {
		return errors.New("invalid session title")
	}
	return r.tx(ctx, func(t *sql.Tx) error {
		res, err := t.Exec("UPDATE session SET title=? WHERE id=?", title, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return sql.ErrNoRows
		}
		_, err = t.Exec("INSERT INTO event(session,run,task,kind,data) VALUES(?,'','','session.renamed',?)", id, title)
		return err
	})
}

// SetSessionMode updates a session's permission mode and emits session.profile.
func (r *Runtime) SetSessionMode(ctx context.Context, id, mode string) error {
	if mode == "" {
		mode = "ask"
	}
	switch mode {
	case "ask", "read", "write", "trust":
	default:
		return errors.New("invalid mode")
	}
	return r.tx(ctx, func(t *sql.Tx) error {
		var model, effort string
		if err := t.QueryRow("SELECT s.model,coalesce(p.effort,'') FROM session s LEFT JOIN profile p ON p.session=s.id WHERE s.id=?", id).Scan(&model, &effort); err != nil {
			return err
		}
		res, err := t.Exec("UPDATE profile SET mode=? WHERE session=?", mode, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return sql.ErrNoRows
		}
		return (job{Session: id}).event(t, "session.profile", model+"/"+effort+"/"+mode)
	})
}

// deleteSessionTx removes a session and all of its dependent records inside an existing transaction.
func deleteSessionTx(t *sql.Tx, id string) error {
	stmts := []struct {
		q string
		a []any
	}{
		{"DELETE FROM patch WHERE task IN (SELECT id FROM task WHERE run IN (SELECT id FROM run WHERE session=?))", []any{id}},
		{"DELETE FROM process WHERE task IN (SELECT id FROM task WHERE run IN (SELECT id FROM run WHERE session=?))", []any{id}},
		{"DELETE FROM checkpoint WHERE task IN (SELECT id FROM task WHERE run IN (SELECT id FROM run WHERE session=?))", []any{id}},
		{"DELETE FROM accounting WHERE task IN (SELECT id FROM task WHERE run IN (SELECT id FROM run WHERE session=?))", []any{id}},
		{"DELETE FROM retry WHERE task IN (SELECT id FROM task WHERE run IN (SELECT id FROM run WHERE session=?))", []any{id}},
		{"DELETE FROM child WHERE session=? OR task IN (SELECT id FROM task WHERE run IN (SELECT id FROM run WHERE session=?))", []any{id, id}},
		{"UPDATE session SET leaf_id=NULL WHERE id=?", []any{id}},
		{"DELETE FROM branch_state WHERE session=?", []any{id}},
		{"UPDATE entry SET parent_id=NULL WHERE session=?", []any{id}},
		{"DELETE FROM large_output WHERE entry IN (SELECT id FROM entry WHERE session=?)", []any{id}},
		{"DELETE FROM steering WHERE session=?", []any{id}},
		{"DELETE FROM inbox WHERE session=?", []any{id}},
		{"DELETE FROM entry WHERE session=?", []any{id}},
		{"DELETE FROM event WHERE session=?", []any{id}},

		{"DELETE FROM task WHERE run IN (SELECT id FROM run WHERE session=?)", []any{id}},
		{"DELETE FROM run WHERE session=?", []any{id}},
		{"DELETE FROM profile WHERE session=?", []any{id}},
		{"DELETE FROM session WHERE id=?", []any{id}},
	}
	for _, stmt := range stmts {
		if _, err := t.Exec(stmt.q, stmt.a...); err != nil {
			return err
		}
	}
	return nil
}

// RemoveWorkspace unregisters a workspace and clears its idle sessions from the database
// without deleting or modifying any local files or folders on disk.
func (r *Runtime) RemoveWorkspace(ctx context.Context, name string) (Info, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Info{}, errors.New("invalid workspace name")
	}
	err := r.tx(ctx, func(t *sql.Tx) error {
		var exists int
		if err := t.QueryRow("SELECT 1 FROM workspace WHERE id=?", name).Scan(&exists); err != nil {
			return err
		}
		var active int
		if err := t.QueryRow("SELECT count(*) FROM run WHERE session IN (SELECT id FROM session WHERE workspace=?) AND finished IS NULL", name).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			return errors.New("cannot remove workspace with running session")
		}
		rows, err := t.Query("SELECT id FROM session WHERE workspace=?", name)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, id := range ids {
			if err := deleteSessionTx(t, id); err != nil {
				return err
			}
		}
		res, err := t.Exec("DELETE FROM workspace WHERE id=?", name)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return sql.ErrNoRows
		}
		return nil
	})
	if err != nil {
		return Info{}, err
	}
	r.rootMu.Lock()
	delete(r.cfg.Roots, name)
	r.rootMu.Unlock()
	return r.Info(ctx)
}

// DeleteSession removes an idle session and all of its dependent records.
// Sessions with an active unfinished run cannot be deleted.
func (r *Runtime) DeleteSession(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("invalid session id")
	}
	err := r.tx(ctx, func(t *sql.Tx) error {
		var exists int
		if err := t.QueryRow("SELECT 1 FROM session WHERE id=?", id).Scan(&exists); err != nil {
			return err
		}
		var active int
		if err := t.QueryRow("SELECT count(*) FROM run WHERE session=? AND finished IS NULL", id).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			return errors.New("cannot delete running session")
		}
		return deleteSessionTx(t, id)
	})
	if err == nil {
		tools.ResetShellSession(id)
	}
	return err
}

func (r *Runtime) Watch(ctx context.Context, id string, after int64, send func(Event) error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.ctx.Err(); err != nil {
			return err
		}
		events, e := r.Events(ctx, id, after)
		if e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if r.ctx.Err() != nil {
				return r.ctx.Err()
			}
			return e
		}
		for _, v := range events {
			if e = send(v); e != nil {
				return e
			}
			after = v.Sequence
		}
		if len(events) < 64 {
			timer := time.NewTimer(75 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-r.ctx.Done():
				timer.Stop()
				return r.ctx.Err()
			case <-timer.C:
			}
		}
	}
}
