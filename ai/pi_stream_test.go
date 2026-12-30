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

type stubLegacyProvider struct {
	fn func(ctx context.Context, q Request, emit Emit) (Result, error)
}

func (s stubLegacyProvider) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	return s.fn(ctx, q, emit)
}

func TestAssistantEventStreamLifecycleAndIsolation(t *testing.T) {
	s := NewAssistantEventStream()
	partial := AssistantMessage{Role: "assistant", API: APIOpenAICompletions, Provider: "openai", Model: "m", StopReason: "pending"}
	s.Push(StreamEvent{Type: EventStart, Partial: &partial})
	partial.Model = "mutated"
	p2 := AssistantMessage{Role: "assistant", Content: []ContentBlock{TextBlock("hi")}, StopReason: "pending"}
	s.Push(StreamEvent{Type: EventTextDelta, Delta: "hi", Partial: &p2})
	done := AssistantMessage{Role: "assistant", Content: []ContentBlock{TextBlock("hi")}, StopReason: StopStop}
	s.Push(StreamEvent{Type: EventDone, Reason: StopStop, Message: &done, Partial: &done})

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

	errStream := NewAssistantEventStream()
	errPartial := AssistantMessage{Role: "assistant", StopReason: StopError, ErrorMessage: "boom"}
	errStream.Push(StreamEvent{Type: EventError, Reason: StopError, Error: &errPartial, Err: errors.New("boom")})
	msg, err := errStream.Result(context.Background())
	if err == nil || msg.ErrorMessage != "boom" || msg.StopReason != StopError {
		t.Fatalf("expected error result, got %+v %v", msg, err)
	}
}

