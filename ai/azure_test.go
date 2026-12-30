package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestAzureLegacyStreamAuthAndURL(t *testing.T) {
	var gotQuery, apiKey, bearer, bodyModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		apiKey = r.Header.Get("api-key")
		bearer = r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyModel, _ = body["model"].(string)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(azureResponsesSSE))
	}))
	defer srv.Close()

	az := Azure{Chat: Chat{URL: srv.URL + "/openai/responses?api-version=2024-12-01-preview", Key: "az-secret", Rate: Rate{Input: 2, Output: 10}}}
	var text strings.Builder
	res, err := az.Stream(context.Background(), Request{
		Model:    "my-deployment",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(s string) error { text.WriteString(s); return nil })
	if err != nil {
		t.Fatalf("Azure Stream: %v", err)
	}
	if gotQuery != "api-version=2024-12-01-preview" {
		t.Fatalf("query lost: %q", gotQuery)
	}
	if apiKey != "az-secret" || bearer != "" {
		t.Fatalf("expected api-key auth, got api-key=%q bearer=%q", apiKey, bearer)
	}
	if bodyModel != "my-deployment" || text.String() != "Hello Azure" {
		t.Fatalf("body model=%q text=%q", bodyModel, text.String())
	}
	if len(res.Message.Calls) != 1 || res.Message.Calls[0].Function.Arguments != `{"q":"az"}` || res.Stop != "tool_calls" {
		t.Fatalf("unexpected calls/stop: %+v %s", res.Message.Calls, res.Stop)
	}

	jwtPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"u1"}`))
	jwt := "eyJhbGciOiJIUzI1NiJ9." + jwtPayload + ".sig"
	az.Chat.Key = jwt
	if _, err := az.Stream(context.Background(), Request{Model: "d", Messages: []Message{{Role: "user", Content: "x"}}}, nil); err != nil {
		t.Fatal(err)
	}
	if bearer != "Bearer "+jwt || apiKey != "" {
		t.Fatalf("expected JWT bearer, got api-key=%q bearer=%q", apiKey, bearer)
	}

	az.Chat.Key = "plain-key"
	az.Chat.Headers = map[string]string{"Authorization": "Bearer custom"}
	if _, err := az.Stream(context.Background(), Request{Model: "d", Messages: []Message{{Role: "user", Content: "x"}}}, nil); err != nil {
		t.Fatal(err)
	}
	if bearer != "Bearer custom" || apiKey != "" {
		t.Fatalf("expected custom Authorization header to win, got api-key=%q bearer=%q", apiKey, bearer)
	}
}

func TestAzurePiStreamAndFactory(t *testing.T) {
	var apiKeyHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKeyHeader = r.Header.Get("api-key")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(azureResponsesSSE))
	}))
	defer srv.Close()

	p, err := NewProviderForAPI(APIAzureOpenAIResponses, Chat{URL: srv.URL + "/openai/responses?api-version=v1", Key: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(Azure); !ok {
		t.Fatalf("expected Azure provider from factory, got %T", p)
	}

	model := Model{ID: "deploy", Name: "Azure", API: APIAzureOpenAIResponses, Provider: "azure", BaseURL: srv.URL + "/openai/responses?api-version=v1", MaxTokens: 100, ContextWindow: 4096, Cost: ModelCost{Input: 1, Output: 2}}
	msg, err := Complete(context.Background(), model, Context{Messages: []ChatMessage{UserMessage{Role: "user", Content: "hi"}}}, StreamOptions{APIKey: "az-key"})
	if err != nil {
		t.Fatalf("Complete azure: %v", err)
	}
	if msg.Text() != "Hello Azure" || apiKeyHeader != "az-key" {
		t.Fatalf("text=%q api-key=%q", msg.Text(), apiKeyHeader)
	}
	if msg.StopReason != StopToolUse || len(msg.ToolCalls()) != 1 || msg.ToolCalls()[0].Arguments["q"] != "az" {
		t.Fatalf("stop=%s calls=%+v", msg.StopReason, msg.ToolCalls())
	}
	if msg.Usage.Input != 16 || msg.Usage.CacheRead != 4 || msg.Usage.Output != 9 {
		t.Fatalf("usage=%+v", msg.Usage)
	}
}
