package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type testContextKey struct{}

func TestAssistantEventStreamLifecycleAndIsolation(t *testing.T) {
	s := NewAssistantEventStream()
	partial := AssistantMessage{Role: "assistant", API: APIOpenAICompletions, Provider: "openai", Model: "m", StopReason: StopPending}
	s.Push(StreamEvent{Type: EventStart, Partial: &partial})
	partial.Model = "mutated"
	p2 := AssistantMessage{Role: "assistant", Content: []ContentBlock{TextBlock("hi")}, StopReason: StopPending}
	s.Push(StreamEvent{Type: EventTextDelta, Delta: "hi", Partial: &p2})
	done := AssistantMessage{Role: "assistant", Content: []ContentBlock{TextBlock("hi")}, StopReason: StopStop}
	s.Push(StreamEvent{Type: EventDone, Reason: StopStop, Message: &done})

	ev1, err := s.Next(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ev1.Partial.Model != "m" {
		t.Fatalf("partial snapshot mutated: %s", ev1.Partial.Model)
	}
	ev2, _ := s.Next(context.Background())
	ev2.Partial.Content[0].(*TextContent).Text = "changed"
	final, err := s.Result(context.Background())
	if err != nil || final.Text() != "hi" || final.StopReason != StopStop {
		t.Fatalf("result: %+v %v", final, err)
	}
}

func TestNewImmediateAssistantStreamAndStreamFunc(t *testing.T) {
	doneMsg := AssistantMessage{Role: "assistant", Content: []ContentBlock{TextBlock("ready")}, StopReason: StopStop}
	okStream := NewImmediateAssistantStream(doneMsg, nil)
	ev, err := okStream.Next(context.Background())
	if err != nil || ev.Type != EventDone {
		t.Fatalf("done event: %+v %v", ev, err)
	}
	got, err := okStream.Result()
	if err != nil || got.Text() != "ready" {
		t.Fatalf("done result: %+v %v", got, err)
	}

	failMsg := AssistantMessage{Role: "assistant", Content: []ContentBlock{TextBlock("partial")}, StopReason: StopError}
	failStream := NewImmediateAssistantStream(failMsg, errors.New("boom"))
	got, err = failStream.Result()
	if err == nil || err.Error() != "boom" || got.Text() != "partial" {
		t.Fatalf("error result must preserve message: %+v %v", got, err)
	}

	provider := APIProvider{
		API: API("immediate-api"),
		Stream: func(m Model, _ TranscriptContext, opts StreamOptions) *AssistantEventStream {
			if opts.Context == nil || opts.Context.Value(testContextKey{}) != "ctx-value" {
				return NewImmediateAssistantStream(AssistantMessage{}, errors.New("context not propagated"))
			}
			return NewImmediateAssistantStream(AssistantMessage{Role: "assistant", Content: []ContentBlock{TextBlock("wrapped")}}, nil)
		},
	}
	r := NewModelRegistry()
	if err := r.RegisterAPIProvider(provider); err != nil {
		t.Fatal(err)
	}
	m := Model{ID: "m", API: provider.API, Provider: "p"}
	var fn StreamFunc = func(ctx context.Context, model Model, transcript TranscriptContext, options StreamOptions) *AssistantEventStream {
		options.Context = ctx
		return r.Stream(model, transcript, options)
	}
	ctx := context.WithValue(context.Background(), testContextKey{}, "ctx-value")
	msg, err := fn(ctx, m, TranscriptContext{}, StreamOptions{}).Result(ctx)
	if err != nil || msg.Text() != "wrapped" {
		t.Fatalf("StreamFunc wrapper: %+v %v", msg, err)
	}
}

func TestOpenAIChatNativeStreamAndTypedCalls(t *testing.T) {
	bodyCh := make(chan map[string]any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyCh <- body
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"model\":\"gpt-test\",\"choices\":[{\"delta\":{\"reasoning_content\":\"hmm\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"model\":\"gpt-test\",\"choices\":[{\"delta\":{\"content\":\"Using tool\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"model\":\"gpt-test\",\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"search\",\"arguments\":\"{\\\"query\\\":\"}}]}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"model\":\"gpt-test\",\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"hello world\\\"}\"}}]}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"model\":\"gpt-test\",\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":30,\"completion_tokens\":12,\"total_tokens\":42,\"prompt_tokens_details\":{\"cached_tokens\":10}}}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	model := Model{
		ID: "gpt-test", Name: "GPT", API: APIOpenAICompletions, Provider: "openai", BaseURL: srv.URL + "/v1",
		Reasoning: true, ContextWindow: 32000, MaxTokens: 1024,
		Cost: ModelCost{Input: 2, Output: 8, CacheRead: 0.5},
	}
	tools := []Tool{{Name: "search", Parameters: map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}}}}
	tc := NormalizeContext(Context{SystemPrompt: "sys", Tools: tools, Messages: []ChatMessage{NewUserMessage("find")}})
	s := Stream(model, tc, StreamOptions{APIKey: "sk", HTTPClient: srv.Client(), ToolChoice: ToolChoiceAuto, Temperature: Float64Ptr(0.3)})
	var partialArgMaps []map[string]any
	for ev := range s.Events(context.Background()) {
		if ev.Type == EventToolCallDelta && ev.Partial != nil {
			for _, call := range ev.Partial.ToolCalls() {
				partialArgMaps = append(partialArgMaps, call.Arguments)
			}
		}
	}
	msg, err := s.Result()
	if err != nil {
		t.Fatalf("Result: %v", err)
	}
	if msg.Text() != "Using tool" || msg.StopReason != StopToolUse || msg.ResponseModel != "gpt-test" {
		t.Fatalf("unexpected msg: %+v", msg)
	}
	if len(msg.ToolCalls()) != 1 || msg.ToolCalls()[0].Arguments["query"] != "hello world" || len(partialArgMaps) < 2 {
		t.Fatalf("tool calls: %+v partials=%v", msg.ToolCalls(), partialArgMaps)
	}
	if msg.Usage.Input != 20 || msg.Usage.CacheRead != 10 || msg.Usage.Output != 12 {
		t.Fatalf("usage: %+v", msg.Usage)
	}
	firstBody := <-bodyCh
	wireTools := firstBody["tools"].([]any)
	firstTool := wireTools[0].(map[string]any)
	fnObj := firstTool["function"].(map[string]any)
	if firstTool["type"] != "function" || fnObj["name"] != "search" {
		t.Fatalf("native tool wire format: %+v", firstTool)
	}

	model.BaseURL = srv.URL
	got, err := CompleteSimple(model, tc, SimpleStreamOptions{APIKey: "k", HTTPClient: srv.Client(), ToolChoice: ToolChoiceRequired, ThinkingLevel: ThinkingHigh, Temperature: Float64Ptr(0.7)})
	if err != nil || got.Text() != "Using tool" {
		t.Fatalf("CompleteSimple: %+v %v", got, err)
	}
	simpleBody := <-bodyCh
	if simpleBody["tool_choice"] != "required" || simpleBody["temperature"] != 0.7 || simpleBody["reasoning_effort"] != "high" || simpleBody["max_completion_tokens"] != float64(1024) {
		t.Fatalf("simple body mismatch: %v", simpleBody)
	}
}

