package server

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
)

func TestRemoteStopProcessSessionScope(t *testing.T) {
	model := durable.ModelEndpoint{
		Model: ai.Model{ID: "test-model", API: ai.APIOpenAICompletions},
		Stream: func(_ context.Context, _ ai.Model, tc ai.TranscriptContext, _ ai.StreamOptions) *ai.AssistantEventStream {
			msg := ai.AssistantMessage{Role: "assistant", StopReason: ai.StopStop, Content: []ai.ContentBlock{ai.TextBlock("done")}}
			if ai.MessageText(tc.Messages[len(tc.Messages)-1]) == "start" {
				msg.StopReason = ai.StopToolUse
				msg.Content = []ai.ContentBlock{ai.NewToolCall("bash-call", "Bash", map[string]any{"command": "sleep 60", "background": true})}
			}
			return ai.NewImmediateAssistantStream(msg, nil)
		},
	}
	r, err := durable.Open(durable.Config{
		Path: ":memory:", Roots: map[string]string{"w": t.TempDir()},
		Models: map[string]durable.ModelEndpoint{"test-model": model},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	create := func() string {
		t.Helper()
		id, err := r.Create(ctx, durable.Session{Workspace: "w", Model: "test-model", Mode: "trust"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id, other := create(), create()
	allowed := Grant{Token: "scoped-job-operator", Workspaces: []string{"w"}, Sessions: []string{id}}
	denied := Grant{Token: "other-job-operator", Workspaces: []string{"w"}, Sessions: []string{other}}
	s := httptest.NewServer(WithGrants(r, "owner", "guest", []Grant{allowed, denied}))
	defer s.Close()
	remote := client.Remote{URL: s.URL, Token: "owner"}
	if _, err := remote.Submit(ctx, id, "key", "start"); err != nil {
		t.Fatal(err)
	}
	ready := errors.New("job started")
	var task string
	err = r.Watch(ctx, id, 0, func(e durable.Event) error {
		if e.Kind() == durable.ProcessStarted {
			task = e.Task
			return ready
		}
		return nil
	})
	if err != ready {
		t.Fatal(err)
	}
	for _, tc := range []struct{ token, session string }{
		{"guest", id}, {denied.Token, id}, {denied.Token, other}, {"owner", other},
	} {
		remote.Token = tc.token
		if err := remote.StopProcess(ctx, tc.session, task); err == nil {
			t.Fatalf("accepted out-of-scope stop for %+v", tc)
		}
	}
	if err := remote.StopProcess(ctx, id, "unknown"); err == nil {
		t.Fatal("accepted unknown task")
	}
	remote.Token = allowed.Token
	check := func(status string) {
		t.Helper()
		snap, err := remote.Snapshot(ctx, id, 0)
		want := durable.Process{ID: task, Command: "sleep 60", Status: status}
		if err != nil || len(snap.Processes) != 1 || snap.Processes[0] != want {
			t.Fatalf("want %+v, got %+v, err=%v", want, snap.Processes, err)
		}
	}
	check("running")
	var processes client.ProcessClient = remote
	if err := processes.StopProcess(ctx, id, task); err != nil {
		t.Fatal(err)
	}
	if err := remote.StopProcess(ctx, id, task); err != nil {
		t.Fatal(err)
	}
	check("stopped")
}
