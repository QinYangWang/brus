package durable

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

func TestMigrateV2ToV3AndTreeBranches(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")
	ws := filepath.Join(dir, "ws")
	os.MkdirAll(ws, 0o700)
	realWS, _ := filepath.EvalSymlinks(ws)

	// Create a genuine schema-v2 database without tree columns.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	v2DDL := `
PRAGMA foreign_keys=ON;
CREATE TABLE workspace(id TEXT PRIMARY KEY, root TEXT UNIQUE NOT NULL);
CREATE TABLE session(id TEXT PRIMARY KEY, workspace TEXT REFERENCES workspace, title TEXT, model TEXT, created INTEGER DEFAULT(unixepoch()));
CREATE TABLE run(id TEXT PRIMARY KEY, session TEXT REFERENCES session, key TEXT NOT NULL, prompt TEXT, status TEXT, created INTEGER DEFAULT(unixepoch()), finished INTEGER, UNIQUE(session,key));
CREATE UNIQUE INDEX one_active ON run(session) WHERE finished IS NULL;
CREATE TABLE task(id TEXT PRIMARY KEY, run TEXT REFERENCES run, kind TEXT, input TEXT, policy TEXT, state TEXT, attempt INTEGER DEFAULT 0, approved INTEGER DEFAULT 0);
CREATE INDEX ready ON task(state,run);
CREATE TABLE entry(id INTEGER PRIMARY KEY, session TEXT REFERENCES session, run TEXT REFERENCES run, body TEXT, tokens INTEGER, stop TEXT);
CREATE INDEX history ON entry(session,id);
CREATE TABLE event(seq INTEGER PRIMARY KEY, session TEXT REFERENCES session, run TEXT, task TEXT, kind TEXT, data TEXT, created INTEGER DEFAULT(unixepoch()));
CREATE INDEX cursor ON event(session,seq);
CREATE TABLE profile(session TEXT PRIMARY KEY REFERENCES session,parent TEXT,effort TEXT,mode TEXT);
CREATE TABLE document(namespace TEXT,key TEXT,version INTEGER,value TEXT,PRIMARY KEY(namespace,key));
CREATE TABLE inbox(id TEXT PRIMARY KEY,session TEXT REFERENCES session,key TEXT,prompt TEXT,wake INTEGER,steer INTEGER,UNIQUE(session,key));
CREATE INDEX due ON inbox(wake);
CREATE TABLE child(task TEXT PRIMARY KEY REFERENCES task,session TEXT UNIQUE REFERENCES session);
CREATE TABLE checkpoint(task TEXT PRIMARY KEY REFERENCES task,path TEXT,original TEXT,proposed TEXT,existed INTEGER);
CREATE TABLE accounting(task TEXT PRIMARY KEY REFERENCES task,input INTEGER,output INTEGER,cost REAL);
CREATE TABLE large_output(entry INTEGER PRIMARY KEY REFERENCES entry,body TEXT);
CREATE TABLE retry(task TEXT PRIMARY KEY REFERENCES task,wake INTEGER);
CREATE TABLE steering(session TEXT REFERENCES session,key TEXT,run TEXT REFERENCES run,prompt TEXT,consumed INTEGER DEFAULT 0,PRIMARY KEY(session,key));
CREATE INDEX run_history ON run(session);
CREATE INDEX run_tasks ON task(run);
INSERT INTO workspace VALUES('w', ?);
INSERT INTO session VALUES('s1','w','Legacy','echo',1000);
INSERT INTO profile VALUES('s1','','','trust');
INSERT INTO run VALUES('r1','s1','k1','first','completed',1000,1001);
INSERT INTO entry VALUES(1,'s1','r1','{"role":"user","content":"first"}',5,'');
INSERT INTO entry VALUES(2,'s1','r1','{"role":"assistant","content":"reply1"}',5,'stop');
PRAGMA user_version=2;
`
	if _, err := db.Exec(v2DDL, realWS); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	// Capture requests to verify branch prefix + cache anchors.
	capProv := &treeCaptureProvider{}
	cfg := Config{
		Path:   dbPath,
		Roots:  map[string]string{"w": ws},
		Engine: agent.Engine{Providers: map[string]ai.Provider{"echo": capProv}, Tools: tools.Files()},
	}
	r := start(t, cfg)
	ctx := t.Context()

	snap, err := r.Snapshot(ctx, "s1", 0)
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	if snap.LeafID != 2 || len(snap.Entries) != 2 || snap.Entries[1].ParentID != 1 {
		r.Close()
		t.Fatalf("migration did not backfill tree: leaf=%d entries=%+v", snap.LeafID, snap.Entries)
	}

	// Continue branch A from entry 2.
	if _, err := r.Submit(ctx, "s1", "ka", "branchA"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	snapA := wait(t, r, "s1", "completed")
	if len(snapA.Entries) != 4 {
		r.Close()
		t.Fatalf("expected 4 entries on branch A, got %d", len(snapA.Entries))
	}

	// Switch back to fork point (entry 2) and submit branch B.
	if err := r.SwitchBranch(ctx, "s1", 2); err != nil {
		r.Close()
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, "s1", "kb", "branchB"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	snapB := wait(t, r, "s1", "completed")
	if len(snapB.Entries) != 4 || snapB.Entries[2].Message.Content != "branchB" {
		r.Close()
		t.Fatalf("expected branch B from entry 2, got %+v", snapB.Entries)
	}
	branches, err := r.Branches(ctx, "s1")
	if err != nil || len(branches) < 2 {
		r.Close()
		t.Fatalf("expected multiple branches, got %+v err=%v", branches, err)
	}

	// Restart and confirm v3 leaf and branch history persist.
	r.Close()
	r2 := start(t, cfg)
	defer r2.Close()
	after, err := r2.Snapshot(ctx, "s1", 0)
	if err != nil || after.LeafID != snapB.LeafID || len(after.Entries) != 4 {
		t.Fatalf("branch did not persist across restart: %+v err=%v", after, err)
	}

	// Verify DeleteSession works cleanly with v3 self-referencing FKs.
	if err := r2.DeleteSession(ctx, "s1"); err != nil {
		t.Fatalf("delete session with v3 FKs failed: %v", err)
	}
}

type treeCaptureProvider struct {
	mu   sync.Mutex
	reqs []ai.Request
}

func (p *treeCaptureProvider) Stream(_ context.Context, q ai.Request, _ ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	p.reqs = append(p.reqs, q)
	p.mu.Unlock()
	if q.DisableTools {
		return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "summary done"}}, nil
	}
	return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "ok"}}, nil
}

func TestSQLiteBackedEpochCompaction(t *testing.T) {
	c := config(t)
	c.CompactTokens = 20 // Force compaction on second turn.
	capProv := &treeCaptureProvider{}
	c.Engine.Providers["test-model"] = capProv
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()

	id, _ := r.Create(ctx, Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if _, err := r.Submit(ctx, id, "k1", strings.Repeat("inspect workspace details ", 10)); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	// Inject a tool.failed event on this branch to verify DeadEnds projection.
	_ = r.tx(ctx, func(tx *sql.Tx) error {
		var runID string
		_ = tx.QueryRow("SELECT id FROM run WHERE session=? ORDER BY rowid DESC LIMIT 1", id).Scan(&runID)
		return (job{Session: id, Run: runID}).event(tx, "tool.failed", "error: old text not found")
	})

	if _, err := r.Submit(ctx, id, "k2", "continue work"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	var compactions int
	_ = r.db.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", id).Scan(&compactions)
	if compactions == 0 {
		t.Fatal("expected epoch compaction entry to be committed")
	}
	st, err := r.BranchState(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.DeadEnds) == 0 || !strings.Contains(strings.Join(st.DeadEnds, " "), "old text not found") {
		t.Fatalf("expected DeadEnds to record tool.failed: %+v", st)
	}

	// Verify compaction refiner prompt preserves tool output findings from the branch.
	_ = r.tx(ctx, func(tx *sql.Tx) error {
		var runID string
		_ = tx.QueryRow("SELECT id FROM run WHERE session=? ORDER BY rowid DESC LIMIT 1", id).Scan(&runID)
		return (job{Session: id, Run: runID}).entry(tx, ai.Message{Role: "tool", CallID: "c1", Content: "finding: port 7331 hardcoded in server"}, 0, "")
	})
	if _, err := r.Submit(ctx, id, "k3", "summarize findings"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	capProv.mu.Lock()
	foundToolFinding := false
	for _, req := range capProv.reqs {
		if req.DisableTools && len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "finding: port 7331 hardcoded in server") {
			foundToolFinding = true
			break
		}
	}
	capProv.mu.Unlock()
	if !foundToolFinding {
		t.Fatal("expected compaction refiner prompt to include tool output findings")
	}
}

func TestEditPreviewErrorReturnsToolErrorAndSelfHeals(t *testing.T) {
	c := config(t)
	p := filepath.Join(c.Roots["w"], "f.txt")
	os.WriteFile(p, []byte("hello world\n"), 0o600)

	prov := &sequenceProvider{results: []ai.Result{
		{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "bad", Type: "function", Function: ai.Function{Name: "edit", Arguments: `{"path":"f.txt","old":"missing","content":"new"}`}},
		}}},
		{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "good", Type: "function", Function: ai.Function{Name: "edit", Arguments: `{"path":"f.txt","old":"hello","content":"HELLO"}`}},
		}}},
		{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "fixed"}},
	}}
	c.Engine.Providers["seq"] = prov
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "seq", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "update f.txt")
	s := wait(t, r, id, "completed")
	if s.Error != "" {
		t.Fatalf("unexpected failure: %s", s.Error)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "HELLO world\n" {
		t.Fatalf("expected self-healed edit, got %q", got)
	}
}

func TestChildSessionCropsDelegateAndHandlesNestedCall(t *testing.T) {
	c := config(t)
	c.Engine.Tools["delegate"] = tools.Delegate()
	var mu sync.Mutex
	var childSawDelegate bool
	childTurns := 0
	parentTurns := 0
	prov := funcProvider(func(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
		isChildReq := false
		for _, m := range q.Messages {
			if m.Role == "user" && strings.Contains(m.Content, "subtask") {
				isChildReq = true
				break
			}
		}
		if isChildReq {
			mu.Lock()
			for _, tl := range q.Tools {
				if tl.Function.Name == "delegate" {
					childSawDelegate = true
				}
			}
			childTurns++
			n := childTurns
			mu.Unlock()
			if n == 1 {
				// Even if a model forces a nested delegate call, child must get a tool error, not fail.
				return ai.Result{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{
					{ID: "nd", Type: "function", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"nested"}`}},
				}}}, nil
			}
			return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "child ok"}}, nil
		}
		mu.Lock()
		parentTurns++
		n := parentTurns
		mu.Unlock()
		if n == 1 {
			return ai.Result{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{
				{ID: "d1", Type: "function", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"subtask"}`}},
			}}}, nil
		}
		return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "parent done"}}, nil
	})
	c.Engine.Providers["p"] = prov
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "p", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "go")
	s := wait(t, r, id, "completed")
	if childSawDelegate {
		t.Fatal("child session must not see delegate in tools list")
	}
	if !strings.Contains(s.Entries[len(s.Entries)-1].Message.Content, "parent done") {
		t.Fatalf("parent did not complete cleanly: %+v", s.Entries)
	}
}

func TestTurnBudgetSoftWindDown(t *testing.T) {
	c := config(t)
	c.MaxTurns = 3
	prov := &treeCaptureProvider{}
	c.Engine.Providers["loop"] = funcProvider(func(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
		prov.mu.Lock()
		prov.reqs = append(prov.reqs, q)
		prov.mu.Unlock()
		if q.DisableTools {
			return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "graceful summary"}}, nil
		}
		return ai.Result{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "r", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"demo"}`}},
		}}}, nil
	})
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "loop", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "loop forever")
	s := wait(t, r, id, "completed")
	if got := s.Entries[len(s.Entries)-1].Message.Content; got != "graceful summary" {
		t.Fatalf("expected graceful summary on final turn, got %q", got)
	}
	if len(prov.reqs) != 3 || !prov.reqs[2].DisableTools {
		t.Fatalf("expected 3 turns with DisableTools on final turn, got %d", len(prov.reqs))
	}
}

