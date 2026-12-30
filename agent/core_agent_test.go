package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

type recordedEvents struct {
	mu     sync.Mutex
	events []agent.AgentEvent
}

func (r *recordedEvents) add(ev agent.AgentEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
}

func (r *recordedEvents) list() []agent.AgentEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]agent.AgentEvent(nil), r.events...)
}

func (r *recordedEvents) types() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.events))
	for i, ev := range r.events {
		out[i] = ev.Type
	}
	return out
}

func streamFromBuilder(fn func(*ai.AssistantEventStream)) agent.StreamFn {
	return func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		es := ai.NewAssistantEventStream()
		fn(es)
		return es, nil
	}
}

func assistantDoneBlockMessage(blocks []ai.ContentBlock, stop ai.StopReason) ai.AssistantMessage {
	if stop == "" {
		stop = ai.StopStop
	}
	return ai.AssistantMessage{
		Role: "assistant", Content: blocks, API: ai.APIOpenAICompletions, Provider: "test", Model: "test-model",
		StopReason: stop, Timestamp: time.Now().UnixMilli(),
		Usage: ai.Usage{Input: 3, Output: 5},
	}
}

func pushTextResponse(es *ai.AssistantEventStream, text string) {
	base := assistantDoneBlockMessage([]ai.ContentBlock{}, ai.StopStop)
	es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &base})
	idx := 0
	es.Push(ai.StreamEvent{Type: ai.EventTextStart, ContentIndex: idx, Partial: &base})
	parts := []string{text}
	if len(text) > 2 {
		parts = []string{text[:2], text[2:]}
	}
	acc := ""
	for _, p := range parts {
		acc += p
		pm := base
		pm.Content = []ai.ContentBlock{ai.TextBlock(acc)}
		es.Push(ai.StreamEvent{Type: ai.EventTextDelta, ContentIndex: idx, Delta: p, Partial: &pm})
	}
	endPartial := base
	endPartial.Content = []ai.ContentBlock{ai.TextBlock(acc)}
	es.Push(ai.StreamEvent{Type: ai.EventTextEnd, ContentIndex: idx, Content: acc, Partial: &endPartial})
	final := assistantDoneBlockMessage([]ai.ContentBlock{ai.TextBlock(acc)}, ai.StopStop)
	es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: ai.StopStop, Message: &final})
}

func pushToolCallResponse(es *ai.AssistantEventStream, calls ...ai.ToolCall) {
	base := assistantDoneBlockMessage([]ai.ContentBlock{}, ai.StopToolUse)
	es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &base})
	blocks := make([]ai.ContentBlock, 0, len(calls))
	for i, tc := range calls {
		if tc.Arguments == nil {
			tc.Arguments = map[string]any{}
		}
		raw, _ := json.Marshal(tc.Arguments)
		blocks = append(blocks, tc)
		pm := base
		pm.Content = append([]ai.ContentBlock(nil), blocks...)
		es.Push(ai.StreamEvent{Type: ai.EventToolCallStart, ContentIndex: i, ToolCall: &tc, Partial: &pm})
		es.Push(ai.StreamEvent{Type: ai.EventToolCallDelta, ContentIndex: i, Delta: string(raw), ToolCall: &tc, Partial: &pm})
		es.Push(ai.StreamEvent{Type: ai.EventToolCallEnd, ContentIndex: i, ToolCall: &tc, Partial: &pm})
	}
	final := assistantDoneBlockMessage(blocks, ai.StopToolUse)
	es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: ai.StopToolUse, Message: &final})
}

func makeCall(id, name, rawArgs string) ai.Call {
	return ai.Call{ID: id, Type: "function", Function: ai.Function{Name: name, Arguments: rawArgs}}
}

func toolCallsFromMessage(m agent.AgentMessage) []string {
	out := make([]string, 0, len(m.Calls))
	for _, c := range m.Calls {
		out = append(out, c.ID)
	}
	return out
}

