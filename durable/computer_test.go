package durable

import (
	"context"
	"github.com/QinYangWang/brus/ai"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
)

type richToolProvider struct {
	sawImage bool
	imageB64 string
}

func (p *richToolProvider) Stream(ctx context.Context, model ai.Model, q ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	streamOut := ai.NewAssistantEventStream()
	go func() {
		__msg, __err := func() (ai.AssistantMessage, error) {
			emit := func(d string) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				streamOut.Push(ai.StreamEvent{Type: ai.EventTextDelta, Delta: d})
				return ctx.Err()
			}
			for _, m := range q.Messages {
				if m.GetRole() == "toolResult" && len(messageImages(m)) == 1 {
					p.sawImage = true
					p.imageB64 = messageImages(m)[0].Data
					_ = emit("seen")
					return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("seen")}, StopReason: ai.StopStop}, nil
				}
			}
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("shot-1", "computer_screenshot", "{}")}, StopReason: ai.StopToolUse}, nil
		}()
		finishAssistantStream(streamOut, __msg, __err)
	}()
	return streamOut
}

func TestMultimodalToolOutputPersistsInLargeOutput(t *testing.T) {
	largeB64 := strings.Repeat("ABCD", 3000) // > 8 KiB so durable stores it in large_output
	prov := &richToolProvider{}
	c := config(t)
	c.Models["test-model"] = streamEndpoint(prov.Stream)
	c.Tools["computer_screenshot"] = agent.Tool{
		Name:   "computer_screenshot",
		Replay: agent.Safe, Execute: func(_ context.Context, _ string, _ string, __nativeEmit3 func(string)) (agent.ToolResult, error) {
			return agent.ToolResult{
				Content: `{"ok":true}`,
				Images:  []ai.ImageContent{ai.ImageContent{Type: "image", Data: largeB64, MimeType: "image/jpeg"}},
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
		if entry.Message.GetRole() == "toolResult" && len(messageImages(entry.Message)) == 1 {
			if messageImages(entry.Message)[0].Data != largeB64 {
				t.Fatalf("image payload mismatch after restart: len=%d want=%d", len(messageImages(entry.Message)[0].Data), len(largeB64))
			}
			found = true
		}
	}
	if !found {
		t.Fatal("multimodal tool output missing after restart")
	}
}

func TestComputerActionNeverPolicyInterruptedWithoutReplay(t *testing.T) {
	calls := 0
	started := make(chan struct{})
	release := make(chan struct{})
	c := config(t)
	c.Tools["computer_action"] = agent.Tool{
		Name: "computer_action", Parameters: map[string]any{"type": "object"},
		Replay: agent.Never, Execute: func(_ context.Context, _ string, _ string, __nativeEmit func(string)) (agent.ToolResult, error) {
			calls++
			close(started)
			<-release
			return toolResultFromText(`{"ok":true}`, nil)
		},
	}
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		if req.Messages[len(req.Messages)-1].GetRole() == "toolResult" {
			return workflowDone("computer interruption handled"), nil
		}
		return workflowCall("computer_action", `{}`), nil
	})
	r := start(t, c)
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "act", "click button"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("computer action did not start")
	}
	r.stop()
	close(release)
	r.wg.Wait()
	r.Close()
	r = start(t, c)
	defer r.Close()
	snap := wait(t, r, id, "completed")
	foundInterrupted := false
	for _, entry := range snap.Entries {
		if entry.Message.GetRole() == "toolResult" && strings.Contains(ai.MessageText(entry.Message), "interrupted") {
			foundInterrupted = true
		}
	}
	if calls != 1 || !foundInterrupted || ai.MessageText(snap.Entries[len(snap.Entries)-1].Message) != "computer interruption handled" {
		t.Fatalf("calls=%d entries=%+v", calls, snap.Entries)
	}
}
