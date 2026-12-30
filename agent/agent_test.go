package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

var (
	_ func(*agent.Agent, context.Context, string, ...ai.ImageContent) error = (*agent.Agent).Prompt
	_ func(*agent.Agent, context.Context) error                             = (*agent.Agent).Continue
	_ func(*agent.Agent)                                                    = (*agent.Agent).Abort
	_ func(*agent.Agent, context.Context) error                             = (*agent.Agent).Wait
	_ func(*agent.Agent) agent.AgentState                                   = (*agent.Agent).State
	_ func(*agent.Agent) []agent.AgentMessage                               = (*agent.Agent).Messages
	_ func(*agent.Agent) []ai.ChatMessage                                   = (*agent.Agent).AIMessages
	_ func(*agent.Agent) bool                                               = (*agent.Agent).IsStreaming
	_ func(*agent.Agent) []agent.Tool                                       = (*agent.Agent).Tools
	_ func(*agent.Agent, []agent.Tool)                                      = (*agent.Agent).SetTools
	_ func(*agent.Agent, []agent.AgentMessage)                              = (*agent.Agent).SetMessages
	_ func(*agent.Agent, ai.Model)                                          = (*agent.Agent).SetModel
	_ func(*agent.Agent) ai.Model                                           = (*agent.Agent).Model
	_ func(*agent.Agent, ai.ThinkingLevel)                                  = (*agent.Agent).SetThinkingLevel
	_ func(*agent.Agent, string) error                                      = (*agent.Agent).SetSystemPrompt
	_ func(*agent.Agent, agent.QueueMode)                                   = (*agent.Agent).SetSteeringMode
	_ func(*agent.Agent) agent.QueueMode                                    = (*agent.Agent).SteeringMode
	_ func(*agent.Agent, agent.QueueMode)                                   = (*agent.Agent).SetFollowUpMode
	_ func(*agent.Agent) agent.QueueMode                                    = (*agent.Agent).FollowUpMode
	_ func(*agent.Agent, agent.AgentMessage) error                          = (*agent.Agent).Steer
	_ func(*agent.Agent, agent.AgentMessage) error                          = (*agent.Agent).FollowUp
	_ func(*agent.Agent)                                                    = (*agent.Agent).ClearSteeringQueue
	_ func(*agent.Agent)                                                    = (*agent.Agent).ClearFollowUpQueue
	_ func(*agent.Agent)                                                    = (*agent.Agent).ClearAllQueues
	_ func(*agent.Agent) bool                                               = (*agent.Agent).HasQueuedMessages
	_ func(*agent.Agent) []agent.AgentMessage                               = (*agent.Agent).PeekQueuedMessages
	_ func(*agent.Agent, func(agent.AgentEvent)) func()                     = (*agent.Agent).Subscribe
	_ func(*agent.Agent) context.Context                                    = (*agent.Agent).Signal
	_ agent.StreamFunc                                                      = func(ctx context.Context, m ai.Model, tc ai.TranscriptContext, o ai.StreamOptions) *ai.AssistantEventStream {
		return ai.Stream(m, tc, o)
	}
)

type eventRecorder struct {
	mu     sync.Mutex
	events []agent.AgentEvent
}

func (r *eventRecorder) add(ev agent.AgentEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
}

func (r *eventRecorder) list() []agent.AgentEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]agent.AgentEvent(nil), r.events...)
}

func (r *eventRecorder) types() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.events))
	for i, ev := range r.events {
		out[i] = ev.Type
	}
	return out
}

func immediateText(text string, stop ai.StopReason) *ai.AssistantEventStream {
	if stop == "" {
		stop = ai.StopStop
	}
	msg := ai.AssistantMessage{
		Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock(text)}, StopReason: stop,
		Usage: ai.Usage{Input: 3, Output: 5}, Timestamp: time.Now().UnixMilli(),
	}
	return ai.NewImmediateAssistantStream(msg, nil)
}

func immediateCalls(calls ...ai.ToolCall) *ai.AssistantEventStream {
	blocks := make([]ai.ContentBlock, 0, len(calls))
	for _, call := range calls {
		blocks = append(blocks, call)
	}
	msg := ai.AssistantMessage{
		Role: "assistant", Content: blocks, StopReason: ai.StopToolUse, Timestamp: time.Now().UnixMilli(),
	}
	return ai.NewImmediateAssistantStream(msg, nil)
}

func richTextStream(text string) *ai.AssistantEventStream {
	es := ai.NewAssistantEventStream()
	start := ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopPending, Timestamp: time.Now().UnixMilli()}
	es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &start})
	pm := start
	pm.Content = []ai.ContentBlock{ai.TextBlock(text[:2])}
	es.Push(ai.StreamEvent{Type: ai.EventTextStart, ContentIndex: 0, Partial: &pm})
	es.Push(ai.StreamEvent{Type: ai.EventTextDelta, ContentIndex: 0, Delta: text[:2], Partial: &pm})
	pm2 := start
	pm2.Content = []ai.ContentBlock{ai.TextBlock(text)}
	es.Push(ai.StreamEvent{Type: ai.EventTextDelta, ContentIndex: 0, Delta: text[2:], Partial: &pm2})
	es.Push(ai.StreamEvent{Type: ai.EventTextEnd, ContentIndex: 0, Content: text, Partial: &pm2})
	final := ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock(text)}, StopReason: ai.StopStop, Timestamp: time.Now().UnixMilli()}
	es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: ai.StopStop, Message: &final})
	return es
}

func assistantOf(t *testing.T, m agent.AgentMessage) ai.AssistantMessage {
	t.Helper()
	am, ok := ai.AsAssistant(m)
	if !ok || am == nil {
		t.Fatalf("expected assistant message, got %T", m)
	}
	return *am
}

func toolResultOf(t *testing.T, m agent.AgentMessage) ai.ToolResultMessage {
	t.Helper()
	tr, ok := ai.AsToolResult(m)
	if !ok || tr == nil {
		t.Fatalf("expected tool result message, got %T", m)
	}
	return *tr
}

func userTexts(tc ai.TranscriptContext) []string {
	var out []string
	for _, m := range tc.Messages {
		if u, ok := ai.AsUser(m); ok && u != nil {
			out = append(out, u.Text())
		}
	}
	return out
}

func rolesOf(messages []agent.AgentMessage) []string {
	out := make([]string, 0, len(messages))
	for _, m := range messages {
		out = append(out, m.GetRole())
	}
	return out
}

