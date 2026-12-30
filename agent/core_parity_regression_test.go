package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func regTextStream(text string, stop ai.StopReason) *ai.AssistantEventStream {
	es := ai.NewAssistantEventStream()
	msg := ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock(text)}, StopReason: stop, Timestamp: time.Now().UnixMilli()}
	es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: stop, Message: &msg})
	return es
}

func regCallStream(calls ...ai.ToolCall) *ai.AssistantEventStream {
	es := ai.NewAssistantEventStream()
	blocks := make([]ai.ContentBlock, 0, len(calls))
	for _, tc := range calls {
		cp := tc
		blocks = append(blocks, &cp)
	}
	msg := ai.AssistantMessage{Role: "assistant", Content: blocks, StopReason: ai.StopToolUse, Timestamp: time.Now().UnixMilli()}
	es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: ai.StopToolUse, Message: &msg})
	return es
}

func compactJSON(s string) string {
	var m any
	if json.Unmarshal([]byte(s), &m) == nil {
		b, _ := json.Marshal(m)
		return string(b)
	}
	return strings.TrimSpace(s)
}

func TestRegressionTypedStreamFnReceivesRunContext(t *testing.T) {
	started := make(chan struct{})
	workerExited := make(chan struct{})
	var optsHadContext bool
	var fn agent.StreamFn = func(_ ai.Model, _ ai.TranscriptContext, opts *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		optsHadContext = opts.Context != nil
		if opts.Context != nil {
			go func() {
				<-opts.Context.Done()
				close(workerExited)
			}()
		}
		es := ai.NewAssistantEventStream()
		close(started)
		return es, nil
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: fn, Model: "m"})
	done := make(chan error, 1)
	go func() { done <- a.Prompt("hi") }()
	<-started
	a.Abort()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Prompt err: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Prompt did not return after Abort")
	}
	if !optsHadContext {
		t.Fatal("opts.Context was nil inside typed StreamFn")
	}
	select {
	case <-workerExited:
	case <-time.After(time.Second):
		t.Fatal("worker waiting on opts.Context.Done leaked after Abort")
	}
}

func TestRegressionGetDefaultStreamFnContext(t *testing.T) {
	type key struct{}
	var got context.Context
	agent.SetDefaultStreamFn(func(ctx context.Context, _ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		got = ctx
		return regTextStream("ok", ai.StopStop)
	})
	defer agent.SetDefaultStreamFn(nil)
	fn := agent.GetDefaultStreamFn()
	if fn == nil {
		t.Fatal("default stream fn nil")
	}
	wantCtx := context.WithValue(context.Background(), key{}, "marker")
	if _, err := fn(ai.Model{}, ai.TranscriptContext{}, &ai.SimpleStreamOptions{Context: wantCtx}); err != nil {
		t.Fatal(err)
	}
	if got.Value(key{}) != "marker" {
		t.Fatalf("GetDefaultStreamFn ignored opts.Context: %v", got)
	}
	if _, err := fn(ai.Model{}, ai.TranscriptContext{}, nil); err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("expected non-nil fallback context when opts nil")
	}
}

