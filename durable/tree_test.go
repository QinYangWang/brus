package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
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
	var seen []map[string]any
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		mu.Lock()
		seen = append(seen, body)
		n := len(seen)
		mu.Unlock()
		if _, hasTools := body["tools"]; !hasTools {
			raw, _ := json.Marshal(body)
			if strings.Contains(string(raw), `"tool_calls"`) || strings.Contains(string(raw), `"role":"tool"`) {
				fmt.Fprint(w, "data: {\"error\":{\"message\":\"tool history rejected without tools\"}}\n")
				return
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"graceful summary\"},\"finish_reason\":\"stop\"}]}\ndata: [DONE]\n")
			return
		}
		id := fmt.Sprintf("r%d", n)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":%q,\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"demo\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\ndata: [DONE]\n", id)
	}))
	defer srv.Close()

	c := config(t)
	c.MaxTurns = 3
	c.Engine.Providers["loop"] = ai.Chat{URL: srv.URL}
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "loop", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "loop forever")
	s := wait(t, r, id, "completed")
	if got := s.Entries[len(s.Entries)-1].Message.Content; got != "graceful summary" {
		t.Fatalf("expected graceful summary on final turn, got %q", got)
	}
	if len(seen) != 3 {
		t.Fatalf("expected 3 turns, got %d", len(seen))
	}
	if _, hasTools := seen[2]["tools"]; hasTools {
		t.Fatalf("expected tools omitted on final turn, got %v", seen[2]["tools"])
	}
	finalJSON, _ := json.Marshal(seen[2])
	if !strings.Contains(string(finalJSON), "[Final turn: tool calls are disabled.") {
		t.Fatalf("expected final-turn wrap-up cue, got %s", finalJSON)
	}
}

func TestTransientStreamErrorRetried(t *testing.T) {
	c := config(t)
	var mu sync.Mutex
	attempts := 0
	c.Engine.Providers["flaky"] = funcProvider(func(context.Context, ai.Request, ai.Emit) (ai.Result, error) {
		mu.Lock()
		attempts++
		n := attempts
		mu.Unlock()
		if n == 1 {
			return ai.Result{}, errors.New("model stream error (transient)")
		}
		return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "recovered"}}, nil
	})
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "flaky", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "hello")
	s := wait(t, r, id, "completed")
	if got := s.Entries[len(s.Entries)-1].Message.Content; got != "recovered" {
		t.Fatalf("expected recovered completion, got %q", got)
	}
	if attempts != 2 {
		t.Fatalf("expected 2 attempts after transient stream error, got %d", attempts)
	}
}

