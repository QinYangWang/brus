package agent_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func TestThrownStreamFnLifecycleMatchesUpstream(t *testing.T) {
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		panic("provider exploded")
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Model: "m"})
	rec := &recordedEvents{}
	a.Subscribe(func(ev agent.AgentEvent) { rec.add(ev) })
	if err := a.Prompt("hello"); err != nil {
		t.Fatal(err)
	}
	got := rec.types()
	want := []string{
		agent.EventAgentStart, agent.EventTurnStart,
		agent.EventMessageStart, agent.EventMessageEnd,
		agent.EventMessageStart, agent.EventMessageEnd,
		agent.EventTurnEnd, agent.EventAgentEnd,
	}
	if len(got) != len(want) {
		t.Fatalf("event count = %d (%v), want %v", len(got), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event[%d] = %s, want %s (all: %v)", i, got[i], want[i], got)
		}
	}
	st := a.State()
	last := st.Messages[len(st.Messages)-1]
	if last.Role != "assistant" || last.StopReason != string(ai.StopError) || last.ErrorMessage != "provider exploded" || st.ErrorMessage != "provider exploded" {
		t.Fatalf("failure state wrong: last=%+v err=%q", last, st.ErrorMessage)
	}
}

func TestBeforeToolCallInPlaceMutationWithoutRevalidation(t *testing.T) {
	executed := ""
	tool := agent.Tool{
		Schema: ai.Schema{Name: "echo", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"value": map[string]any{"type": "string"}}, "required": []any{"value"},
		}},
		Replay: agent.Safe,
		Execute: func(_ context.Context, _ string, raw string) (string, error) {
			executed = raw
			return "ok", nil
		},
	}
	calls := 0
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		calls++
		es := ai.NewAssistantEventStream()
		if calls == 1 {
			pushToolCallResponse(es, ai.NewToolCall("t1", "echo", map[string]any{"value": "hello"}))
		} else {
			pushTextResponse(es, "done")
		}
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Tools: []agent.Tool{tool},
		BeforeToolCall: func(in agent.BeforeToolCallContext) {
			in.Args["value"] = 123
		},
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if executed != `{"value":123}` {
		t.Fatalf("expected in-place mutated arg 123 without revalidation, got %q", executed)
	}
}

func TestLateToolUpdatesIgnoredAfterSettle(t *testing.T) {
	var lateUpdate func(agent.ToolResult)
	tools := []agent.Tool{
		{
			Schema: ai.Schema{Name: "early"}, Replay: agent.Safe,
			ExecuteAgent: func(_ string, _ map[string]any, _ context.Context, onUpdate func(agent.ToolResult)) agent.ToolResult {
				lateUpdate = onUpdate
				return agent.ToolResult{Text: "early-done"}
			},
		},
		{
			Schema: ai.Schema{Name: "slow"}, Replay: agent.Safe,
			Execute: func(ctx context.Context, _ string, _ string) (string, error) {
				time.Sleep(80 * time.Millisecond)
				return "slow-done", nil
			},
		},
	}
	calls := 0
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		calls++
		es := ai.NewAssistantEventStream()
		if calls == 1 {
			pushToolCallResponse(es, ai.NewToolCall("1", "early", map[string]any{}), ai.NewToolCall("2", "slow", map[string]any{}))
		} else {
			pushTextResponse(es, "done")
		}
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: tools, ToolExecution: agent.ToolExecutionParallel})
	rec := &recordedEvents{}
	a.Subscribe(func(ev agent.AgentEvent) { rec.add(ev) })
	done := make(chan error, 1)
	go func() { done <- a.Prompt("go") }()
	// Wait until early tool finishes while slow tool is still running, then fire a late update.
	deadline := time.Now().Add(2 * time.Second)
	for {
		found := false
		for _, id := range toolEndIDs(rec.list()) {
			if id == "1" {
				found = true
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("early tool did not finish")
		}
		time.Sleep(2 * time.Millisecond)
	}
	lateUpdate(agent.ToolResult{Text: "TOO-LATE"})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, ev := range rec.list() {
		if ev.Type == agent.EventToolExecutionUpdate && ev.ToolCallID == "1" {
			t.Fatalf("late update emitted after tool settle: %+v", ev)
		}
	}
}

