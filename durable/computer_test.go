package durable

import (
	"context"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

type richToolProvider struct {
	sawImage bool
	imageB64 string
}

func (p *richToolProvider) Stream(_ context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	for _, m := range q.Messages {
		if m.Role == "tool" && len(m.Images) == 1 {
			p.sawImage = true
			p.imageB64 = m.Images[0].Base64
			_ = emit("seen")
			return ai.Result{
				Stop:    "stop",
				Message: ai.Message{Role: "assistant", Content: "seen"},
			}, nil
		}
	}
	return ai.Result{
		Stop: "tool_calls",
		Message: ai.Message{
			Role:  "assistant",
			Calls: []ai.Call{{ID: "shot-1", Type: "function", Function: ai.Function{Name: "computer_screenshot", Arguments: "{}"}}},
		},
	}, nil
}

func TestMultimodalToolOutputPersistsInLargeOutput(t *testing.T) {
	largeB64 := strings.Repeat("ABCD", 3000) // > 8 KiB so durable stores it in large_output
	prov := &richToolProvider{}
	c := config(t)
	c.Engine.Providers["test-model"] = prov
	c.Engine.Tools["computer_screenshot"] = agent.Tool{
		Schema: ai.Schema{Name: "computer_screenshot"},
		Replay: agent.Safe,
		ExecuteRich: func(context.Context, string, string, ai.Emit) (agent.ToolResult, error) {
			return agent.ToolResult{
				Text:   `{"ok":true}`,
				Images: []ai.Image{{MediaType: "image/jpeg", Base64: largeB64}},
			}, nil
		},
	}

	r := start(t, c)
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "k1", "take screenshot"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	if !prov.sawImage || prov.imageB64 != largeB64 {
		t.Fatalf("model did not receive screenshot image (saw=%v len=%d)", prov.sawImage, len(prov.imageB64))
	}
	r.Close()

	// Re-open from disk and verify large_output persisted the full image payload.
	r = start(t, c)
	defer r.Close()
	snap, err := r.Snapshot(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, entry := range snap.Entries {
		if entry.Message.Role == "tool" && len(entry.Message.Images) == 1 {
			if entry.Message.Images[0].Base64 != largeB64 {
				t.Fatalf("image payload mismatch after restart: len=%d want=%d", len(entry.Message.Images[0].Base64), len(largeB64))
			}
			found = true
		}
	}
	if !found {
		t.Fatal("multimodal tool output missing after restart")
	}
}

func TestComputerActionNeverPolicyRecoversToUnknown(t *testing.T) {
	calls := 0
	c := config(t)
	c.Engine.Tools["computer_action"] = agent.Tool{
		Schema: ai.Schema{Name: "computer_action"},
		Replay: agent.Never,
		Execute: func(context.Context, string, string) (string, error) {
			calls++
			return `{"ok":true}`, nil
		},
	}

	r := start(t, c)
	id := session(t, r)
	r.stop()
	r.wg.Wait()
	run, err := r.Submit(context.Background(), id, "act", "click button")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.db.Exec("UPDATE task SET state='running',policy='never',attempt=1 WHERE run=?", run); err != nil {
		t.Fatal(err)
	}
	r.Close()

	r = start(t, c)
	defer r.Close()
	snap := wait(t, r, id, "unknown")
	if calls != 0 || snap.Approval == "" {
		t.Fatalf("expected unknown without replay (calls=%d approval=%q)", calls, snap.Approval)
	}
}
