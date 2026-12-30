package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderFormats(t *testing.T) {
	for kind, stream := range map[string]string{
		"responses": `data: {"type":"response.output_text.delta","delta":"ok"}
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":3,"output_tokens":2,"input_tokens_details":{"cached_tokens":2}},"output":[{"type":"function_call","call_id":"a","name":"read","arguments":"{}"}]}}
`,
		"anthropic": `data: {"type":"message_start","message":{"usage":{"input_tokens":3,"cache_read_input_tokens":2}}}
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"ok"}}
data: {"type":"content_block_start","content_block":{"type":"tool_use","id":"a","name":"read","input":{}}}
data: {"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{}"}}
data: {"type":"content_block_stop"}
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":2}}
data: {"type":"message_stop"}
`} {
		t.Run(kind, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body object
				if json.NewDecoder(r.Body).Decode(&body) != nil || body["model"] != "test" {
					t.Error("bad body")
				}
				if field := map[string]string{"anthropic": "max_tokens", "responses": "max_output_tokens"}[kind]; body[field] != float64(1024) {
					t.Errorf("missing output cap %s", field)
				}
				if kind == "anthropic" {
					if r.Header.Get("x-api-key") != "key" || body["messages"] == nil {
						t.Error("bad messages")
					}
					sys, ok := body["system"].([]any)
					if !ok || len(sys) != 2 {
						t.Errorf("expected 2 system blocks, got %#v", body["system"])
					} else {
						last := sys[1].(map[string]any)
						if last["cache_control"] == nil {
							t.Errorf("expected cache_control on last system block: %#v", last)
						}
					}
					msgs := body["messages"].([]any)
					firstContent := msgs[0].(map[string]any)["content"].([]any)
					if firstContent[len(firstContent)-1].(map[string]any)["cache_control"] == nil {
						t.Errorf("expected cache_control on anchored message: %#v", msgs[0])
					}
				}
				if kind == "responses" {
					if r.Header.Get("Authorization") != "Bearer key" || body["input"] == nil {
						t.Error("bad input")
					}
					if body["prompt_cache_key"] != "ws:1" {
						t.Errorf("expected prompt_cache_key=ws:1, got %#v", body["prompt_cache_key"])
					}
				}
				fmt.Fprint(w, stream)
			}))
			defer server.Close()
			chat := Chat{URL: server.URL, Key: "key", Rate: Rate{Input: 1, Output: 1}}
			var p Provider = Responses{chat}
			if kind == "anthropic" {
				p = Anthropic{chat}
			}
			var text strings.Builder
			req := Request{
				Model:           "test",
				MaxOutputTokens: 1024,
				CacheKey:        "ws:1",
				CacheAnchors:    []int{2},
				Messages: []Message{
					{Role: "system", Content: "global"},
					{Role: "system", Content: "workspace"},
					{Role: "user", Content: "Hello", Images: []Image{{"image/png", "AA=="}}},
				},
			}
			result, e := p.Stream(t.Context(), req, func(s string) error { text.WriteString(s); return nil })
			if e != nil || result.Tokens != 5 || result.Usage.CachedInput != 2 || result.Usage.CostUSD != 0.000005 || text.String() != "ok" || len(result.Message.Calls) != 1 || result.Message.Calls[0].Function.Name != "read" {
				t.Fatal(result, e)
			}
		})
	}
}

