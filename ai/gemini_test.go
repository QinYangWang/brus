package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func writeGeminiSSE(w http.ResponseWriter, payloads ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, p := range payloads {
		_, _ = io.WriteString(w, "data: "+p+"\n\n")
	}
}

func TestGeminiLegacyStreamRequestAndSSE(t *testing.T) {
	var gotPath, gotQuery, gotKey, gotAuth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotKey = r.Header.Get("x-goog-api-key")
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeGeminiSSE(w,
			`{"candidates":[{"content":{"role":"model","parts":[{"thought":true,"text":"plan ","thoughtSignature":"c2ln"},{"text":"hello"}]}}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":10,"thoughtsTokenCount":5,"cachedContentTokenCount":20,"totalTokenCount":115}}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"text":" world"},{"functionCall":{"name":"lookup","args":{"q":"go"}},"thoughtSignature":"c2lnMg=="}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":12,"thoughtsTokenCount":5,"cachedContentTokenCount":20,"totalTokenCount":117}}`,
		)
	}))
	defer srv.Close()

	g := Gemini{Chat: Chat{URL: srv.URL + "/v1beta", Key: "gem-key", Rate: Rate{Input: 1, Output: 4, CacheRead: 0.1}}}
	var streamed strings.Builder
	res, err := g.Stream(context.Background(), Request{
		Model: "gemini-2.5-flash",
		Messages: []Message{
			{Role: "system", Content: "Be brief"},
			{Role: "user", Content: "Hi", Images: []Image{{MediaType: "image/png", Base64: "aGVsbG8="}}},
		},
		Tools:           []Tool{{Type: "function", Function: Schema{Name: "lookup", Description: "Lookup", Parameters: map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "additionalProperties": false}}}},
		MaxOutputTokens: 256,
		Effort:          "low",
		ToolChoice:      ToolChoiceAuto,
	}, func(s string) error { streamed.WriteString(s); return nil })
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if gotPath != "/v1beta/models/gemini-2.5-flash:streamGenerateContent" || !strings.Contains(gotQuery, "alt=sse") {
		t.Fatalf("unexpected endpoint %s?%s", gotPath, gotQuery)
	}
	if gotKey != "gem-key" || gotAuth != "" {
		t.Fatalf("unexpected auth key=%q bearer=%q", gotKey, gotAuth)
	}
	if streamed.String() != "hello world" || res.Message.Content != "hello world" {
		t.Fatalf("unexpected text %q", streamed.String())
	}
	if res.Message.Reasoning != "plan " || res.Message.ReasoningSignature != "c2ln" {
		t.Fatalf("unexpected reasoning %+v", res.Message)
	}
	if len(res.Message.Calls) != 1 || res.Message.Calls[0].Function.Name != "lookup" || res.Stop != "tool_calls" {
		t.Fatalf("expected tool_calls stop and call, got stop=%q calls=%+v", res.Stop, res.Message.Calls)
	}
	if res.Usage.Input != 80 || res.Usage.CacheRead != 20 || res.Usage.Output != 17 {
		t.Fatalf("unexpected usage %+v", res.Usage)
	}
	if body["systemInstruction"] == nil || body["generationConfig"] == nil {
		t.Fatalf("missing generationConfig/systemInstruction: %v", body)
	}
	gen := body["generationConfig"].(map[string]any)
	if gen["maxOutputTokens"].(float64) != 256 || gen["thinkingConfig"] == nil {
		t.Fatalf("unexpected generationConfig: %v", gen)
	}
}

