package durable

import (
	"context"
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

func TestOpenEmptyRootsAndAddWorkspaceRestart(t *testing.T) {
	base := t.TempDir()
	dbPath := filepath.Join(base, "brus.db")
	wsDir := filepath.Join(base, "proj")
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	makeCfg := func() Config {
		return Config{
			Path:  dbPath,
			Roots: map[string]string{},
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
	info, err := r.Info(ctx)
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	if len(info.Workspaces) != 0 {
		r.Close()
		t.Fatalf("expected empty workspaces, got %v", info.Workspaces)
	}
	if _, err := r.AddWorkspace(ctx, "proj", wsDir); err != nil {
		r.Close()
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r2, err := Open(makeCfg())
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	info2, err := r2.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(info2.Workspaces, []string{"proj"}) {
		t.Fatalf("expected [proj] after reopen, got %v", info2.Workspaces)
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

func TestRemoveWorkspaceKeepsLocalFilesAndPersists(t *testing.T) {
	base := t.TempDir()
	dbPath := filepath.Join(base, "brus.db")
	wsDir := filepath.Join(base, "proj")
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinelPath := filepath.Join(wsDir, "keep.txt")
	const sentinelContent = "important local data"
	if err := os.WriteFile(sentinelPath, []byte(sentinelContent), 0o600); err != nil {
		t.Fatal(err)
	}

	h := hold{started: make(chan struct{})}
	makeCfg := func() Config {
		return Config{
			Path:  dbPath,
			Roots: map[string]string{},
			Engine: agent.Engine{
				Providers: map[string]ai.Provider{
					"test-model": testutil.Offline{},
					"hold-model": h,
				},
				Tools: tools.Files(),
			},
		}
	}

	r, err := Open(makeCfg())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	if _, err := r.AddWorkspace(ctx, "proj", wsDir); err != nil {
		r.Close()
		t.Fatal(err)
	}
	if _, err := r.Create(ctx, Session{Workspace: "proj", Model: "test-model", Title: "Idle"}); err != nil {
		r.Close()
		t.Fatal(err)
	}
	activeID, err := r.Create(ctx, Session{Workspace: "proj", Model: "hold-model", Title: "Running"})
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	run, err := r.Submit(ctx, activeID, "k", "pause")
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	select {
	case <-h.started:
	case <-time.After(time.Second):
		r.Close()
		t.Fatal("model call did not start")
	}

	// Refuse removing a workspace with an active running session.
	if _, err := r.RemoveWorkspace(ctx, "proj"); err == nil {
		r.Close()
		t.Fatal("expected removing workspace with running session to fail")
	}
	if err := r.Abort(ctx, run); err != nil {
		r.Close()
		t.Fatal(err)
	}
	wait(t, r, activeID, "cancelled")

	// Reject empty name.
	if _, err := r.RemoveWorkspace(ctx, "  "); err == nil {
		r.Close()
		t.Fatal("expected empty workspace name rejection")
	}

	info, err := r.RemoveWorkspace(ctx, "proj")
	if err != nil {
		r.Close()
		t.Fatalf("RemoveWorkspace failed: %v", err)
	}
	if slices.Contains(info.Workspaces, "proj") {
		r.Close()
		t.Fatalf("proj still present in info.Workspaces: %v", info.Workspaces)
	}
	list, err := r.List(ctx)
	if err != nil || len(list) != 0 {
		r.Close()
		t.Fatalf("expected empty sessions after workspace removal, got %+v (err=%v)", list, err)
	}
	if _, err := r.RemoveWorkspace(ctx, "proj"); err == nil {
		r.Close()
		t.Fatal("expected second removal of proj to fail")
	}

	// Local files must remain untouched on disk.
	got, err := os.ReadFile(sentinelPath)
	if err != nil || string(got) != sentinelContent {
		r.Close()
		t.Fatalf("sentinel file altered or missing: content=%q err=%v", got, err)
	}

	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen with empty Roots: removed workspace stays gone and local file stays intact.
	r2, err := Open(makeCfg())
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	info2, err := r2.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(info2.Workspaces, "proj") {
		t.Fatalf("removed workspace reappeared after restart: %v", info2.Workspaces)
	}
	got, err = os.ReadFile(sentinelPath)
	if err != nil || string(got) != sentinelContent {
		t.Fatalf("sentinel file altered or missing after restart: content=%q err=%v", got, err)
	}
}

type scriptedToolProvider struct {
	call ai.Call
	sent bool
}

func (p *scriptedToolProvider) Stream(_ context.Context, _ ai.Request, _ ai.Emit) (ai.Result, error) {
	if !p.sent {
		p.sent = true
		return ai.Result{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{p.call}}}, nil
	}
	return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "done"}}, nil
}

func TestEditReplaceAllAndDynamicShellModes(t *testing.T) {
	// 1. edit with replace_all through durable checkpoint preview.
	c := config(t)
	os.WriteFile(filepath.Join(c.Roots["w"], "a.txt"), []byte("foo 1\nfoo 2\n"), 0o600)
	c.Engine.Providers["script"] = &scriptedToolProvider{
		call: ai.Call{ID: "e1", Type: "function", Function: ai.Function{Name: "edit", Arguments: `{"path":"a.txt","old":"foo","content":"bar","replace_all":true}`}},
	}
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()
	id, err := r.Create(ctx, Session{Workspace: "w", Model: "script", Mode: "write"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, id, "k1", "replace"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	data, err := os.ReadFile(filepath.Join(c.Roots["w"], "a.txt"))
	if err != nil || string(data) != "bar 1\nbar 2\n" {
		t.Fatalf("edit replace_all result = %q, err=%v", data, err)
	}

	// 2. Dynamic Classify + SandboxWrite policy on a shell-like tool.
	if !tools.SandboxAvailable() {
		return
	}
	c2 := config(t)
	c2.Engine.Tools["shell"] = tools.Shell()
	c2.Engine.Providers["ro"] = &scriptedToolProvider{
		call: ai.Call{ID: "s1", Type: "function", Function: ai.Function{Name: "shell", Arguments: `{"command":"printf ok"}`}},
	}
	c2.Engine.Providers["mut_ask"] = &scriptedToolProvider{
		call: ai.Call{ID: "s2", Type: "function", Function: ai.Function{Name: "shell", Arguments: `{"command":"touch created.txt"}`}},
	}
	c2.Engine.Providers["mut_write"] = &scriptedToolProvider{
		call: ai.Call{ID: "s3", Type: "function", Function: ai.Function{Name: "shell", Arguments: `{"command":"touch auto.txt"}`}},
	}
	c2.Engine.Providers["bypass_write"] = &scriptedToolProvider{
		call: ai.Call{ID: "s4", Type: "function", Function: ai.Function{Name: "shell", Arguments: `{"command":"printf hi","bypass_sandbox":true}`}},
	}
	r2 := start(t, c2)
	defer r2.Close()

	// Read-only shell auto-runs in ask mode.
	roID, _ := r2.Create(ctx, Session{Workspace: "w", Model: "ro", Mode: "ask"})
	r2.Submit(ctx, roID, "k", "ro")
	wait(t, r2, roID, "completed")

	// Workspace-write shell waits for approval in ask mode.
	askID, _ := r2.Create(ctx, Session{Workspace: "w", Model: "mut_ask", Mode: "ask"})
	r2.Submit(ctx, askID, "k", "mut")
	wait(t, r2, askID, "waiting")

	// Workspace-write shell auto-runs in write mode (inside sandbox).
	writeID, _ := r2.Create(ctx, Session{Workspace: "w", Model: "mut_write", Mode: "write"})
	r2.Submit(ctx, writeID, "k", "auto")
	wait(t, r2, writeID, "completed")
	if _, err := os.Stat(filepath.Join(c2.Roots["w"], "auto.txt")); err != nil {
		t.Fatalf("expected auto.txt created in write mode: %v", err)
	}

	// bypass_sandbox ALWAYS waits for approval even in write mode.
	bypassID, _ := r2.Create(ctx, Session{Workspace: "w", Model: "bypass_write", Mode: "write"})
	r2.Submit(ctx, bypassID, "k", "bypass")
	wait(t, r2, bypassID, "waiting")
}