func TestReactiveContextOverflowCompactsAndRetries(t *testing.T) {
	var mu sync.Mutex
	mainCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if _, hasTools := body["tools"]; !hasTools {
			// Compaction refiner request.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"facts\\\":[\\\"compacted after overflow\\\"]}\"},\"finish_reason\":\"stop\"}]}\ndata: [DONE]\n")
			return
		}
		mu.Lock()
		mainCalls++
		n := mainCalls
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"maximum context length exceeded"}}`)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered after compact\"},\"finish_reason\":\"stop\"}]}\ndata: [DONE]\n")
	}))
	defer srv.Close()

	c := config(t)
	c.Engine.Providers["overflow"] = ai.Chat{URL: srv.URL}
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "overflow", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "k1", "huge task"); err != nil {
		t.Fatal(err)
	}
	s := wait(t, r, id, "completed")
	if got := s.Entries[len(s.Entries)-1].Message.Content; got != "recovered after compact" {
		t.Fatalf("expected recovery after emergency compaction, got %q", got)
	}
	var compactions int
	if err := r.db.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", id).Scan(&compactions); err != nil || compactions != 1 {
		t.Fatalf("expected 1 emergency compaction entry, got %d err=%v", compactions, err)
	}
}

func TestDoomLoopDetectionNudgesAndStops(t *testing.T) {
	var mu sync.Mutex
	var sawWarning, sawStop bool
	calls := 0
	c := config(t)
	c.MaxTurns = 20
	c.Engine.Providers["looper"] = funcProvider(func(_ context.Context, q ai.Request, _ ai.Emit) (ai.Result, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		for _, m := range q.Messages {
			if strings.Contains(m.Content, "[Loop warning:") {
				mu.Lock()
				sawWarning = true
				mu.Unlock()
			}
			if strings.Contains(m.Content, "[Stopped loop:") {
				mu.Lock()
				sawStop = true
				mu.Unlock()
			}
		}
		if q.DisableTools {
			return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "stopped repeated loop"}}, nil
		}
		return ai.Result{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: fmt.Sprintf("c%d", calls), Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"demo"}`}},
		}}}, nil
	})
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "looper", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "k1", "repeat"); err != nil {
		t.Fatal(err)
	}
	s := wait(t, r, id, "completed")
	if got := s.Entries[len(s.Entries)-1].Message.Content; got != "stopped repeated loop" {
		t.Fatalf("expected doom-loop stop summary, got %q", got)
	}
	if !sawWarning || !sawStop || calls != 6 {
		t.Fatalf("unexpected doom-loop behavior: sawWarning=%v sawStop=%v calls=%d", sawWarning, sawStop, calls)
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

func TestSessionGlobalUsageAccounting(t *testing.T) {
	c := config(t)
	c.Engine.Tools["delegate"] = tools.Delegate()
	c.Engine.Providers["main-model"] = funcProvider(func(_ context.Context, q ai.Request, _ ai.Emit) (ai.Result, error) {
		last := ""
		if len(q.Messages) > 0 {
			last = q.Messages[len(q.Messages)-1].Content
		}
		if strings.HasPrefix(last, "User:\n") {
			return workflowDone("Session title"), nil
		}
		switch last {
		case "first":
			return ai.Result{
				Stop:    "stop",
				Usage:   ai.Usage{Input: 100, CachedInput: 40, Output: 20, CostUSD: 0.01},
				Message: ai.Message{Role: "assistant", Content: "first done"},
			}, nil
		case "second":
			return ai.Result{
				Stop:    "stop",
				Usage:   ai.Usage{Input: 220, CachedInput: 150, Output: 35, CostUSD: 0.02},
				Message: ai.Message{Role: "assistant", Content: "second done"},
			}, nil
		case "run-fork":
			return ai.Result{
				Stop:    "stop",
				Usage:   ai.Usage{Input: 500, CachedInput: 100, Output: 50, CostUSD: 0.05},
				Message: ai.Message{Role: "assistant", Content: "fork done"},
			}, nil
		case "delegate":
			return ai.Result{
				Stop:  "tool_calls",
				Usage: ai.Usage{Input: 10, CachedInput: 0, Output: 5, CostUSD: 0.001},
				Message: ai.Message{
					Role:  "assistant",
					Calls: []ai.Call{{ID: "d1", Type: "function", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"sub work","role":"researcher"}`}}},
				},
			}, nil
		default:
			return ai.Result{
				Stop:    "stop",
				Usage:   ai.Usage{Input: 20, CachedInput: 10, Output: 10, CostUSD: 0.002},
				Message: ai.Message{Role: "assistant", Content: "third done"},
			}, nil
		}
	})
	c.Engine.Providers["child-model"] = funcProvider(func(_ context.Context, _ ai.Request, _ ai.Emit) (ai.Result, error) {
		return ai.Result{
			Stop:    "stop",
			Usage:   ai.Usage{Input: 1000, CachedInput: 200, Output: 80, CostUSD: 0.04},
			Message: ai.Message{Role: "assistant", Content: "child done"},
		}, nil
	})
	settings := DefaultRuntimeSettings()
	settings.RoleModels = map[string]RoleModelConfig{
		"researcher": {Model: "child-model"},
	}
	c.Settings = &settings

	r := start(t, c)
	defer r.Close()
	assertUsage := func(label string, got ai.Usage, wantIn, wantCached, wantOut int, wantCost float64) {
		t.Helper()
		if got.Input != wantIn || got.CachedInput != wantCached || got.Output != wantOut || math.Abs(got.CostUSD-wantCost) > 1e-9 {
			t.Fatalf("%s usage mismatch: got=%+v want=(in:%d cached:%d out:%d cost:%.4f)", label, got, wantIn, wantCached, wantOut, wantCost)
		}
	}

	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "main-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "r1", "first"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	if _, err := r.Submit(t.Context(), id, "r2", "second"); err != nil {
		t.Fatal(err)
	}
	snap := wait(t, r, id, "completed")
	assertUsage("after two runs", snap.Usage, 320, 190, 55, 0.03)

	// Forked sessions are independent branches and must not roll up into the parent.
	forkID, err := r.Fork(t.Context(), id, "forked")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), forkID, "rf", "run-fork"); err != nil {
		t.Fatal(err)
	}
	forkSnap := wait(t, r, forkID, "completed")
	assertUsage("fork", forkSnap.Usage, 500, 100, 50, 0.05)
	parentSnap, err := r.Snapshot(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertUsage("parent after fork", parentSnap.Usage, 320, 190, 55, 0.03)

	// Delegated child sessions roll up into the parent session total.
	if _, err := r.Submit(t.Context(), id, "r3", "delegate"); err != nil {
		t.Fatal(err)
	}
	parentSnap = wait(t, r, id, "completed")
	assertUsage("parent with child", parentSnap.Usage, 1350, 400, 150, 0.073)

	var childID string
	sessions, err := r.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sessions {
		if s.Parent == id && s.ID != forkID {
			childID = s.ID
			break
		}
	}
	if childID == "" {
		t.Fatalf("delegated child session not found in %+v", sessions)
	}
	childSnap, err := r.Snapshot(t.Context(), childID, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertUsage("child", childSnap.Usage, 1000, 200, 80, 0.04)
}

func TestMigrateV5ToV6CompactionFirstKeptAndRestart(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "v5.db")
	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "target.go"), []byte("package p\nconst Version = 6\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	realWS, _ := filepath.EvalSymlinks(ws)

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	v5SQL := `
CREATE TABLE workspace(id TEXT PRIMARY KEY, root TEXT UNIQUE NOT NULL);
CREATE TABLE session(id TEXT PRIMARY KEY, workspace TEXT REFERENCES workspace, title TEXT, model TEXT, created INTEGER DEFAULT(unixepoch()), leaf_id INTEGER REFERENCES entry(id));
CREATE TABLE run(id TEXT PRIMARY KEY, session TEXT REFERENCES session, key TEXT NOT NULL, prompt TEXT, status TEXT, created INTEGER DEFAULT(unixepoch()), finished INTEGER, workdir TEXT NOT NULL DEFAULT '', branch TEXT NOT NULL DEFAULT '', UNIQUE(session,key));
CREATE TABLE task(id TEXT PRIMARY KEY, run TEXT REFERENCES run, kind TEXT, input TEXT, policy TEXT, state TEXT, attempt INTEGER DEFAULT 0, approved INTEGER DEFAULT 0);
CREATE TABLE entry(id INTEGER PRIMARY KEY, session TEXT REFERENCES session, run TEXT REFERENCES run, body TEXT, tokens INTEGER, stop TEXT, parent_id INTEGER REFERENCES entry(id), kind TEXT NOT NULL DEFAULT 'message', prefix_hash TEXT NOT NULL DEFAULT '');
CREATE TABLE event(seq INTEGER PRIMARY KEY, session TEXT REFERENCES session, run TEXT, task TEXT, kind TEXT, data TEXT, created INTEGER DEFAULT(unixepoch()));
CREATE TABLE profile(session TEXT PRIMARY KEY REFERENCES session,parent TEXT,effort TEXT,mode TEXT);
CREATE TABLE branch_state(entry_id INTEGER PRIMARY KEY REFERENCES entry(id),session TEXT NOT NULL REFERENCES session(id),goal TEXT NOT NULL DEFAULT '',facts_json TEXT NOT NULL DEFAULT '[]',done_json TEXT NOT NULL DEFAULT '[]',active_json TEXT NOT NULL DEFAULT '[]',todo_json TEXT NOT NULL DEFAULT '[]',dead_ends_json TEXT NOT NULL DEFAULT '[]',created INTEGER DEFAULT(unixepoch()));
INSERT INTO workspace VALUES('w', ?);
INSERT INTO session VALUES('s-v5','w','Legacy V5','m',1000,3);
INSERT INTO profile VALUES('s-v5','','','trust');
INSERT INTO run VALUES('r0','s-v5','k0','initial goal','completed',1000,1001,'','');
INSERT INTO entry VALUES(1,'s-v5','r0','{"role":"user","content":"initial goal"}',10,'',NULL,'message','h1');
INSERT INTO entry VALUES(2,'s-v5','r0','{"role":"assistant","content":"done step 0"}',10,'stop',1,'message','h2');
INSERT INTO entry VALUES(3,'s-v5','r0','{"role":"user","content":"<session_state>Goal: initial goal</session_state>"}',10,'compaction',2,'compaction','h3');
INSERT INTO branch_state(entry_id,session,goal,facts_json,done_json,active_json,todo_json,dead_ends_json)
VALUES(3,'s-v5','initial goal','["legacy v5 fact"]','["step 0"]','[]','[]','[]');
PRAGMA user_version=5;
`
	if _, err := db.Exec(v5SQL, realWS); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	var mu sync.Mutex
	turn := 0
	var lastMsgs []ai.Message
	cfg := Config{
		Path:          dbPath,
		Roots:         map[string]string{"w": ws},
		CompactTokens: 800,
		Engine: agent.Engine{
			Providers: map[string]ai.Provider{
				"m": funcProvider(func(_ context.Context, q ai.Request, _ ai.Emit) (ai.Result, error) {
					if q.DisableTools {
						return ai.Result{
							Stop: "stop",
							Message: ai.Message{
								Role:    "assistant",
								Content: "## Goal\ninitial goal\n\n## Progress\n### Done\n- [x] step 0\n- [x] inspected target.go\n\n## Key Decisions\n- **Keep Version=6**: verified in target.go\n",
							},
						}, nil
					}
					mu.Lock()
					turn++
					n := turn
					lastMsgs = append([]ai.Message(nil), q.Messages...)
					mu.Unlock()
					if n == 1 {
						return ai.Result{
							Stop: "tool_calls",
							Message: ai.Message{
								Role:  "assistant",
								Calls: []ai.Call{{ID: "c1", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"target.go"}`}}},
							},
						}, nil
					}
					if n == 2 {
						return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: strings.Repeat("analysis padding ", 220)}}, nil
					}
					return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "post-v6-compact ok"}}, nil
				}),
			},
			Tools: tools.Files(),
		},
	}

	r := start(t, cfg)
	ctx := t.Context()
	var ver int
	if err := r.db.QueryRow("PRAGMA user_version").Scan(&ver); err != nil || ver != 6 {
		r.Close()
		t.Fatalf("expected user_version=6 after migration, got %d err=%v", ver, err)
	}
	if _, err := r.Submit(ctx, "s-v5", "k1", "inspect target.go"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	wait(t, r, "s-v5", "completed")
	if _, err := r.Submit(ctx, "s-v5", "k2", "finish after compaction"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	wait(t, r, "s-v5", "completed")

	var firstKept int64
	var summaryMD, readJSON string
	if err := r.db.QueryRow(`SELECT first_kept_entry_id, summary_md, read_files_json
		FROM branch_state WHERE session='s-v5' ORDER BY entry_id DESC LIMIT 1`).Scan(&firstKept, &summaryMD, &readJSON); err != nil {
		r.Close()
		t.Fatal(err)
	}
	if firstKept <= 3 || !strings.Contains(summaryMD, "Keep Version=6") || !strings.Contains(readJSON, "target.go") {
		r.Close()
		t.Fatalf("unexpected v6 branch_state: firstKept=%d summaryMD=%q readJSON=%q", firstKept, summaryMD, readJSON)
	}
	r.Close()

	// Restart runtime and verify v6 state + cut-point projection survive cleanly.
	r2 := start(t, cfg)
	defer r2.Close()
	st, err := r2.BranchState(ctx, "s-v5")
	if err != nil {
		t.Fatal(err)
	}
	if st.Goal != "initial goal" || !strings.Contains(strings.Join(st.Facts, " "), "Keep Version=6") {
		t.Fatalf("BranchState lost v6 summary facts across restart: %+v", st)
	}
	if _, err := r2.Submit(ctx, "s-v5", "k3", "after restart"); err != nil {
		t.Fatal(err)
	}
	wait(t, r2, "s-v5", "completed")
	mu.Lock()
	msgs := append([]ai.Message(nil), lastMsgs...)
	mu.Unlock()
	foundSummary := false
	for _, m := range msgs {
		if isCompactionSummaryContent(m.Content) && strings.Contains(m.Content, "<read-files>\ntarget.go\n</read-files>") {
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Fatalf("expected v6 compaction summary with <read-files> replayed after restart, got %+v", msgs)
	}
}

func TestFailedAndCancelledRunEntriesSurviveContinuation(t *testing.T) {
	var mu sync.Mutex
	var run2Bodies []map[string]any
	stepN := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		mu.Lock()
		stepN++
		n := stepN
		if n >= 4 {
			run2Bodies = append(run2Bodies, body)
		}
		mu.Unlock()
		switch n {
		case 1:
			// Run 1 Turn 1: inspect demo file.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_read1\",\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"demo\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\ndata: [DONE]\n")
		case 2:
			// Run 1 Turn 2: edit demo file.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_edit1\",\"function\":{\"name\":\"write\",\"arguments\":\"{\\\"path\\\":\\\"demo\\\",\\\"content\\\":\\\"edited-in-run1\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\ndata: [DONE]\n")
		case 3:
			// Run 1 Turn 3: unrecoverable 400 error -> run.status becomes 'failed'!
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"bad request"}}`)
		default:
			// Run 2 ("继续"): verify all committed turns from failed Run 1 are present + interrupted tool call if any is repaired.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"resumed cleanly\"},\"finish_reason\":\"stop\"}]}\ndata: [DONE]\n")
		}
	}))
	defer srv.Close()

	c := config(t)
	c.Engine.Providers["http-m"] = ai.Chat{URL: srv.URL}
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()

	id, err := r.Create(ctx, Session{Workspace: "w", Model: "http-m", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	const bigGoal = "Remove brus-ship, remove builtin skills, and translate comments except i18n"
	if _, err := r.Submit(ctx, id, "run1", bigGoal); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "failed")

	// Also simulate an interrupted assistant tool_call entry at the tip (as if cancelled/crashed before tool result committed).
	if err := r.tx(ctx, func(tx *sql.Tx) error {
		var runID string
		if err := tx.QueryRow("SELECT id FROM run WHERE session=? ORDER BY rowid DESC LIMIT 1", id).Scan(&runID); err != nil {
			return err
		}
		return (job{Session: id, Run: runID}).entry(tx, ai.Message{
			Role:  "assistant",
			Calls: []ai.Call{{ID: "call_interrupted", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"demo"}`}}},
		}, 5, "tool_calls")
	}); err != nil {
		t.Fatal(err)
	}

	// User sends "继续": model MUST still see bigGoal, read result, write result, AND synthetic "No result provided" for call_interrupted!
	if _, err := r.Submit(ctx, id, "run2", "继续"); err != nil {
		t.Fatal(err)
	}
	snap := wait(t, r, id, "completed")
	if got := snap.Entries[len(snap.Entries)-1].Message.Content; got != "resumed cleanly" {
		t.Fatalf("expected clean continuation reply, got %q", got)
	}

	mu.Lock()
	if len(run2Bodies) == 0 {
		mu.Unlock()
		t.Fatal("missing run 2 request body")
	}
	rawBody, _ := json.Marshal(run2Bodies[0])
	mu.Unlock()
	wireStr := string(rawBody)
	for _, want := range []string{
		bigGoal,
		"call_read1",
		"call_edit1",
		"call_interrupted",
		"No result provided",
		"继续",
	} {
		if !strings.Contains(wireStr, want) {
			t.Fatalf("run 2 continuation lost %q from failed run history:\n%s", want, wireStr)
		}
	}
}