func TestAgentPromptLifecycleEventsAndState(t *testing.T) {
	var calls int
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		es := ai.NewAssistantEventStream()
		calls++
		if calls == 1 {
			base := assistantDoneBlockMessage([]ai.ContentBlock{}, ai.StopToolUse)
			es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &base})
			pmThink := base
			pmThink.Content = []ai.ContentBlock{ai.ThinkingContent{Thinking: "think"}}
			es.Push(ai.StreamEvent{Type: ai.EventThinkingStart, ContentIndex: 0, Partial: &pmThink})
			es.Push(ai.StreamEvent{Type: ai.EventThinkingDelta, ContentIndex: 0, Delta: "think", Partial: &pmThink})
			es.Push(ai.StreamEvent{Type: ai.EventThinkingEnd, ContentIndex: 0, Content: "think", Partial: &pmThink})
			tc := ai.NewToolCall("c1", "echo", map[string]any{"text": "hi"})
			blocks := []ai.ContentBlock{ai.ThinkingContent{Thinking: "think"}, tc}
			pmCall := base
			pmCall.Content = blocks
			es.Push(ai.StreamEvent{Type: ai.EventToolCallStart, ContentIndex: 1, ToolCall: &tc, Partial: &pmCall})
			es.Push(ai.StreamEvent{Type: ai.EventToolCallEnd, ContentIndex: 1, ToolCall: &tc, Partial: &pmCall})
			final := assistantDoneBlockMessage(blocks, ai.StopToolUse)
			es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: ai.StopToolUse, Message: &final})
		} else {
			pushTextResponse(es, "done")
		}
		return es
	}

	tools := []agent.Tool{{
		Schema: ai.Schema{Name: "echo", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []any{"text"},
		}},
		Replay: agent.Safe,
		ExecuteRich: func(_ context.Context, _ string, raw string, _ ai.Emit) (agent.ToolResult, error) {
			return agent.ToolResult{
				Text: "echo:" + raw, Details: map[string]any{"kind": "rich"},
				Usage: &ai.Usage{Input: 1, Output: 2},
			}, nil
		},
	}}

	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Model: "test-model", SystemPrompt: "be helpful", Tools: tools,
	})
	rec := &recordedEvents{}
	order2 := make([]string, 0)
	var mu sync.Mutex
	var seenIsStreamingAtEnd bool
	a.Subscribe(func(ev agent.AgentEvent) {
		rec.add(ev)
		_ = a.State()
		_ = a.IsStreaming()
	})
	a.Subscribe(func(ev agent.AgentEvent) {
		mu.Lock()
		order2 = append(order2, ev.Type)
		mu.Unlock()
		if ev.Type == agent.EventAgentEnd {
			seenIsStreamingAtEnd = a.State().IsStreaming
		}
	})

	if err := a.Prompt("hello"); err != nil {
		t.Fatal(err)
	}
	events := rec.list()
	if events[0].Type != agent.EventAgentStart || events[1].Type != agent.EventTurnStart {
		t.Fatalf("bad prefix events: %+v", typesOf(events[:2]))
	}
	var msgUpdateTypes []string
	toolResultEnds := 0
	lastEvent := events[len(events)-1]
	if lastEvent.Type != agent.EventAgentEnd {
		t.Fatalf("last event = %s", lastEvent.Type)
	}
	for _, ev := range events {
		if ev.Type == agent.EventMessageUpdate {
			msgUpdateTypes = append(msgUpdateTypes, ev.AssistantMessageEvent.Type)
		}
		if ev.Type == agent.EventMessageEnd && ev.Message.Role == "toolResult" {
			toolResultEnds++
		}
	}
	wantUpdates := []string{"thinking_start", "thinking_delta", "thinking_end", "toolcall_start", "toolcall_end"}
	if !reflect.DeepEqual(msgUpdateTypes[:5], wantUpdates) {
		t.Fatalf("unexpected message_update subevents: %v", msgUpdateTypes)
	}
	if toolResultEnds != 1 {
		t.Fatalf("expected 1 toolResult message_end, got %d", toolResultEnds)
	}
	if !seenIsStreamingAtEnd {
		t.Fatal("expected IsStreaming true inside agent_end listener")
	}
	mu.Lock()
	if !reflect.DeepEqual(order2, rec.types()) {
		t.Fatal("subscriber 2 saw different event order than subscriber 1")
	}
	mu.Unlock()

	st := a.State()
	if st.IsStreaming || st.StreamingMessage != nil || len(st.PendingToolCalls) != 0 || st.ErrorMessage != "" {
		t.Fatalf("unexpected final state: %+v", st)
	}
	if st.SystemPrompt != "be helpful" {
		t.Fatalf("system prompt = %q", st.SystemPrompt)
	}
	roles := make([]string, 0, len(st.Messages))
	for _, m := range st.Messages {
		roles = append(roles, m.Role)
	}
	if !reflect.DeepEqual(roles, []string{"system", "user", "assistant", "toolResult", "assistant"}) {
		t.Fatalf("unexpected transcript roles: %v", roles)
	}
	asst := st.Messages[2]
	if asst.Reasoning != "think" || len(asst.Calls) != 1 || asst.Calls[0].Function.Name != "echo" || asst.StopReason != string(ai.StopToolUse) {
		t.Fatalf("assistant message not reconstructed: %+v", asst)
	}
	tr := st.Messages[3]
	if tr.IsError || tr.CallID != "c1" || tr.ToolName != "echo" || !strings.Contains(tr.Content, "hi") {
		t.Fatalf("tool result message wrong: %+v", tr)
	}
	if tr.Usage == nil || tr.Details == nil || asst.Usage == nil {
		t.Fatalf("expected usage/details preserved: tr=%+v asst=%+v", tr, asst)
	}
	if len(lastEvent.Messages) != 4 {
		t.Fatalf("agent_end new messages = %d, want 4", len(lastEvent.Messages))
	}
	if a.WaitForIdle() != nil {
		t.Fatal("WaitForIdle after completion failed")
	}
	if a.Signal() != nil {
		t.Fatal("Signal should be nil when idle")
	}
}

