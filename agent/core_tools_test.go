package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func toolMsgIDs(evs []agent.AgentEvent) []string {
	var ids []string
	for _, ev := range evs {
		if ev.Type == agent.EventMessageEnd && (ev.Message.Role == "toolResult" || ev.Message.Role == "tool") {
			ids = append(ids, ev.Message.CallID)
		}
	}
	return ids
}

func toolEndIDs(evs []agent.AgentEvent) []string {
	var ids []string
	for _, ev := range evs {
		if ev.Type == agent.EventToolExecutionEnd {
			ids = append(ids, ev.ToolCallID)
		}
	}
	return ids
}

func TestParallelToolOrderingAndUpdates(t *testing.T) {
	chB := make(chan struct{})
	chC := make(chan struct{})
	rec := &recordedEvents{}
	waitEnd := func(id string) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			for _, prev := range toolEndIDs(rec.list()) {
				if prev == id {
					return
				}
			}
			time.Sleep(time.Millisecond)
		}
		t.Errorf("timed out waiting for tool_execution_end %s", id)
	}
	var started atomic.Int32
	barrier := make(chan struct{})
	markStart := func() {
		if started.Add(1) == 3 {
			close(barrier)
		}
	}
	tools := []agent.Tool{
		{
			Schema: ai.Schema{Name: "a"}, Replay: agent.Safe,
			Execute: func(context.Context, string, string) (string, error) {
				markStart()
				<-barrier
				<-chC
				waitEnd("3")
				return "A", nil
			},
		},
		{
			Schema: ai.Schema{Name: "b"}, Replay: agent.Safe,
			ExecuteRich: func(_ context.Context, _ string, _ string, send ai.Emit) (agent.ToolResult, error) {
				markStart()
				<-barrier
				send("working")
				close(chB)
				return agent.ToolResult{Text: "B"}, nil
			},
		},
		{
			Schema: ai.Schema{Name: "c"}, Replay: agent.Safe,
			Execute: func(context.Context, string, string) (string, error) {
				markStart()
				<-barrier
				<-chB
				waitEnd("2")
				close(chC)
				return "C", nil
			},
		},
	}
	sfn := streamFromBuilder(func(es *ai.AssistantEventStream) {
		pushToolCallResponse(es,
			ai.NewToolCall("1", "a", map[string]any{}),
			ai.NewToolCall("2", "b", map[string]any{}),
			ai.NewToolCall("3", "c", map[string]any{}),
		)
	})
	// Only emit tool calls on first provider turn.
	sfn2 := func(m ai.Model, tc ai.TranscriptContext, o *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		isFirst := true
		for _, msg := range tc.Messages {
			if msg.GetRole() == "toolResult" {
				isFirst = false
			}
		}
		if isFirst {
			return sfn(m, tc, o)
		}
		es := ai.NewAssistantEventStream()
		pushTextResponse(es, "all done")
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn2, Tools: tools})
	a.Subscribe(func(ev agent.AgentEvent) { rec.add(ev) })
	if err := a.Prompt("run"); err != nil {
		t.Fatal(err)
	}
	evs := rec.list()
	endIDs := toolEndIDs(evs)
	if !reflect.DeepEqual(endIDs, []string{"2", "3", "1"}) {
		t.Fatalf("parallel tool_execution_end order = %v, want [2 3 1]", endIDs)
	}
	msgIDs := toolMsgIDs(evs)
	if !reflect.DeepEqual(msgIDs, []string{"1", "2", "3"}) {
		t.Fatalf("tool result messages order = %v, want [1 2 3]", msgIDs)
	}
	// All starts must precede all ends in parallel mode.
	lastStartIdx, firstEndIdx := -1, len(evs)
	updates := 0
	for i, ev := range evs {
		if ev.Type == agent.EventToolExecutionStart {
			lastStartIdx = i
		}
		if ev.Type == agent.EventToolExecutionEnd && i < firstEndIdx {
			firstEndIdx = i
		}
		if ev.Type == agent.EventToolExecutionUpdate {
			updates++
			if ev.PartialResult.Text != "working" {
				t.Fatalf("unexpected partial result: %+v", ev.PartialResult)
			}
		}
	}
	if lastStartIdx >= firstEndIdx {
		t.Fatalf("parallel starts (%d) must precede first end (%d)", lastStartIdx, firstEndIdx)
	}
	if updates != 1 {
		t.Fatalf("expected 1 tool_execution_update, got %d", updates)
	}
	st := a.State()
	if len(st.PendingToolCalls) != 0 {
		t.Fatal("pendingToolCalls not empty")
	}
}