func TestProviderMultimodalToolResults(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "look"},
		{Role: "assistant", Calls: []Call{{ID: "c1", Type: "function", Function: Function{Name: "computer_screenshot", Arguments: "{}"}}}},
		{Role: "tool", CallID: "c1", Content: `{"ok":true}`, Images: []Image{{MediaType: "image/jpeg", Base64: "AA=="}}},
		{Role: "tool", CallID: "c2", Content: "plain"},
	}
	t.Run("anthropic", func(t *testing.T) {
		var got object
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `data: {"type":"message_start","message":{"usage":{"input_tokens":1}}}
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"done"}}
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}
data: {"type":"message_stop"}
`)
		}))
		defer server.Close()
		p := Anthropic{Chat: Chat{URL: server.URL, Key: "k"}}
		if _, err := p.Stream(t.Context(), Request{Model: "claude", Messages: msgs}, func(string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		items := got["messages"].([]any)
		toolResults := items[2].(map[string]any)["content"].([]any)
		if len(toolResults) != 2 {
			t.Fatalf("expected consecutive tool results in one user message, got %+v", toolResults)
		}
		blocks := toolResults[0].(map[string]any)["content"].([]any)
		if len(blocks) != 2 || blocks[0].(map[string]any)["type"] != "text" || blocks[1].(map[string]any)["type"] != "image" {
			t.Fatalf("unexpected anthropic tool_result blocks: %+v", blocks)
		}
		plain := toolResults[1].(map[string]any)
		if plain["content"] != "plain" {
			t.Fatalf("expected plain string content, got %#v", plain["content"])
		}
	})
	t.Run("responses", func(t *testing.T) {
		var got object
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `data: {"type":"response.output_text.delta","delta":"done"}
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":1,"output_tokens":1},"output":[]}}
`)
		}))
		defer server.Close()
		p := Responses{Chat: Chat{URL: server.URL, Key: "k"}}
		if _, err := p.Stream(t.Context(), Request{Model: "gpt", Messages: msgs}, func(string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		items := got["input"].([]any)
		rich := items[2].(map[string]any)["output"].([]any)
		if len(rich) != 2 || rich[0].(map[string]any)["type"] != "input_text" || rich[1].(map[string]any)["image_url"] != "data:image/jpeg;base64,AA==" {
			t.Fatalf("unexpected responses function_call_output: %+v", rich)
		}
		plain := items[3].(map[string]any)["output"]
		if plain != "plain" {
			t.Fatalf("expected plain string output, got %#v", plain)
		}
	})
}

func TestAnthropicLengthStop(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `data: {"type":"message_start","message":{"usage":{"input_tokens":2}}}
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"partial"}}
data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":3}}
data: {"type":"message_stop"}
`)
	}))
	defer server.Close()
	p := Anthropic{Chat: Chat{URL: server.URL, Key: "k"}}
	r, err := p.Stream(t.Context(), Request{Model: "claude", Messages: []Message{{Role: "user", Content: "go"}}}, func(string) error { return nil })
	if err != nil || r.Stop != "length" || r.Message.Content != "partial" || r.Tokens != 5 {
		t.Fatalf("unexpected anthropic length result: %+v err=%v", r, err)
	}
}

func TestAnthropicThinkingCaptureAndReplay(t *testing.T) {
	var seen []object
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		seen = append(seen, body)
		fmt.Fprint(w, `data: {"type":"message_start","message":{"usage":{"input_tokens":5}}}
data: {"type":"content_block_start","content_block":{"type":"thinking"}}
data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"deep thought"}}
data: {"type":"content_block_delta","delta":{"type":"signature_delta","signature":"sig-abc"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"ok"}}
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}
data: {"type":"message_stop"}
`)
	}))
	defer server.Close()
	p := Anthropic{Chat: Chat{URL: server.URL, Key: "k"}}
	r1, err := p.Stream(t.Context(), Request{Model: "claude", Messages: []Message{{Role: "user", Content: "hi"}}}, func(string) error { return nil })
	if err != nil || r1.Message.Reasoning != "deep thought" || r1.Message.ReasoningSignature != "sig-abc" {
		t.Fatalf("unexpected thinking capture: %+v err=%v", r1.Message, err)
	}
	if _, err := p.Stream(t.Context(), Request{Model: "claude", Messages: []Message{
		{Role: "user", Content: "hi"},
		r1.Message,
		{Role: "user", Content: "next"},
	}}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	msgs := seen[1]["messages"].([]any)
	parts := msgs[1].(map[string]any)["content"].([]any)
	think := parts[0].(map[string]any)
	if think["type"] != "thinking" || think["thinking"] != "deep thought" || think["signature"] != "sig-abc" {
		t.Fatalf("expected replayed thinking block with signature, got %+v", parts)
	}
}