func typesOf(evs []agent.AgentEvent) []string {
	out := make([]string, len(evs))
	for i, ev := range evs {
		out[i] = ev.Type
	}
	return out
}

type fakeProvider struct {
	mu    sync.Mutex
	calls int
	fn    func(n int, ctx context.Context, req ai.Request, emit ai.Emit) (ai.Result, error)
}

func (p *fakeProvider) Stream(ctx context.Context, req ai.Request, emit ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	p.calls++
	n := p.calls
	p.mu.Unlock()
	return p.fn(n, ctx, req, emit)
}

func TestAgentLegacyProviderAdapterAndOptions(t *testing.T) {
	p := &fakeProvider{fn: func(n int, _ context.Context, req ai.Request, emit ai.Emit) (ai.Result, error) {
		if len(req.Tools) != 1 || req.Tools[0].Function.Name != "noop" {
			return ai.Result{}, errors.New("expected tool declaration in request")
		}
		emit("hel")
		emit("lo")
		return ai.Result{
			Message: ai.Message{Role: "assistant", Content: "hello"},
			Stop:    "stop", Usage: ai.Usage{Input: 10, Output: 2},
		}, nil
	}}
	tools := []agent.Tool{{Schema: ai.Schema{Name: "noop"}, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) { return "ok", nil }}}
	a := agent.NewAgent(agent.AgentOptions{
		Provider: p, Model: "m1", Tools: tools, ThinkingLevel: "medium",
	})
	rec := &recordedEvents{}
	a.Subscribe(func(ev agent.AgentEvent) { rec.add(ev) })
	if err := a.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	var updates []string
	for _, ev := range rec.list() {
		if ev.Type == agent.EventMessageUpdate {
			updates = append(updates, ev.AssistantMessageEvent.Type)
		}
	}
	if !reflect.DeepEqual(updates, []string{"text_start", "text_delta", "text_delta", "text_end"}) {
		t.Fatalf("legacy provider updates = %v", updates)
	}
	st := a.State()
	last := st.Messages[len(st.Messages)-1]
	if last.Content != "hello" || last.Usage == nil || last.Usage.Input != 10 || last.ThinkingLevel != "medium" {
		t.Fatalf("legacy final message wrong: %+v", last)
	}
}