func TestSequentialToolOrderingAndPerToolOverride(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mode  agent.ToolExecutionMode
		tools func() []agent.Tool
	}{
		{"global-sequential", agent.ToolExecutionSequential, func() []agent.Tool {
			return []agent.Tool{
				{Schema: ai.Schema{Name: "a"}, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) { return "a", nil }},
				{Schema: ai.Schema{Name: "b"}, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) { return "b", nil }},
			}
		}},
		{"per-tool-override", "", func() []agent.Tool {
			return []agent.Tool{
				{Schema: ai.Schema{Name: "a"}, Replay: agent.Safe, ExecutionMode: agent.ToolExecutionSequential, Execute: func(context.Context, string, string) (string, error) { return "a", nil }},
				{Schema: ai.Schema{Name: "b"}, Replay: agent.Safe, ExecutionMode: agent.ToolExecutionParallel, Execute: func(context.Context, string, string) (string, error) { return "b", nil }},
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			providerCalls := 0
			sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
				providerCalls++
				es := ai.NewAssistantEventStream()
				if providerCalls == 1 {
					pushToolCallResponse(es, ai.NewToolCall("1", "a", map[string]any{}), ai.NewToolCall("2", "b", map[string]any{}))
				} else {
					pushTextResponse(es, "ok")
				}
				return es, nil
			}
			a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: tc.tools(), ToolExecution: tc.mode})
			rec := &recordedEvents{}
			a.Subscribe(func(ev agent.AgentEvent) { rec.add(ev) })
			if err := a.Prompt("go"); err != nil {
				t.Fatal(err)
			}
			var batch []string
			for _, ev := range rec.list() {
				switch ev.Type {
				case agent.EventToolExecutionStart:
					batch = append(batch, "start:"+ev.ToolCallID)
				case agent.EventToolExecutionEnd:
					batch = append(batch, "end:"+ev.ToolCallID)
				case agent.EventMessageEnd:
					if ev.Message.Role == "toolResult" {
						batch = append(batch, "msg:"+ev.Message.CallID)
					}
				}
			}
			want := []string{"start:1", "end:1", "msg:1", "start:2", "end:2", "msg:2"}
			if !reflect.DeepEqual(batch, want) {
				t.Fatalf("sequential event order = %v, want %v", batch, want)
			}
		})
	}
}

func TestPrepareAndBeforeAfterHooks(t *testing.T) {
	var executedArgs []map[string]any
	tool := agent.Tool{
		Schema: ai.Schema{Name: "calc", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text":  map[string]any{"type": "string"},
				"count": map[string]any{"type": "integer"},
			},
			"required": []any{"text", "count"},
		}},
		PrepareArguments: func(args map[string]any) map[string]any {
			out := map[string]any{}
			for k, v := range args {
				out[k] = v
			}
			if v, ok := out["legacy_text"]; ok {
				out["text"] = v
				delete(out, "legacy_text")
			}
			return out
		},
		Replay: agent.Safe,
		ExecuteRich: func(_ context.Context, _ string, raw string, _ ai.Emit) (agent.ToolResult, error) {
			var m map[string]any
			json.Unmarshal([]byte(raw), &m)
			executedArgs = append(executedArgs, m)
			return agent.ToolResult{
				Text: "original", Details: "d0", StructuredContent: map[string]any{"s": 1},
				Usage: &ai.Usage{Input: 7}, IsError: false, Terminate: false,
			}, nil
		},
	}
	providerCalls := 0
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		providerCalls++
		es := ai.NewAssistantEventStream()
		if providerCalls == 1 {
			pushToolCallResponse(es, ai.NewToolCall("c1", "calc", map[string]any{"legacy_text": "hello", "count": "4"}))
		} else {
			pushTextResponse(es, "done")
		}
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Tools: []agent.Tool{tool},
		AfterToolCall: func(in agent.AfterToolCallContext) agent.AfterToolCallResult {
			return agent.AfterToolCallResult{
				Text: agent.StringPtr("replaced"), IsError: agent.BoolPtr(true),
				Terminate: agent.BoolPtr(true),
			}
		},
	})
	rec := &recordedEvents{}
	a.Subscribe(func(ev agent.AgentEvent) { rec.add(ev) })
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	// Terminate=true on all results stops loop after first tool batch.
	if providerCalls != 1 {
		t.Fatalf("expected terminate to stop after 1 provider turn, got %d", providerCalls)
	}
	if len(executedArgs) != 1 || executedArgs[0]["text"] != "hello" || executedArgs[0]["count"] != float64(4) {
		t.Fatalf("PrepareArguments/coercion failed: %+v", executedArgs)
	}
	st := a.State()
	var tr agent.AgentMessage
	for _, m := range st.Messages {
		if m.Role == "toolResult" {
			tr = m
		}
	}
	if tr.Content != "replaced" || !tr.IsError || tr.Usage == nil || tr.Usage.Input != 7 || tr.Details != "d0" {
		t.Fatalf("afterToolCall merge wrong: %+v", tr)
	}
	// Check StructuredContent cleared when content replaced without structuredContent via RunToolCall inspection.
	out := a.RunToolCall(context.Background(), makeCall("x", "calc", `{"legacy_text":"z","count":1}`))
	if out.Result.StructuredContent != nil {
		t.Fatalf("structuredContent should be dropped when content replaced: %+v", out.Result)
	}
}

