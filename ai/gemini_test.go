package ai

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type geminiRequestCapture struct {
	path  string
	query string
	key   string
	auth  string
	body  map[string]any
}

func writeGeminiSSE(w http.ResponseWriter, payloads ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, p := range payloads {
		_, _ = io.WriteString(w, "data: "+p+"\n\n")
	}
}

func TestGeminiNativeRequestAndSSE(t *testing.T) {
	captures := make(chan geminiRequestCapture, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		captures <- geminiRequestCapture{path: r.URL.Path, query: r.URL.RawQuery, key: r.Header.Get("x-goog-api-key"), auth: r.Header.Get("Authorization"), body: body}
		writeGeminiSSE(w,
			`{"candidates":[{"content":{"role":"model","parts":[{"thought":true,"text":"plan ","thoughtSignature":"c2ln"},{"text":"hello"}]}}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":10,"thoughtsTokenCount":5,"cachedContentTokenCount":20,"totalTokenCount":115}}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"text":" world"},{"functionCall":{"name":"lookup","args":{"q":"go"}},"thoughtSignature":"c2lnMg=="}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":12,"thoughtsTokenCount":5,"cachedContentTokenCount":20,"totalTokenCount":117}}`,
		)
	}))
	defer srv.Close()

	model := Model{ID: "gemini-2.5-flash", API: APIGoogleGenerativeAI, Provider: "google", BaseURL: srv.URL + "/v1beta", Input: []string{"text", "image"}, Reasoning: true, ContextWindow: 100000, MaxTokens: 256, Cost: ModelCost{Input: 1, Output: 4, CacheRead: 0.1}}
	tc := NormalizeContext(Context{
		SystemPrompt: "Be brief",
		Tools:        []Tool{{Name: "lookup", Description: "Lookup", Parameters: map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}}}},
		Messages:     []ChatMessage{NewUserMessage("Hi", NewImageContent("aGVsbG8=", "image/png"))},
	})
	msg, err := CompleteSimple(model, tc, SimpleStreamOptions{APIKey: "gem-key", MaxTokens: 256, ThinkingLevel: ThinkingLow, ToolChoice: ToolChoiceAuto})
	capture := <-captures
	if err != nil {
		t.Fatal(err)
	}
	if capture.path != "/v1beta/models/gemini-2.5-flash:streamGenerateContent" || !strings.Contains(capture.query, "alt=sse") {
		t.Fatalf("unexpected endpoint %s?%s", capture.path, capture.query)
	}
	if capture.key != "gem-key" || capture.auth != "" {
		t.Fatalf("unexpected auth key=%q bearer=%q", capture.key, capture.auth)
	}
	if msg.Text() != "hello world" || msg.StopReason != StopToolUse || len(msg.ToolCalls()) != 1 || msg.ToolCalls()[0].Name != "lookup" {
		t.Fatalf("unexpected message %+v", msg)
	}
	if msg.Usage.Input != 80 || msg.Usage.CacheRead != 20 || msg.Usage.Output != 17 {
		t.Fatalf("unexpected usage %+v", msg.Usage)
	}
	gen := capture.body["generationConfig"].(map[string]any)
	if gen["maxOutputTokens"].(float64) != 256 || gen["thinkingConfig"] == nil || capture.body["systemInstruction"] == nil {
		t.Fatalf("unexpected generationConfig: %v", capture.body)
	}
}

func TestGeminiVertexAndOAuthAuth(t *testing.T) {
	captures := make(chan geminiRequestCapture, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captures <- geminiRequestCapture{path: r.URL.Path, auth: r.Header.Get("Authorization")}
		writeGeminiSSE(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"MAX_TOKENS"}]}`)
	}))
	defer srv.Close()

	vertex := Model{ID: "gemini-2.5-pro", API: APIGoogleVertex, Provider: "google-vertex", BaseURL: srv.URL + "/v1beta1", MaxTokens: 128, ContextWindow: 10000}
	msg, err := Complete(vertex, TranscriptContext{Messages: []ChatMessage{NewUserMessage("x")}}, StreamOptions{APIKey: "oauth:vertex-token"})
	if err != nil || msg.StopReason != StopLength {
		t.Fatalf("vertex result: %+v %v", msg, err)
	}
	vCap := <-captures
	if vCap.path != "/v1beta1/publishers/google/models/gemini-2.5-pro:streamGenerateContent" || vCap.auth != "Bearer vertex-token" {
		t.Fatalf("vertex path/auth mismatch: %+v", vCap)
	}

	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user"}`))
	jwtLikeKey := "eyJhbGciOiJub25lIn0." + payload + ".sig"
	geminiModel := vertex
	geminiModel.API = APIGoogleGenerativeAI
	geminiModel.Provider = "google"
	geminiModel.BaseURL = srv.URL + "/v1beta"
	if _, err := Complete(geminiModel, TranscriptContext{Messages: []ChatMessage{NewUserMessage("x")}}, StreamOptions{APIKey: jwtLikeKey}); err != nil {
		t.Fatal(err)
	}
	if got := (<-captures).auth; got != "Bearer "+jwtLikeKey {
		t.Fatalf("expected JWT bearer header, got %q", got)
	}
}