func TestSnapshotPersistsFailureReasonAfterRestart(t *testing.T) {
	c := config(t)
	c.Engine.Providers["boom"] = funcProvider(func(context.Context, ai.Request, ai.Emit) (ai.Result, error) {
		return ai.Result{}, os.ErrPermission
	})
	r := start(t, c)
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "boom", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "fail")
	wait(t, r, id, "failed")
	r.Close()

	r2 := start(t, c)
	defer r2.Close()
	snap, err := r2.Snapshot(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snap.Error, "permission denied") {
		t.Fatalf("expected persisted failure reason in Snapshot.Error, got %q", snap.Error)
	}
}

type sequenceProvider struct {
	mu      sync.Mutex
	results []ai.Result
	idx     int
}

func (p *sequenceProvider) Stream(context.Context, ai.Request, ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idx >= len(p.results) {
		return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "done"}}, nil
	}
	r := p.results[p.idx]
	p.idx++
	return r, nil
}

type funcProvider func(context.Context, ai.Request, ai.Emit) (ai.Result, error)

func (f funcProvider) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	return f(ctx, q, emit)
}

func TestReasoningReplayAndCachedInputAccounting(t *testing.T) {
	c := config(t)
	var mu sync.Mutex
	var turn2Reasoning, turn2Field, turn2CacheKey string
	turns := 0
	c.Engine.Providers["think"] = funcProvider(func(_ context.Context, q ai.Request, _ ai.Emit) (ai.Result, error) {
		mu.Lock()
		turns++
		n := turns
		if n == 2 {
			turn2CacheKey = q.CacheKey
			for _, m := range q.Messages {
				if m.Role == "assistant" {
					turn2Reasoning = m.Reasoning
					turn2Field = m.ReasoningField
				}
			}
		}
		mu.Unlock()
		if n == 1 {
			return ai.Result{
				Stop:  "tool_calls",
				Usage: ai.Usage{Input: 100, Output: 20, CachedInput: 60},
				Message: ai.Message{
					Role:           "assistant",
					Reasoning:      "first check demo",
					ReasoningField: "reasoning_content",
					Calls:          []ai.Call{{ID: "r1", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"demo"}`}}},
				},
			}, nil
		}
		return ai.Result{
			Stop:    "stop",
			Usage:   ai.Usage{Input: 140, Output: 10, CachedInput: 100},
			Message: ai.Message{Role: "assistant", Content: "done"},
		}, nil
	})
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "think", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "inspect")
	snap := wait(t, r, id, "completed")
	if turn2Reasoning != "first check demo" || turn2Field != "reasoning_content" || turn2CacheKey != id {
		t.Fatalf("reasoning/cacheKey not replayed: reasoning=%q field=%q cacheKey=%q", turn2Reasoning, turn2Field, turn2CacheKey)
	}
	if snap.Usage.Input != 240 || snap.Usage.CachedInput != 160 || snap.Usage.Output != 30 {
		t.Fatalf("cached_input accounting mismatch: %+v", snap.Usage)
	}
}