func TestChatKimiNativeWireCompat(t *testing.T) {
	bodyCh := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyCh <- body
		writeWireSSE(w, `{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	model := Model{ID: "kimi-k3.2-flash", API: APIOpenAICompletions, Provider: "kimi", BaseURL: srv.URL, MaxTokens: 4096, ContextWindow: 100000, Reasoning: true}
	msgs := []ChatMessage{
		AssistantMessage{Role: "assistant", API: model.API, Provider: model.Provider, Model: model.ID, StopReason: StopToolUse,
			Content: []ContentBlock{NewToolCall("c1", "read", map[string]any{"path": "a.go"})}},
		NewUserMessage("继续"),
	}
	_, err := Complete(model, TranscriptContext{Messages: msgs}, StreamOptions{ThinkingLevel: ThinkingMedium, HTTPClient: srv.Client(), APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	body := <-bodyCh
	if _, ok := body["reasoning_effort"]; ok {
		t.Fatalf("Kimi medium default effort must be omitted: %v", body)
	}
	if body["max_tokens"] != float64(4096) {
		t.Fatalf("Kimi max_tokens missing: %v", body)
	}
	wireMsgs := body["messages"].([]any)
	if len(wireMsgs) != 3 {
		t.Fatalf("expected assistant, synthetic result, user: %+v", wireMsgs)
	}
	assistant := wireMsgs[0].(map[string]any)
	if _, ok := assistant["reasoning_content"]; !ok {
		t.Fatalf("Kimi assistant must carry reasoning_content: %+v", assistant)
	}
	synth := wireMsgs[1].(map[string]any)
	if synth["role"] != "tool" || synth["tool_call_id"] != "c1" || synth["content"] != "No result provided" {
		t.Fatalf("synthetic tool result: %+v", synth)
	}
}

func TestAnthropicNativeThinkingSignatureAndTool(t *testing.T) {
	headerCh := make(chan http.Header, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headerCh <- r.Header.Clone()
		w.Header().Set("Content-Type", "text/event-stream")
		events := []string{
			`{"type":"message_start","message":{"usage":{"input_tokens":25,"cache_creation_input_tokens":3,"cache_read_input_tokens":5}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"reason"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-abc"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"act","input":{}}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"n\":"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"42}"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":14}}`,
			`{"type":"message_stop"}`,
		}
		for _, e := range events {
			_, _ = io.WriteString(w, "data: "+e+"\n\n")
		}
	}))
	defer srv.Close()

	model := Model{ID: "claude-test", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, Reasoning: true, ContextWindow: 100000, MaxTokens: 4096}
	msg, err := CompleteSimple(model, NormalizeContext(Context{Messages: []ChatMessage{NewUserMessage("go")}}),
		SimpleStreamOptions{APIKey: "oauth:sk-ant-oat01-test", HTTPClient: srv.Client(), ThinkingLevel: ThinkingMedium})
	headers := <-headerCh
	if err != nil {
		t.Fatalf("anthropic CompleteSimple: %v", err)
	}
	if headers.Get("Authorization") != "Bearer sk-ant-oat01-test" || headers.Get("anthropic-beta") == "" || headers.Get("x-api-key") != "" {
		t.Fatalf("oauth headers mismatch: %v", headers)
	}
	if msg.StopReason != StopToolUse || len(msg.ToolCalls()) != 1 || msg.ToolCalls()[0].Arguments["n"] != float64(42) {
		t.Fatalf("tool call mismatch: %+v", msg.ToolCalls())
	}
	var found bool
	for _, b := range msg.Content {
		if th, ok := asThinking(b); ok && th.Thinking == "reason" && th.ThinkingSignature == "sig-abc" {
			found = true
		}
	}
	if !found {
		t.Fatalf("thinking signature mismatch: %+v", msg.Content)
	}
	if msg.Usage.CacheRead != 5 || msg.Usage.CacheWrite != 3 {
		t.Fatalf("cache usage: %+v", msg.Usage)
	}
}