func TestGeminiErrorsAndPromptBlock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("case") {
		case "block":
			writeGeminiSSE(w, `{"promptFeedback":{"blockReason":"PROHIBITED_CONTENT"}}`)
		case "unterminated":
			writeGeminiSSE(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"partial"}]}}]}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"bad request"}}`)
		}
	}))
	defer srv.Close()
	model := Model{ID: "gemini-2.5-flash", API: APIGoogleGenerativeAI, Provider: "google", MaxTokens: 128, ContextWindow: 10000}
	for _, tc := range []struct {
		name    string
		wantErr string
	}{
		{"block", "PROHIBITED_CONTENT"},
		{"unterminated", "finish reason"},
		{"http", ""},
	} {
		m := model
		m.BaseURL = srv.URL + "/v1beta?case=" + tc.name
		_, err := Complete(m, TranscriptContext{Messages: []ChatMessage{NewUserMessage("x")}}, StreamOptions{APIKey: "k"})
		if err == nil || tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("case %s expected error containing %q, got %v", tc.name, tc.wantErr, err)
		}
	}
	noKey := model
	noKey.BaseURL = srv.URL + "/v1beta"
	_, err := Complete(noKey, TranscriptContext{}, StreamOptions{})
	if err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("expected missing API key error, got %v", err)
	}
}

func TestGeminiPiStreamSimpleAndHandoff(t *testing.T) {
	bodyCh := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyCh <- body
		writeGeminiSSE(w,
			`{"responseId":"resp-1","candidates":[{"content":{"role":"model","parts":[{"thought":true,"text":"think"},{"text":"answer"}]}}]}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"id":"fc1","name":"echo","args":{"value":"x"}},"thoughtSignature":"dGVzdA=="}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":50,"candidatesTokenCount":4,"thoughtsTokenCount":6,"cachedContentTokenCount":10,"totalTokenCount":60}}`,
		)
	}))
	defer srv.Close()

	model := Model{
		ID: "gemini-2.5-flash", Name: "Gemini", API: APIGoogleGenerativeAI, Provider: "google",
		BaseURL: srv.URL + "/v1beta", Input: []string{"text", "image"}, Reasoning: true, ContextWindow: 10000, MaxTokens: 1024,
		Cost: ModelCost{Input: 0.3, Output: 2.5, CacheRead: 0.075},
	}
	tc := NormalizeContext(Context{
		SystemPrompt: "sys",
		Tools:        []Tool{{Name: "echo", Description: "echo", Parameters: map[string]any{"type": "object"}}},
		Messages: []ChatMessage{
			NewUserMessage("hello"),
			AssistantMessage{Role: "assistant", API: APIOpenAICompletions, Provider: "openai", Model: "gpt-4o", StopReason: StopToolUse,
				Content: []ContentBlock{ThinkingBlock("foreign thought"), NewToolCall("call|weird id", "echo", map[string]any{"value": "old"})}},
		},
	})
	msg, err := StreamSimple(model, tc, SimpleStreamOptions{
		APIKey: "key", ThinkingLevel: ThinkingHigh, ToolChoice: ToolChoiceAny, Temperature: Float64Ptr(0.25),
	}).Result()
	if err != nil {
		t.Fatalf("Result: %v", err)
	}
	if msg.Text() != "answer" || msg.StopReason != StopToolUse || msg.ResponseID != "resp-1" {
		t.Fatalf("unexpected message text=%q stop=%s id=%s", msg.Text(), msg.StopReason, msg.ResponseID)
	}
	if msg.Usage.Output != 10 || msg.Usage.Input != 40 || msg.Usage.CacheRead != 10 {
		t.Fatalf("unexpected usage %+v", msg.Usage)
	}
	body := <-bodyCh
	gen := body["generationConfig"].(map[string]any)
	tcConf := gen["thinkingConfig"].(map[string]any)
	if tcConf["thinkingBudget"].(float64) <= 0 || tcConf["includeThoughts"] != true {
		t.Fatalf("thinking config mismatch: %v", tcConf)
	}
	fc := body["toolConfig"].(map[string]any)["functionCallingConfig"].(map[string]any)
	if fc["mode"] != "ANY" {
		t.Fatalf("toolConfig mismatch: %v", fc)
	}
	contents := body["contents"].([]any)
	foundSyntheticResult := false
	for _, raw := range contents {
		c := raw.(map[string]any)
		parts := c["parts"].([]any)
		for _, rawPart := range parts {
			p := rawPart.(map[string]any)
			if _, ok := p["functionResponse"].(map[string]any); ok {
				foundSyntheticResult = true
			}
			if txt, ok := p["text"].(string); ok && strings.Contains(txt, "foreign thought") {
				t.Fatalf("foreign thinking leaked into request: %v", body)
			}
		}
	}
	if !foundSyntheticResult {
		t.Fatalf("expected repaired orphan tool result in contents: %v", contents)
	}
}