func TestPiStyleSplitTurnAndMultiEpochCompaction(t *testing.T) {
	c := config(t)
	c.CompactTokens = 1600 // keepRecentTokens = 400 tokens (~1600 chars)
	ws := c.Roots["w"]
	for i := 1; i <= 6; i++ {
		content := fmt.Sprintf("package mod%d\n// FILE_MARKER_%d\n%s", i, i, strings.Repeat("// body line for compaction cut point\n", 95))
		if err := os.WriteFile(filepath.Join(ws, fmt.Sprintf("f%d.go", i)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	compactionCalls := 0
	var sawPreviousSummaryTag bool
	var finalTurnMsgs []ai.Message
	readStep := 0

	c.Engine.Providers["pi-m"] = funcProvider(func(_ context.Context, q ai.Request, _ ai.Emit) (ai.Result, error) {
		if q.DisableTools {
			mu.Lock()
			compactionCalls++
			n := compactionCalls
			if strings.Contains(q.Messages[0].Content, "<previous-summary>") {
				sawPreviousSummaryTag = true
			}
			mu.Unlock()
			return ai.Result{
				Stop: "stop",
				Message: ai.Message{
					Role:    "assistant",
					Content: fmt.Sprintf("## Goal\nRefactor 6 modules\n\n## Progress\n### Done\n- [x] Epoch %d checkpoint\n\n## Next Steps\n1. Continue remaining modules\n", n),
				},
			}, nil
		}
		mu.Lock()
		readStep++
		step := readStep
		finalTurnMsgs = append([]ai.Message(nil), q.Messages...)
		mu.Unlock()
		if step <= 6 {
			return ai.Result{
				Stop: "tool_calls",
				Message: ai.Message{
					Role: "assistant",
					Calls: []ai.Call{{
						ID:       fmt.Sprintf("call_%d", step),
						Type:     "function",
						Function: ai.Function{Name: "read", Arguments: fmt.Sprintf(`{"path":"f%d.go"}`, step)},
					}},
				},
			}, nil
		}
		return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "all 6 modules refactored"}}, nil
	})

	r := start(t, c)
	defer r.Close()
	ctx := t.Context()
	id, err := r.Create(ctx, Session{Workspace: "w", Model: "pi-m", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, id, "single-long-run", "Refactor all 6 modules in one multi-step run"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	mu.Lock()
	cc := compactionCalls
	sawPrev := sawPreviousSummaryTag
	msgs := append([]ai.Message(nil), finalTurnMsgs...)
	mu.Unlock()

	if cc < 2 || !sawPrev {
		t.Fatalf("expected >=2 iterative compactions with <previous-summary> chaining in single split-turn run, got calls=%d sawPrev=%v", cc, sawPrev)
	}

	// Verify final turn wire sequence: [system..., user(<summary>), assistant(call_k), tool(result_k), ...]
	nonSys := 0
	var summaryMsg ai.Message
	var firstAfterSummary ai.Message
	for _, m := range msgs {
		if m.Role == "system" {
			continue
		}
		if nonSys == 0 {
			summaryMsg = m
		} else if nonSys == 1 {
			firstAfterSummary = m
		}
		nonSys++
	}
	if !isCompactionSummaryContent(summaryMsg.Content) {
		t.Fatalf("expected first non-system message to be Pi <summary>, got role=%s content=%q", summaryMsg.Role, summaryMsg.Content)
	}
	if firstAfterSummary.Role != "assistant" || len(firstAfterSummary.Calls) == 0 {
		t.Fatalf("expected split-turn cut point to land cleanly on an assistant tool_call entry right after <summary>, got %+v", firstAfterSummary)
	}
	// Cumulative <read-files> must track earlier summarized files f1.go, f2.go, ...
	if !strings.Contains(summaryMsg.Content, "<read-files>") || !strings.Contains(summaryMsg.Content, "f1.go") {
		t.Fatalf("expected cumulative <read-files> containing f1.go in summary:\n%s", summaryMsg.Content)
	}
}