func TestBeforeToolCallBlockArgsModifyAndErrors(t *testing.T) {
	cases := []struct {
		name      string
		before    any
		wantExec  bool
		wantText  string
		wantIsErr bool
		wantTerm  bool
	}{
		{"block-default-reason", agent.BeforeToolCallResult{Block: true}, false, "Tool execution was blocked", true, false},
		{"block-custom-reason", map[string]any{"block": true, "reason": "policy"}, false, "policy", true, false},
		{"modify-args", agent.BeforeToolCallResult{Args: map[string]any{"v": "modified"}}, true, "modified", false, false},
		{"hook-error", func(agent.BeforeToolCallContext) (agent.BeforeToolCallResult, error) {
			return agent.BeforeToolCallResult{}, errors.New("hook boom")
		}, false, "hook boom", true, false},
		{"hook-panic", func(agent.BeforeToolCallContext) agent.BeforeToolCallResult {
			panic("panic-in-hook")
		}, false, "panic-in-hook", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			execCount := 0
			tool := agent.Tool{
				Schema: ai.Schema{Name: "t", Parameters: map[string]any{
					"type": "object", "properties": map[string]any{"v": map[string]any{"type": "string"}}, "required": []any{"v"},
				}},
				Replay: agent.Safe,
				Execute: func(_ context.Context, _ string, raw string) (string, error) {
					execCount++
					var m map[string]any
					json.Unmarshal([]byte(raw), &m)
					return m["v"].(string), nil
				},
			}
			calls := 0
			sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
				calls++
				es := ai.NewAssistantEventStream()
				if calls == 1 {
					pushToolCallResponse(es, ai.NewToolCall("c1", "t", map[string]any{"v": "orig"}))
				} else {
					pushTextResponse(es, "next")
				}
				return es, nil
			}
			a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: []agent.Tool{tool}, BeforeToolCall: tc.before})
			if err := a.Prompt("go"); err != nil {
				t.Fatal(err)
			}
			if (execCount == 1) != tc.wantExec {
				t.Fatalf("execCount = %d, wantExec %v", execCount, tc.wantExec)
			}
			var tr *agent.AgentMessage
			for _, m := range a.State().Messages {
				if m.Role == "toolResult" {
					mm := m
					tr = &mm
				}
			}
			if tr == nil || tr.Content != tc.wantText || tr.IsError != tc.wantIsErr {
				t.Fatalf("tool result = %+v, want text=%q isErr=%v", tr, tc.wantText, tc.wantIsErr)
			}
			_ = tc.wantTerm
			if calls != 2 {
				t.Fatalf("loop did not recover cleanly to next provider turn: calls=%d", calls)
			}
		})
	}
}