func TestTransformMessagesAndHandoff(t *testing.T) {
	src := []ChatMessage{
		SystemMessage{Role: "system", Content: "system prompt"},
		NewUserMessage("look", NewImageContent("aGk=", "image/png")),
		AssistantMessage{Role: "assistant", API: APIOpenAICompletions, Provider: "openai", Model: "gpt", StopReason: StopError,
			Content: []ContentBlock{TextBlock("errored turn must be skipped")}},
		AssistantMessage{Role: "assistant", API: APIOpenAICompletions, Provider: "openai", Model: "gpt", StopReason: StopToolUse,
			Content: []ContentBlock{
				ThinkingContent{Type: "thinking", Thinking: "secret thought", ThinkingSignature: "sig"},
				TextContent{Type: "text", Text: "calling", TextSignature: "textsig"},
				NewToolCall("toolu_abc|def ghi", "run", map[string]any{"x": 1}),
			}},
		NewUserMessage("next user turn"),
	}
	anthModel := Model{ID: "claude-sonnet-4", API: APIAnthropicMessages, Provider: "anthropic", Input: []string{"text"}}
	out := TransformMessages(src, anthModel)
	var roles []string
	for _, m := range out {
		roles = append(roles, m.GetRole())
		if am, ok := AsAssistant(m); ok {
			if am.StopReason == StopError {
				t.Fatal("errored assistant should be skipped")
			}
			for _, b := range am.Content {
				if b.BlockType() == "thinking" {
					t.Fatal("cross-provider thinking should be stripped")
				}
				if tc, ok := asToolCall(b); ok && strings.ContainsAny(tc.ID, "| ") {
					t.Fatalf("Anthropic tool ID not normalized: %s", tc.ID)
				}
			}
		}
	}
	wantRoles := []string{"system", "user", "assistant", "toolResult", "user"}
	if strings.Join(roles, ",") != strings.Join(wantRoles, ",") {
		t.Fatalf("roles = %v, want %v", roles, wantRoles)
	}
	u0, _ := AsUser(out[1])
	for _, b := range u0.Content {
		if b.BlockType() == "image" {
			t.Fatal("image should be downgraded for non-vision model")
		}
	}
	if MessageText(u0) == "look" {
		t.Fatalf("expected image placeholder text, got %q", MessageText(u0))
	}

	h := HandoffContext(Context{SystemPrompt: "sys prompt", Tools: []Tool{{Name: "t"}}, Messages: src[1:]}, anthModel)
	if h.SystemPrompt != "sys prompt" {
		t.Fatalf("handoff system prompt: %q", h.SystemPrompt)
	}
	if countSystemMessages(NormalizeContext(h).Messages) != 1 {
		t.Fatal("expected one normalized system message")
	}
}