func waitForToolEnd(t *testing.T, rec *eventRecorder, id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, ev := range rec.list() {
			if ev.Type == agent.EventToolExecutionEnd && ev.ToolCallID == id {
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for tool_execution_end %s", id)
}

func TestExactContractShape(t *testing.T) {
	optsType := reflect.TypeOf(agent.AgentOptions{})
	for i := 0; i < optsType.NumField(); i++ {
		f := optsType.Field(i)
		if f.Type.Kind() == reflect.Interface {
			t.Errorf("AgentOptions.%s must not be an interface", f.Name)
		}
		switch f.Name {
		case "Engine", "Provider", "Providers", "StreamFunction", "Workspace", "Cwd", "ModelSpec", "ToolExecutionMode", "MaxRetryDelayMs":
			t.Errorf("legacy synonym field present: %s", f.Name)
		}
	}
	for _, forbidden := range []string{"ToolCallId", "Arguments", "Duration", "Delta"} {
		if _, ok := reflect.TypeOf(agent.AgentEvent{}).FieldByName(forbidden); ok {
			t.Errorf("AgentEvent has forbidden field %s", forbidden)
		}
	}
	if _, ok := reflect.TypeOf(agent.AfterToolCallResult{}).FieldByName("Text"); ok {
		t.Fatal("AfterToolCallResult must not have Text synonym")
	}
	state := agent.AgentState{StreamingMessage: ai.NewUserMessage("x"), Model: ai.Model{ID: "m"}, ThinkingLevel: ai.ThinkingHigh}
	if state.StreamingMessage.GetRole() != "user" || state.Model.ID != "m" || state.ThinkingLevel != ai.ThinkingHigh {
		t.Fatalf("AgentState field types wrong: %+v", state)
	}
	if agent.QueueAll != "all" || agent.QueueOneAtATime != "one-at-a-time" || agent.DefaultMaxTurns != 200 {
		t.Fatal("queue or turn constants wrong")
	}
}

func TestAgentPromptLifecycleEventsAndState(t *testing.T) {
	model := ai.Model{ID: "model-1", Provider: "prov", API: ai.APIOpenAICompletions, MaxTokens: 4096}
	calls := 0
	sfn := func(ctx context.Context, gotModel ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
		calls++
		if ctx != opts.Context || ctx.Err() != nil || gotModel.ID != "model-1" {
			t.Errorf("stream context/model wrong: ctxMatch=%v model=%+v", ctx == opts.Context, gotModel)
		}
		if calls == 1 {
			if ai.GetCurrentSystemPrompt(tc.Messages) != "be helpful" || len(ai.GetCurrentTools(tc.Messages)) != 1 {
				t.Errorf("initial transcript system/tools wrong: %+v", tc.Messages)
			}
			es := ai.NewAssistantEventStream()
			base := ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopPending, Timestamp: time.Now().UnixMilli()}
			es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &base})
			th := base
			th.Content = []ai.ContentBlock{ai.ThinkingBlock("think")}
			es.Push(ai.StreamEvent{Type: ai.EventThinkingStart, ContentIndex: 0, Partial: &base})
			es.Push(ai.StreamEvent{Type: ai.EventThinkingDelta, ContentIndex: 0, Delta: "think", Partial: &th})
			es.Push(ai.StreamEvent{Type: ai.EventThinkingEnd, ContentIndex: 0, Content: "think", Partial: &th})
			tcBlock := ai.NewToolCall("c1", "echo", map[string]any{"text": "hi"})
			withCall := th
			withCall.Content = append(withCall.Content, tcBlock)
			es.Push(ai.StreamEvent{Type: ai.EventToolCallStart, ContentIndex: 1, ToolCall: &tcBlock, Partial: &withCall})
			es.Push(ai.StreamEvent{Type: ai.EventToolCallEnd, ContentIndex: 1, ToolCall: &tcBlock, Partial: &withCall})
			final := ai.AssistantMessage{
				Role: "assistant", Content: []ai.ContentBlock{ai.ThinkingBlock("think"), tcBlock},
				StopReason: ai.StopToolUse, Usage: ai.Usage{Input: 4, Output: 8}, Timestamp: time.Now().UnixMilli(),
			}
			es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: ai.StopToolUse, Message: &final})
			return es
		}
		if len(tc.Messages) == 0 || tc.Messages[len(tc.Messages)-1].GetRole() != "toolResult" {
			t.Errorf("second turn missing toolResult: %+v", rolesOf(tc.Messages))
		}
		return richTextStream("done")
	}
	echo := agent.Tool{
		Name: "echo", Description: "Echo text",
		Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []any{"text"},
		},
		Replay: agent.Safe,
		Execute: func(ctx context.Context, root string, argsJSON string, emit func(string)) (agent.ToolResult, error) {
			if root != "/repo" {
				t.Errorf("tool root = %q", root)
			}
			emit("echoing")
			return agent.ToolResult{
				Content: "echo:hi", Images: []ai.ImageContent{{Data: "AAAA", MimeType: "image/png"}},
				Details: map[string]any{"kind": "echo"}, Usage: &ai.Usage{Input: 1, Output: 2},
			}, nil
		},
	}
	a := agent.NewAgent(agent.AgentOptions{
		Model: model, StreamFn: sfn, SystemPrompt: "be helpful", ThinkingLevel: ai.ThinkingHigh,
		Tools: []agent.Tool{echo}, Root: "/repo",
	})
	rec1, rec2 := &eventRecorder{}, &eventRecorder{}
	a.Subscribe(rec1.add)
	unsub := a.Subscribe(rec2.add)
	var sawStreamingAtEnd bool
	a.Subscribe(func(ev agent.AgentEvent) {
		if ev.Type == agent.EventAgentEnd && a.State().IsStreaming {
			sawStreamingAtEnd = true
		}
	})
	img := ai.NewImageContent("BBBB", "image/png")
	if err := a.Prompt(context.Background(), "hello", img); err != nil {
		t.Fatal(err)
	}
	unsub()
	if !sawStreamingAtEnd || a.IsStreaming() || a.Signal() != nil {
		t.Fatalf("streaming flags wrong: sawAtEnd=%v state=%v", sawStreamingAtEnd, a.IsStreaming())
	}
	if !reflect.DeepEqual(rec1.types(), rec2.types()) {
		t.Fatal("subscribers observed different event sequences")
	}
	events := rec1.list()
	if events[0].Type != agent.EventAgentStart || events[1].Type != agent.EventTurnStart || events[len(events)-1].Type != agent.EventAgentEnd {
		t.Fatalf("lifecycle endpoints wrong: %v", rec1.types())
	}
	var lastStart, firstEnd = -1, len(events)
	var updates []string
	var partialText string
	for i, ev := range events {
		if ev.Type == agent.EventToolExecutionStart {
			lastStart = i
		}
		if ev.Type == agent.EventToolExecutionEnd && i < firstEnd {
			firstEnd = i
		}
		if ev.Type == agent.EventMessageUpdate {
			updates = append(updates, ev.AssistantMessageEvent.Type)
			if p, ok := ai.AsAssistant(ev.Message); ok && p != nil {
				partialText = p.Text()
			}
		}
	}
	if !reflect.DeepEqual(updates[:3], []string{ai.EventThinkingStart, ai.EventThinkingDelta, ai.EventThinkingEnd}) || partialText != "done" {
		t.Fatalf("message update payloads wrong: %v partial=%q", updates, partialText)
	}
	if lastStart < 0 || lastStart > firstEnd {
		t.Fatalf("tool start must precede tool end")
	}
	st := a.State()
	if !reflect.DeepEqual(rolesOf(st.Messages), []string{"user", "assistant", "toolResult", "assistant"}) {
		t.Fatalf("transcript roles = %v", rolesOf(st.Messages))
	}
	u0 := st.Messages[0]
	if ai.MessageText(u0) != "hello" {
		t.Fatalf("user text = %q", ai.MessageText(u0))
	}
	uMsg, _ := ai.AsUser(u0)
	if uMsg == nil || len(uMsg.Content) != 2 {
		t.Fatalf("user image block missing: %+v", uMsg)
	}
	am1 := assistantOf(t, st.Messages[1])
	if len(am1.ToolCalls()) != 1 || am1.ToolCalls()[0].Name != "echo" || am1.Usage.Output != 8 {
		t.Fatalf("assistant tool call not preserved: %+v", am1)
	}
	tr := toolResultOf(t, st.Messages[2])
	if tr.ToolCallID != "c1" || tr.ToolName != "echo" || tr.IsError || tr.Details == nil || tr.Usage == nil || len(tr.Content) != 2 {
		t.Fatalf("toolResult message fields wrong: %+v", tr)
	}
	aiSlice := a.AIMessages()
	var llmSlice []ai.ChatMessage = a.Messages()
	if len(aiSlice) != 4 || len(llmSlice) != 4 {
		t.Fatal("AgentMessage alias slices mismatch")
	}
	agentEnd := events[len(events)-1]
	if len(agentEnd.Messages) != 4 {
		t.Fatalf("agent_end new messages = %d, want 4", len(agentEnd.Messages))
	}
}