func TestTerminateBatchRequiresAll(t *testing.T) {
	for _, allTerminate := range []bool{true, false} {
		calls := 0
		mkTool := func(name string, term bool) agent.Tool {
			return agent.Tool{
				Schema: ai.Schema{Name: name}, Replay: agent.Safe,
				ExecuteRich: func(context.Context, string, string, ai.Emit) (agent.ToolResult, error) {
					return agent.ToolResult{Text: name, Terminate: term}, nil
				},
			}
		}
		sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
			calls++
			es := ai.NewAssistantEventStream()
			if calls == 1 {
				pushToolCallResponse(es, ai.NewToolCall("1", "one", map[string]any{}), ai.NewToolCall("2", "two", map[string]any{}))
			} else {
				pushTextResponse(es, "continued")
			}
			return es, nil
		}
		a := agent.NewAgent(agent.AgentOptions{
			StreamFn: sfn,
			Tools:    []agent.Tool{mkTool("one", true), mkTool("two", allTerminate)},
		})
		if err := a.Prompt("go"); err != nil {
			t.Fatal(err)
		}
		if allTerminate && calls != 1 {
			t.Fatalf("expected terminate batch to stop, got %d calls", calls)
		}
		if !allTerminate && calls != 2 {
			t.Fatalf("expected batch without all terminate to continue, got %d calls", calls)
		}
	}
}

func TestAbortDuringModelStream(t *testing.T) {
	started := make(chan struct{})
	sfn := func(ctx context.Context, _ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		es := ai.NewAssistantEventStream()
		pm := assistantDoneBlockMessage([]ai.ContentBlock{ai.TextBlock("partial")}, ai.StopPending)
		es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &pm})
		es.Push(ai.StreamEvent{Type: ai.EventTextStart, ContentIndex: 0, Partial: &pm})
		pm.Content = []ai.ContentBlock{ai.TextBlock("partial-more")}
		es.Push(ai.StreamEvent{Type: ai.EventTextDelta, ContentIndex: 0, Delta: "-more", Partial: &pm})
		close(started)
		return es
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Model: "m"})
	done := make(chan error, 1)
	go func() { done <- a.Prompt("hi") }()
	<-started
	// Give Prompt a moment to enter Next wait; Abort must cancel stream promptly.
	time.Sleep(10 * time.Millisecond)
	a.Abort()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Abort did not cancel model stream promptly")
	}
	st := a.State()
	if st.IsStreaming || st.ErrorMessage == "" {
		t.Fatalf("expected aborted state with errorMessage: %+v", st)
	}
	last := st.Messages[len(st.Messages)-1]
	if last.StopReason != string(ai.StopAborted) || last.Content != "partial-more" {
		t.Fatalf("expected aborted partial assistant message, got %+v", last)
	}
}

func TestAbortDuringSequentialToolsProducesUnexecutedResults(t *testing.T) {
	var executed []string
	var a *agent.Agent
	mk := func(name string) agent.Tool {
		return agent.Tool{
			Schema: ai.Schema{Name: name}, Replay: agent.Safe,
			Execute: func(ctx context.Context, _ string, _ string) (string, error) {
				executed = append(executed, name)
				if name == "one" {
					a.Abort()
					return "partial", nil
				}
				return "should-not-run", nil
			},
		}
	}
	calls := 0
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		calls++
		es := ai.NewAssistantEventStream()
		if calls == 1 {
			pushToolCallResponse(es, ai.NewToolCall("1", "one", map[string]any{}), ai.NewToolCall("2", "two", map[string]any{}), ai.NewToolCall("3", "three", map[string]any{}))
		} else {
			pushTextResponse(es, "after abort")
		}
		return es, nil
	}
	a = agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Tools: []agent.Tool{mk("one"), mk("two"), mk("three")}, ToolExecution: agent.ToolExecutionSequential,
	})
	rec := &recordedEvents{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.Subscribe(func(ev agent.AgentEvent) {
			rec.add(ev)
			// Reentrant calls from callbacks must never deadlock.
			_ = a.State()
			if ev.Type == agent.EventToolExecutionStart && ev.ToolCallID == "2" {
				_ = a.Steer("queued-during-abort")
			}
		})
		if err := a.Prompt("go"); err != nil {
			t.Errorf("Prompt error: %v", err)
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("deadlock on Abort from inside tool execution")
	}
	if !reflect.DeepEqual(executed, []string{"one"}) {
		t.Fatalf("unexecuted tools ran: %v", executed)
	}
	// Continuation after aborted turn consumed the steering message so last state has tool results for all 3 calls.
	evs := rec.list()
	endIDs := toolEndIDs(evs)
	if !reflect.DeepEqual(endIDs, []string{"1", "2", "3"}) {
		t.Fatalf("expected tool_execution_end for all calls including aborted, got %v", endIDs)
	}
	trs := toolMsgIDs(evs)
	if len(trs) < 3 || trs[0] != "1" || trs[1] != "2" || trs[2] != "3" {
		t.Fatalf("expected tool result messages for all calls, got %v", trs)
	}
	var abortResults int
	for _, m := range a.State().Messages {
		if m.Role == "toolResult" && m.IsError && strings.Contains(m.Content, "Operation aborted") {
			abortResults++
		}
	}
	if abortResults < 2 {
		t.Fatalf("expected >=2 Operation aborted tool results, got %d", abortResults)
	}
	if len(a.State().PendingToolCalls) != 0 {
		t.Fatal("pendingToolCalls not cleared")
	}
}

