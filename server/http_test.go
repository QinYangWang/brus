package server

import (
	"context"
	"errors"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/internal/testutil"
	"github.com/QinYangWang/brus/tools"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReconnect(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/demo", []byte("ok"), 0600)
	r, e := durable.Open(durable.Config{Path: ":memory:", Roots: map[string]string{"w": d}, Models: map[string]durable.ModelEndpoint{"test-model": {Model: ai.Model{ID: "test-model", API: ai.APIOpenAICompletions}, Stream: testutil.Offline{}.Stream}}, Tools: tools.Builtins(tools.Options{})})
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
	spec := durable.Session{Workspace: "w", Model: "test-model"}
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
	r, e := durable.Open(durable.Config{Path: ":memory:", Roots: map[string]string{"one": t.TempDir(), "two": t.TempDir()}, Models: map[string]durable.ModelEndpoint{"test-model": {Model: ai.Model{ID: "test-model", API: ai.APIOpenAICompletions}, Stream: testutil.Offline{}.Stream}}, Tools: tools.Builtins(tools.Options{})})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx := t.Context()
	id, e := r.Create(ctx, durable.Session{Workspace: "one", Model: "test-model"})
	if e != nil {
		t.Fatal(e)
	}
	other, e := r.Create(ctx, durable.Session{Workspace: "two", Model: "test-model"})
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

func TestWorkspaceAndSessionPermissions(t *testing.T) {
	r, e := durable.Open(durable.Config{
		Path:  ":memory:",
		Roots: map[string]string{"one": t.TempDir()},
		Models: map[string]durable.ModelEndpoint{
			"test-model": {Model: ai.Model{ID: "test-model", API: ai.APIOpenAICompletions}, Stream: testutil.Offline{}.Stream},
		},
		Tools: tools.Builtins(tools.Options{}),
	})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx := t.Context()
	id, e := r.Create(ctx, durable.Session{Workspace: "one", Model: "test-model", Title: "Initial"})
	if e != nil {
		t.Fatal(e)
	}
	g := Grant{Token: "scoped-test-operator", Workspaces: []string{"one"}, Sessions: []string{id}}
	srv := httptest.NewServer(WithGrants(r, "owner", "guest", []Grant{g}))
	defer srv.Close()

	extraDir := t.TempDir()
	sentinelPath := filepath.Join(extraDir, "keep.txt")
	if e = os.WriteFile(sentinelPath, []byte("keep"), 0o600); e != nil {
		t.Fatal(e)
	}
	// Observer cannot add workspace, rename, or delete.
	c := client.Remote{URL: srv.URL, Token: "guest"}
	if _, e = c.AddWorkspace(ctx, "extra", extraDir); e == nil {
		t.Fatal("observer should be denied AddWorkspace")
	}
	if e = c.RenameSession(ctx, id, "Guest rename"); e == nil {
		t.Fatal("observer should be denied RenameSession")
	}
	if e = c.DeleteSession(ctx, id); e == nil {
		t.Fatal("observer should be denied DeleteSession")
	}

	// Scoped grant can rename its allowed session, but cannot add workspace or delete.
	c.Token = g.Token
	if _, e = c.AddWorkspace(ctx, "extra", extraDir); e == nil {
		t.Fatal("scoped grant should be denied AddWorkspace")
	}
	if e = c.DeleteSession(ctx, id); e == nil {
		t.Fatal("scoped grant should be denied DeleteSession")
	}
	if e = c.RenameSession(ctx, id, "Scoped rename"); e != nil {
		t.Fatalf("scoped grant rename failed: %v", e)
	}

	// Owner can add workspace and delete session.
	c.Token = "owner"
	info, e := c.AddWorkspace(ctx, "extra", extraDir)
	if e != nil {
		t.Fatalf("owner AddWorkspace failed: %v", e)
	}
	found := false
	for _, w := range info.Workspaces {
		if w == "extra" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("extra workspace missing from response: %v", info.Workspaces)
	}
	if e = c.DeleteSession(ctx, id); e != nil {
		t.Fatalf("owner DeleteSession failed: %v", e)
	}

	// Observer and scoped grant cannot remove workspace.
	c.Token = "guest"
	if _, e = c.RemoveWorkspace(ctx, "extra"); e == nil {
		t.Fatal("observer should be denied RemoveWorkspace")
	}
	c.Token = g.Token
	if _, e = c.RemoveWorkspace(ctx, "extra"); e == nil {
		t.Fatal("scoped grant should be denied RemoveWorkspace")
	}

	// Owner can remove workspace without deleting local files.
	c.Token = "owner"
	info, e = c.RemoveWorkspace(ctx, "extra")
	if e != nil {
		t.Fatalf("owner RemoveWorkspace failed: %v", e)
	}
	for _, w := range info.Workspaces {
		if w == "extra" {
			t.Fatalf("extra workspace still present after removal: %v", info.Workspaces)
		}
	}
	if data, err := os.ReadFile(sentinelPath); err != nil || string(data) != "keep" {
		t.Fatalf("sentinel file altered or missing after RemoveWorkspace: data=%q err=%v", data, err)
	}
}

type askUserProvider struct {
	sent bool
}

func (p *askUserProvider) stream(_ context.Context, _ ai.Model, _ ai.TranscriptContext, _ ai.StreamOptions) *ai.AssistantEventStream {
	if !p.sent {
		p.sent = true
		return ai.NewImmediateAssistantStream(ai.AssistantMessage{
			Role: "assistant", StopReason: ai.StopToolUse,
			Content: []ai.ContentBlock{ai.ToolCall{Type: "toolCall", ID: "q1", Name: "AskUserQuestion", Arguments: map[string]any{"question": "Proceed?", "options": []any{"Yes", "No"}}}},
		}, nil)
	}
	return ai.NewImmediateAssistantStream(ai.AssistantMessage{
		Role: "assistant", StopReason: ai.StopStop, Content: []ai.ContentBlock{ai.TextBlock("done")},
	}, nil)
}

func TestQuestionPermissions(t *testing.T) {
	askProv := &askUserProvider{}
	reg := tools.Builtins(tools.Options{})
	reg["AskUserQuestion"] = tools.AskUser()
	r, e := durable.Open(durable.Config{
		Path:  ":memory:",
		Roots: map[string]string{"one": t.TempDir(), "two": t.TempDir()},
		Models: map[string]durable.ModelEndpoint{
			"ask-model": {Model: ai.Model{ID: "ask-model", API: ai.APIOpenAICompletions}, Stream: askProv.stream},
		},
		Tools: reg,
	})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx := t.Context()
	id, e := r.Create(ctx, durable.Session{Workspace: "one", Model: "ask-model"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = r.Submit(ctx, id, "k1", "ask"); e != nil {
		t.Fatal(e)
	}
	var qID string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := r.Snapshot(ctx, id, 0)
		if err == nil && snap.Question != nil {
			qID = snap.Question.TaskID
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if qID == "" {
		t.Fatal("question did not enter waiting state")
	}
	otherGrant := Grant{Token: "scoped-other-workspace", Workspaces: []string{"two"}}
	allowGrant := Grant{Token: "scoped-allow-workspace", Workspaces: []string{"one"}, Sessions: []string{id}}
	srv := httptest.NewServer(WithGrants(r, "owner", "guest", []Grant{otherGrant, allowGrant}))
	defer srv.Close()

	c := client.Remote{URL: srv.URL, Token: "guest"}
	if e = c.Answer(ctx, qID, "Yes"); e == nil {
		t.Fatal("observer should be denied Answer")
	}
	c.Token = otherGrant.Token
	if e = c.Answer(ctx, qID, "Yes"); e == nil {
		t.Fatal("out-of-scope grant should be denied Answer")
	}
	c.Token = allowGrant.Token
	if e = c.Answer(ctx, qID, "Yes"); e != nil {
		t.Fatalf("in-scope grant Answer failed: %v", e)
	}
}

func TestSetSessionModeEndpointAndScope(t *testing.T) {
	r, e := durable.Open(durable.Config{
		Path:  filepath.Join(t.TempDir(), "m.db"),
		Roots: map[string]string{"w": t.TempDir()},
		Models: map[string]durable.ModelEndpoint{
			"test-model": {Model: ai.Model{ID: "test-model", API: ai.APIOpenAICompletions}, Stream: testutil.Offline{}.Stream},
		},
		Tools: tools.Builtins(tools.Options{}),
	})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx := context.Background()
	id, e := r.Create(ctx, durable.Session{Workspace: "w", Model: "test-model"})
	if e != nil {
		t.Fatal(e)
	}
	g := Grant{Token: "scoped-mode-token", Workspaces: []string{"w"}, Sessions: []string{id}}
	srv := httptest.NewServer(WithGrants(r, "owner-mode", "guest-mode", []Grant{g}))
	defer srv.Close()

	owner := client.Remote{URL: srv.URL, Token: "owner-mode"}
	if e = owner.SetSessionMode(ctx, id, "trust"); e != nil {
		t.Fatalf("owner SetSessionMode failed: %v", e)
	}
	snap, _ := owner.Snapshot(ctx, id, 0)
	if snap.Session.Mode != "trust" {
		t.Fatalf("expected trust mode, got %q", snap.Session.Mode)
	}
	if e = owner.SetSessionMode(ctx, id, "bogus"); e == nil {
		t.Fatal("invalid mode should fail")
	}

	scoped := client.Remote{URL: srv.URL, Token: g.Token}
	if e = scoped.SetSessionMode(ctx, id, "trust"); e == nil {
		t.Fatal("scoped token must not self-grant trust mode")
	}
	if e = scoped.SetSessionMode(ctx, id, "ask"); e != nil {
		t.Fatalf("scoped token lowering to ask should succeed: %v", e)
	}
}