func TestProvidersFlattenToolMessagesWhenToolsDisabled(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "check"},
		{Role: "assistant", Calls: []Call{{ID: "c1", Type: "function", Function: Function{Name: "read", Arguments: "{}"}}}},
		{Role: "tool", CallID: "c1", Content: "ok", Images: []Image{{MediaType: "image/png", Base64: "AA=="}}},
		{Role: "user", Content: "wrap up"},
	}
	for _, kind := range []string{"anthropic", "responses"} {
		t.Run(kind, func(t *testing.T) {
			var raw string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body object
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				b, _ := json.Marshal(body)
				raw = string(b)
				if kind == "anthropic" {
					fmt.Fprint(w, "data: \n\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":1}}}\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"done\"}}\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\ndata: {\"type\":\"message_stop\"}\n")
				} else {
					fmt.Fprint(w, "data: \n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"done\"}\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1},\"output\":[]}}\n")
				}
			}))
			defer server.Close()
			chat := Chat{URL: server.URL, Key: "k"}
			var p Provider = Responses{chat}
			if kind == "anthropic" {
				p = Anthropic{chat}
			}
			if _, err := p.Stream(t.Context(), Request{Model: "m", DisableTools: true, Messages: msgs}, func(string) error { return nil }); err != nil {
				t.Fatal(err)
			}
			for _, forbidden := range []string{`"tool_use"`, `"tool_result"`, `"function_call"`, `"function_call_output"`, `"tools"`} {
				if strings.Contains(raw, forbidden) {
					t.Fatalf("%s wire body still contains %s: %s", kind, forbidden, raw)
				}
			}
			if !strings.Contains(raw, "[Called tools: read]") || !strings.Contains(raw, "[Tool result (read)]") {
				t.Fatalf("%s wire body missing flattened tool context: %s", kind, raw)
			}
		})
	}
}

func TestAnthropicCoalescesAdjacentPlainUserAndRepairsInterruptedCalls(t *testing.T) {
	var got object
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `data: {"type":"message_start","message":{"usage":{"input_tokens":10}}}
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"ok"}}
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}
data: {"type":"message_stop"}
`)
	}))
	defer server.Close()

	p := Anthropic{Chat: Chat{URL: server.URL, Key: "k"}}
	msgs := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "The conversation history before this point was compacted into the following summary:\n\n<summary>\n## Goal\nFix bug\n</summary>"},
		{Role: "user", Content: "First kept user message"},
		{Role: "assistant", Content: ""}, // empty assistant skipped
		{Role: "assistant", Calls: []Call{{ID: "tu_1", Type: "function", Function: Function{Name: "read", Arguments: `{"path":"main.go"}`}}}},
		// Missing tool result before next user continuation -> must synthesize No result provided!
		{Role: "user", Content: "继续"},
	}
	if _, err := p.Stream(t.Context(), Request{
		Model:        "claude-sonnet-4-5",
		CacheAnchors: []int{1, 5},
		Messages:     msgs,
	}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	items := got["messages"].([]any)
	// Expected items:
	// [0]: coalesced user([<summary>, "First kept user message"])
	// [1]: assistant(tool_use tu_1)
	// [2]: user(tool_result tu_1 = "No result provided")
	// [3]: user("继续")
	if len(items) != 4 {
		t.Fatalf("expected 4 anthropic items, got %d: %#v", len(items), items)
	}
	firstBlocks := items[0].(map[string]any)["content"].([]any)
	if len(firstBlocks) != 2 {
		t.Fatalf("expected summary + firstKept user messages coalesced into 2 blocks, got %#v", firstBlocks)
	}
	toolRes := items[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if toolRes["type"] != "tool_result" || toolRes["tool_use_id"] != "tu_1" || toolRes["content"] != "No result provided" {
		t.Fatalf("expected synthetic anthropic tool_result for interrupted tool_use, got %#v", toolRes)
	}
}