func TestValidationEdgeCasesAndMissingTool(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"n":   map[string]any{"type": "integer", "minimum": 1},
			"tag": map[string]any{"type": "string", "enum": []any{"x", "y"}},
		},
		"required":             []any{"n"},
		"additionalProperties": false,
	}
	if _, err := agent.ValidateArguments(schema, `{"n":"42"}`); err != nil {
		t.Fatalf("numeric string should coerce to integer: %v", err)
	}
	invalidCases := []string{
		`{}`,                // missing required
		`{"n":0}`,           // below minimum
		`{"n":2,"tag":"z"}`, // enum mismatch
		`{"n":2,"extra":1}`, // additionalProperties false
		`{"n":`,             // broken JSON
		`[1,2]`,             // non-object array
		`"hello"`,           // non-object string
		`{"n":1} {"n":2}`,   // trailing JSON
	}
	for _, raw := range invalidCases {
		if _, err := agent.ValidateArguments(schema, raw); err == nil {
			t.Errorf("expected validation error for %s", raw)
		}
	}
	if got, err := agent.ValidateArguments(schema, `{"n":1.5}`); err != nil || got["n"] != float64(1) {
		t.Fatalf("expected fractional integer coercion to 1, got %v, err=%v", got, err)
	}
	if _, err := agent.ValidateArguments(map[string]any{"type": "object"}, ""); err != nil {
		t.Fatalf("empty arguments should be treated as {}: %v", err)
	}

	// End-to-end: invalid args, missing tool, and custom missingToolError all become error tool results without executing tools.
	var ran int
	tools := []agent.Tool{{
		Schema: ai.Schema{Name: "strict", Parameters: schema}, Replay: agent.Safe,
		Execute: func(context.Context, string, string) (string, error) { ran++; return "ok", nil },
	}}
	calls := 0
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		calls++
		es := ai.NewAssistantEventStream()
		if calls == 1 {
			pushToolCallResponse(es,
				ai.NewToolCall("bad1", "strict", map[string]any{}),
				ai.NewToolCall("bad2", "unknown_tool", map[string]any{}),
				ai.NewToolCall("bad3", "strict", map[string]any{"n": 0}),
				ai.NewToolCall("bad4", "unknown_tool2", map[string]any{}),
			)
		} else {
			pushTextResponse(es, "handled errors")
		}
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Tools: tools,
		MissingToolError: func(call ai.Call) string {
			if call.Function.Name == "unknown_tool2" {
				return "custom missing message"
			}
			return ""
		},
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if ran != 0 {
		t.Fatalf("no invalid/missing tool should execute, ran=%d", ran)
	}
	var results []agent.AgentMessage
	for _, m := range a.State().Messages {
		if m.Role == "toolResult" {
			results = append(results, m)
		}
	}
	if len(results) != 4 {
		t.Fatalf("expected 4 error tool results, got %d", len(results))
	}
	for i, r := range results {
		if !r.IsError {
			t.Fatalf("result %d expected IsError: %+v", i, r)
		}
	}
	if results[1].Content != "Tool unknown_tool not found" {
		t.Fatalf("default missing tool message: %q", results[1].Content)
	}
	if results[3].Content != "custom missing message" {
		t.Fatalf("missingToolError hook message: %q", results[3].Content)
	}
}