func countSystemMessages(msgs []ChatMessage) int {
	n := 0
	for _, m := range msgs {
		if m != nil && m.GetRole() == "system" {
			n++
		}
	}
	return n
}

func TestMessageSerializationAndHelpers(t *testing.T) {
	input := `[
		{"role":"system","content":"sys"},
		{"role":"user","content":"hello"},
		{"role":"user","content":[{"type":"text","text":"world"},{"type":"image","data":"AA==","mimeType":"image/png"}]},
		{"role":"assistant","content":[{"type":"text","text":"hi"}],"api":"openai-completions","provider":"p","model":"m"},
		{"role":"toolResult","toolCallId":"c1","toolName":"f","content":"done"}
	]`
	msgs, err := UnmarshalMessages([]byte(input))
	if err != nil || len(msgs) != 5 {
		t.Fatalf("UnmarshalMessages: %v", err)
	}
	u1 := msgs[1].(UserMessage)
	if u1.Text() != "hello" || MessageText(msgs[1]) != "hello" {
		t.Fatalf("string user content decode: %+v", u1)
	}
	if MessageText(msgs[2]) != "world" || MessageText((*UserMessage)(nil)) != "" || MessageText(nil) != "" {
		t.Fatalf("MessageText: %q", MessageText(msgs[2]))
	}
	for _, tc := range []struct {
		msg  ChatMessage
		role string
	}{
		{SystemMessage{Content: "s"}, "system"},
		{NewUserMessage("u"), "user"},
		{AssistantMessage{Content: []ContentBlock{TextBlock("a")}}, "assistant"},
		{ToolResultMessage{ToolCallID: "id", Content: []ContentBlock{TextBlock("t")}}, "toolResult"},
	} {
		data, err := MarshalMessage(tc.msg)
		if err != nil {
			t.Fatal(err)
		}
		round, err := UnmarshalMessage(data)
		if err != nil || round.GetRole() != tc.role || MessageText(round) == "" {
			t.Fatalf("roundtrip %s: %+v %v (%s)", tc.role, round, err, data)
		}
	}
	all, err := MarshalMessages(msgs)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := UnmarshalMessages(all); err != nil || len(again) != len(msgs) {
		t.Fatalf("MarshalMessages roundtrip: %v", err)
	}
	if ImageURL("image/png", "aGk=") != "data:image/png;base64,aGk=" || (ToolCall{}).RawArguments() != "{}" {
		t.Fatal("URL or RawArguments helper mismatch")
	}
	rawTC, _ := json.Marshal(NewToolCall("id", "n", map[string]any{"x": 1}))
	var decoded ToolCall
	if json.Unmarshal(rawTC, &decoded) != nil || decoded.RawArguments() != `{"x":1}` {
		t.Fatalf("ToolCall JSON roundtrip: %s", rawTC)
	}
}

