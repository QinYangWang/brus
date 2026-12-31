package durable

import (
	"context"
	"database/sql"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"

	"github.com/QinYangWang/brus/internal/testutil"
	"github.com/QinYangWang/brus/tools"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGraph(t *testing.T) {
	c := config(t)
	c.Workers = 1
	c.Tools["Agent"] = tools.Delegate()
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, e := r.Submit(t.Context(), id, "one", "delegate read demo"); e != nil {
		t.Fatal(e)
	}
	s := wait(t, r, id, "completed")
	if len(s.Tasks) != 3 || s.Tasks[1].Child == "" || !strings.Contains(ai.MessageText(s.Entries[3].Message), "hello") {
		t.Fatal(s)
	}
	child := wait(t, r, s.Tasks[1].Child, "completed")
	if child.Session.Mode != "read" || child.Session.Parent != id {
		t.Fatal(child)
	}
	fork, e := r.Fork(t.Context(), id, "branch")
	if e != nil {
		t.Fatal(e)
	}
	f := wait(t, r, fork, "completed")
	if f.Session.Parent != id || len(f.Entries) != 4 {
		t.Fatal(f)
	}
}
func TestPreRenameWriteApproval(t *testing.T) {
	c := config(t)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	ctx := t.Context()
	if _, err := r.Submit(ctx, id, "legacy", "write demo changed"); err != nil {
		t.Fatal(err)
	}
	task := wait(t, r, id, "waiting").Approval
	if _, err := r.db.Exec(`UPDATE task SET input=json_set(input,'$.name','write') WHERE id=?`, task); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	resumed := start(t, c)
	defer resumed.Close()
	snap := wait(t, resumed, id, "waiting")
	if snap.Approval != task || snap.Change == nil || snap.Change.Proposed != "changed" {
		t.Fatal("pending approval changed on restart")
	}
	if err := resumed.Decide(ctx, task, true); err != nil {
		t.Fatal(err)
	}
	wait(t, resumed, id, "completed")
	got, err := os.ReadFile(filepath.Join(c.Roots["w"], "demo"))
	if err != nil || string(got) != "changed" {
		t.Fatalf("approved write: %q, %v", got, err)
	}
}

func TestQueue(t *testing.T) {
	c := config(t)
	r := start(t, c)
	id := session(t, r)
	ctx := t.Context()
	if _, e := r.Submit(ctx, id, "1", "write demo approved"); e != nil {
		t.Fatal(e)
	}
	s := wait(t, r, id, "waiting")
	if s.Change == nil || s.Change.Original != "hello" || s.Change.Proposed != "approved" {
		t.Fatal(s)
	}
	next, e := r.Submit(ctx, id, "2", "read demo")
	if e != nil {
		t.Fatal(e)
	}
	later, e := r.Schedule(ctx, id, Submission{Key: "3", Prompt: "read demo", Wake: time.Now().Unix() + 120})
	if e != nil {
		t.Fatal(e)
	}
	r.Close()
	r = start(t, c)
	defer r.Close()
	if e = r.Abort(ctx, later); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(c.Roots["w"], "demo"), []byte("manual"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = r.Decide(ctx, s.Approval, true); e != nil {
		t.Fatal(e)
	}
	a := wait(t, r, id, "completed")
	if a.Session.Run != next || !strings.Contains(ai.MessageText(a.Entries[len(a.Entries)-1].Message), "manual") {
		t.Fatal(a)
	}
}
func TestDocument(t *testing.T) {
	c := config(t)
	r := start(t, c)
	defer r.Close()
	d := Document{Namespace: "a", Key: "b", Value: "c"}
	if n, e := r.Put(t.Context(), d); n != 1 || e != nil {
		t.Fatal(n, e)
	}
	if _, e := r.Put(t.Context(), d); e == nil {
		t.Fatal("lost update")
	}
	d, e := r.Get(t.Context(), "a", "b")
	if e != nil || d.Version != 1 || d.Value != "c" {
		t.Fatal(d, e)
	}
	if n, e := r.Put(t.Context(), d); n != 2 || e != nil {
		t.Fatal(n, e)
	}
}
func TestRealCrash(t *testing.T) {
	if root := os.Getenv("BRUS_CRASH_TEST_ROOT"); root != "" {
		c := Config{Path: filepath.Join(root, "data.db"), Roots: map[string]string{"w": filepath.Join(root, "work")}, Models: map[string]ModelEndpoint{"test-model": streamEndpoint((testutil.Offline{}).Stream)}, Tools: testFileTools()}
		tool := c.Tools["Write"]
		original := tool.Execute
		tool.Execute = func(ctx context.Context, dir string, raw string, nativeEmit func(string)) (agent.ToolResult, error) {
			v, e := original(ctx, dir, raw, nativeEmit)
			if e == nil {
				os.Exit(42)
			}
			return v, e
		}
		c.Tools["Write"] = tool
		r := start(t, c)
		id, e := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "write"})
		if e != nil {
			t.Fatal(e)
		}
		r.Submit(t.Context(), id, "test", "write result done")
		time.Sleep(4 * time.Second)
		t.Fatal("crash not reached")
	}
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if e := os.Mkdir(work, 0700); e != nil {
		t.Fatal(e)
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(exe, "-test.run=^TestRealCrash$")
	cmd.Env = append(os.Environ(), "BRUS_CRASH_TEST_ROOT="+root)
	if b, e := cmd.CombinedOutput(); e == nil || cmd.ProcessState.ExitCode() != 42 {
		t.Fatalf("%s %v", b, e)
	}
	c := config(t)
	c.Path = filepath.Join(root, "data.db")
	c.Roots["w"] = work
	tool := c.Tools["Write"]
	tool.Execute = func(_ context.Context, _ string, _ string, _ func(string)) (agent.ToolResult, error) {
		panic("replayed write")
	}
	c.Tools["Write"] = tool
	r := start(t, c)
	defer r.Close()
	list, e := r.List(t.Context())
	if e != nil || len(list) != 1 {
		t.Fatal(list, e)
	}
	wait(t, r, list[0].ID, "completed")
}
func BenchmarkHistory(b *testing.B) {
	r, e := Open(Config{Path: ":memory:", Roots: map[string]string{"w": b.TempDir()}, Models: map[string]ModelEndpoint{"test-model": streamEndpoint((testutil.Offline{}).Stream)}})
	if e != nil {
		b.Fatal(e)
	}
	defer r.Close()
	id, e := r.Create(b.Context(), Session{Workspace: "w", Model: "test-model"})
	if e != nil {
		b.Fatal(e)
	}
	if e = r.tx(b.Context(), func(tx *sql.Tx) error {
		if _, e := tx.Exec("INSERT INTO run(id,session,key,status,finished) VALUES('a',?,'k','completed',1)", id); e != nil {
			return e
		}
		_, e := tx.Exec(`WITH RECURSIVE gen(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM gen WHERE n<10000) INSERT INTO entry(session,run,body,tokens,stop) SELECT ?,'a','{"role":"user","content":"hello"}',0,'' FROM gen`, id)
		return e
	}); e != nil {
		b.Fatal(e)
	}
	for b.Loop() {
		v, e := r.Snapshot(b.Context(), id, 5100)
		if e != nil || len(v.Entries) != 100 || v.Entries[0].ID != 5000 {
			b.Fatal(e)
		}
	}
}

func TestSteerAndSchedule(t *testing.T) {
	c := config(t)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	ctx := t.Context()
	run, e := r.Submit(ctx, id, "a", "write demo never")
	if e != nil {
		t.Fatal(e)
	}
	s := wait(t, r, id, "waiting")
	for range 2 {
		if got, e := r.Schedule(ctx, id, Submission{Key: "steer", Prompt: "read demo", Steer: true}); e != nil || got != run {
			t.Fatal(got, e)
		}
	}
	if e = r.Decide(ctx, s.Approval, false); e != nil {
		t.Fatal(e)
	}
	s = wait(t, r, id, "completed")
	if len(s.Entries) != 7 || !strings.Contains(ai.MessageText(s.Entries[6].Message), "hello") {
		t.Fatal(s)
	}
	newID := session(t, r)
	if _, e = r.Schedule(ctx, newID, Submission{Key: "future", Prompt: "read demo", Wake: time.Now().Unix() + 1}); e != nil {
		t.Fatal(e)
	}
	wait(t, r, newID, "completed")
}
func TestRejectsPreV7Database(t *testing.T) {
	c := config(t)
	db, err := sql.Open("sqlite", c.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE legacy_marker(id INTEGER); PRAGMA user_version=1;"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	r, err := Open(c)
	if r != nil {
		r.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "unsupported database version") {
		t.Fatalf("expected unsupported database version error, got %v", err)
	}
}