func TestOpenAIChatPiStreamToolArgumentsAndToolChoice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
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
	tools := []Tool{{Function: Schema{Name: "search", Parameters: map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}}}}}
	var partialArgMaps []map[string]any
	s := Stream(context.Background(), model, Context{SystemPrompt: "sys", Tools: tools, Messages: []ChatMessage{UserMessage{Role: "user", Content: "find"}}},
		StreamOptions{APIKey: "sk", HTTPClient: srv.Client(), ToolChoice: ToolChoiceAuto, Temperature: Float64Ptr(0.3)})
	for ev := range s.Events(context.Background()) {
		if ev.Type == EventToolCallDelta && ev.Partial != nil {
			for _, tc := range ev.Partial.ToolCalls() {
				cp := map[string]any{}
				for k, v := range tc.Arguments {
					cp[k] = v
				}
				partialArgMaps = append(partialArgMaps, cp)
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
	if len(msg.ToolCalls()) != 1 || msg.ToolCalls()[0].Arguments["query"] != "hello world" {
		t.Fatalf("tool calls: %+v", msg.ToolCalls())
	}
	if len(partialArgMaps) < 2 {
		t.Fatalf("expected partial arg updates, got %v", partialArgMaps)
	}
	if msg.Usage.Input != 20 || msg.Usage.CacheRead != 10 || msg.Usage.Output != 12 {
		t.Fatalf("usage: %+v", msg.Usage)
	}
}

func TestOpenAIChatRequestBodyToolChoiceAndThinking(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	model := Model{ID: "m", API: APIOpenAICompletions, Provider: "p", BaseURL: srv.URL, ContextWindow: 10000, MaxTokens: 500, Reasoning: true}
	tools := []Tool{{Type: "function", Function: Schema{Name: "f", Parameters: map[string]any{"type": "object"}}}}
	msg, err := CompleteSimple(context.Background(), model, Context{Tools: tools, Messages: []ChatMessage{UserMessage{Role: "user", Content: "hi"}}},
		SimpleStreamOptions{APIKey: "k", HTTPClient: srv.Client(), ToolChoice: ToolChoiceRequired, Reasoning: ThinkingHigh, Temperature: Float64Ptr(0.7)})
	if err != nil || msg.Text() != "ok" {
		t.Fatalf("CompleteSimple: %+v %v", msg, err)
	}
	if body["tool_choice"] != "required" || body["temperature"] != 0.7 || body["reasoning_effort"] != "high" {
		t.Fatalf("body mismatch: %v", body)
	}
	if _, ok := body["tools"]; !ok {
		t.Fatalf("tools missing: %v", body)
	}
}

func TestAnthropicPiStreamThinkingSignatureAndTool(t *testing.T) {
	var headers http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers = r.Header.Clone()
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

	model := Model{ID: "claude-test", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, Reasoning: true, ContextWindow: 100000, MaxTokens: 4096, Cost: ModelCost{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}}
	msg, err := CompleteSimple(context.Background(), model, Context{Messages: []ChatMessage{UserMessage{Role: "user", Content: "go"}}},
		SimpleStreamOptions{APIKey: "sk-ant-oat01-test", HTTPClient: srv.Client(), Reasoning: ThinkingMedium})
	if err != nil {
		t.Fatalf("anthropic CompleteSimple: %v", err)
	}
	if headers.Get("Authorization") != "Bearer sk-ant-oat01-test" || headers.Get("anthropic-beta") == "" || headers.Get("x-api-key") != "" {
		t.Fatalf("oauth headers mismatch: %v", headers)
	}
	if msg.StopReason != StopToolUse || len(msg.ToolCalls()) != 1 || msg.ToolCalls()[0].Arguments["n"] != float64(42) {
		t.Fatalf("tool call mismatch: %+v", msg.ToolCalls())
	}
	ths := []string{}
	for _, b := range msg.Content {
		if th, ok := b.(*ThinkingContent); ok {
			ths = append(ths, th.Thinking+":"+th.ThinkingSignature)
		}
	}
	if len(ths) == 0 || ths[0] != "reason:sig-abc" {
		t.Fatalf("thinking signature mismatch: %v (%+v)", ths, msg.Content)
	}
	if msg.Usage.CacheRead != 5 || msg.Usage.CacheWrite != 3 {
		t.Fatalf("cache usage: %+v", msg.Usage)
	}
}

func TestTransformMessagesAndHandoff(t *testing.T) {
	src := []ChatMessage{
		SystemMessage{Role: "system", Content: "system prompt"},
		UserMessage{Role: "user", Content: []ContentBlock{TextBlock("look"), NewImageContent("aGk=", "image/png")}},
		AssistantMessage{Role: "assistant", API: APIOpenAICompletions, Provider: "openai", Model: "gpt", StopReason: StopError, ErrorMessage: "failed",
			Content: []ContentBlock{TextBlock("errored turn must be skipped")}},
		AssistantMessage{Role: "assistant", API: APIOpenAICompletions, Provider: "openai", Model: "gpt", StopReason: StopToolUse,
			Content: []ContentBlock{
				ThinkingContent{Type: "thinking", Thinking: "secret thought", ThinkingSignature: "sig"},
				TextContent{Type: "text", Text: "calling", TextSignature: "textsig"},
				NewToolCall("toolu_abc|def ghi", "run", map[string]any{"x": 1}),
			}},
		UserMessage{Role: "user", Content: "next user turn"},
	}
	anthModel := Model{ID: "claude-sonnet-4", API: APIAnthropicMessages, Provider: "anthropic", Input: []string{"text"}}
	out := TransformMessages(src, anthModel)
	// Orphan tool call followed by user message -> synthetic error toolResult inserted before user message.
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
				if tx, ok := b.(*TextContent); ok && tx.TextSignature != "" {
					t.Fatal("cross-provider text signature should be stripped")
				}
				if tc, ok := asToolCall(b); ok {
					if strings.ContainsAny(tc.ID, "| ") {
						t.Fatalf("Anthropic tool ID not normalized: %s", tc.ID)
					}
				}
			}
		}
		if tr, ok := AsToolResult(m); ok && tr.ToolCallID == "" {
			t.Fatal("empty tool result id")
		}
	}
	wantRoles := []string{"system", "user", "assistant", "toolResult", "user"}
	if strings.Join(roles, ",") != strings.Join(wantRoles, ",") {
		t.Fatalf("roles = %v, want %v", roles, wantRoles)
	}
	u0, _ := AsUser(out[1])
	for _, b := range BlocksFromContent(u0.Content) {
		if b.BlockType() == "image" {
			t.Fatal("image should be downgraded for non-vision model")
		}
	}

	h := HandoffContext(Context{SystemPrompt: "sys prompt", Tools: []Tool{{Name: "t"}}, Messages: src[1:]}, anthModel)
	if h.SystemPrompt != "sys prompt" {
		t.Fatalf("handoff system prompt: %q", h.SystemPrompt)
	}
	norm := NormalizeContext(h)
	if sysCount := countSystemMessages(norm.Messages); sysCount != 1 {
		t.Fatalf("expected exactly 1 system message after round-trip, got %d", sysCount)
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

func TestCostCalculationTiersAndCache(t *testing.T) {
	imgRate := 40.0
	m := Model{Cost: ModelCost{
		Input: 2, Output: 8, CacheRead: 0.5, CacheWrite: 2.5, ImageOutput: &imgRate,
		Tiers: []ModelCostTier{{InputTokensAbove: 200, Input: 4, Output: 16, CacheRead: 1, CacheWrite: 5}},
	}}
	// input + cacheRead + cacheWrite = 250 > 200 -> tier rates apply.
	imgTokens := 30
	u := Usage{Input: 100, CacheRead: 50, CacheWrite: 100, CacheWrite1h: 40, Output: 100, ImageOutput: &imgTokens}
	c := CalculateCost(m, &u)
	// longWrite = min(40, 100) = 40, shortWrite = 60.
	wantIn := 4 * 100 / 1e6
	wantOut := (16*70 + 40*30) / 1e6
	wantCR := 1 * 50 / 1e6
	wantCW := (5*60 + 4*2*40) / 1e6
	if !approxEq(c.Input, wantIn) || !approxEq(c.Output, wantOut) || !approxEq(c.CacheRead, wantCR) || !approxEq(c.CacheWrite, wantCW) {
		t.Fatalf("cost breakdown %+v want in=%v out=%v cr=%v cw=%v", c, wantIn, wantOut, wantCR, wantCW)
	}
}

func approxEq(a, b float64) bool {
	d := a - b
	return d < 1e-12 && d > -1e-12
}

func TestThinkingLevelsAndClamp(t *testing.T) {
	disabled := "off"
	nonReasoning := Model{ID: "m", Reasoning: false}
	if got := ClampThinkingLevel(nonReasoning, ThinkingHigh); got != ThinkingOff {
		t.Fatalf("non-reasoning model should clamp to off, got %s", got)
	}
	m := Model{ID: "m", Reasoning: true, ThinkingLevelMap: map[ThinkingLevel]*string{
		ThinkingMinimal: StringPtr("low"), ThinkingXHigh: nil, ThinkingMax: nil, ThinkingOff: &disabled,
	}}
	levels := GetSupportedThinkingLevels(m)
	foundXHigh := false
	for _, l := range levels {
		if l == ThinkingXHigh {
			foundXHigh = true
		}
	}
	if foundXHigh {
		t.Fatalf("xhigh mapped to nil should be unsupported: %v", levels)
	}
}

func TestRegistryCustomProvidersAndFactory(t *testing.T) {
	reg := NewModelRegistry()
	reg.ResetAPIProviders()
	if _, ok := reg.GetAPIProvider(APIOpenAICompletions); !ok {
		t.Fatal("ResetAPIProviders should restore built-in providers")
	}

	customAPI := API("custom-test-api")
	if err := reg.RegisterAPIProvider(APIProvider{
		API: customAPI,
		Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
			s := NewAssistantEventStream()
			go func() {
				msg := AssistantMessage{Role: "assistant", API: m.API, Provider: m.Provider, Model: m.ID, Content: []ContentBlock{TextBlock("from-custom-api")}, StopReason: StopStop}
				s.Push(StreamEvent{Type: EventStart, Partial: &msg})
				s.Push(StreamEvent{Type: EventDone, Reason: StopStop, Message: &msg})
			}()
			return s
		},
	}, "ext-1"); err != nil {
		t.Fatal(err)
	}
	defer reg.UnregisterAPIProviders("ext-1")

	m := Model{ID: "cm", Name: "CM", API: customAPI, Provider: "custom-p", MaxTokens: 100}
	if err := reg.RegisterModel(m); err != nil {
		t.Fatal(err)
	}
	if reg.GetModel("custom-p", "cm") == nil || len(reg.GetModels("custom-p")) != 1 {
		t.Fatal("model lookup failed")
	}
	msg, err := reg.Complete(context.Background(), m, Context{Messages: []ChatMessage{UserMessage{Role: "user", Content: "hi"}}})
	if err != nil || msg.Text() != "from-custom-api" {
		t.Fatalf("custom APIProvider complete: %+v %v", msg, err)
	}

	// Custom legacy Provider via Backend on ProviderRegistration.
	legacyModel := Model{ID: "legacy-1", API: API("legacy-unsupported-api"), Provider: "legacy-provider", MaxTokens: 100}
	reg2 := NewModelRegistry()
	backend := stubLegacyProvider{fn: func(ctx context.Context, q Request, emit Emit) (Result, error) {
		if q.ToolChoice != ToolChoiceAuto || len(q.Tools) != 1 {
			return Result{}, errors.New("tool choice or tools not propagated")
		}
		if emit != nil {
			_ = emit("legacy text")
		}
		return Result{Stop: "stop", Message: Message{Role: "assistant", Content: "legacy text"}}, nil
	}}
	if err := reg2.RegisterProvider(ProviderRegistration{ID: "legacy-provider", Backend: backend, Models: []Model{legacyModel}}, "ext-2"); err != nil {
		t.Fatal(err)
	}
	got, err := reg2.Complete(context.Background(), legacyModel, Context{Tools: []Tool{{Name: "echo"}}, Messages: []ChatMessage{UserMessage{Role: "user", Content: "go"}}},
		StreamOptions{ToolChoice: ToolChoiceAuto})
	if err != nil || got.Text() != "legacy text" || got.StopReason != StopStop {
		t.Fatalf("legacy backend complete: %+v %v", got, err)
	}
	reg2.UnregisterProviders("ext-2")
	if reg2.GetModel("legacy-provider", "legacy-1") != nil {
		t.Fatal("expected provider models removed with UnregisterProviders")
	}

	// Default global registry built-ins.
	if GetModel("openai", "gpt-4o") == nil {
		t.Fatal("expected built-in catalog model openai/gpt-4o")
	}

	for _, api := range []API{APIOpenAICompletions, APIOpenAIResponses, APIAzureOpenAIResponses, APIOpenAICodexResponses, APIAnthropicMessages, APIGoogleGenerativeAI, APIGoogleVertex} {
		args := []any{Chat{URL: "https://example.test/v1", Key: "k"}}
		if api == APIAzureOpenAIResponses {
			args = append(args, "https://example.test/openai/responses")
		}
		p, err := NewProviderForAPI(api, args...)
		if err != nil || p == nil {
			t.Fatalf("NewProviderForAPI(%s): %v", api, err)
		}
	}
	if _, err := NewProviderForAPI(APIBedrockConverseStream, Chat{}); err == nil {
		t.Fatal("expected error for unsupported API in factory")
	}

	// Concurrency smoke test on registry reads.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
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