func TestDefaultConvertToLLMAndCustomConversion(t *testing.T) {
	messages := []agent.AgentMessage{
		ai.SystemMessage{Role: "system", Content: "sys"},
		ai.NewUserMessage("user"),
		ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("asst")}},
		ai.ToolResultMessage{Role: "toolResult", ToolCallID: "t", Content: []ai.ContentBlock{ai.TextBlock("out")}},
		agent.NewCustomMessage("ui-banner", "banner"),
	}
	converted := agent.DefaultConvertToLLM(messages)
	if !reflect.DeepEqual(rolesOf(converted), []string{"system", "user", "assistant", "toolResult"}) {
		t.Fatalf("DefaultConvertToLLM roles = %v", rolesOf(converted))
	}

	var sawCustom bool
	var modelSawBanner bool
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: func(_ context.Context, _ ai.Model, tc ai.TranscriptContext, _ ai.StreamOptions) *ai.AssistantEventStream {
			for _, m := range tc.Messages {
				if m.GetRole() == "ui-banner" {
					t.Error("custom role leaked to model")
				}
				if ai.MessageText(m) == "banner" {
					modelSawBanner = true
				}
			}
			return immediateText("ok", ai.StopStop)
		},
		Messages: messages,
		TransformContext: func(_ context.Context, msgs []agent.AgentMessage) ([]agent.AgentMessage, error) {
			for _, m := range msgs {
				if m.GetRole() == "ui-banner" {
					sawCustom = true
				}
			}
			return msgs, nil
		},
		ConvertToLLM: func(msgs []agent.AgentMessage) []ai.ChatMessage {
			out := make([]ai.ChatMessage, 0, len(msgs))
			for _, m := range msgs {
				if cm, ok := m.(agent.CustomMessage); ok {
					out = append(out, ai.NewUserMessage(ai.MessageText(ai.UserMessage{Content: cm.Content})))
					continue
				}
				if _, ok := m.(ai.SystemMessage); ok {
					continue
				}
				out = append(out, m)
			}
			return out
		},
	})
	if err := a.Prompt(context.Background(), "next"); err != nil {
		t.Fatal(err)
	}
	if !sawCustom || !modelSawBanner {
		t.Fatalf("custom conversion hooks not applied: sawCustom=%v modelSawBanner=%v", sawCustom, modelSawBanner)
	}
}