func TestAgentStreamFnOptionsResolution(t *testing.T) {
	var gotOpts ai.SimpleStreamOptions
	var gotModel ai.Model
	var gotTC ai.TranscriptContext
	sfn := func(ctx context.Context, m ai.Model, tc ai.TranscriptContext, opts ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		gotModel = m
		gotTC = tc
		gotOpts = opts
		es := ai.NewAssistantEventStream()
		pushTextResponse(es, "ok")
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn:      sfn,
		Model:         ai.Model{ID: "model-x", Provider: "prov-x", API: ai.APIAnthropicMessages},
		ThinkingLevel: "high", MaxRetryDelay: 3 * time.Second, SessionID: "sess-1",
		GetApiKey: func(provider string) string {
			if provider != "prov-x" {
				t.Errorf("getApiKey provider = %q", provider)
			}
			return "sk-dynamic"
		},
	})
	if err := a.Prompt("ping"); err != nil {
		t.Fatal(err)
	}
	if gotModel.ID != "model-x" || gotOpts.APIKey != "sk-dynamic" || gotOpts.Reasoning != ai.ThinkingHigh || gotOpts.MaxRetryDelay != 3*time.Second || gotOpts.SessionID != "sess-1" {
		t.Fatalf("stream options not forwarded: model=%+v opts=%+v", gotModel, gotOpts)
	}
	if len(gotTC.Messages) < 1 || gotTC.Messages[len(gotTC.Messages)-1].GetRole() != "user" {
		t.Fatalf("expected transcript with user message, got %d", len(gotTC.Messages))
	}
}

func TestAgentDefaultStreamFnFallback(t *testing.T) {
	agent.SetDefaultStreamFn(agent.StreamFn(func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		es := ai.NewAssistantEventStream()
		pushTextResponse(es, "from-default")
		return es, nil
	}))
	defer agent.SetDefaultStreamFn(nil)
	a := agent.NewAgent(agent.AgentOptions{Model: "m"})
	if err := a.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	msgs := a.State().Messages
	if msgs[len(msgs)-1].Content != "from-default" {
		t.Fatalf("default stream fn not used: %+v", msgs[len(msgs)-1])
	}
}

func TestAgentContinueRules(t *testing.T) {
	var userPrompts []string
	sfn := func(_ ai.Model, tc ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		var lastUser string
		for _, m := range tc.Messages {
			if u, ok := ai.AsUser(m); ok {
				lastUser = ai.ContentText(u.Content)
			}
		}
		userPrompts = append(userPrompts, lastUser)
		es := ai.NewAssistantEventStream()
		pushTextResponse(es, "reply")
		return es
	}

	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, SystemPrompt: "sys"})
	if err := a.Continue(); !errors.Is(err, agent.ErrNoMessages) {
		t.Fatalf("expected ErrNoMessages on system-only transcript, got %v", err)
	}
	a.SetMessages([]agent.AgentMessage{{Role: "assistant", Content: "prior"}})
	if err := a.Continue(); !errors.Is(err, agent.ErrContinueAssistant) {
		t.Fatalf("expected ErrContinueAssistant, got %v", err)
	}
	if err := a.Steer("steer-after-assistant"); err != nil {
		t.Fatal(err)
	}
	if err := a.Continue(); err != nil {
		t.Fatal(err)
	}
	if userPrompts[len(userPrompts)-1] != "steer-after-assistant" {
		t.Fatalf("steering not used on Continue from assistant: %v", userPrompts)
	}
	// Last message is now assistant; followUp fallback also works.
	if err := a.FollowUp("follow-after-assistant"); err != nil {
		t.Fatal(err)
	}
	if err := a.Continue(); err != nil {
		t.Fatal(err)
	}
	if userPrompts[len(userPrompts)-1] != "follow-after-assistant" {
		t.Fatalf("followUp not used on Continue from assistant: %v", userPrompts)
	}
	// Continuation from user message adds no new user prompt message.
	if err := a.SetMessages([]agent.AgentMessage{{Role: "user", Content: "existing"}}); err != nil {
		t.Fatal(err)
	}
	before := len(a.State().Messages)
	if err := a.Continue(); err != nil {
		t.Fatal(err)
	}
	after := a.State().Messages
	if len(after) != before+1 || after[len(after)-1].Role != "assistant" {
		t.Fatalf("continuation added wrong messages: before=%d after=%d", before, len(after))
	}
}

