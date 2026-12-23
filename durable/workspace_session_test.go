package durable

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/internal/testutil"
	"github.com/QinYangWang/brus/tools"
)

func TestAddWorkspacePersistsAcrossRestart(t *testing.T) {
	base := t.TempDir()
	dbPath := filepath.Join(base, "brus.db")
	initialDir := filepath.Join(base, "initial")
	extraDir := filepath.Join(base, "extra")
	if err := os.MkdirAll(initialDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(extraDir, 0o700); err != nil {
		t.Fatal(err)
	}

	makeCfg := func() Config {
		return Config{
			Path:  dbPath,
			Roots: map[string]string{"local": initialDir},
			Engine: agent.Engine{
				Providers: map[string]ai.Provider{"test-model": testutil.Offline{}},
				Tools:     tools.Files(),
			},
		}
	}

	r, err := Open(makeCfg())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	// Reject database directory inside workspace, invalid names, and duplicates.
	if _, err := r.AddWorkspace(ctx, "bad/name", extraDir); err == nil {
		t.Fatal("expected invalid name rejection")
	}
	if _, err := r.AddWorkspace(ctx, "hasdb", base); err == nil {
		t.Fatal("expected workspace containing db to be rejected")
	}
	info, err := r.AddWorkspace(ctx, "extra", extraDir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(info.Workspaces, "extra") {
		t.Fatalf("missing extra in info.Workspaces: %v", info.Workspaces)
	}
	if _, err := r.AddWorkspace(ctx, "extra", extraDir); err == nil {
		t.Fatal("expected duplicate workspace name rejection")
	}
	if _, err := r.AddWorkspace(ctx, "dup-path", extraDir); err == nil {
		t.Fatal("expected duplicate workspace path rejection")
	}

	sid, err := r.Create(ctx, Session{Workspace: "extra", Model: "test-model", Title: "In extra"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen with only initial cfg.Roots: persisted workspace must reload cleanly.
	r2, err := Open(makeCfg())
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	info2, err := r2.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(info2.Workspaces, "extra") {
		t.Fatalf("extra workspace lost across restart: %v", info2.Workspaces)
	}
	list, err := r2.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range list {
		if s.ID == sid && s.Workspace == "extra" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("session %s not found after restart: %+v", sid, list)
	}
}

func TestRenameAndDeleteSession(t *testing.T) {
	c := config(t)
	h := hold{started: make(chan struct{})}
	c.Engine.Providers["hold-model"] = h
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()

	id := session(t, r)
	if err := r.RenameSession(ctx, id, "Renamed title"); err != nil {
		t.Fatal(err)
	}
	snap, err := r.Snapshot(ctx, id, 0)
	if err != nil || snap.Session.Title != "Renamed title" {
		t.Fatalf("rename failed: err=%v title=%q", err, snap.Session.Title)
	}
	events, err := r.Events(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	renamedEvent := false
	for _, ev := range events {
		if ev.Type == "session.renamed" && ev.Data == "Renamed title" {
			renamedEvent = true
			break
		}
	}
	if !renamedEvent {
		t.Fatalf("expected session.renamed event, got %+v", events)
	}
	if err := r.DeleteSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	list, err := r.List(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("expected empty list after delete, got %+v (err=%v)", list, err)
	}

	// Refuse deleting a running session.
	activeID, err := r.Create(ctx, Session{Workspace: "w", Model: "hold-model", Title: "Running"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.Submit(ctx, activeID, "k", "pause")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.started:
	case <-time.After(time.Second):
		t.Fatal("model call did not start")
	}
	if err := r.DeleteSession(ctx, activeID); err == nil {
		t.Fatal("expected deleting active session to fail")
	}
	if err := r.Abort(ctx, run); err != nil {
		t.Fatal(err)
	}
	wait(t, r, activeID, "cancelled")
	if err := r.DeleteSession(ctx, activeID); err != nil {
		t.Fatalf("expected deleting cancelled session to succeed: %v", err)
	}
}