func TestAgentStreamOptionsAndSetters(t *testing.T) {
	temp := 0.2
	var seenModel ai.Model
	var seenOpts ai.StreamOptions
	var seenTC ai.TranscriptContext
	sfn := func(_ context.Context, m ai.Model, tc ai.TranscriptContext, o ai.StreamOptions) *ai.AssistantEventStream {
		seenModel, seenOpts, seenTC = m, o, tc
		return immediateText("ok", ai.StopStop)
	}
	initial := ai.Model{ID: "m1", Provider: "p1", API: ai.APIOpenAICompletions, MaxTokens: 1000}
	a := agent.NewAgent(agent.AgentOptions{
		Model: initial, StreamFn: sfn, ThinkingLevel: ai.ThinkingLow, SystemPrompt: "one",
		MaxOutputTokens: 77, MaxRetryDelay: 4 * time.Second, SessionID: "s1",
		StreamOptions: ai.StreamOptions{ToolChoice: ai.ToolChoiceAuto, Temperature: &temp, MaxTokens: 99},
		GetAPIKey: func(ctx context.Context, provider string) (string, error) {
			if ctx == nil || provider != "p2" {
				return "", fmt.Errorf("unexpected provider %q", provider)
			}
			return "secret-key", nil
		},
	})
	if a.Model().ID != "m1" {
		t.Fatal("Model getter mismatch")
	}
	a.SetModel(ai.Model{ID: "m2", Provider: "p2", API: ai.APIAnthropicMessages, MaxTokens: 2000})
	a.SetThinkingLevel(ai.ThinkingMedium)
	if err := a.SetSystemPrompt("two"); err != nil {
		t.Fatal(err)
	}
	if err := a.Prompt(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if seenModel.ID != "m2" || seenOpts.APIKey != "secret-key" || seenOpts.MaxTokens != 77 ||
		seenOpts.ThinkingLevel != ai.ThinkingMedium || seenOpts.MaxRetryDelay != 4*time.Second ||
		seenOpts.SessionID != "s1" || seenOpts.ToolChoice != ai.ToolChoiceAuto || seenOpts.Temperature == nil || *seenOpts.Temperature != temp {
		t.Fatalf("merged stream options wrong: model=%+v opts=%+v", seenModel, seenOpts)
	}
	if ai.GetCurrentSystemPrompt(seenTC.Messages) != "two" || a.State().SystemPrompt != "two" {
		t.Fatalf("system prompt not updated: %q", ai.GetCurrentSystemPrompt(seenTC.Messages))
	}
	if err := a.SetSystemPrompt("three"); err != nil {
		t.Fatal(err)
	}
	a.SetTools([]agent.Tool{{Name: "t2"}})
	a.SetMessages([]agent.AgentMessage{ai.NewUserMessage("manual")})
	if len(a.Tools()) != 1 || a.Tools()[0].Name != "t2" || rolesOf(a.Messages())[0] != "user" {
		t.Fatal("SetTools/SetMessages failed")
	}
}

func TestSteeringAndFollowUpModes(t *testing.T) {
	for _, mode := range []agent.QueueMode{agent.QueueOneAtATime, agent.QueueAll} {
		t.Run("steer-"+string(mode), func(t *testing.T) {
			calls := 0
			seen := make([][]string, 0)
			var a *agent.Agent
			sfn := func(_ context.Context, _ ai.Model, tc ai.TranscriptContext, _ ai.StreamOptions) *ai.AssistantEventStream {
				calls++
				texts := userTexts(tc)
				var steers []string
				for _, s := range texts {
					if strings.HasPrefix(s, "s-") {
						steers = append(steers, s)
					}
				}
				seen = append(seen, steers)
				if calls == 1 {
					_ = a.Steer(ai.NewUserMessage("s-1"))
					_ = a.Steer(ai.NewUserMessage("s-2"))
					_ = a.Steer(ai.NewUserMessage("s-3"))
				}
				return immediateText(fmt.Sprintf("r%d", calls), ai.StopStop)
			}
			a = agent.NewAgent(agent.AgentOptions{StreamFn: sfn, SteeringMode: mode})
			if err := a.Prompt(context.Background(), "go"); err != nil {
				t.Fatal(err)
			}
			if mode == agent.QueueAll {
				if calls != 2 || !reflect.DeepEqual(seen[1], []string{"s-1", "s-2", "s-3"}) {
					t.Fatalf("QueueAll steering: calls=%d seen=%v", calls, seen)
				}
			} else if calls != 4 || !reflect.DeepEqual(seen[1], []string{"s-1"}) || !reflect.DeepEqual(seen[2], []string{"s-1", "s-2"}) || !reflect.DeepEqual(seen[3], []string{"s-1", "s-2", "s-3"}) {
				t.Fatalf("one-at-a-time steering: calls=%d seen=%v", calls, seen)
			}
			if a.HasQueuedMessages() {
				t.Fatal("steering queue should be drained")
			}
		})

		t.Run("follow-"+string(mode), func(t *testing.T) {
			calls := 0
			var a *agent.Agent
			sfn := func(_ context.Context, _ ai.Model, tc ai.TranscriptContext, _ ai.StreamOptions) *ai.AssistantEventStream {
				calls++
				if calls == 1 {
					_ = a.FollowUp(ai.NewUserMessage("f-1"))
					_ = a.FollowUp(ai.NewUserMessage("f-2"))
					_ = a.Steer(ai.NewUserMessage("peek-steer"))
				}
				if calls == 2 {
					// Follow-up waits until steering and current model turn settle; peek only checks queue state.
					a.ClearSteeringQueue()
				}
				countF := 0
				for _, s := range userTexts(tc) {
					if strings.HasPrefix(s, "f-") {
						countF++
					}
				}
				if mode == agent.QueueAll && calls == 2 && countF != 0 {
					t.Errorf("steering should run before follow-up, got countF=%d", countF)
				}
				return immediateText("ok", ai.StopStop)
			}
			a = agent.NewAgent(agent.AgentOptions{StreamFn: sfn, FollowUpMode: mode, SteeringMode: agent.QueueAll})
			if err := a.Prompt(context.Background(), "go"); err != nil {
				t.Fatal(err)
			}
			if mode == agent.QueueAll && calls != 3 {
				// Turn 1 -> steering turn 2 -> all follow-ups turn 3.
				t.Fatalf("expected steering turn plus follow-up turn, calls=%d", calls)
			}
			if mode == agent.QueueOneAtATime && calls != 4 {
				// Turn 1 -> steering turn 2 -> f1 turn 3 -> f2 turn 4.
				t.Fatalf("expected 4 turns, calls=%d", calls)
			}
			a.SetFollowUpMode(agent.QueueAll)
			a.SetSteeringMode(agent.QueueAll)
			_ = a.FollowUp(ai.NewUserMessage("left-f"))
			_ = a.Steer(ai.NewUserMessage("left-s"))
			if len(a.PeekQueuedMessages()) != 1 || ai.MessageText(a.PeekQueuedMessages()[0]) != "left-s" {
				t.Fatalf("expected steering to take peek priority: %+v", a.PeekQueuedMessages())
			}
			a.ClearSteeringQueue()
			if len(a.PeekQueuedMessages()) != 1 {
				t.Fatal("follow-up should become visible after steering clears")
			}
			a.ClearFollowUpQueue()
			if a.HasQueuedMessages() {
				t.Fatal("queues not empty")
			}
		})
	}
}

func TestContinueRules(t *testing.T) {
	var prompts []string
	sfn := func(_ context.Context, _ ai.Model, tc ai.TranscriptContext, _ ai.StreamOptions) *ai.AssistantEventStream {
		prompts = append(prompts, strings.Join(userTexts(tc), "|"))
		return immediateText("reply", ai.StopStop)
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, SystemPrompt: "sys"})
	ctx := context.Background()
	if err := a.Continue(ctx); !errors.Is(err, agent.ErrNoMessages) {
		t.Fatalf("expected ErrNoMessages, got %v", err)
	}
	a.SetMessages([]agent.AgentMessage{ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("prior")}}})
	if err := a.Continue(ctx); !errors.Is(err, agent.ErrContinueAssistant) {
		t.Fatalf("expected ErrContinueAssistant, got %v", err)
	}
	_ = a.Steer(ai.NewUserMessage("steer-after"))
	if err := a.Continue(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(prompts[len(prompts)-1], "steer-after") {
		t.Fatalf("Continue with steering did not deliver prompt: %v", prompts)
	}
	_ = a.FollowUp(ai.NewUserMessage("follow-after"))
	if err := a.Continue(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(prompts[len(prompts)-1], "follow-after") {
		t.Fatalf("Continue with follow-up did not deliver prompt: %v", prompts)
	}
	a.SetMessages([]agent.AgentMessage{ai.NewUserMessage("existing")})
	before := len(a.Messages())
	if err := a.Continue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(a.Messages()) != before+1 {
		t.Fatalf("Continue from user should append only assistant: before=%d after=%d", before, len(a.Messages()))
	}
}

func TestToolHooksOverrideBlockApproveAndAfterMerge(t *testing.T) {
	baseTool := func(exec func(string) agent.ToolResult) agent.Tool {
		return agent.Tool{
			Name: "edit",
			Parameters: map[string]any{
				"type": "object", "properties": map[string]any{"v": map[string]any{"type": "string"}}, "required": []any{"v"},
			},
			PrepareArguments: func(args map[string]any) map[string]any {
				if _, ok := args["v"]; !ok {
					args["v"] = args["raw"]
				}
				delete(args, "raw")
				return args
			},
			Execute: func(_ context.Context, _ string, argsJSON string, _ func(string)) (agent.ToolResult, error) {
				var m map[string]any
				_ = json.Unmarshal([]byte(argsJSON), &m)
				v, _ := m["v"].(string)
				return exec(v), nil
			},
		}
	}
	run := func(opts agent.AgentOptions, callArgs map[string]any) []ai.ToolResultMessage {
		calls := 0
		opts.StreamFn = func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
			calls++
			if calls == 1 {
				return immediateCalls(ai.NewToolCall("tc1", "edit", callArgs))
			}
			return immediateText("done", ai.StopStop)
		}
		a := agent.NewAgent(opts)
		if err := a.Prompt(context.Background(), "go"); err != nil {
			t.Fatal(err)
		}
		var out []ai.ToolResultMessage
		for _, m := range a.Messages() {
			if tr, ok := ai.AsToolResult(m); ok && tr != nil {
				out = append(out, *tr)
			}
		}
		return out
	}

	t.Run("override and after merge", func(t *testing.T) {
		var execArgs string
		var beforeRaw, afterRaw string
		var startArgs map[string]any
		tool := baseTool(func(v string) agent.ToolResult {
			execArgs = v
			return agent.ToolResult{Content: "raw-error", IsError: true, Terminate: true, Details: "old"}
		})
		opts := agent.AgentOptions{
			Tools: []agent.Tool{tool},
			BeforeToolCall: func(_ context.Context, in agent.BeforeToolCallContext) (agent.BeforeToolCallResult, error) {
				beforeRaw = in.ToolCall.RawArguments()
				if in.Args["v"] != "orig" {
					t.Errorf("Before Args not prepared/validated: %+v", in.Args)
				}
				return agent.BeforeToolCallResult{Args: map[string]any{"v": "over"}}, nil
			},
			AfterToolCall: func(_ context.Context, in agent.AfterToolCallContext) (agent.AfterToolCallResult, error) {
				afterRaw = in.ToolCall.RawArguments()
				if in.Args["v"] != "over" || !in.IsError {
					t.Errorf("After context wrong: %+v", in)
				}
				return agent.AfterToolCallResult{
					Content: agent.StringPtr("clean"), IsError: agent.BoolPtr(false), Terminate: agent.BoolPtr(false),
					Images: []ai.ImageContent{}, Details: "new", Usage: &ai.Usage{Input: 9},
				}, nil
			},
		}
		// Subscribe is wired by running an Agent directly for event inspection.
		calls := 0
		opts.StreamFn = func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
			calls++
			if calls == 1 {
				return immediateCalls(ai.NewToolCall("tc1", "edit", map[string]any{"raw": "orig"}))
			}
			return immediateText("done", ai.StopStop)
		}
		a := agent.NewAgent(opts)
		a.Subscribe(func(ev agent.AgentEvent) {
			if ev.Type == agent.EventToolExecutionStart {
				startArgs = ev.ToolCall.Arguments
			}
		})
		if err := a.Prompt(context.Background(), "go"); err != nil {
			t.Fatal(err)
		}
		if execArgs != "over" || beforeRaw != `{"raw":"orig"}` || afterRaw != `{"raw":"orig"}` || startArgs["raw"] != "orig" {
			t.Fatalf("original call mutated or override missed: exec=%q before=%q after=%q start=%v", execArgs, beforeRaw, afterRaw, startArgs)
		}
		tr := toolResultOf(t, a.Messages()[2])
		if tr.IsError || ai.MessageText(tr) != "clean" || tr.Details != "new" || tr.Usage == nil || tr.Usage.Input != 9 {
			t.Fatalf("AfterToolCall merge wrong: %+v text=%q", tr, ai.MessageText(tr))
		}
	})

	t.Run("invalid override blocks execution", func(t *testing.T) {
		ran := false
		tool := baseTool(func(string) agent.ToolResult { ran = true; return agent.ToolResult{Content: "ran"} })
		res := run(agent.AgentOptions{
			Tools: []agent.Tool{tool},
			BeforeToolCall: func(context.Context, agent.BeforeToolCallContext) (agent.BeforeToolCallResult, error) {
				return agent.BeforeToolCallResult{Args: map[string]any{}}, nil
			},
		}, map[string]any{"raw": "ok"})
		if ran || len(res) != 1 || !res[0].IsError || !strings.HasPrefix(ai.MessageText(res[0]), "error: ") {
			t.Fatalf("invalid override ran=%v results=%+v", ran, res)
		}
	})

	t.Run("block and approve", func(t *testing.T) {
		ran := 0
		tool := baseTool(func(string) agent.ToolResult { ran++; return agent.ToolResult{Content: "ran"} })
		res := run(agent.AgentOptions{
			Tools: []agent.Tool{tool},
			BeforeToolCall: func(context.Context, agent.BeforeToolCallContext) (agent.BeforeToolCallResult, error) {
				return agent.BeforeToolCallResult{Block: true, Reason: "policy", Terminate: true}, nil
			},
		}, map[string]any{"raw": "ok"})
		if ran != 0 || len(res) != 1 || !strings.Contains(ai.MessageText(res[0]), "policy") {
			t.Fatalf("blocked tool ran: ran=%d res=%+v", ran, res)
		}
		res = run(agent.AgentOptions{
			Tools:   []agent.Tool{tool},
			Approve: func(ai.ToolCall) bool { return false },
		}, map[string]any{"raw": "ok"})
		if ran != 0 || len(res) != 1 || !strings.Contains(ai.MessageText(res[0]), "permission denied") {
			t.Fatalf("denied tool ran: ran=%d res=%+v", ran, res)
		}
	})
}

