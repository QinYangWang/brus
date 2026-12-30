package durable

import (
	"strings"
	"testing"

	"github.com/QinYangWang/brus/ai"
)

func TestSessionActionContextUsageBreakdown(t *testing.T) {
	c := config(t)
	ep := c.Models["test-model"]
	ep.Model.ContextWindow = 1_000_000
	c.Models["test-model"] = ep
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()
	id, err := r.Create(ctx, Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	seedActionEntries(t, r, id, []ai.ChatMessage{
		ai.NewUserMessage(strings.Repeat("question ", 40)),
		ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("answer")}, StopReason: ai.StopStop},
	})

	res, err := r.SessionAction(ctx, id, SessionActionRequest{Action: "context"})
	if err != nil || res.Context == nil {
		t.Fatalf("context action: res=%+v err=%v", res, err)
	}
	u := *res.Context
	if u.Window != 1_000_000 || u.System <= 0 || u.Tools <= 0 || u.User <= 0 || u.Assistant <= 0 || u.Buffer <= 0 {
		t.Fatalf("unexpected context breakdown: %+v", u)
	}

	fresh, err := r.SessionAction(ctx, "", SessionActionRequest{Action: "context", Model: "test-model", Workspace: "w"})
	if err != nil || fresh.Context == nil || fresh.Context.User != 0 || fresh.Context.Window != 1_000_000 {
		t.Fatalf("new-chat context usage: %+v err=%v", fresh.Context, err)
	}
}
