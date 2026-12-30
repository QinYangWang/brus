package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestLegacyAnthropicThinkingBlocksRoundTrip(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		writeWireSSE(w,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"initial "}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"thought"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-1a"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"+1b"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"opaque-data"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"thinking","thinking":"second thought","signature":"start-sig"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"signature_delta","signature":"+tail"}}`,
			`{"type":"content_block_stop","index":2}`,
			`{"type":"content_block_start","index":3,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":3,"delta":{"type":"text_delta","text":"answer done"}}`,
			`{"type":"content_block_stop","index":3}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":10}}`,
			`{"type":"message_stop"}`,
		)
	}))
	defer srv.Close()

	p := Anthropic{Chat: Chat{URL: srv.URL, Key: "api-key", Client: srv.Client()}}
	res, err := p.Stream(context.Background(), Request{
		Model:    "claude-x",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantBlocks := []ThinkingContent{
		{Type: "thinking", Thinking: "initial thought", ThinkingSignature: "sig-1a+1b"},
		{Type: "thinking", Redacted: true, ThinkingSignature: "opaque-data"},
		{Type: "thinking", Thinking: "second thought", ThinkingSignature: "start-sig+tail"},
	}
	if res.Message.Content != "answer done" {
		t.Fatalf("unexpected content %q", res.Message.Content)
	}
	if res.Message.Reasoning != "initial thoughtsecond thought" {
		t.Fatalf("unexpected compatibility reasoning %q", res.Message.Reasoning)
	}
	if res.Message.ReasoningSignature != "sig-1a+1b" {
		t.Fatalf("ReasoningSignature concatenated distinct blocks or lost block signature: %q", res.Message.ReasoningSignature)
	}
	if !reflect.DeepEqual(res.Message.ThinkingBlocks, wantBlocks) {
		t.Fatalf("ThinkingBlocks mismatch:\n got: %#v\nwant: %#v", res.Message.ThinkingBlocks, wantBlocks)
	}

	if _, err := p.Stream(context.Background(), Request{
		Model: "claude-x",
		Messages: []Message{
			{Role: "user", Content: "hi"},
			res.Message,
			{Role: "user", Content: "continue"},
		},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("expected 2 request bodies, got %d", len(bodies))
	}
	assertOrderedAnthropicThinkingBlocks(t, bodies[1], []map[string]any{
		{"type": "thinking", "thinking": "initial thought", "signature": "sig-1a+1b"},
		{"type": "redacted_thinking", "data": "opaque-data"},
		{"type": "thinking", "thinking": "second thought", "signature": "start-sig+tail"},
	})

	converted := ToLegacyMessages(FromLegacyMessages([]Message{res.Message}))
	if len(converted) != 1 {
		t.Fatalf("expected one converted message, got %d", len(converted))
	}
	body, err := (Chat{}).buildGenerateBody(Request{Model: "claude-x", Messages: converted}, true)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	assertOrderedAnthropicThinkingBlocks(t, decoded, []map[string]any{
		{"type": "thinking", "thinking": "initial thought", "signature": "sig-1a+1b"},
		{"type": "redacted_thinking", "data": "opaque-data"},
		{"type": "thinking", "thinking": "second thought", "signature": "start-sig+tail"},
	})
}

func TestNativeAnthropicThinkingBlocksRoundTrip(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeWireSSE(w,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
		)
	}))
	defer srv.Close()

	m := Model{ID: "claude-x", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, MaxTokens: 1024, ContextWindow: 10000}
	prior := AssistantMessage{
		Role: "assistant", API: m.API, Provider: m.Provider, Model: m.ID, StopReason: StopStop,
		Content: []ContentBlock{
			&ThinkingContent{Type: "thinking", Thinking: "one", ThinkingSignature: "sig-one"},
			&ThinkingContent{Type: "thinking", Redacted: true, ThinkingSignature: "redacted-payload"},
			&ThinkingContent{Type: "thinking", Thinking: "two", ThinkingSignature: "sig-two"},
			TextBlock("reply"),
		},
	}
	if _, err := Complete(context.Background(), m, Context{Messages: []ChatMessage{
		UserMessage{Role: "user", Content: "hi"},
		prior,
		UserMessage{Role: "user", Content: "again"},
	}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()}); err != nil {
		t.Fatal(err)
	}
	assertOrderedAnthropicThinkingBlocks(t, body, []map[string]any{
		{"type": "thinking", "thinking": "one", "signature": "sig-one"},
		{"type": "redacted_thinking", "data": "redacted-payload"},
		{"type": "thinking", "thinking": "two", "signature": "sig-two"},
	})
}

func assertOrderedAnthropicThinkingBlocks(t *testing.T, body map[string]any, want []map[string]any) {
	t.Helper()
	messages := wireObjectList(t, body["messages"])
	var blocks []map[string]any
	for _, msg := range messages {
		if msg["role"] == "assistant" {
			blocks = wireObjectList(t, msg["content"])
			break
		}
	}
	if len(blocks) < len(want) {
		t.Fatalf("expected at least %d thinking blocks, got %+v", len(want), blocks)
	}
	for i, w := range want {
		got := blocks[i]
		for k, v := range w {
			if got[k] != v {
				t.Fatalf("block %d field %s = %#v, want %#v (block=%+v)", i, k, got[k], v, got)
			}
		}
		if w["type"] == "thinking" {
			if _, hasData := got["data"]; hasData {
				t.Fatalf("thinking block %d unexpectedly has data: %+v", i, got)
			}
		} else if w["type"] == "redacted_thinking" {
			if _, hasThinking := got["thinking"]; hasThinking {
				t.Fatalf("redacted block %d should only carry type and data: %+v", i, got)
			}
		}
	}
}

type bridgeThinkingProvider struct{ msg Message }

func (p bridgeThinkingProvider) Stream(_ context.Context, req Request, emit Emit) (Result, error) {
	if p.msg.Reasoning != "" && req.Progress != nil {
		_ = req.Progress(p.msg.Reasoning)
	}
	_ = emit(p.msg.Content)
	return Result{Message: p.msg, Stop: "stop"}, nil
}

func TestLegacyBridgePreservesThinkingBlocks(t *testing.T) {
	th := []ThinkingContent{
		{Type: "thinking", Redacted: true, ThinkingSignature: "opaque-blob"},
		{Type: "thinking", Thinking: "p1", ThinkingSignature: "SIG_A"},
		{Type: "thinking", Thinking: "p2", ThinkingSignature: "SIG_B"},
	}
	backend := bridgeThinkingProvider{msg: Message{Role: "assistant", Content: "ok", Reasoning: "p1p2", ReasoningSignature: "SIG_A", ThinkingBlocks: th}}
	model := Model{Provider: "custom", ID: "m1", API: APIAnthropicMessages}
	stream := streamFromLegacyProvider(model, TranscriptContext{}, StreamOptions{}, backend, false)
	var msg *AssistantMessage
	for ev := range stream.Events(context.Background()) {
		if ev.Type == EventDone {
			msg = ev.Message
		}
	}
	if msg == nil {
		t.Fatal("no done message")
	}
	got, err := json.Marshal(msg.Content)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"thinking","thinking":"","thinkingSignature":"opaque-blob","redacted":true},{"type":"thinking","thinking":"p1","thinkingSignature":"SIG_A"},{"type":"thinking","thinking":"p2","thinkingSignature":"SIG_B"},{"type":"text","text":"ok"}]`
	if string(got) != want {
		t.Fatalf("bridge content mismatch:\n got: %s\nwant: %s", got, want)
	}
}