func TestParallelToolOrderingAndLateUpdates(t *testing.T) {
	rec := &eventRecorder{}
	var barrierOnce sync.Once
	barrier := make(chan struct{})
	chB := make(chan struct{})
	chC := make(chan struct{})
	var started atomic.Int32
	mark := func() {
		if started.Add(1) == 3 {
			barrierOnce.Do(func() { close(barrier) })
		}
	}
	lateEmitCh := make(chan func(string), 1)
	tools := []agent.Tool{
		{Name: "a", Execute: func(_ context.Context, _ string, _ string, _ func(string)) (agent.ToolResult, error) {
			mark()
			<-barrier
			<-chC
			return agent.ToolResult{Content: "A"}, nil
		}},
		{Name: "b", Execute: func(_ context.Context, _ string, _ string, emit func(string)) (agent.ToolResult, error) {
			mark()
			<-barrier
			emit("working")
			lateEmitCh <- emit
			close(chB)
			return agent.ToolResult{Content: "B"}, nil
		}},
		{Name: "c", Execute: func(_ context.Context, _ string, _ string, _ func(string)) (agent.ToolResult, error) {
			mark()
			<-barrier
			<-chB
			close(chC)
			return agent.ToolResult{Content: "C"}, nil
		}},
	}
	calls := 0
	sfn := func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
		calls++
		if calls == 1 {
			return immediateCalls(ai.NewToolCall("1", "a", nil), ai.NewToolCall("2", "b", nil), ai.NewToolCall("3", "c", nil))
		}
		return immediateText("done", ai.StopStop)
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: tools, ToolExecution: agent.ToolExecutionParallel})
	a.Subscribe(rec.add)
	done := make(chan error, 1)
	go func() { done <- a.Prompt(context.Background(), "run") }()
	waitForToolEnd(t, rec, "1")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	lateEmit := <-lateEmitCh
	lateEmit("TOO-LATE")
	time.Sleep(5 * time.Millisecond)

	evs := rec.list()
	var endIDs, msgIDs []string
	lastStart, firstEnd, updates := -1, len(evs), 0
	for i, ev := range evs {
		switch ev.Type {
		case agent.EventToolExecutionStart:
			lastStart = i
		case agent.EventToolExecutionEnd:
			endIDs = append(endIDs, ev.ToolCallID)
			if i < firstEnd {
				firstEnd = i
			}
		case agent.EventToolExecutionUpdate:
			updates++
			if ev.PartialResult.Content != "working" {
				t.Errorf("unexpected partial: %+v", ev.PartialResult)
			}
		case agent.EventMessageEnd:
			if tr, ok := ai.AsToolResult(ev.Message); ok && tr != nil {
				msgIDs = append(msgIDs, tr.ToolCallID)
			}
		}
	}
	if !reflect.DeepEqual(msgIDs, []string{"1", "2", "3"}) {
		t.Fatalf("tool result messages must be source ordered: %v", msgIDs)
	}
	if len(endIDs) != 3 {
		t.Fatalf("expected 3 tool_execution_end events, got %v", endIDs)
	}
	seen := map[string]bool{}
	for _, id := range endIDs {
		seen[id] = true
	}
	if len(seen) != 3 || !seen["1"] || !seen["2"] || !seen["3"] {
		t.Fatalf("tool_execution_end ids = %v", endIDs)
	}
	if lastStart >= firstEnd || updates != 1 {
		t.Fatalf("starts/updates invariant failed: lastStart=%d firstEnd=%d updates=%d", lastStart, firstEnd, updates)
	}
	if len(a.State().PendingToolCalls) != 0 {
		t.Fatal("PendingToolCalls not cleared")
	}
}