func TestTruncatedLengthToolCallsNotExecuted(t *testing.T) {
	ran := 0
	tool := agent.Tool{Schema: ai.Schema{Name: "t"}, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) { ran++; return "ok", nil }}
	calls := 0
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		calls++
		es := ai.NewAssistantEventStream()
		if calls == 1 {
			final := assistantDoneBlockMessage([]ai.ContentBlock{ai.NewToolCall("t1", "t", map[string]any{"a": 1})}, ai.StopLength)
			es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &final})
			es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: ai.StopLength, Message: &final})
		} else {
			pushTextResponse(es, "recovered")
		}
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: []agent.Tool{tool}})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if ran != 0 {
		t.Fatal("truncated tool call must not run")
	}
	var tr agent.AgentMessage
	for _, m := range a.State().Messages {
		if m.Role == "toolResult" {
			tr = m
		}
	}
	if !tr.IsError || !strings.Contains(tr.Content, "output token limit") {
		t.Fatalf("expected truncation error result, got %+v", tr)
	}
}

func TestRunToolCallNoEventsAndAbortedSkipsHooks(t *testing.T) {
	tool := agent.Tool{
		Schema: ai.Schema{Name: "t", Parameters: map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}}}, Replay: agent.Safe,
		Execute: func(context.Context, string, string) (string, error) { return "ran", nil },
	}
	a := agent.NewAgent(agent.AgentOptions{Tools: []agent.Tool{tool}})
	rec := &recordedEvents{}
	a.Subscribe(func(ev agent.AgentEvent) { rec.add(ev) })
	beforeRan := false
	updates := 0
	out := a.RunToolCall(context.Background(), makeCall("r1", "t", `{"x":"1"}`), agent.RunToolCallOptions{
		BeforeToolCall: func(agent.BeforeToolCallContext) {
			beforeRan = true
		},
		OnUpdate: func(agent.ToolResult) { updates++ },
	})
	if !beforeRan || out.IsError || out.Result.Text != "ran" {
		t.Fatalf("RunToolCall failed: %+v", out)
	}
	if len(rec.list()) != 0 {
		t.Fatalf("RunToolCall must not emit agent events, got %v", rec.types())
	}
	_ = updates

	abortedBefore := false
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out = a.RunToolCall(ctx, makeCall("r2", "t", `{}`), agent.RunToolCallOptions{
		BeforeToolCall: func(agent.BeforeToolCallContext) { abortedBefore = true },
	})
	if !out.IsError || out.Result.Text != "Operation aborted" || abortedBefore {
		t.Fatalf("aborted RunToolCall should skip hooks: out=%+v beforeRan=%v", out, abortedBefore)
	}
}

func TestResetAndToolDeclarationChanges(t *testing.T) {
	t1 := agent.Tool{
		Schema: ai.Schema{Name: "alpha", Parameters: map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string"}}}},
		Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) { return "", nil },
	}
	toolMapForLoop := []agent.Tool{t1}
	calls := 0
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		calls++
		es := ai.NewAssistantEventStream()
		pushTextResponse(es, "ok")
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Model: "m", SystemPrompt: "initial prompt", Tools: toolMapForLoop,
	})
	a.Steer("queued")
	a.FollowUp("later")
	if err := a.Prompt("first"); err != nil {
		t.Fatal(err)
	}
	// Update tool schema (redefinition) and remove tools on next turn.
	t2 := t1
	t2.Schema.Description = "new description"
	if err := a.SetTools([]agent.Tool{t2}); err != nil {
		t.Fatal(err)
	}
	if err := a.Prompt("second"); err != nil {
		t.Fatal(err)
	}
	// Check transcript has a system tool-change message declaring removal of alpha and adding redefined alpha.
	var redefinedDelta bool
	for _, m := range a.State().Messages {
		if m.Role == "system" {
			hasAdd, hasRem := false, false
			for _, t := range m.ToolsAdded {
				if t.ToolSchema().Description == "new description" {
					hasAdd = true
				}
			}
			for _, n := range m.ToolsRemoved {
				if n == "alpha" {
					hasRem = true
				}
			}
			if hasAdd && hasRem {
				redefinedDelta = true
			}
		}
	}
	if !redefinedDelta {
		t.Fatalf("expected tool redefinition to declare toolsAdded and toolsRemoved: %+v", a.State().Messages)
	}
	st := a.State()
	if st.SystemPrompt != "initial prompt" {
		t.Fatalf("systemPrompt = %q", st.SystemPrompt)
	}
	if err := a.Reset(); err != nil {
		t.Fatal(err)
	}
	st = a.State()
	if len(st.Messages) != 1 || st.Messages[0].Role != "system" || st.SystemPrompt != "initial prompt" {
		t.Fatalf("reset did not preserve replayed system baseline: %+v", st.Messages)
	}
	if a.HasQueuedMessages() {
		t.Fatal("reset should clear queues")
	}
	if st.ErrorMessage != "" {
		t.Fatal("error message should clear")
	}
}

