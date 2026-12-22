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