func TestWaitForIdleWaitsForAgentEndListeners(t *testing.T) {
	sfn := streamFromBuilder(func(es *ai.AssistantEventStream) { pushTextResponse(es, "ok") })
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Model: "m"})
	barrier := make(chan struct{})
	reachedEnd := make(chan struct{})
	a.Subscribe(func(ev agent.AgentEvent) {
		if ev.Type == agent.EventAgentEnd {
			close(reachedEnd)
			<-barrier
		}
	})
	done := make(chan error, 1)
	go func() { done <- a.Prompt("hi") }()
	<-reachedEnd
	waitCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := a.WaitForIdle(waitCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitForIdle should block until agent_end listeners settle, got %v", err)
	}
	if !a.State().IsStreaming {
		t.Fatal("IsStreaming should stay true until agent_end listeners finish")
	}
	close(barrier)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := a.WaitForIdle(); err != nil {
		t.Fatal(err)
	}
	if a.State().IsStreaming {
		t.Fatal("IsStreaming should be false after listener settles")
	}
}

func TestQueuesPreservedOnFinishEndAndError(t *testing.T) {
	sfn := streamFromBuilder(func(es *ai.AssistantEventStream) { pushTextResponse(es, "ok") })
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Model: "m",
		FinishTurn: func(agent.AgentTurnContext) agent.AgentTurnDecision {
			return agent.AgentTurnDecision{Action: agent.TurnActionEnd}
		},
	})
	a.FollowUp("later")
	a.Subscribe(func(ev agent.AgentEvent) {
		if ev.Type == agent.EventMessageEnd && ev.Message.Role == "assistant" {
			_ = a.Steer("steer-now")
		}
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	peek := a.PeekQueuedMessages()
	if len(peek) != 1 || peek[0].Content != "steer-now" {
		t.Fatalf("expected steering queued ahead of followUp after end, got %+v", peek)
	}
	a.ClearSteeringQueue()
	peek = a.PeekQueuedMessages()
	if len(peek) != 1 || peek[0].Content != "later" {
		t.Fatalf("expected followUp still queued, got %+v", peek)
	}
	a.ClearAllQueues()

	// Error response with finishTurn continue must still keep queues.
	errSfn := streamFromBuilder(func(es *ai.AssistantEventStream) {
		final := assistantDoneBlockMessage([]ai.ContentBlock{}, ai.StopAborted)
		final.ErrorMessage = "aborted"
		es.Push(ai.StreamEvent{Type: ai.EventError, Reason: ai.StopAborted, Error: &final})
	})
	b := agent.NewAgent(agent.AgentOptions{
		StreamFn: errSfn, Model: "m",
		FinishTurn: func(agent.AgentTurnContext) string { return "continue" },
	})
	b.FollowUp("follow-kept")
	b.Subscribe(func(ev agent.AgentEvent) {
		if ev.Type == agent.EventMessageEnd && ev.Message.Role == "assistant" {
			_ = b.Steer("steer-kept")
		}
	})
	if err := b.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if len(b.PeekQueuedMessages()) != 1 || b.PeekQueuedMessages()[0].Content != "steer-kept" {
		t.Fatalf("queues should be kept on aborted response: %+v", b.PeekQueuedMessages())
	}
	b.ClearSteeringQueue()
	if len(b.PeekQueuedMessages()) != 1 || b.PeekQueuedMessages()[0].Content != "follow-kept" {
		t.Fatalf("expected followUp kept after clearing steering: %+v", b.PeekQueuedMessages())
	}
	if b.State().ErrorMessage != "aborted" {
		t.Fatalf("expected aborted errorMessage, got %q", b.State().ErrorMessage)
	}
}

func TestUsageAggregationOnAssistantAndTools(t *testing.T) {
	u := ai.Usage{Input: 11, Output: 7}
	tool := agent.Tool{
		Schema: ai.Schema{Name: "u"}, Replay: agent.Safe,
		ExecuteRich: func(context.Context, string, string, ai.Emit) (agent.ToolResult, error) {
			return agent.ToolResult{Text: "ok", Usage: &u, Terminate: true}, nil
		},
	}
	sfn := streamFromBuilder(func(es *ai.AssistantEventStream) {
		tc := ai.NewToolCall("c1", "u", map[string]any{})
		final := assistantDoneBlockMessage([]ai.ContentBlock{tc}, ai.StopToolUse)
		final.Usage = u
		es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: ai.StopToolUse, Message: &final})
	})
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: []agent.Tool{tool}})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	st := a.State()
	var asstUsage, toolUsage *ai.Usage
	for _, m := range st.Messages {
		if m.Role == "assistant" {
			asstUsage = m.Usage
		}
		if m.Role == "toolResult" {
			toolUsage = m.Usage
		}
	}
	if asstUsage == nil || asstUsage.Input != 11 || toolUsage == nil || toolUsage.Input != 11 {
		t.Fatalf("usage not recorded on assistant/toolResult: asst=%v tool=%v", asstUsage, toolUsage)
	}
}