func TestTransformConvertImagesAndCustomMessages(t *testing.T) {
	var seenByModel []ai.ChatMessage
	var sawCustomBeforeConvert bool
	sfn := func(_ ai.Model, tc ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		seenByModel = tc.Messages
		es := ai.NewAssistantEventStream()
		pushTextResponse(es, "got it")
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Model: "m",
		TransformContext: func(msgs []agent.AgentMessage, ctx context.Context) []agent.AgentMessage {
			// Drop custom UI-only messages before conversion and confirm hook sees them.
			out := make([]agent.AgentMessage, 0, len(msgs))
			for _, m := range msgs {
				if m.Role == "ui-banner" {
					sawCustomBeforeConvert = true
					continue
				}
				out = append(out, m)
			}
			return out
		},
		ConvertToLLM: func(msgs []agent.AgentMessage) []ai.ChatMessage {
			out := make([]ai.ChatMessage, 0, len(msgs))
			for _, m := range msgs {
				if cm, ok := m.ChatMessage(); ok {
					out = append(out, cm)
				}
			}
			return out
		},
	})
	a.SetMessages([]agent.AgentMessage{{Role: "ui-banner", Content: "notification"}, {Role: "user", Content: "earlier"}})
	if err := a.Prompt("describe this", []ai.Image{{MediaType: "image/png", Base64: "AAAA"}}); err != nil {
		t.Fatal(err)
	}
	if !sawCustomBeforeConvert {
		t.Fatal("transformContext should receive custom AgentMessage entries")
	}
	for _, m := range seenByModel {
		if m.GetRole() == "ui-banner" {
			t.Fatal("custom message leaked into LLM context")
		}
	}
	var lastUser *ai.UserMessage
	for _, m := range seenByModel {
		if u, ok := ai.AsUser(m); ok {
			uCopy := *u
			lastUser = &uCopy
		}
	}
	if lastUser == nil || ai.ContentText(lastUser.Content) != "describe this" {
		t.Fatalf("expected user text preserved through convert, got %+v", lastUser)
	}
	blocks := ai.BlocksFromContent(lastUser.Content)
	foundImage := false
	for _, b := range blocks {
		switch b.(type) {
		case ai.ImageContent, *ai.ImageContent:
			foundImage = true
		}
	}
	if !foundImage {
		t.Fatalf("expected image content block in converted user message: %+v", blocks)
	}
}

func TestStreamErrorEventProducesErrorTurnAndState(t *testing.T) {
	sfn := streamFromBuilder(func(es *ai.AssistantEventStream) {
		pm := assistantDoneBlockMessage([]ai.ContentBlock{}, ai.StopError)
		es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &pm})
		final := assistantDoneBlockMessage([]ai.ContentBlock{}, ai.StopError)
		final.ErrorMessage = "provider rate limited"
		es.Push(ai.StreamEvent{Type: ai.EventError, Reason: ai.StopError, Error: &final, Err: errors.New("provider rate limited")})
	})
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Model: "m"})
	rec := &recordedEvents{}
	a.Subscribe(func(ev agent.AgentEvent) { rec.add(ev) })
	if err := a.Prompt("hi"); err != nil {
		t.Fatalf("model error should be encoded in stream, not returned as Go error: %v", err)
	}
	st := a.State()
	if st.ErrorMessage != "provider rate limited" || st.IsStreaming {
		t.Fatalf("state error message not set: %+v", st)
	}
	last := st.Messages[len(st.Messages)-1]
	if last.StopReason != string(ai.StopError) || last.ErrorMessage != "provider rate limited" {
		t.Fatalf("failure assistant message wrong: %+v", last)
	}
	types := rec.types()
	if !reflect.DeepEqual(types[len(types)-2:], []string{agent.EventTurnEnd, agent.EventAgentEnd}) {
		t.Fatalf("expected turn_end then agent_end at tail, got %v", types)
	}
}