func TestRegressionOriginalToolCallPreservedAcrossHooksAndEvents(t *testing.T) {
	origArgs := `{"legacy":"raw"}`
	var beforeToolArgs, beforeArgs, afterToolArgs, afterArgs, startArgs, updateArgs, endToolArgs string
	var execRaw string
	tool := agent.Tool{
		Schema: ai.Schema{Name: "edit", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"edits": map[string]any{"type": "string"}}, "required": []any{"edits"},
		}},
		PrepareArguments: func(args map[string]any) map[string]any { return map[string]any{"edits": "normalized"} },
		ExecuteAgent: func(_ string, args map[string]any, _ context.Context, onUpdate func(agent.ToolResult)) agent.ToolResult {
			b, _ := json.Marshal(args)
			execRaw = string(b)
			onUpdate(agent.ToolResult{Text: "partial"})
			return agent.ToolResult{Text: "ok"}
		},
	}
	calls := 0
	sfn := func(ai.Model, ai.TranscriptContext, *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		calls++
		if calls == 1 {
			return regCallStream(ai.NewToolCall("t1", "edit", map[string]any{"legacy": "raw"}))
		}
		return regTextStream("done", ai.StopStop)
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Tools: []agent.Tool{tool},
		BeforeToolCall: func(in agent.BeforeToolCallContext) {
			beforeToolArgs = in.ToolCall.Function.Arguments
			b, _ := json.Marshal(in.Args)
			beforeArgs = string(b)
		},
		AfterToolCall: func(in agent.AfterToolCallContext) {
			afterToolArgs = in.ToolCall.Function.Arguments
			b, _ := json.Marshal(in.Args)
			afterArgs = string(b)
		},
	})
	a.Subscribe(func(ev agent.AgentEvent) {
		switch ev.Type {
		case agent.EventToolExecutionStart:
			startArgs = ev.ToolCall.Function.Arguments
		case agent.EventToolExecutionUpdate:
			b, _ := json.Marshal(ev.Args)
			updateArgs = string(b)
		case agent.EventToolExecutionEnd:
			endToolArgs = ev.ToolCall.Function.Arguments
		}
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	wantOrig := `{"legacy":"raw"}`
	wantPrepared := `{"edits":"normalized"}`
	for label, pair := range map[string][2]string{
		"before.toolCall": {beforeToolArgs, wantOrig},
		"after.toolCall":  {afterToolArgs, wantOrig},
		"execution_start": {startArgs, wantOrig},
		"execution_end":   {endToolArgs, wantOrig},
		"toolCall update": {updateArgs, wantOrig},
		"before.args":     {compactJSON(beforeArgs), wantPrepared},
		"after.args":      {compactJSON(afterArgs), wantPrepared},
		"execute args":    {compactJSON(execRaw), wantPrepared},
	} {
		got, want := pair[0], pair[1]
		if compactJSON(got) != compactJSON(want) {
			t.Fatalf("%s = %s, want %s", label, got, want)
		}
	}
	var tr agent.AgentMessage
	for _, m := range a.State().Messages {
		if m.Role == "toolResult" {
			tr = m
		}
	}
	if tr.CallID != "t1" || tr.ToolName != "edit" || tr.Content != "ok" || origArgs != `{"legacy":"raw"}` {
		t.Fatalf("unexpected toolResult message: %+v", tr)
	}

	// BeforeToolCallResult.Args override changes execution args only, not original toolCall or event args.
	execRaw = ""
	executed := false
	tool.ExecuteAgent = nil
	tool.Execute = func(_ context.Context, _, raw string) (string, error) {
		executed = true
		execRaw = raw
		return "ok", nil
	}
	var overrideBefore, overrideAfter string
	calls = 0
	b := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Tools: []agent.Tool{tool},
		BeforeToolCall: func(agent.BeforeToolCallContext) agent.BeforeToolCallResult {
			return agent.BeforeToolCallResult{Args: map[string]any{"edits": "overridden"}}
		},
	})
	b.AfterToolCall = func(in agent.AfterToolCallContext) {
		overrideBefore = in.ToolCall.Function.Arguments
		bts, _ := json.Marshal(in.Args)
		overrideAfter = string(bts)
	}
	var overrideStart string
	b.Subscribe(func(ev agent.AgentEvent) {
		if ev.Type == agent.EventToolExecutionStart {
			overrideStart = ev.ToolCall.Function.Arguments
		}
	})
	if err := b.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if !executed || compactJSON(execRaw) != `{"edits":"overridden"}` {
		t.Fatalf("override not applied to execution: executed=%v raw=%s", executed, execRaw)
	}
	if compactJSON(overrideStart) != wantOrig || compactJSON(overrideBefore) != wantOrig || compactJSON(overrideAfter) != `{"edits":"overridden"}` {
		t.Fatalf("override mutated original call: start=%s toolCall=%s afterArgs=%s", overrideStart, overrideBefore, overrideAfter)
	}
}

