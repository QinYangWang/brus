package durable

import (
	"context"
	"database/sql"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/internal/testutil"
	"github.com/QinYangWang/brus/tools"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func config(t *testing.T) Config {
	d := t.TempDir()
	if e := os.WriteFile(filepath.Join(d, "demo"), []byte("hello"), 0600); e != nil {
		t.Fatal(e)
	}
	return Config{Path: filepath.Join(t.TempDir(), "test.db"), Roots: map[string]string{"w": d}, Engine: agent.Engine{Providers: map[string]ai.Provider{"test-model": testutil.Offline{}}, Tools: tools.Files()}}
}
func start(t *testing.T, c Config) *Runtime {
	r, e := Open(c)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func session(t *testing.T, r *Runtime) string {
	id, e := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model"})
	if e != nil {
		t.Fatal(e)
	}
	return id
}
func wait(t *testing.T, r *Runtime, id, state string) Snapshot {
	t.Helper()
	for range 300 {
		s, e := r.Snapshot(t.Context(), id, 0)
		if e != nil {
			t.Fatal(e)
		}
		if s.Session.Status == state {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	v, _ := r.Events(t.Context(), id, 0)
	t.Fatal(v)
	return Snapshot{}
}
func TestConformance(t *testing.T) {
	for _, memory := range []bool{true, false} {
		c := config(t)
		if memory {
			c.Path = ":memory:"
		}
		r := start(t, c)
		ctx := t.Context()
		if !memory {
			if other, e := Open(c); e == nil {
				other.Close()
				t.Fatal("double owner")
			}
		}
		id := session(t, r)
		id2 := session(t, r)
		run, e := r.Submit(ctx, id, "k", "read demo")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = r.Submit(ctx, id2, "k", "read demo"); e != nil {
			t.Fatal(e)
		}
		if dup, e := r.Submit(ctx, id, "k", "read demo"); e != nil || dup != run {
			t.Fatal(dup, e)
		}
		if _, e = r.Submit(ctx, id, "k", "other"); e == nil {
			t.Fatal("conflicting key")
		}
		s := wait(t, r, id, "completed")
		wait(t, r, id2, "completed")
		if len(s.Entries) != 4 || s.Entries[2].Message.Content != "hello" {
			t.Fatal(s)
		}
		events, e := r.Events(ctx, id, s.Sequence-1)
		if e != nil || len(events) != 1 || events[0].Type != "run.completed" {
			t.Fatal(e, events)
		}
		err := r.tx(ctx, func(tx *sql.Tx) error {
			if e := (job{Session: id}).event(tx, "rollback", ""); e != nil {
				t.Fatal(e)
			}
			return errors.New("fault")
		})
		if err == nil {
			t.Fatal("missing rollback")
		}
		v, _ := r.Events(ctx, id, s.Sequence)
		if len(v) != 0 {
			t.Fatal(v)
		}
		r.Close()
		if !memory {
			r = start(t, c)
			if wait(t, r, id, "completed").Sequence != s.Sequence {
				t.Fatal("cursor")
			}
			r.Close()
		}
	}
}
func TestApproval(t *testing.T) {
	c := config(t)
	r := start(t, c)
	id := session(t, r)
	ctx := t.Context()
	if _, e := r.Submit(ctx, id, "w", "write demo updated"); e != nil {
		t.Fatal(e)
	}
	a := wait(t, r, id, "waiting")
	r.Close()
	r = start(t, c)
	defer r.Close()
	if wait(t, r, id, "waiting").Approval != a.Approval {
		t.Fatal("approval changed")
	}
	if e := r.Decide(ctx, a.Approval, true); e != nil {
		t.Fatal(e)
	}
	if e := r.Decide(ctx, a.Approval, true); e == nil {
		t.Fatal("approval reused")
	}
	wait(t, r, id, "completed")
	b, _ := os.ReadFile(filepath.Join(c.Roots["w"], "demo"))
	if string(b) != "updated" {
		t.Fatal(string(b))
	}
}
func TestInterrupted(t *testing.T) {
	for _, tc := range []struct {
		policy string
		n      int
		want   string
	}{{"safe", 1, "completed"}, {"safe", 3, "failed"}, {"never", 1, "unknown"}, {"verify", 1, "unknown"}} {
		c := config(t)
		r := start(t, c)
		id := session(t, r)
		// Inject the on-disk state left after claiming a task but before committing its result.
		r.stop()
		r.wg.Wait()
		run, e := r.Submit(context.Background(), id, "k", "read demo")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = r.db.Exec("UPDATE task SET state='running',policy=?,attempt=? WHERE run=?", tc.policy, tc.n, run); e != nil {
			t.Fatal(e)
		}
		r.Close()
		r = start(t, c)
		s := wait(t, r, id, tc.want)
		if tc.want == "unknown" && len(s.Entries) != 1 {
			t.Fatal("unexpected replay")
		}
		r.Close()
	}
}

type hold struct{ started chan struct{} }

func (h hold) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	close(h.started)
	<-ctx.Done()
	return ai.Result{}, ctx.Err()
}

type thinkingProvider struct {
	progressed chan struct{}
	release    chan struct{}
}

func (p thinkingProvider) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	if err := q.Progress("short thought"); err != nil {
		return ai.Result{}, err
	}
	close(p.progressed)
	select {
	case <-p.release:
	case <-ctx.Done():
		return ai.Result{}, ctx.Err()
	}
	if err := emit("ok"); err != nil {
		return ai.Result{}, err
	}
	return ai.Result{Message: ai.Message{Role: "assistant", Content: "ok"}, Stop: "stop"}, nil
}

func TestThinkingFlushesBeforeModelCompletes(t *testing.T) {
	p := thinkingProvider{progressed: make(chan struct{}), release: make(chan struct{})}
	c := config(t)
	c.Engine.Providers["test-model"] = p
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, e := r.Submit(t.Context(), id, "think", "go"); e != nil {
		t.Fatal(e)
	}
	<-p.progressed
	deadline := time.Now().Add(2 * time.Second)
	seen := false
	for !seen && time.Now().Before(deadline) {
		evs, err := r.Events(t.Context(), id, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range evs {
			if ev.Type == "thinking.delta" && ev.Data == "short thought" {
				seen = true
			}
		}
		if !seen {
			time.Sleep(10 * time.Millisecond)
		}
	}
	close(p.release)
	if !seen {
		t.Fatal("thinking.delta not persisted while model still running")
	}
	wait(t, r, id, "completed")
}

func TestCancel(t *testing.T) {
	c := config(t)
	h := hold{make(chan struct{})}
	c.Engine.Providers["test-model"] = h
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	run, e := r.Submit(t.Context(), id, "k", "pause")
	if e != nil {
		t.Fatal(e)
	}
	select {
	case <-h.started:
	case <-time.After(time.Second):
		t.Fatal("no model call")
	}
	if e = r.Abort(t.Context(), run); e != nil {
		t.Fatal(e)
	}
	wait(t, r, id, "cancelled")
}
