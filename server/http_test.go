package server

import (
	"context"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/tools"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestReconnect(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/demo", []byte("ok"), 0600)
	r, e := durable.Open(durable.Config{Path: ":memory:", Roots: map[string]string{"w": d}, Engine: agent.Engine{Providers: map[string]ai.Provider{"fake": ai.Fake{}}, Tools: tools.Files()}})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	s := httptest.NewServer(Handler(r, "owner", "guest"))
	defer s.Close()
	c := client.Remote{URL: s.URL}
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	if _, e = c.List(ctx); e == nil {
		t.Fatal("unauthenticated")
	}
	spec := durable.Session{Workspace: "w", Model: "fake"}
	c.Token = "guest"
	if _, e = c.Create(ctx, spec); e == nil {
		t.Fatal("guest write")
	}
	c.Token = "owner"
	id, e := c.Create(ctx, spec)
	if e != nil {
		t.Fatal(e)
	}
	run, e := c.Submit(ctx, id, "k", "read demo")
	if e != nil {
		t.Fatal(e)
	}
	if x, e := c.Submit(ctx, id, "k", "read demo"); e != nil || x != run {
		t.Fatal(x, e)
	}
	done := errors.New("detach")
	var seq int64
	c.Token = "guest"
	for _, kind := range []string{"run.started", "run.completed"} {
		e = c.Watch(ctx, id, seq, func(v durable.Event) error {
			if v.Sequence <= seq {
				return errors.New("duplicate")
			}
			seq = v.Sequence
			if v.Type == kind {
				return done
			}
			return nil
		})
		if e != done {
			t.Fatal(e)
		}
		time.Sleep(100 * time.Millisecond)
	}
	snap, e := c.Snapshot(ctx, id, 0)
	if e != nil || snap.Sequence != seq || len(snap.Entries) != 4 {
		t.Fatal(e, snap)
	}
}

func TestScopedAPI(t *testing.T) {
	r, e := durable.Open(durable.Config{Path: ":memory:", Roots: map[string]string{"one": t.TempDir(), "two": t.TempDir()}, Engine: agent.Engine{Providers: map[string]ai.Provider{"fake": ai.Fake{}}, Tools: tools.Files()}})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx := t.Context()
	id, e := r.Create(ctx, durable.Session{Workspace: "one", Model: "fake"})
	if e != nil {
		t.Fatal(e)
	}
	other, e := r.Create(ctx, durable.Session{Workspace: "two", Model: "fake"})
	if e != nil {
		t.Fatal(e)
	}
	g := Grant{Token: "scoped-test-operator", Workspaces: []string{"one"}, Sessions: []string{id}}
	s := httptest.NewServer(WithGrants(r, "owner", "guest", []Grant{g}))
	defer s.Close()
	c := client.Remote{URL: s.URL, Token: g.Token}
	if list, e := c.List(ctx); e != nil || len(list) != 1 || list[0].ID != id {
		t.Fatal(list, e)
	}
	if _, e = c.Snapshot(ctx, other, 0); e == nil {
		t.Fatal("out of scope")
	}
	if _, e = c.Fork(ctx, id, "fork"); e == nil {
		t.Fatal("escaped session grant")
	}
	if _, e = c.Submit(ctx, other, "1", "read file"); e == nil {
		t.Fatal("unauthorized submit")
	}
	run, e := c.Schedule(ctx, id, durable.Submission{Key: "schedule", Prompt: "read file", Wake: time.Now().Unix() + 60})
	if e != nil {
		t.Fatal(e)
	}
	if e = c.Abort(ctx, run); e != nil {
		t.Fatal(e)
	}
	c.Token = "owner"
	if _, e = c.Fork(ctx, id, "branch"); e != nil {
		t.Fatal(e)
	}
}