func TestSequentialPerToolModeAndLengthTruncation(t *testing.T) {
	var mu sync.Mutex
	var active, maxActive, ran int
	tool := agent.Tool{
		Name: "t", ExecutionMode: agent.ToolExecutionSequential,
		Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
			mu.Lock()
			active++
			ran++
			if active > maxActive {
				maxActive = active
			}
			mu.Unlock()
			time.Sleep(10 * time.Millisecond)
			mu.Lock()
			active--
			mu.Unlock()
			return agent.ToolResult{Content: "ok"}, nil
		},
	}
	calls := 0
	sfn := func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
		calls++
		if calls == 1 {
			return immediateCalls(ai.NewToolCall("1", "t", nil), ai.NewToolCall("2", "t", nil))
		}
		return immediateText("done", ai.StopStop)
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: []agent.Tool{tool}})
	if err := a.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if ran != 2 || maxActive != 1 {
		t.Fatalf("per-tool sequential override failed: ran=%d maxActive=%d", ran, maxActive)
	}

	ran = 0
	tool.ExecutionMode = agent.ToolExecutionParallel
	calls = 0
	lengthSfn := func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
		calls++
		if calls == 1 {
			return ai.NewImmediateAssistantStream(ai.AssistantMessage{
				Role: "assistant", Content: []ai.ContentBlock{ai.NewToolCall("lt", "t", map[string]any{"x": 1})}, StopReason: ai.StopLength,
			}, nil)
		}
		return immediateText("recovered", ai.StopStop)
	}
	b := agent.NewAgent(agent.AgentOptions{StreamFn: lengthSfn, Tools: []agent.Tool{tool}})
	if err := b.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if ran != 0 || calls != 2 {
		t.Fatalf("length-truncated tool must not execute: ran=%d calls=%d", ran, calls)
	}
	tr := toolResultOf(t, b.Messages()[2])
	if !tr.IsError || ai.MessageText(tr) != agent.TruncatedToolContent("t") {
		t.Fatalf("truncated tool content mismatch: %+v text=%q", tr, ai.MessageText(tr))
	}
}

func TestMaxTurnsDisablesToolsOnFinalTurn(t *testing.T) {
	if agent.DefaultMaxTurns != 200 {
		t.Fatal("DefaultMaxTurns changed")
	}
	var toolCounts []int
	var choices []ai.ToolChoice
	calls := 0
	sfn := func(_ context.Context, _ ai.Model, tc ai.TranscriptContext, o ai.StreamOptions) *ai.AssistantEventStream {
		calls++
		toolCounts = append(toolCounts, len(ai.GetCurrentTools(tc.Messages)))
		choices = append(choices, o.ToolChoice)
		return immediateCalls(ai.NewToolCall(fmt.Sprintf("c%d", calls), "loop", nil))
	}
	ran := 0
	a := agent.NewAgent(agent.AgentOptions{
		MaxTurns: 3,
		Tools: []agent.Tool{{Name: "loop", Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
			ran++
			return agent.ToolResult{Content: "ok"}, nil
		}}},
		StreamFn: sfn,
	})
	if err := a.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if calls != 3 || !reflect.DeepEqual(toolCounts, []int{1, 1, 0}) || choices[2] != ai.ToolChoiceNone || ran != 2 {
		t.Fatalf("MaxTurns final-turn tool disabling wrong: calls=%d tools=%v choices=%v ran=%d", calls, toolCounts, choices, ran)
	}
}