func TestRegistryTypedProvidersAndConcurrency(t *testing.T) {
	reg := NewModelRegistry()
	customAPI := API("custom-test-api")
	if err := reg.RegisterAPIProvider(APIProvider{
		API: customAPI,
		Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
			return NewImmediateAssistantStream(AssistantMessage{Role: "assistant", API: m.API, Provider: m.Provider, Model: m.ID, Content: []ContentBlock{TextBlock("from-custom-api")}}, nil)
		},
	}); err != nil {
		t.Fatal(err)
	}
	m := Model{ID: "cm", Name: "CM", API: customAPI, Provider: "custom-p", MaxTokens: 100}
	if err := reg.RegisterProviderSource(ProviderRegistration{
		ID: "custom-p", BaseURL: "https://example.test", Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
			return NewImmediateAssistantStream(AssistantMessage{Role: "assistant", Content: []ContentBlock{TextBlock("provider-stream")}}, nil)
		}, Models: []Model{m},
	}, "ext-1"); err != nil {
		t.Fatal(err)
	}
	got, err := reg.Complete(m, TranscriptContext{}, StreamOptions{})
	if err != nil || got.Text() != "provider-stream" {
		t.Fatalf("custom provider stream: %+v %v", got, err)
	}
	m2 := m
	m2.Provider = "custom-api-only"
	if err := reg.RegisterModel(m2); err != nil {
		t.Fatal(err)
	}
	got, err = reg.CompleteSimple(m2, TranscriptContext{}, SimpleStreamOptions{})
	if err != nil || got.Text() != "from-custom-api" {
		t.Fatalf("custom API provider: %+v %v", got, err)
	}

	abortAPI := API("abort-api")
	_ = reg.RegisterAPIProvider(APIProvider{
		API: abortAPI,
		Stream: func(m Model, tc TranscriptContext, opts StreamOptions) *AssistantEventStream {
			return NewImmediateAssistantStream(AssistantMessage{Role: "assistant", StopReason: StopAborted, Content: []ContentBlock{TextBlock("partial")}}, opts.Context.Err())
		},
	})
	abortedModel := Model{ID: "abort", API: abortAPI, Provider: "abort-provider"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	abortedMsg, err := reg.Complete(abortedModel, TranscriptContext{}, StreamOptions{Context: ctx})
	if err == nil || abortedMsg.Text() != "partial" || abortedMsg.StopReason != StopAborted {
		t.Fatalf("canceled Complete must preserve message: %+v %v", abortedMsg, err)
	}
	doneAbortAPI := API("done-abort-api")
	_ = reg.RegisterAPIProvider(APIProvider{
		API: doneAbortAPI,
		Stream: func(m Model, tc TranscriptContext, opts StreamOptions) *AssistantEventStream {
			return NewImmediateAssistantStream(AssistantMessage{Role: "assistant", StopReason: StopError, ErrorMessage: "failed", Content: []ContentBlock{TextBlock("partial-error")}}, nil)
		},
	})
	errMsg, err := reg.Complete(Model{ID: "e", API: doneAbortAPI, Provider: "p"}, TranscriptContext{}, StreamOptions{})
	if err == nil || errMsg.Text() != "partial-error" {
		t.Fatalf("StopError EventDone must return error and message: %+v %v", errMsg, err)
	}
	reg.UnregisterProviders("ext-1")
	if reg.GetModel("custom-p", "cm") != nil {
		t.Fatal("provider models not removed")
	}
	if GetModel("openai", "gpt-4o") == nil {
		t.Fatal("expected built-in model")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = reg.GetModels()
				_, _ = reg.GetAPIProvider(customAPI)
			}
		}()
	}
	wg.Wait()
}

func TestCostCalculationTiersAndThinkingLevels(t *testing.T) {
	imgRate := 40.0
	m := Model{Cost: ModelCost{
		Input: 2, Output: 8, CacheRead: 0.5, CacheWrite: 2.5, ImageOutput: &imgRate,
		Tiers: []ModelCostTier{{InputTokensAbove: 200, Input: 4, Output: 16, CacheRead: 1, CacheWrite: 5}},
	}}
	imgTokens := 30
	u := Usage{Input: 100, CacheRead: 50, CacheWrite: 100, CacheWrite1h: 40, Output: 100, ImageOutput: &imgTokens}
	c := CalculateCost(m, &u)
	wantTotal := 4*100/1e6 + (16*70+40*30)/1e6 + 1*50/1e6 + (5*60+4*2*40)/1e6
	if diff := c.Total - wantTotal; diff > 1e-12 || diff < -1e-12 {
		t.Fatalf("cost breakdown: %+v", c)
	}
	reasoningModel := Model{ID: "m", Reasoning: true, ThinkingLevelMap: map[ThinkingLevel]*string{ThinkingXHigh: nil}}
	for _, level := range GetSupportedThinkingLevels(reasoningModel) {
		if level == ThinkingXHigh {
			t.Fatal("nil mapped xhigh should be unsupported")
		}
	}
}