func TestRegressionBeforeToolCallArgsOverrideRevalidated(t *testing.T) {
	executed := false
	tool := agent.Tool{
		Schema:  ai.Schema{Name: "s", Parameters: map[string]any{"type": "object", "properties": map[string]any{"v": map[string]any{"type": "string"}}, "required": []any{"v"}}},
		Execute: func(context.Context, string, string) (string, error) { executed = true; return "ok", nil },
	}
	calls := 0
	sfn := func(ai.Model, ai.TranscriptContext, *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		calls++
		if calls == 1 {
			return regCallStream(ai.NewToolCall("t1", "s", map[string]any{"v": "ok"}))
		}
		return regTextStream("done", ai.StopStop)
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Tools: []agent.Tool{tool},
		BeforeToolCall: func(agent.BeforeToolCallContext) agent.BeforeToolCallResult {
			return agent.BeforeToolCallResult{Args: map[string]any{}}
		},
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if executed {
		t.Fatal("invalid Args override was not revalidated")
	}
}

func TestRegressionAfterToolCallMergeSemantics(t *testing.T) {
	oldUsage := &ai.Usage{Input: 11}
	runWith := func(after any) agent.ToolResult {
		tool := agent.Tool{
			Schema: ai.Schema{Name: "img"},
			ExecuteRich: func(context.Context, string, string, ai.Emit) (agent.ToolResult, error) {
				return agent.ToolResult{
					Text: "old", Images: []ai.Image{{MediaType: "image/png", Base64: "AAAA"}},
					Details: "keep", StructuredContent: map[string]any{"k": 1}, Usage: oldUsage, Terminate: true,
				}, nil
			},
		}
		calls := 0
		sfn := func(ai.Model, ai.TranscriptContext, *ai.SimpleStreamOptions) *ai.AssistantEventStream {
			calls++
			if calls == 1 {
				return regCallStream(ai.NewToolCall("t1", "img", map[string]any{}))
			}
			return regTextStream("done", ai.StopStop)
		}
		a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: []agent.Tool{tool}, AfterToolCall: after})
		if err := a.Prompt("go"); err != nil {
			t.Fatal(err)
		}
		for _, m := range a.State().Messages {
			if m.Role == "toolResult" {
				return agent.ToolResult{
					Text: m.Content, Images: m.Images, Details: m.Details, Usage: m.Usage, IsError: m.IsError,
				}
			}
		}
		t.Fatal("no toolResult emitted")
		return agent.ToolResult{}
	}

	t.Run("map content clears images and structured", func(t *testing.T) {
		res := runWith(func(agent.AfterToolCallContext) map[string]any {
			return map[string]any{"content": []ai.ContentBlock{ai.TextBlock("new")}}
		})
		if res.Text != "new" || len(res.Images) != 0 || res.Details != "keep" || res.Usage == nil || res.Usage.Input != 11 {
			t.Fatalf("unexpected merge: %+v", res)
		}
	})
	t.Run("map images key presence empty slice", func(t *testing.T) {
		res := runWith(func(agent.AfterToolCallContext) map[string]any {
			return map[string]any{"images": []ai.Image{}}
		})
		if len(res.Images) != 0 || res.Text != "old" || res.Details != "keep" {
			t.Fatalf("explicit empty images should clear images: %+v", res)
		}
	})
	t.Run("map images explicit non-empty with content", func(t *testing.T) {
		res := runWith(func(agent.AfterToolCallContext) map[string]any {
			return map[string]any{"content": "new", "images": []ai.Image{{MediaType: "image/jpeg", Base64: "BBBB"}}}
		})
		if len(res.Images) != 1 || res.Images[0].Base64 != "BBBB" || res.Text != "new" {
			t.Fatalf("explicit images should win: %+v", res)
		}
	})

	// ToolResult struct return merges non-zero fields without wiping omitted ones.
	structTool := agent.Tool{
		Schema: ai.Schema{Name: "r"},
		ExecuteRich: func(context.Context, string, string, ai.Emit) (agent.ToolResult, error) {
			return agent.ToolResult{Text: "orig", Details: "orig-details", Usage: &ai.Usage{Input: 3}, IsError: true, Terminate: true}, nil
		},
	}
	for _, ret := range []any{
		agent.ToolResult{Text: "patched"},
		&agent.ToolResult{Text: "patched"},
	} {
		calls := 0
		sfn2 := func(m ai.Model, tc ai.TranscriptContext, o *ai.SimpleStreamOptions) *ai.AssistantEventStream {
			calls++
			if calls == 1 {
				return regCallStream(ai.NewToolCall("t1", "r", map[string]any{}))
			}
			return regTextStream("done", ai.StopStop)
		}
		a := agent.NewAgent(agent.AgentOptions{
			StreamFn: sfn2, Tools: []agent.Tool{structTool},
			AfterToolCall: func(agent.AfterToolCallContext) any { return ret },
		})
		if err := a.Prompt("go"); err != nil {
			t.Fatal(err)
		}
		var tr agent.AgentMessage
		for _, m := range a.State().Messages {
			if m.Role == "toolResult" {
				tr = m
			}
		}
		if tr.Content != "patched" || tr.Details != "orig-details" || tr.Usage == nil || tr.Usage.Input != 3 || !tr.IsError {
			t.Fatalf("ToolResult partial patch wiped fields: %+v", tr)
		}
	}
	// Explicit false via AfterToolCallResult clears IsError and Terminate; ToolResult patch with non-nil Details/Usage replaces them.
	runner := agent.NewAgent(agent.AgentOptions{})
	out := runner.RunToolCall(context.Background(), ai.Call{ID: "x", Type: "function", Function: ai.Function{Name: "r", Arguments: "{}"}}, agent.RunToolCallOptions{
		Tools: []agent.Tool{structTool},
		AfterToolCall: func(agent.AfterToolCallContext) agent.AfterToolCallResult {
			return agent.AfterToolCallResult{IsError: agent.BoolPtr(false), Terminate: agent.BoolPtr(false), Details: "new-d", Usage: &ai.Usage{Input: 9}}
		},
	})
	if out.Result.IsError || out.IsError || out.Result.Terminate || out.Result.Details != "new-d" || out.Result.Usage.Input != 9 {
		t.Fatalf("AfterToolCallResult pointer merge wrong: %+v isErr=%v", out.Result, out.IsError)
	}
}