func TestTerminateStopsFollowUpAndAfterClearsIt(t *testing.T) {
	calls := 0
	sfn := func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
		calls++
		if calls == 1 {
			return immediateCalls(ai.NewToolCall("t1", "stopper", nil))
		}
		return immediateText("should not reach here", ai.StopStop)
	}
	var a *agent.Agent
	tool := agent.Tool{Name: "stopper", Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
		_ = a.Steer(ai.NewUserMessage("queued steer"))
		return agent.ToolResult{Content: "stopping", Terminate: true}, nil
	}}
	a = agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: []agent.Tool{tool}})
	_ = a.FollowUp(ai.NewUserMessage("queued follow-up"))
	if err := a.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	peek := a.PeekQueuedMessages()
	if calls != 1 || len(peek) != 1 || ai.MessageText(peek[0]) != "queued steer" {
		t.Fatalf("Terminate should preserve steering queue: calls=%d peek=%+v", calls, peek)
	}
	a.ClearSteeringQueue()
	peek = a.PeekQueuedMessages()
	if len(peek) != 1 || ai.MessageText(peek[0]) != "queued follow-up" {
		t.Fatalf("Terminate should preserve follow-up queue: peek=%+v", peek)
	}

	calls = 0
	afterCalls := 0
	b := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Tools: []agent.Tool{tool},
		AfterToolCall: func(context.Context, agent.AfterToolCallContext) (agent.AfterToolCallResult, error) {
			afterCalls++
			return agent.AfterToolCallResult{Terminate: agent.BoolPtr(false)}, nil
		},
	})
	_ = b.FollowUp(ai.NewUserMessage("follow runs"))
	if err := b.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if calls != 3 || afterCalls != 1 {
		t.Fatalf("clearing Terminate should allow follow-up: calls=%d after=%d roles=%v", calls, afterCalls, rolesOf(b.Messages()))
	}
}

func TestPrepareHooksAndModelUpdates(t *testing.T) {
	nextModel := ai.Model{ID: "next", Provider: "p2", API: ai.APIAnthropicMessages, MaxTokens: 512}
	thirdModel := ai.Model{ID: "third", Provider: "p3", API: ai.APIOpenAIResponses, MaxTokens: 256}
	var models []string
	var levels []ai.ThinkingLevel
	calls := 0
	nextCalls, reqCalls := 0, 0
	sfn := func(_ context.Context, m ai.Model, _ ai.TranscriptContext, o ai.StreamOptions) *ai.AssistantEventStream {
		calls++
		models = append(models, m.ID)
		levels = append(levels, o.ThinkingLevel)
		if calls == 1 {
			return immediateCalls(ai.NewToolCall("t", "noop", nil))
		}
		return immediateText("done", ai.StopStop)
	}
	tool := agent.Tool{Name: "noop", Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
		return agent.ToolResult{Content: "ok"}, nil
	}}
	a := agent.NewAgent(agent.AgentOptions{
		Model: ai.Model{ID: "start", Provider: "p1"}, ThinkingLevel: ai.ThinkingLow, StreamFn: sfn, Tools: []agent.Tool{tool},
		PrepareNextTurn: func(_ context.Context, in agent.AgentTurnContext) (agent.AgentLoopTurnUpdate, error) {
			nextCalls++
			if in.Message.GetRole() != "assistant" || len(in.ToolResults) != 1 {
				t.Errorf("AgentTurnContext wrong: %+v", in)
			}
			return agent.AgentLoopTurnUpdate{Model: nextModel, ThinkingLevel: ai.ThinkingHigh}, nil
		},
		PrepareRequest: func(_ context.Context, in agent.PrepareRequestContext) (agent.AgentLoopTurnUpdate, error) {
			reqCalls++
			if reqCalls == 2 {
				return agent.AgentLoopTurnUpdate{Model: thirdModel}, nil
			}
			if in.Model.ID != "start" || in.ThinkingLevel != ai.ThinkingLow {
				t.Errorf("first PrepareRequest input wrong: %+v", in)
			}
			return agent.AgentLoopTurnUpdate{}, nil
		},
	})
	if err := a.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(models, []string{"start", "third"}) || levels[1] != ai.ThinkingHigh || nextCalls != 1 || reqCalls != 2 {
		t.Fatalf("hook model updates wrong: models=%v levels=%v next=%d req=%d", models, levels, nextCalls, reqCalls)
	}
	if a.Model().ID != "third" || a.State().ThinkingLevel != ai.ThinkingHigh {
		t.Fatalf("state model/thinking not updated: %+v", a.State())
	}
}

