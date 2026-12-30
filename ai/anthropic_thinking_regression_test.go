package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNativeAnthropicThinkingOrderAndSignatureRoundTrip(t *testing.T) {
	bodyCh := make(chan map[string]any, 2)
	call := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyCh <- body
		call++
		if call == 1 {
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
				`{"type":"content_block_start","index":3,"content_block":{"type":"text","text":"answer done"}}`,
				`{"type":"content_block_stop","index":3}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":10}}`,
				`{"type":"message_stop"}`,
			)
			return
		}
		writeWireSSE(w,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
			`{"type":"message_stop"}`,
		)
	}))
	defer srv.Close()

	m := Model{ID: "claude-x", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, MaxTokens: 4096, ContextWindow: 100000, Reasoning: true}
	msg1, err := Complete(m, TranscriptContext{Messages: []ChatMessage{NewUserMessage("hi")}}, StreamOptions{APIKey: "key", HTTPClient: srv.Client()})
	if err != nil || msg1.Text() != "answer done" {
		t.Fatalf("turn 1: %+v %v", msg1, err)
	}
	<-bodyCh
	if _, err := Complete(m, TranscriptContext{Messages: []ChatMessage{NewUserMessage("hi"), msg1, NewUserMessage("continue")}}, StreamOptions{APIKey: "key", HTTPClient: srv.Client()}); err != nil {
		t.Fatal(err)
	}
	assertOrderedAnthropicThinkingBlocks(t, <-bodyCh, []map[string]any{
		{"type": "thinking", "thinking": "initial thought", "signature": "sig-1a+1b"},
		{"type": "redacted_thinking", "data": "opaque-data"},
		{"type": "thinking", "thinking": "second thought", "signature": "start-sig+tail"},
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
		if w["type"] == "redacted_thinking" {
			if _, hasThinking := got["thinking"]; hasThinking {
				t.Fatalf("redacted block %d should only carry type and data: %+v", i, got)
			}
		}
	}
}