func TestRegressionPreFirstRequestAbortRunsPipelineAndTerminates(t *testing.T) {
	for _, stop := range []ai.StopReason{ai.StopAborted, ai.StopStop} {
		t.Run(fmt.Sprintf("streamStop=%s", stop), func(t *testing.T) {
			var mu sync.Mutex
			var order []string
			calls := 0
			sfn := func(ctx context.Context, _ ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
				mu.Lock()
				order = append(order, fmt.Sprintf("streamFn(ctxDone=%v)", ctx.Err() != nil))
				mu.Unlock()
				calls++
				if stop == ai.StopAborted {
					return regTextStream("aborted", ai.StopAborted)
				}
				return regTextStream("ignored cancel", stop)
			}
			a := agent.NewAgent(agent.AgentOptions{
				StreamFn: sfn, Model: ai.Model{ID: "m", Provider: "prov", API: ai.APIOpenAICompletions},
				TransformContext: func(msgs []agent.AgentMessage) []agent.AgentMessage {
					mu.Lock()
					order = append(order, "transform")
					mu.Unlock()
					return msgs
				},
				ConvertToLLM: func(msgs []agent.AgentMessage) []ai.Message {
					mu.Lock()
					order = append(order, "convert")
					mu.Unlock()
					return agent.DefaultConvertToLLM(msgs)
				},
				GetApiKey: func(string) string {
					mu.Lock()
					order = append(order, "key")
					mu.Unlock()
					return "k"
				},
			})
			endEvents := 0
			a.Subscribe(func(ev agent.AgentEvent) {
				if ev.Type == agent.EventMessageEnd && ev.Message.Role == "user" {
					a.Abort()
				}
				if ev.Type == agent.EventAgentEnd {
					endEvents++
				}
			})
			if err := a.Prompt("go"); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			got := append([]string(nil), order...)
			mu.Unlock()
			if len(got) != 4 || got[0] != "transform" || got[1] != "convert" || got[2] != "key" || got[3] != "streamFn(ctxDone=true)" {
				t.Fatalf("pipeline hooks order wrong on pre-request abort: %v", got)
			}
			if calls != 1 || endEvents != 1 {
				t.Fatalf("loop did not terminate cleanly: streamCalls=%d agentEnd=%d", calls, endEvents)
			}
			if a.IsStreaming() {
				t.Fatal("still streaming after abort")
			}
		})
	}

	// Context cancelled before Prompt also runs hooks and exits after one request even if StreamFn returns tool calls.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: func(opts *ai.SimpleStreamOptions) *ai.AssistantEventStream {
			if opts.Context == nil || opts.Context.Err() == nil {
				t.Error("StreamFn opts.Context should be cancelled")
			}
			calls++
			return regCallStream(ai.NewToolCall("t1", "never", map[string]any{}))
		},
	})
	done := make(chan error, 1)
	go func() { done <- a.Prompt(ctx, "go") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pre-cancelled context run hung")
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 stream call on pre-cancelled run, got %d", calls)
	}
}