func TestAbortDuringStreamAndSequentialToolsAndPreAborted(t *testing.T) {
	t.Run("abort stream promptly", func(t *testing.T) {
		started := make(chan struct{})
		sfn := func(ctx context.Context, _ ai.Model, _ ai.TranscriptContext, o ai.StreamOptions) *ai.AssistantEventStream {
			es := ai.NewAssistantEventStream()
			pm := ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("partial-more")}, StopReason: ai.StopPending, Timestamp: time.Now().UnixMilli()}
			es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &pm})
			close(started)
			return es
		}
		a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Model: ai.Model{ID: "m"}})
		done := make(chan error, 1)
		go func() { done <- a.Prompt(context.Background(), "hi") }()
		<-started
		a.Abort()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Abort did not unblock stream promptly")
		}
		st := a.State()
		last := assistantOf(t, st.Messages[len(st.Messages)-1])
		if last.StopReason != ai.StopAborted || last.Text() != "partial-more" || st.ErrorMessage == "" || st.IsStreaming {
			t.Fatalf("aborted state wrong: %+v state=%+v", last, st)
		}
	})

	t.Run("abort sequential tools skips remaining", func(t *testing.T) {
		var mu sync.Mutex
		var executed []string
		var a *agent.Agent
		mk := func(name string) agent.Tool {
			return agent.Tool{Name: name, Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
				mu.Lock()
				executed = append(executed, name)
				mu.Unlock()
				if name == "one" {
					a.Abort()
				}
				return agent.ToolResult{Content: "partial"}, nil
			}}
		}
		a = agent.NewAgent(agent.AgentOptions{
			StreamFn: func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
				return immediateCalls(ai.NewToolCall("1", "one", nil), ai.NewToolCall("2", "two", nil), ai.NewToolCall("3", "three", nil))
			},
			Tools: []agent.Tool{mk("one"), mk("two"), mk("three")}, ToolExecution: agent.ToolExecutionSequential,
		})
		if err := a.Prompt(context.Background(), "go"); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(executed, []string{"one"}) {
			t.Fatalf("tools ran after abort: %v", executed)
		}
		abortResults := 0
		for _, m := range a.Messages() {
			if tr, ok := ai.AsToolResult(m); ok && tr != nil && tr.IsError {
				abortResults++
			}
		}
		if abortResults < 2 || len(a.State().PendingToolCalls) != 0 {
			t.Fatalf("expected unexecuted tool error results, got %d pending=%v", abortResults, a.State().PendingToolCalls)
		}
	})

	t.Run("pre-aborted context still streams once without tools", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var order []string
		streamCalls, ran := 0, 0
		tool := agent.Tool{Name: "never", Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
			ran++
			return agent.ToolResult{Content: "ran"}, nil
		}}
		a := agent.NewAgent(agent.AgentOptions{
			Tools: []agent.Tool{tool},
			TransformContext: func(context.Context, []agent.AgentMessage) ([]agent.AgentMessage, error) {
				order = append(order, "transform")
				return []agent.AgentMessage{ai.NewUserMessage("x")}, nil
			},
			ConvertToLLM: func(m []agent.AgentMessage) []ai.ChatMessage {
				order = append(order, "convert")
				return agent.DefaultConvertToLLM(m)
			},
			GetAPIKey: func(context.Context, string) (string, error) {
				order = append(order, "key")
				return "k", nil
			},
			StreamFn: func(sctx context.Context, _ ai.Model, _ ai.TranscriptContext, o ai.StreamOptions) *ai.AssistantEventStream {
				streamCalls++
				if sctx.Err() == nil || o.Context.Err() == nil {
					t.Error("StreamFn received non-cancelled context")
				}
				order = append(order, "stream")
				return immediateCalls(ai.NewToolCall("1", "never", nil))
			},
		})
		ends := 0
		a.Subscribe(func(ev agent.AgentEvent) {
			if ev.Type == agent.EventAgentEnd {
				ends++
			}
		})
		if err := a.Prompt(ctx, "go"); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(order, []string{"transform", "convert", "key", "stream"}) || streamCalls != 1 || ran != 0 || ends != 1 {
			t.Fatalf("pre-aborted pipeline wrong: order=%v streams=%d ran=%d ends=%d", order, streamCalls, ran, ends)
		}
	})
}

func TestStreamErrorsPanicsAndBusyWait(t *testing.T) {
	t.Run("stream error event", func(t *testing.T) {
		msg := ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopError, ErrorMessage: "rate limited"}
		a := agent.NewAgent(agent.AgentOptions{StreamFn: func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
			return ai.NewImmediateAssistantStream(msg, errors.New("rate limited"))
		}})
		rec := &eventRecorder{}
		a.Subscribe(rec.add)
		if err := a.Prompt(context.Background(), "hi"); err != nil {
			t.Fatal(err)
		}
		st := a.State()
		last := assistantOf(t, st.Messages[len(st.Messages)-1])
		if last.StopReason != ai.StopError || st.ErrorMessage != "rate limited" || st.IsStreaming {
			t.Fatalf("error state wrong: %+v %+v", last, st)
		}
		types := rec.types()
		if types[len(types)-2] != agent.EventTurnEnd || types[len(types)-1] != agent.EventAgentEnd {
			t.Fatalf("error event tail wrong: %v", types)
		}
	})

	t.Run("panicking stream fn becomes failure message", func(t *testing.T) {
		a := agent.NewAgent(agent.AgentOptions{StreamFn: func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
			panic("provider exploded")
		}})
		rec := &eventRecorder{}
		a.Subscribe(rec.add)
		if err := a.Prompt(context.Background(), "hi"); err != nil {
			t.Fatal(err)
		}
		last := assistantOf(t, a.State().Messages[len(a.State().Messages)-1])
		if last.StopReason != ai.StopError || last.ErrorMessage != "provider exploded" || rec.types()[len(rec.types())-1] != agent.EventAgentEnd {
			t.Fatalf("panic handling wrong: %+v events=%v", last, rec.types())
		}
	})

	t.Run("busy guards wait and concurrent listeners", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		sfn := func(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
			es := ai.NewAssistantEventStream()
			close(started)
			go func() {
				<-release
				m := ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("ok")}, StopReason: ai.StopStop}
				es.Push(ai.StreamEvent{Type: ai.EventDone, Message: &m})
			}()
			return es
		}
		a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn})
		barrier := make(chan struct{})
		reachedEnd := make(chan struct{})
		a.Subscribe(func(ev agent.AgentEvent) {
			_ = a.State()
			if ev.Type == agent.EventAgentEnd {
				close(reachedEnd)
				<-barrier
			}
		})
		done := make(chan error, 1)
		go func() { done <- a.Prompt(context.Background(), "first") }()
		<-started
		if err := a.Prompt(context.Background(), "second"); !errors.Is(err, agent.ErrAgentBusy) {
			t.Fatalf("busy Prompt = %v", err)
		}
		if err := a.Continue(context.Background()); !errors.Is(err, agent.ErrAgentBusy) {
			t.Fatalf("busy Continue = %v", err)
		}
		close(release)
		<-reachedEnd
		waitCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		if err := a.Wait(waitCtx); !errors.Is(err, context.DeadlineExceeded) || !a.IsStreaming() {
			t.Fatalf("Wait should block until agent_end listeners finish: err=%v streaming=%v", err, a.IsStreaming())
		}
		close(barrier)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := a.Wait(context.Background()); err != nil || a.IsStreaming() {
			t.Fatalf("post-run Wait/state wrong: err=%v streaming=%v", err, a.IsStreaming())
		}
	})
}

func TestDefaultStreamFnAbortCancelsInflightHTTP(t *testing.T) {
	requestSeen := make(chan struct{})
	serverCanceled := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(requestSeen) })
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
		close(serverCanceled)
	}))
	defer srv.Close()

	a := agent.NewAgent(agent.AgentOptions{
		Model: ai.Model{
			ID: "http-cancel-model", Provider: "local-test-provider", API: ai.APIOpenAICompletions,
			BaseURL: srv.URL, MaxTokens: 128, ContextWindow: 4096,
		},
		StreamOptions: ai.StreamOptions{APIKey: "test-key", MaxRetries: 0},
	})
	done := make(chan error, 1)
	go func() { done <- a.Prompt(context.Background(), "hello") }()
	select {
	case <-requestSeen:
	case <-time.After(3 * time.Second):
		t.Fatal("model HTTP request never reached local server")
	}
	a.Abort()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Prompt returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Prompt did not finish after Abort with in-flight HTTP")
	}
	select {
	case <-serverCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP server request context was not canceled")
	}
}
