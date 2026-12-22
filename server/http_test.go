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
