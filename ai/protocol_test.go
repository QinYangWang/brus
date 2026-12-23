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
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":3,"output_tokens":2},"output":[{"type":"function_call","call_id":"a","name":"read","arguments":"{}"}]}}
`,
		"anthropic": `data: {"type":"message_start","message":{"usage":{"input_tokens":3}}}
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
				if kind == "anthropic" && (r.Header.Get("x-api-key") != "key" || body["messages"] == nil) {
					t.Error("bad messages")
				}
				if kind == "responses" && (r.Header.Get("Authorization") != "Bearer key" || body["input"] == nil) {
					t.Error("bad input")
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
			result, e := p.Stream(t.Context(), Request{Model: "test", Messages: []Message{{Role: "user", Content: "Hello", Images: []Image{{"image/png", "AA=="}}}}}, func(s string) error { text.WriteString(s); return nil })
			if e != nil || result.Tokens != 5 || result.Usage.CostUSD != 0.000005 || text.String() != "ok" || len(result.Message.Calls) != 1 || result.Message.Calls[0].Function.Name != "read" {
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
		rich := items[2].(map[string]any)["content"].([]any)[0].(map[string]any)
		blocks := rich["content"].([]any)
		if len(blocks) != 2 || blocks[0].(map[string]any)["type"] != "text" || blocks[1].(map[string]any)["type"] != "image" {
			t.Fatalf("unexpected anthropic tool_result blocks: %+v", blocks)
		}
		plain := items[3].(map[string]any)["content"].([]any)[0].(map[string]any)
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