func TestGeminiVertexAndOAuthAuth(t *testing.T) {
	var paths []string
	var auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		auths = append(auths, r.Header.Get("Authorization"))
		writeGeminiSSE(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"MAX_TOKENS"}]}`)
	}))
	defer srv.Close()

	v := Gemini{Vertex: true, Chat: Chat{URL: srv.URL + "/v1beta1", Key: "oauth:vertex-token"}}
	res, err := v.Stream(context.Background(), Request{Model: "gemini-2.5-pro", Messages: []Message{{Role: "user", Content: "x"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Stop != "length" {
		t.Fatalf("expected length stop, got %q", res.Stop)
	}
	if paths[0] != "/v1beta1/publishers/google/models/gemini-2.5-pro:streamGenerateContent" || auths[0] != "Bearer vertex-token" {
		t.Fatalf("vertex path/auth mismatch: %v %v", paths, auths)
	}

	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user"}`))
	jwtLikeKey := "eyJhbGciOiJub25lIn0." + payload + ".sig"
	g := Gemini{Chat: Chat{URL: srv.URL + "/v1beta", Key: jwtLikeKey}}
	if _, err := g.Stream(context.Background(), Request{Model: "gemini-2.5-flash", Messages: []Message{{Role: "user", Content: "x"}}}, nil); err != nil {
		t.Fatal(err)
	}
	if auths[1] != "Bearer "+jwtLikeKey {
		t.Fatalf("expected JWT bearer header, got %q", auths[1])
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
	g := Gemini{Chat: Chat{URL: srv.URL + "/v1beta?case=block", Key: "k", Client: srv.Client()}}
	if _, err := g.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "x"}}}, nil); err == nil || !strings.Contains(err.Error(), "PROHIBITED_CONTENT") {
		t.Fatalf("expected prompt block error, got %v", err)
	}
	g.Chat.URL = srv.URL + "/v1beta?case=unterminated"
	if _, err := g.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "x"}}}, nil); err == nil || !strings.Contains(err.Error(), "finish reason") {
		t.Fatalf("expected missing finish reason error, got %v", err)
	}
	g.Chat.URL = srv.URL + "/v1beta?case=http"
	if _, err := g.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "x"}}}, nil); err == nil {
		t.Fatal("expected HTTP error")
	}
}

func TestGeminiPiStreamSimpleAndHandoff(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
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
			UserMessage{Role: "user", Content: "hello"},
			AssistantMessage{Role: "assistant", API: APIOpenAICompletions, Provider: "openai", Model: "gpt-4o", StopReason: StopToolUse,
				Content: []ContentBlock{ThinkingBlock("foreign thought"), NewToolCall("call|weird id", "echo", map[string]any{"value": "old"})}},
		},
	})
	s := StreamSimple(context.Background(), model, tc, SimpleStreamOptions{
		APIKey: "key", Reasoning: ThinkingHigh, ToolChoice: ToolChoiceAny, Temperature: Float64Ptr(0.25),
	})
	var types []string
	var partialArgs string
	for ev := range s.Events(context.Background()) {
		types = append(types, ev.Type)
		if ev.Type == EventToolCallDelta && ev.Partial != nil {
			for _, tcBlock := range ev.Partial.ToolCalls() {
				b, _ := json.Marshal(tcBlock.Arguments)
				partialArgs = string(b)
			}
		}
	}
	msg, err := s.Result()
	if err != nil {
		t.Fatalf("Result: %v (events=%v)", err, types)
	}
	if types[0] != EventStart || types[len(types)-1] != EventDone {
		t.Fatalf("unexpected lifecycle: %v", types)
	}
	if msg.Text() != "answer" || msg.StopReason != StopToolUse || msg.ResponseID != "resp-1" {
		t.Fatalf("unexpected message text=%q stop=%s id=%s", msg.Text(), msg.StopReason, msg.ResponseID)
	}
	calls := msg.ToolCalls()
	if len(calls) != 1 || calls[0].Arguments["value"] != "x" {
		t.Fatalf("unexpected tool calls %+v", calls)
	}
	if partialArgs == "" {
		t.Fatal("expected partial tool args during streaming")
	}
	if msg.Usage.Output != 10 || msg.Usage.Input != 40 || msg.Usage.CacheRead != 10 {
		t.Fatalf("unexpected usage %+v", msg.Usage)
	}
	wantCost := (40*0.3 + 10*2.5 + 10*0.075) / 1e6
	if msg.Usage.Cost.Total < wantCost*0.99 || msg.Usage.Cost.Total > wantCost*1.01 {
		t.Fatalf("cost mismatch: got %v want %v", msg.Usage.Cost.Total, wantCost)
	}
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