func TestFinishTurnAndPrepareHooks(t *testing.T) {
	providerCalls := 0
	prepareRequestCalls := 0
	prepareNextCalls := 0
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		providerCalls++
		es := ai.NewAssistantEventStream()
		pushTextResponse(es, fmt.Sprintf("turn-%d", providerCalls))
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Model: "m",
		PrepareRequest: func(in agent.PrepareRequestContext) {
			prepareRequestCalls++
			if in.Model != "m" {
				t.Errorf("PrepareRequest model = %q", in.Model)
			}
		},
		PrepareNextTurnWithContext: func(in agent.PrepareNextTurnContext) agent.AgentLoopTurnUpdate {
			prepareNextCalls++
			return agent.AgentLoopTurnUpdate{ThinkingLevel: "low"}
		},
		FinishTurn: func(in agent.AgentTurnContext) string {
			if providerCalls < 2 {
				return "continue"
			}
			return "end"
		},
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if providerCalls != 2 || prepareRequestCalls != 2 || prepareNextCalls != 1 {
		t.Fatalf("hook counts: provider=%d prepareRequest=%d prepareNext=%d", providerCalls, prepareRequestCalls, prepareNextCalls)
	}
	// Explicit continue with no new user message adds context-only turn.
	st := a.State()
	if len(st.Messages) != 3 || st.Messages[len(st.Messages)-1].Content != "turn-2" {
		t.Fatalf("unexpected transcript after finishTurn continue: %+v", st.Messages)
	}
}

func TestBusyGuardsAndConcurrentRaceSafety(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	sfn := func(_ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		es := ai.NewAssistantEventStream()
		pm := assistantDoneBlockMessage([]ai.ContentBlock{}, ai.StopStop)
		es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &pm})
		close(entered)
		go func() {
			<-release
			final := assistantDoneBlockMessage([]ai.ContentBlock{ai.TextBlock("ok")}, ai.StopStop)
			es.Push(ai.StreamEvent{Type: ai.EventDone, Message: &final})
		}()
		return es, nil
	}
	tool := agent.Tool{Schema: ai.Schema{Name: "t"}, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) { return "ok", nil }}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: []agent.Tool{tool}, Model: "m"})
	done := make(chan error, 1)
	go func() { done <- a.Prompt("first") }()
	<-entered
	if err := a.Prompt("second"); !errors.Is(err, agent.ErrAgentBusy) {
		t.Fatalf("Prompt while busy = %v, want ErrAgentBusy", err)
	}
	if err := a.Continue(); !errors.Is(err, agent.ErrAgentBusy) {
		t.Fatalf("Continue while busy = %v, want ErrAgentBusy", err)
	}
	if err := a.Reset(); !errors.Is(err, agent.ErrAgentBusy) {
		t.Fatalf("Reset while busy = %v, want ErrAgentBusy", err)
	}

	var wg sync.WaitGroup
	stopCh := make(chan struct{})
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for {
				select {
				case <-stopCh:
					return
				default:
				}
				_ = a.State()
				_ = a.Messages()
				_ = a.Tools()
				_ = a.HasQueuedMessages()
				_ = a.PeekQueuedMessages()
				_ = a.SteeringMode()
				_ = a.FollowUpMode()
				a.SetSteeringMode(agent.QueueOneAtATime)
				a.SetFollowUpMode(agent.QueueAll)
				a.Steer(fmt.Sprintf("s-%d", id))
				a.FollowUp(fmt.Sprintf("f-%d", id))
				unsub := a.Subscribe(func(ev agent.AgentEvent) {
					_ = a.State()
				})
				unsub()
			}
		}(i)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	close(stopCh)
	wg.Wait()
	if err := a.WaitForIdle(); err != nil {
		t.Fatal(err)
	}
	if a.IsStreaming() {
		t.Fatal("agent should be idle after run")
	}
}
