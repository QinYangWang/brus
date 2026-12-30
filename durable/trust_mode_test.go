package durable

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func TestTrustModeRunsWithoutApprovalButRespectsBlocks(t *testing.T) {
	ctx := t.Context()

	// 1. Trust mode auto-runs edit calls that would pause for approval in ask mode.
	c := config(t)
	p := filepath.Join(c.Roots["w"], "a.txt")
	os.WriteFile(p, []byte("foo 1\n"), 0o600)
	c.Engine.Providers["script"] = &scriptedToolProvider{
		call: ai.Call{ID: "e1", Type: "function", Function: ai.Function{Name: "edit", Arguments: `{"path":"a.txt","old":"foo","content":"bar"}`}},
	}
	r := start(t, c)
	defer r.Close()

	askID, _ := r.Create(ctx, Session{Workspace: "w", Model: "script", Mode: "ask"})
	r.Submit(ctx, askID, "k1", "edit")
	wait(t, r, askID, "waiting")

	// Switching the paused session to trust mode and approving resumes it; later runs skip prompts.
	if err := r.SetSessionMode(ctx, askID, "trust"); err != nil {
		t.Fatal(err)
	}
	snap, _ := r.Snapshot(ctx, askID, 0)
	if snap.Session.Mode != "trust" {
		t.Fatalf("expected mode trust, got %q", snap.Session.Mode)
	}
	if err := r.Decide(ctx, snap.Approval, true); err != nil {
		t.Fatal(err)
	}
	wait(t, r, askID, "completed")
	data, _ := os.ReadFile(p)
	if string(data) != "bar 1\n" {
		t.Fatalf("expected approved edit applied, got %q", data)
	}

	c.Engine.Providers["script2"] = &scriptedToolProvider{
		call: ai.Call{ID: "e1b", Type: "function", Function: ai.Function{Name: "edit", Arguments: `{"path":"a.txt","old":"foo","content":"bar"}`}},
	}
	trustID, _ := r.Create(ctx, Session{Workspace: "w", Model: "script2", Mode: "trust"})
	os.WriteFile(p, []byte("foo 2\n"), 0o600)
	r.Submit(ctx, trustID, "k2", "edit")
	s := wait(t, r, trustID, "completed")
	if s.Approval != "" {
		t.Fatal("trust mode must not request approval")
	}
	data, _ = os.ReadFile(p)
	if string(data) != "bar 2\n" {
		t.Fatalf("expected trust edit applied without preview checkpoint failure, got %q", data)
	}

	// Fork drops trust back to ask.
	forkID, err := r.Fork(ctx, trustID, "fork")
	if err != nil {
		t.Fatal(err)
	}
	fs, _ := r.Snapshot(ctx, forkID, 0)
	if fs.Session.Mode != "ask" {
		t.Fatalf("fork must reset trust to ask, got %q", fs.Session.Mode)
	}

	// 2. GateBlock still blocks in trust mode.
	c2 := config(t)
	c2.Engine.Providers["script"] = &scriptedToolProvider{
		call: ai.Call{ID: "e2", Type: "function", Function: ai.Function{Name: "write", Arguments: `{"path":"blocked.txt","content":"nope"}`}},
	}
	c2.Engine.BeforeToolCall = func(context.Context, agent.ToolGateInput) agent.ToolGateResult {
		return agent.ToolGateResult{Decision: agent.GateBlock, Reason: "protected"}
	}
	r2 := start(t, c2)
	defer r2.Close()
	blockedID, _ := r2.Create(ctx, Session{Workspace: "w", Model: "script", Mode: "trust"})
	r2.Submit(ctx, blockedID, "k", "write")
	s2 := wait(t, r2, blockedID, "completed")
	if s2.Approval != "" {
		t.Fatal("blocked call must not request approval")
	}
	if _, err := os.Stat(filepath.Join(c2.Roots["w"], "blocked.txt")); !os.IsNotExist(err) {
		t.Fatalf("GateBlock must still prevent execution in trust mode, stat err=%v", err)
	}
}
