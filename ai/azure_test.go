package ai

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

const azureResponsesSSE = `data: {"type":"response.created","response":{"id":"resp_az"}}

data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"lookup","arguments":""}}

data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"q\":\"az\"}"}

data: {"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"lookup","arguments":"{\"q\":\"az\"}"}}

data: {"type":"response.output_item.added","output_index":1,"item":{"type":"message","id":"msg_1"}}

data: {"type":"response.output_text.delta","output_index":1,"delta":"Hello "}

data: {"type":"response.output_text.delta","output_index":1,"delta":"Azure"}

data: {"type":"response.output_item.done","output_index":1,"item":{"type":"message","id":"msg_1","content":[{"type":"output_text","text":"Hello Azure"}]}}

data: {"type":"response.completed","response":{"id":"resp_az","status":"completed","usage":{"input_tokens":20,"output_tokens":9,"total_tokens":29,"input_tokens_details":{"cached_tokens":4}}}}

`

type azureRequestCapture struct {
	query   string
	headers http.Header
	body    map[string]any
}

func TestAzureNativeStreamAuthURLAndPayload(t *testing.T) {
	captures := make(chan azureRequestCapture, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		captures <- azureRequestCapture{query: r.URL.RawQuery, headers: r.Header.Clone(), body: body}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(azureResponsesSSE))
	}))
	defer srv.Close()

	base := srv.URL + "/openai/responses?api-version=2024-12-01-preview"
	model := Model{ID: "my-deployment", API: APIAzureOpenAIResponses, Provider: "azure", BaseURL: base, MaxTokens: 100, ContextWindow: 4096, Cost: ModelCost{Input: 2, Output: 10}}
	msg, err := Complete(model, TranscriptContext{Messages: []ChatMessage{NewUserMessage("hi")}}, StreamOptions{APIKey: "az-secret", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	first := <-captures
	if first.query != "api-version=2024-12-01-preview" || first.headers.Get("api-key") != "az-secret" || first.headers.Get("Authorization") != "" {
		t.Fatalf("query/auth mismatch: %+v", first)
	}
	if msg.Text() != "Hello Azure" || msg.StopReason != StopToolUse || len(msg.ToolCalls()) != 1 || msg.ToolCalls()[0].RawArguments() != `{"q":"az"}` {
		t.Fatalf("unexpected message: %+v", msg)
	}
	if msg.Usage.Input != 16 || msg.Usage.CacheRead != 4 || msg.Usage.Output != 9 {
		t.Fatalf("usage: %+v", msg.Usage)
	}

	jwtPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"u1"}`))
	jwt := "eyJhbGciOiJIUzI1NiJ9." + jwtPayload + ".sig"
	if _, err := Complete(model, TranscriptContext{}, StreamOptions{APIKey: jwt, HTTPClient: srv.Client()}); err != nil {
		t.Fatal(err)
	}
	second := <-captures
	if second.headers.Get("Authorization") != "Bearer "+jwt || second.headers.Get("api-key") != "" {
		t.Fatalf("JWT bearer auth: %+v", second.headers)
	}

	_, err = Complete(model, TranscriptContext{}, StreamOptions{
		APIKey: "plain-key", Headers: map[string]string{"authorization": "Bearer custom"}, HTTPClient: srv.Client(), MaxTokens: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	third := <-captures
	if third.headers.Get("Authorization") != "Bearer custom" || third.headers.Get("api-key") != "" || third.body["max_output_tokens"] != float64(16) {
		t.Fatalf("custom bearer/min16: headers=%v max=%v", third.headers, third.body["max_output_tokens"])
	}

	missingBase := model
	missingBase.BaseURL = ""
	_, err = Complete(missingBase, TranscriptContext{}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()})
	if err == nil {
		t.Fatal("expected missing Azure base URL error")
	}
}
