package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

type seqProvider struct {
	mu      sync.Mutex
	calls   int
	handler func(turn int, req ai.Request) ai.Result
}

func (p *seqProvider) Stream(_ context.Context, req ai.Request, _ ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	turn := p.calls
	p.calls++
	p.mu.Unlock()
	return p.handler(turn, req), nil
}

func waitRunDone(t *testing.T, r *Runtime, sid string) Snapshot {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := r.Snapshot(context.Background(), sid, 0)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Session.Status == "completed" || snap.Session.Status == "failed" || snap.Session.Status == "cancelled" {
			return snap
		}
		time.Sleep(25 * time.Millisecond)
	}
	snap, _ := r.Snapshot(context.Background(), sid, 0)
	t.Fatalf("timed out waiting for run completion; status=%s error=%s", snap.Session.Status, snap.Error)
	return snap
}

func TestUpdatePlanAndCompletionGateRetriesUntilVerified(t *testing.T) {
	ws := t.TempDir()
	mainProv := &seqProvider{
		handler: func(turn int, req ai.Request) ai.Result {
			switch turn {
			case 0:
				return ai.Result{
					Message: ai.Message{
						Role: "assistant",
						Calls: []ai.Call{{
							ID:   "c1",
							Type: "function",
							Function: ai.Function{
								Name:      "update_plan",
								Arguments: `{"playbook":"feature","goal":"Ship greeting","exit_criteria":["verifier passes"],"steps":[{"id":"s1","title":"Implement","status":"in_progress"}]}`,
							},
						}},
					},
					Stop: "tool_calls",
				}
			case 1:
				// Premature claim of completion while step s1 is still in_progress and no verifier ran.
				return ai.Result{Message: ai.Message{Role: "assistant", Content: "All done!"}, Stop: "stop"}
			case 2:
				// Gate sent feedback! Mark plan done.
				return ai.Result{
					Message: ai.Message{
						Role: "assistant",
						Calls: []ai.Call{{
							ID:   "c2",
							Type: "function",
							Function: ai.Function{
								Name:      "update_plan",
								Arguments: `{"playbook":"feature","goal":"Ship greeting","exit_criteria":["verifier passes"],"steps":[{"id":"s1","title":"Implement","status":"done"}]}`,
							},
						}},
					},
					Stop: "tool_calls",
				}
			case 3:
				// Delegate to independent verifier on distinct model.
				return ai.Result{
					Message: ai.Message{
						Role: "assistant",
						Calls: []ai.Call{{
							ID:   "c3",
							Type: "function",
							Function: ai.Function{
								Name:      "delegate",
								Arguments: `{"prompt":"Verify greeting","role":"verifier"}`,
							},
						}},
					},
					Stop: "tool_calls",
				}
			default:
				return ai.Result{Message: ai.Message{Role: "assistant", Content: "Verified and ready."}, Stop: "stop"}
			}
		},
	}
	verifierSawNoWrite := false
	verifierProv := &seqProvider{
		handler: func(_ int, req ai.Request) ai.Result {
			hasWrite := false
			for _, tl := range req.Tools {
				if tl.Function.Name == "write" || tl.Function.Name == "edit" || tl.Function.Name == "ship_pr" {
					hasWrite = true
				}
			}
			verifierSawNoWrite = !hasWrite
			return ai.Result{
				Message: ai.Message{
					Role: "assistant",
					Content: "Checked everything.\n```json\n" +
						`{"verdict":"pass","summary":"All checks green","checks":[{"name":"smoke","passed":true}],"blocking_issues":[]}` +
						"\n```",
				},
				Stop: "stop",
			}
		},
	}

	reg := tools.Files()
	reg["update_plan"] = tools.UpdatePlan()
	reg["delegate"] = tools.Delegate()
	for k, v := range tools.ShipTools() {
		reg[k] = v
	}
	settings := DefaultRuntimeSettings()
	settings.Delegate = true
	settings.RoleModels = map[string]RoleModelConfig{
		"verifier": {Model: "verif-model", Effort: "high"},
	}
	r, err := Open(Config{
		Path:          ":memory:",
		Roots:         map[string]string{"demo": ws},
		Settings:      &settings,
		BuiltinSkills: true,
		Engine: agent.Engine{
			Providers: map[string]ai.Provider{
				"main-model":  mainProv,
				"verif-model": verifierProv,
			},
			Tools: reg,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	sid, err := r.Create(context.Background(), Session{Workspace: "demo", Title: "Gate Test", Model: "main-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Schedule(context.Background(), sid, Submission{
		Key:    "k1",
		Prompt: "Build and verify",
		Delivery: &DeliverySpec{
			Autonomy:        "local",
			RequireVerifier: true,
			MaxGateRetries:  2,
		},
	}); err != nil {
		t.Fatal(err)
	}

	snap := waitRunDone(t, r, sid)
	if snap.Session.Status != "completed" {
		t.Fatalf("expected completed, got %s (%s)", snap.Session.Status, snap.Error)
	}
	if !verifierSawNoWrite {
		t.Fatalf("verifier child must not have write/edit/ship_pr tools")
	}
	if snap.Plan == nil || len(snap.Plan.Steps) != 1 || snap.Plan.Steps[0].Status != "done" {
		t.Fatalf("unexpected plan snapshot: %+v", snap.Plan)
	}
	if snap.Delivery == nil || snap.Delivery.Status != "ready" || snap.Delivery.Verdict != "pass" {
		t.Fatalf("unexpected delivery snapshot: %+v", snap.Delivery)
	}
	if snap.Delivery.GateAttempts != 1 {
		t.Fatalf("expected 1 failed gate retry before pass, got %d", snap.Delivery.GateAttempts)
	}

	// Verify events recorded.
	events, err := r.Events(context.Background(), sid, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, ev := range events {
		seen[ev.Type] = true
	}
	for _, k := range []EventKind{PlanUpdated, VerifyStarted, VerifyVerdict, DeliveryReady} {
		if !seen[string(k)] {
			t.Fatalf("missing event %q in %v", k, seen)
		}
	}
}

func TestStaleVerifierFingerprintInvalidatesVerdict(t *testing.T) {
	ws := t.TempDir()
	fpBefore := workspaceFingerprint(context.Background(), ws)
	if err := os.WriteFile(filepath.Join(ws, "changed.txt"), []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	fpAfter := workspaceFingerprint(context.Background(), ws)
	if fpBefore == fpAfter {
		t.Fatalf("expected workspace fingerprint to change after file edit")
	}
}

func TestSchemaV3ToV4MigrationAndShipRecovery(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")
	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if realWS, err := filepath.EvalSymlinks(ws); err == nil {
		ws = realWS
	}

	// Build a minimal v3 SQLite DB manually with one legacy session/run/entry.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	v3SQL := `
CREATE TABLE workspace(id TEXT PRIMARY KEY, root TEXT UNIQUE NOT NULL);
CREATE TABLE session(id TEXT PRIMARY KEY, workspace TEXT REFERENCES workspace, title TEXT, model TEXT, created INTEGER DEFAULT(unixepoch()), leaf_id INTEGER REFERENCES entry(id));
CREATE TABLE run(id TEXT PRIMARY KEY, session TEXT REFERENCES session, key TEXT NOT NULL, prompt TEXT, status TEXT, created INTEGER DEFAULT(unixepoch()), finished INTEGER, UNIQUE(session,key));
CREATE UNIQUE INDEX one_active ON run(session) WHERE finished IS NULL;
CREATE TABLE task(id TEXT PRIMARY KEY, run TEXT REFERENCES run, kind TEXT, input TEXT, policy TEXT, state TEXT, attempt INTEGER DEFAULT 0, approved INTEGER DEFAULT 0);
CREATE TABLE entry(id INTEGER PRIMARY KEY, session TEXT REFERENCES session, run TEXT REFERENCES run, body TEXT, tokens INTEGER, stop TEXT, parent_id INTEGER REFERENCES entry(id), kind TEXT NOT NULL DEFAULT 'message', prefix_hash TEXT NOT NULL DEFAULT '');
CREATE TABLE event(seq INTEGER PRIMARY KEY, session TEXT REFERENCES session, run TEXT, task TEXT, kind TEXT, data TEXT, created INTEGER DEFAULT(unixepoch()));
CREATE TABLE profile(session TEXT PRIMARY KEY REFERENCES session,parent TEXT,effort TEXT,mode TEXT);
CREATE TABLE document(namespace TEXT,key TEXT,version INTEGER,value TEXT,PRIMARY KEY(namespace,key));
CREATE TABLE inbox(id TEXT PRIMARY KEY,session TEXT REFERENCES session,key TEXT,prompt TEXT,wake INTEGER,steer INTEGER,UNIQUE(session,key));
CREATE TABLE child(task TEXT PRIMARY KEY REFERENCES task,session TEXT UNIQUE REFERENCES session);
CREATE TABLE checkpoint(task TEXT PRIMARY KEY REFERENCES task,path TEXT,original TEXT,proposed TEXT,existed INTEGER);
CREATE TABLE accounting(task TEXT PRIMARY KEY REFERENCES task,input INTEGER,output INTEGER,cost REAL,cached_input INTEGER NOT NULL DEFAULT 0);
CREATE TABLE large_output(entry INTEGER PRIMARY KEY REFERENCES entry,body TEXT);
CREATE TABLE retry(task TEXT PRIMARY KEY REFERENCES task,wake INTEGER);
CREATE TABLE branch_state(entry_id INTEGER PRIMARY KEY REFERENCES entry(id),session TEXT NOT NULL REFERENCES session(id),goal TEXT NOT NULL DEFAULT '',done_json TEXT NOT NULL DEFAULT '[]',active_json TEXT NOT NULL DEFAULT '[]',todo_json TEXT NOT NULL DEFAULT '[]',dead_ends_json TEXT NOT NULL DEFAULT '[]',created INTEGER DEFAULT(unixepoch()));
CREATE TABLE steering(session TEXT REFERENCES session,key TEXT,run TEXT REFERENCES run,prompt TEXT,consumed INTEGER DEFAULT 0,PRIMARY KEY(session,key));
INSERT INTO workspace VALUES('w1', ?);
INSERT INTO session VALUES('s1','w1','Legacy','m1',1,1);
INSERT INTO run VALUES('r1','s1','k1','hi','running',1,NULL);
INSERT INTO profile VALUES('s1','','','ask');
INSERT INTO entry VALUES(1,'s1','r1','{"role":"user","content":"hi"}',1,'',NULL,'message','abc');
INSERT INTO task VALUES('t-ship','r1','tool','{"id":"c1","type":"function","function":{"name":"ship_pr","arguments":"{}"}}','never','running',1,1);
PRAGMA user_version=3;
`
	if _, err := db.Exec(v3SQL, ws); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	// Reopen under v4; verify migration AND interrupted ship_pr moves to 'unknown' (never auto-replayed).
	r, err := Open(Config{
		Path:  dbPath,
		Roots: map[string]string{"w1": ws},
		Engine: agent.Engine{
			Providers: map[string]ai.Provider{"m1": &seqProvider{}},
			Tools:     tools.ShipTools(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	var ver int
	if err := r.db.QueryRow("PRAGMA user_version").Scan(&ver); err != nil || ver != 4 {
		t.Fatalf("expected user_version=4, got %d err=%v", ver, err)
	}
	snap, err := r.Snapshot(context.Background(), "s1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Session.Title != "Legacy" || len(snap.Entries) != 1 {
		t.Fatalf("legacy session/entry not preserved: %+v", snap)
	}
	if snap.Session.Status != "unknown" || snap.Approval != "t-ship" {
		t.Fatalf("expected interrupted ship_pr task to recover to unknown, got status=%s approval=%s", snap.Session.Status, snap.Approval)
	}
}

func TestWorktreeCreateLandAndDiscard(t *testing.T) {
	repo := t.TempDir()
	runGitCmd := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v %s", args, err, string(out))
		}
	}
	runGitCmd(repo, "init", "-b", "main")
	runGitCmd(repo, "config", "user.email", "test@example.com")
	runGitCmd(repo, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, "base.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitCmd(repo, "add", "base.txt")
	runGitCmd(repo, "commit", "-m", "base")

	ctx := context.Background()
	wt, branch, base, err := createWorktree(ctx, repo, "run-1234567890", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if base != "main" || !strings.HasPrefix(branch, "brus/") {
		t.Fatalf("unexpected worktree branch=%s base=%s", branch, base)
	}
	runGitCmd(wt, "config", "user.email", "test@example.com")
	runGitCmd(wt, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(wt, "feat.txt"), []byte("ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitCmd(wt, "add", "feat.txt")
	runGitCmd(wt, "commit", "-m", "feat")

	sha, err := landWorktree(ctx, repo, wt, branch, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(sha) < 7 {
		t.Fatalf("expected commit sha, got %q", sha)
	}
	if _, err := os.Stat(filepath.Join(repo, "feat.txt")); err != nil {
		t.Fatalf("expected feat.txt merged to main: %v", err)
	}

	// Test discard flow.
	wt2, branch2, _, err := createWorktree(ctx, repo, "run-discard99", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := discardWorktree(ctx, repo, wt2, branch2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt2); !os.IsNotExist(err) {
		t.Fatalf("expected discarded worktree removed: %v", err)
	}
}

func TestParseVerificationVerdictFailClosed(t *testing.T) {
	if vv := parseVerificationVerdict("looks good to me"); vv.Verdict != "fail" {
		t.Fatalf("expected invalid JSON to fail closed, got %+v", vv)
	}
	raw := "notes\n```json\n{\"verdict\":\"pass\",\"summary\":\"ok\"}\n```"
	vv := parseVerificationVerdict(raw)
	if vv.Verdict != "pass" || vv.Summary != "ok" {
		t.Fatalf("unexpected parsed verdict: %+v", vv)
	}
	_ = json.Marshal
}

func TestAutopilotDefaultAndBabysitCarryForward(t *testing.T) {
	spec, err := normalizeDeliverySpec(&DeliverySpec{})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Autonomy != "autopilot" {
		t.Fatalf("expected default autonomy autopilot, got %q", spec.Autonomy)
	}
	if isMutatingTool("ship_ci_logs") || isMutatingTool("ship_ci_status") {
		t.Fatalf("ci read tools must not be marked mutating")
	}
	if !isMutatingTool("ship_merge") || !isMutatingTool("ship_pr") || !isMutatingTool("ship_commit") {
		t.Fatalf("ship_commit/ship_pr/ship_merge must be marked mutating")
	}

	ws := t.TempDir()
	r, err := Open(Config{
		Path:  ":memory:",
		Roots: map[string]string{"demo": ws},
		Engine: agent.Engine{
			Providers: map[string]ai.Provider{"m": &seqProvider{handler: func(_ int, _ ai.Request) ai.Result {
				return ai.Result{Message: ai.Message{Role: "assistant", Content: "ok"}, Stop: "stop"}
			}}},
			Tools: tools.ShipTools(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	sid, err := r.Create(context.Background(), Session{Workspace: "demo", Title: "Babysit", Model: "m", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	// Seed a prior active autopilot delivery + due babysit inbox wakeup.
	if err := r.tx(context.Background(), func(tx *sql.Tx) error {
		if _, e := tx.Exec("INSERT INTO run(id,session,key,prompt,status,finished,workdir,branch) VALUES('r-old',?,'k-old','init','completed',unixepoch(),'/tmp/wt','brus/feat')", sid); e != nil {
			return e
		}
		if _, e := tx.Exec(`INSERT INTO run_delivery(run,session,autonomy,status,branch,workdir,pr_url,pr_number,verdict,verdict_fingerprint) VALUES('r-old',?,'autopilot','ready','brus/feat','/tmp/wt','https://github.com/o/r/pull/9',9,'pass','fp1')`, sid); e != nil {
			return e
		}
		if _, e := tx.Exec("INSERT INTO inbox(id,session,key,prompt,wake,steer) VALUES('b-new',?,'babysit-1','poll ci',unixepoch()-1,0)", sid); e != nil {
			return e
		}
		return promote(tx)
	}); err != nil {
		t.Fatal(err)
	}

	var workdir, branch, prURL, autonomy string
	if err := r.db.QueryRow("SELECT r.workdir, r.branch, d.pr_url, d.autonomy FROM run r JOIN run_delivery d ON d.run=r.id WHERE r.id='b-new'").Scan(&workdir, &branch, &prURL, &autonomy); err != nil {
		t.Fatal(err)
	}
	if workdir != "/tmp/wt" || branch != "brus/feat" || prURL != "https://github.com/o/r/pull/9" || autonomy != "autopilot" {
		t.Fatalf("babysit promotion did not carry forward delivery context: workdir=%q branch=%q pr=%q auto=%q", workdir, branch, prURL, autonomy)
	}
}

func TestAutopilotCompletionGateAndShipMergeRecovery(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "merge.db")
	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if realWS, err := filepath.EvalSymlinks(ws); err == nil {
		ws = realWS
	}

	// Test autopilot gate blocks premature completion without ship_pr, then succeeds after ship_pr + ship_babysit.
	turns := 0
	r, err := Open(Config{
		Path:  dbPath,
		Roots: map[string]string{"w1": ws},
		Engine: agent.Engine{
			Providers: map[string]ai.Provider{"m1": &seqProvider{handler: func(_ int, _ ai.Request) ai.Result {
				turns++
				switch turns {
				case 1:
					// Try finishing immediately without PR/babysit.
					return ai.Result{Message: ai.Message{Role: "assistant", Content: "Done!"}, Stop: "stop"}
				case 2:
					// Simulate PR recorded by prior ship_pr, now schedule babysit.
					return ai.Result{Message: ai.Message{Role: "assistant", Calls: []ai.Call{{
						ID: "cb1", Type: "function", Function: ai.Function{Name: "ship_babysit", Arguments: `{"interval_sec":300}`},
					}}}, Stop: "tool_calls"}
				default:
					return ai.Result{Message: ai.Message{Role: "assistant", Content: "Babysit scheduled."}, Stop: "stop"}
				}
			}}},
			Tools: tools.ShipTools(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sid, err := r.Create(context.Background(), Session{Workspace: "w1", Title: "AP", Model: "m1", Mode: "trust"})
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	runID, err := r.Schedule(context.Background(), sid, Submission{
		Key:      "k-ap",
		Prompt:   "Ship PR",
		Delivery: &DeliverySpec{RequireVerifier: false, MaxGateRetries: 2},
	})
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	// Wait until gate retries once (turns >= 2) and attach PR URL so babysit lets run complete.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		dv, _ := r.Delivery(context.Background(), sid)
		if dv.GateAttempts >= 1 {
			_ = r.tx(context.Background(), func(tx *sql.Tx) error {
				_, e := tx.Exec("UPDATE run_delivery SET pr_url='https://github.com/o/r/pull/1', pr_number=1 WHERE run=?", runID)
				return e
			})
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap := waitRunDone(t, r, sid)
	if snap.Session.Status != "completed" || snap.Delivery == nil || snap.Delivery.GateAttempts < 1 {
		r.Close()
		t.Fatalf("expected autopilot gate retry then completion with babysit; snap=%+v deliv=%+v", snap.Session, snap.Delivery)
	}
	// Inject an interrupted ship_merge task and verify restart moves it to 'unknown'.
	if err := r.tx(context.Background(), func(tx *sql.Tx) error {
		if _, e := tx.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES('r-crash',?,'k-crash','merge','running')", sid); e != nil {
			return e
		}
		_, e := tx.Exec(`INSERT INTO task(id,run,kind,input,policy,state,attempt,approved) VALUES('t-merge','r-crash','tool','{"id":"cm","type":"function","function":{"name":"ship_merge","arguments":"{}"}}','never','running',1,1)`)
		return e
	}); err != nil {
		r.Close()
		t.Fatal(err)
	}
	r.Close()

	r2, err := Open(Config{
		Path:  dbPath,
		Roots: map[string]string{"w1": ws},
		Engine: agent.Engine{
			Providers: map[string]ai.Provider{"m1": &seqProvider{}},
			Tools:     tools.ShipTools(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	snap2, err := r2.Snapshot(context.Background(), sid, 0)
	if err != nil {
		t.Fatal(err)
	}
	if snap2.Session.Status != "unknown" || snap2.Approval != "t-merge" {
		t.Fatalf("expected interrupted ship_merge to recover to unknown, got status=%s approval=%s", snap2.Session.Status, snap2.Approval)
	}
}