func TestSteeringQueueModes(t *testing.T) {
	for _, mode := range []agent.QueueMode{agent.QueueOneAtATime, agent.QueueAll} {
		t.Run(string(mode), func(t *testing.T) {
			var turns []map[string]int
			providerCalls := 0
			var a *agent.Agent
			sfn := func(_ ai.Model, tc ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
				providerCalls++
				counts := map[string]int{}
				for _, m := range tc.Messages {
					if u, ok := ai.AsUser(m); ok {
						s := ai.ContentText(u.Content)
						if strings.HasPrefix(s, "steer-") {
							counts[s]++
						}
					}
				}
				turns = append(turns, counts)
				es := ai.NewAssistantEventStream()
				if providerCalls == 1 {
					// Queue two steering messages during the first model turn.
					if err := a.Steer("steer-1"); err != nil {
						t.Error(err)
					}
					if err := a.Steer("steer-2"); err != nil {
						t.Error(err)
					}
					if err := a.Steer("steer-3"); err != nil {
						t.Error(err)
					}
				}
				pushTextResponse(es, fmt.Sprintf("answer-%d", providerCalls))
				return es
			}
			a = agent.NewAgent(agent.AgentOptions{
				StreamFn: sfn, Model: "m", SteeringMode: mode,
			})
			if err := a.Prompt("go"); err != nil {
				t.Fatal(err)
			}
			if mode == agent.QueueOneAtATime {
				// Turn 1: initial prompt (steering drained after turn 1). Turn 2: steer-1. Turn 3: steer-2. Turn 4: steer-3.
				if providerCalls != 4 {
					t.Fatalf("one-at-a-time provider calls = %d, want 4", providerCalls)
				}
				if turns[1]["steer-1"] != 1 || turns[1]["steer-2"] != 0 || turns[1]["steer-3"] != 0 {
					t.Fatalf("unexpected turn 2 steering: %v", turns[1])
				}
				if turns[2]["steer-2"] != 1 || turns[2]["steer-3"] != 0 {
					t.Fatalf("unexpected turn 3 steering: %v", turns[2])
				}
				if turns[3]["steer-3"] != 1 {
					t.Fatalf("unexpected turn 4 steering: %v", turns[3])
				}
			} else {
				// QueueAll: all 3 drained together after turn 1 -> 2 provider turns total.
				if providerCalls != 2 {
					t.Fatalf("all-mode provider calls = %d, want 2", providerCalls)
				}
				if turns[1]["steer-1"] != 1 || turns[1]["steer-2"] != 1 || turns[1]["steer-3"] != 1 {
					t.Fatalf("expected all steering messages in turn 2: %v", turns[1])
				}
			}
			if a.HasQueuedMessages() {
				t.Fatal("queues should be empty at end")
			}
		})
	}
}

func TestFollowUpQueueModesAndPeekClear(t *testing.T) {
	for _, mode := range []agent.QueueMode{agent.QueueOneAtATime, agent.QueueAll} {
		t.Run(string(mode), func(t *testing.T) {
			calls := 0
			followUpsSentInTurn := make([]int, 0)
			var a *agent.Agent
			sfn := func(_ ai.Model, tc ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
				calls++
				fuCount := 0
				for _, m := range tc.Messages {
					if u, ok := ai.AsUser(m); ok {
						if strings.HasPrefix(ai.ContentText(u.Content), "fu-") {
							fuCount++
						}
					}
				}
				followUpsSentInTurn = append(followUpsSentInTurn, fuCount)
				es := ai.NewAssistantEventStream()
				if calls == 1 {
					a.FollowUp("fu-1")
					a.FollowUp("fu-2")
					if !a.HasQueuedMessages() {
						t.Error("HasQueuedMessages should be true")
					}
					peek := a.PeekQueuedMessages()
					wantLen := 1
					if mode == agent.QueueAll {
						wantLen = 2
					}
					if len(peek) != wantLen || peek[0].Content != "fu-1" {
						t.Errorf("unexpected peek: %+v", peek)
					}
				}
				pushTextResponse(es, fmt.Sprintf("r%d", calls))
				return es
			}
			a = agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Model: "m", FollowUpMode: mode})
			if err := a.Prompt("go"); err != nil {
				t.Fatal(err)
			}
			if mode == agent.QueueOneAtATime {
				if calls != 3 || !reflect.DeepEqual(followUpsSentInTurn, []int{0, 1, 2}) {
					t.Fatalf("one-at-a-time followUp: calls=%d seen=%v", calls, followUpsSentInTurn)
				}
			} else if calls != 2 || !reflect.DeepEqual(followUpsSentInTurn, []int{0, 2}) {
				t.Fatalf("all followUp: calls=%d seen=%v", calls, followUpsSentInTurn)
			}
			a.FollowUp("leftover")
			a.Steer("leftover")
			a.ClearAllQueues()
			if a.HasQueuedMessages() {
				t.Fatal("ClearAllQueues failed")
			}
		})
	}
}