func TestRegressionPartialMessageKeepsPendingStopReason(t *testing.T) {
	pm := ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("hi")}, StopReason: ai.StopPending, Timestamp: 42}
	converted := agent.AgentMessageFromAIAssistant(pm)
	if converted.StopReason != string(ai.StopPending) || converted.ToAssistantMessage().StopReason != ai.StopPending {
		t.Fatalf("pending stop reason lost: %+v", converted)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	sfn := func(ai.Model, ai.TranscriptContext, *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		es := ai.NewAssistantEventStream()
		es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &pm})
		close(started)
		go func() {
			<-release
			m := pm
			m.StopReason = ai.StopStop
			es.Push(ai.StreamEvent{Type: ai.EventDone, Message: &m})
		}()
		return es
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Model: "m"})
	gotStop := make(chan string, 1)
	a.Subscribe(func(ev agent.AgentEvent) {
		if ev.Type == agent.EventMessageStart && ev.Message.Role == "assistant" {
			gotStop <- ev.Message.StopReason
		}
	})
	done := make(chan error, 1)
	go func() { done <- a.Prompt("hi") }()
	<-started
	got := <-gotStop
	close(release)
	<-done
	if got != string(ai.StopPending) {
		t.Fatalf("partial message StopReason = %q, want %q", got, ai.StopPending)
	}
}

func TestRegressionPrepareArgumentsTypedAnyReceivesMap(t *testing.T) {
	var seen any
	tool := agent.Tool{
		Schema: ai.Schema{Name: "echo", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"v": map[string]any{"type": "string"}},
			"required": []any{"v"}, "additionalProperties": false,
		}},
		PrepareArguments: func(args any) map[string]any {
			seen = args
			if m, ok := args.(map[string]any); ok {
				return map[string]any{"v": m["legacy"]}
			}
			return map[string]any{}
		},
		Execute: func(_ context.Context, _ string, raw string) (string, error) { return raw, nil },
	}
	calls := 0
	sfn := func(ai.Model, ai.TranscriptContext, *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		calls++
		if calls == 1 {
			return regCallStream(ai.NewToolCall("t1", "echo", map[string]any{"legacy": "ok"}))
		}
		return regTextStream("done", ai.StopStop)
	}
	a := agent.NewAgent(agent.AgentOptions{StreamFn: sfn, Tools: []agent.Tool{tool}})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if _, ok := seen.(map[string]any); !ok {
		t.Fatalf("PrepareArguments func(any) received %T (%#v), want map[string]any", seen, seen)
	}
}

func TestRegressionModelReplacementUpdatesFullModel(t *testing.T) {
	nextModel := ai.Model{ID: "next-id", Provider: "next-prov", API: ai.APIAnthropicMessages, MaxTokens: 777}
	var seenModels []ai.Model
	var seenOpts []*ai.SimpleStreamOptions
	calls := 0
	sfn := func(m ai.Model, _ ai.TranscriptContext, opts *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		calls++
		seenModels = append(seenModels, m)
		seenOpts = append(seenOpts, opts)
		if calls == 1 {
			return regTextStream("t1", ai.StopStop)
		}
		return regTextStream("t2", ai.StopStop)
	}
	turnUpdates := 0
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Model: ai.Model{ID: "start-id", Provider: "start-prov", API: ai.APIOpenAICompletions},
		PrepareNextTurn: func(agent.AgentTurnContext) map[string]any {
			turnUpdates++
			if turnUpdates == 1 {
				return map[string]any{"model": nextModel}
			}
			return map[string]any{"model": &ai.Model{ID: "third-id", Provider: "third-prov", API: ai.APIOpenAICompletions}}
		},
		FinishTurn: func(agent.AgentTurnContext) string {
			if turnUpdates < 2 {
				return "continue"
			}
			return "end"
		},
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if len(seenModels) != 3 {
		t.Fatalf("expected 3 provider calls, got %d", len(seenModels))
	}
	if !reflect.DeepEqual(seenModels[1], nextModel) || seenOpts[1].MaxTokens != 777 {
		t.Fatalf("PrepareNextTurn map model update left stale spec: got %+v opts max=%d", seenModels[1], seenOpts[1].MaxTokens)
	}
	if seenModels[2].ID != "third-id" || seenModels[2].Provider != "third-prov" {
		t.Fatalf("*ai.Model map update failed: %+v", seenModels[2])
	}

	// PrepareRequest map update with ai.Model.
	calls = 0
	seenModels = nil
	b := agent.NewAgent(agent.AgentOptions{
		StreamFn: func(m ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
			seenModels = append(seenModels, m)
			return regTextStream("ok", ai.StopStop)
		},
		Model: ai.Model{ID: "start", Provider: "p1", API: ai.APIOpenAICompletions},
		PrepareRequest: func(agent.PrepareRequestContext) map[string]any {
			return map[string]any{"model": nextModel}
		},
	})
	if err := b.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if len(seenModels) != 1 || !reflect.DeepEqual(seenModels[0], nextModel) {
		t.Fatalf("PrepareRequest model update failed: %+v", seenModels)
	}

	// Struct update via ModelSpec and SetModel string consistency.
	b.SetModel("renamed")
	if st := b.State(); st.Model != "renamed" || st.ModelSpec.ID != "renamed" {
		t.Fatalf("SetModel string inconsistent: %+v", st)
	}
	c := agent.NewAgent(agent.AgentOptions{
		StreamFn: func(m ai.Model, _ ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
			seenModels = append(seenModels, m)
			return regTextStream("ok", ai.StopStop)
		},
		Model: "m0",
		PrepareRequest: func(agent.PrepareRequestContext) agent.AgentLoopTurnUpdate {
			return agent.AgentLoopTurnUpdate{ModelSpec: nextModel}
		},
	})
	seenModels = nil
	if err := c.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if len(seenModels) != 1 || seenModels[0].Provider != "next-prov" || seenModels[0].ID != "next-id" {
		t.Fatalf("AgentLoopTurnUpdate ModelSpec failed: %+v", seenModels)
	}
}

func TestRegressionGetApiKeyReceivesModelProviderAsIs(t *testing.T) {
	var gotProvider string
	sfn := func(ai.Model, ai.TranscriptContext, *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		return regTextStream("ok", ai.StopStop)
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, ModelSpec: ai.Model{ID: "model-id", Provider: "", API: ai.APIOpenAICompletions},
		GetApiKey: func(p string) string { gotProvider = p; return "k" },
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	if gotProvider != "" {
		t.Fatalf("GetApiKey provider = %q, want empty model.Provider", gotProvider)
	}
}

func TestRegressionConvertToLLMLegacyMessagesPreservesMetadata(t *testing.T) {
	orig := ai.AssistantMessage{
		Role: "assistant", API: ai.APIAnthropicMessages, Provider: "anthropic", Model: "claude",
		Content: []ai.ContentBlock{
			ai.ThinkingContent{Type: "thinking", Thinking: "step", ThinkingSignature: "sig-1"},
			ai.TextBlock("prior"),
		},
		Usage: ai.Usage{Input: 12, Output: 4}, StopReason: ai.StopStop, Timestamp: 12345,
	}
	am := agent.AgentMessageFromAIAssistant(orig)
	var seen []ai.ChatMessage
	sfn := func(_ ai.Model, tc ai.TranscriptContext, _ *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		seen = tc.Messages
		return regTextStream("next", ai.StopStop)
	}
	a := agent.NewAgent(agent.AgentOptions{
		StreamFn: sfn, Model: "m",
		Messages:     []agent.AgentMessage{am},
		ConvertToLLM: func(msgs []agent.AgentMessage) []ai.Message { return agent.DefaultConvertToLLM(msgs) },
	})
	if err := a.Prompt("go"); err != nil {
		t.Fatal(err)
	}
	var found *ai.AssistantMessage
	for _, m := range seen {
		if as, ok := ai.AsAssistant(m); ok {
			cp := *as
			found = &cp
		}
	}
	if found == nil || found.API != ai.APIAnthropicMessages || found.Timestamp != 12345 || found.Provider != "anthropic" || found.Model != "claude" {
		t.Fatalf("converted assistant lost API/timestamp/model: %+v", found)
	}
	if found.Usage.Input != 12 || found.StopReason != ai.StopStop {
		t.Fatalf("converted assistant lost usage/stop: %+v", found)
	}
	hasSig := false
	for _, b := range found.Content {
		switch th := b.(type) {
		case ai.ThinkingContent:
			if th.ThinkingSignature == "sig-1" {
				hasSig = true
			}
		case *ai.ThinkingContent:
			if th != nil && th.ThinkingSignature == "sig-1" {
				hasSig = true
			}
		}
	}
	if !hasSig {
		t.Fatalf("thinking signature lost: %+v", found.Content)
	}
}

func TestRegressionDefaultMaxTurnsRestored(t *testing.T) {
	if agent.DefaultMaxTurns != 200 {
		t.Fatalf("DefaultMaxTurns = %d, want 200", agent.DefaultMaxTurns)
	}
}
