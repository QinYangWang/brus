package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const sample = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"read","arguments":"{"}}]}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}
data: [DONE]
`

func TestChat(t *testing.T) {
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.WriteHeader(429)
			return
		}
		var body object
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["max_completion_tokens"] != float64(1024) {
			t.Error("missing chat completion cap")
		}
		fmt.Fprint(w, sample)
	}))
	defer s.Close()
	p := Chat{URL: s.URL}
	r, e := p.Stream(t.Context(), Request{MaxOutputTokens: 1024}, func(string) error { return nil })
	if e != nil || len(r.Message.Calls) != 1 || r.Message.Calls[0].Function.Arguments != "{}" {
		t.Fatal(r, e)
	}
	c, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = p.Stream(c, Request{}, nil); e == nil {
		t.Fatal("cancel")
	}
	if _, e = parse(strings.NewReader("data: {}"), nil); e == nil {
		t.Fatal("truncated")
	}
}

func TestChatReasoningProgress(t *testing.T) {
	const stream = `data: {"choices":[{"delta":{"reasoning":"plan "}}]}
` + "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"more\"}}]}\n" + `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}
data: [DONE]
`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, stream)
	}))
	defer s.Close()
	p := Chat{URL: s.URL}
	var thought, text string
	res, err := p.Stream(t.Context(), Request{Progress: func(d string) error { thought += d; return nil }}, func(d string) error { text += d; return nil })
	if err != nil || thought != "plan more" || text != "done" || res.Message.Content != "done" {
		t.Fatalf("thought=%q text=%q err=%v", thought, text, err)
	}
}

func FuzzStream(f *testing.F) {
	f.Add(sample)
	f.Fuzz(func(t *testing.T, s string) { parse(strings.NewReader(s), func(string) error { return nil }) })
}
func BenchmarkStream(b *testing.B) {
	for b.Loop() {
		parse(strings.NewReader(sample), func(string) error { return nil })
	}
}

func TestGatewayQuotaInStream(t *testing.T) {
	_, err := parse(strings.NewReader("data: {\"error\":{\"message\":\"usage limit reached (HTTP 429) private details\"}}\n"), func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "429") || strings.Contains(err.Error(), "private") {
		t.Fatal("gateway errors must be sanitized")
	}
}

func TestChatFlushesToolImagesAfterConsecutiveToolMessages(t *testing.T) {
	var body struct {
		Messages []object `json:"messages"`
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\ndata: [DONE]\n")
	}))
	defer s.Close()
	p := Chat{URL: s.URL}
	msgs := []Message{
		{Role: "user", Content: "check"},
		{Role: "assistant", Calls: []Call{
			{ID: "c1", Type: "function", Function: Function{Name: "snap", Arguments: "{}"}},
			{ID: "c2", Type: "function", Function: Function{Name: "snap", Arguments: "{}"}},
		}},
		{Role: "tool", CallID: "c1", Content: "img1", Images: []Image{{MediaType: "image/jpeg", Base64: "AQ=="}}},
		{Role: "tool", CallID: "c2", Content: "img2", Images: []Image{{MediaType: "image/png", Base64: "Ag=="}}},
		{Role: "assistant", Content: "saw both"},
		{Role: "tool", CallID: "c3", Content: "trailing", Images: []Image{{MediaType: "image/jpeg", Base64: "Aw=="}}},
	}
	if _, err := p.Stream(t.Context(), Request{Model: "m", Messages: msgs}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != 8 {
		t.Fatalf("expected 8 wire messages, got %d: %+v", len(body.Messages), body.Messages)
	}
	if body.Messages[2]["role"] != "tool" || body.Messages[2]["content"] != "img1" {
		t.Fatalf("tool 1 must keep string content: %+v", body.Messages[2])
	}
	if body.Messages[3]["role"] != "tool" || body.Messages[3]["content"] != "img2" {
		t.Fatalf("tool 2 must keep string content: %+v", body.Messages[3])
	}
	if body.Messages[4]["role"] != "user" {
		t.Fatalf("expected flushed user message at index 4, got %+v", body.Messages[4])
	}
	parts := body.Messages[4]["content"].([]any)
	if len(parts) != 3 {
		t.Fatalf("expected text + 2 images in flushed user message, got %d", len(parts))
	}
	if body.Messages[7]["role"] != "user" {
		t.Fatalf("expected trailing flushed user message at index 7, got %+v", body.Messages[7])
	}
}

func TestChatLengthStop(t *testing.T) {
	const truncated = `data: {"choices":[{"delta":{"content":"partial","tool_calls":[{"index":0,"id":"a","function":{"name":"read","arguments":"{\"path\":"}}]},"finish_reason":"length"}]}
data: [DONE]
`
	r, err := parse(strings.NewReader(truncated), func(string) error { return nil })
	if err != nil || r.Stop != "length" || r.Message.Content != "partial" || len(r.Message.Calls) != 1 || r.Message.Calls[0].ID != "a" || r.Message.Calls[0].Function.Name != "read" {
		t.Fatalf("unexpected length result: %+v err=%v", r, err)
	}
	if _, err := parse(strings.NewReader("data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"content_filter\"}]}\ndata: [DONE]\n"), func(string) error { return nil }); err == nil {
		t.Fatal("unknown finish reason must still fail")
	}
}

func TestChatCachedTokens(t *testing.T) {
	stream := `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10,"total_tokens":110,"prompt_tokens_details":{"cached_tokens":80}}}
data: [DONE]
`
	r, err := parse(strings.NewReader(stream), func(string) error { return nil })
	if err != nil || r.Usage.Input != 100 || r.Usage.Output != 10 || r.Usage.CachedInput != 80 {
		t.Fatalf("unexpected cached usage: %+v err=%v", r.Usage, err)
	}
}

func TestChatMergesSystemAndReplaysReasoning(t *testing.T) {
	var gotBody struct {
		Messages []object `json:"messages"`
	}
	var gotAffinity, gotReqID string
	var calls int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		gotAffinity = r.Header.Get("x-session-affinity")
		gotReqID = r.Header.Get("x-client-request-id")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Error(err)
		}
		if calls == 1 {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"plan step 1"},"index":0}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"read","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}
data: [DONE]
`)
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"final"},"finish_reason":"stop","usage":{"prompt_tokens":50,"completion_tokens":5,"total_tokens":55,"prompt_tokens_details":{"cached_tokens":40}}}]}
data: [DONE]
`)
	}))
	defer s.Close()

	p := Chat{URL: s.URL}
	msgs := []Message{
		{Role: "system", Content: "global block"},
		{Role: "system", Content: "workspace block"},
		{Role: "user", Content: "start"},
	}
	r1, err := p.Stream(t.Context(), Request{Model: "m", CacheKey: "sess-123", Messages: msgs}, func(string) error { return nil })
	if err != nil || r1.Message.Reasoning != "plan step 1" || r1.Message.ReasoningField != "reasoning_content" {
		t.Fatalf("turn 1 reasoning not captured: %+v err=%v", r1.Message, err)
	}
	if len(gotBody.Messages) != 2 || gotBody.Messages[0]["role"] != "system" || gotBody.Messages[0]["content"] != "global block\n\nworkspace block" {
		t.Fatalf("expected merged single leading system message, got %+v", gotBody.Messages)
	}
	if gotAffinity != "sess-123" || gotReqID != "sess-123" {
		t.Fatalf("expected session affinity headers, got affinity=%q reqID=%q", gotAffinity, gotReqID)
	}

	msgs = append(msgs, r1.Message, Message{Role: "tool", CallID: "c1", Content: "data"})
	r2, err := p.Stream(t.Context(), Request{Model: "m", CacheKey: "sess-123", Messages: msgs}, func(string) error { return nil })
	if err != nil || r2.Usage.CachedInput != 40 {
		t.Fatalf("turn 2 choice.usage cached_tokens failed: %+v err=%v", r2.Usage, err)
	}
	if gotBody.Messages[2]["reasoning_content"] != "plan step 1" {
		t.Fatalf("expected reasoning_content replayed on assistant turn, got %+v", gotBody.Messages[2])
	}
}

func TestFlattenToolMessagesWhenToolsDisabled(t *testing.T) {
	var raw string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		b, _ := json.Marshal(body)
		raw = string(b)
		if _, hasTools := body["tools"]; hasTools {
			t.Errorf("expected no tools field when DisableTools=true, got %v", body["tools"])
		}
		// Blank keep-alive data line + clean EOF after finish_reason=stop without [DONE].
		fmt.Fprint(w, "data: \n\ndata: {\"choices\":[{\"delta\":{\"content\":\"wrapped up\"},\"finish_reason\":\"stop\"}]}\n")
	}))
	defer s.Close()

	msgs := []Message{
		{Role: "user", Content: "start"},
		{Role: "assistant", Content: "checking", Reasoning: "secret thought", ReasoningField: "reasoning_content", Calls: []Call{{ID: "c1", Type: "function", Function: Function{Name: "read", Arguments: `{"path":"a.go"}`}}}},
		{Role: "tool", CallID: "c1", Content: "package main", Images: []Image{{MediaType: "image/png", Base64: "AA=="}}},
		{Role: "user", Content: "summarize"},
	}
	p := Chat{URL: s.URL}
	res, err := p.Stream(t.Context(), Request{Model: "m", DisableTools: true, Messages: msgs}, func(string) error { return nil })
	if err != nil || res.Message.Content != "wrapped up" {
		t.Fatalf("expected clean EOF completion, got %+v err=%v", res, err)
	}
	for _, forbidden := range []string{`"tool_calls"`, `"tool_call_id"`, `"role":"tool"`, `"reasoning_content"`} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("wire body still contains %s: %s", forbidden, raw)
		}
	}
	if !strings.Contains(raw, "[Called tools: read]") || !strings.Contains(raw, "[Tool result (read)]") || !strings.Contains(raw, "image_url") {
		t.Fatalf("flattened body missing expected context/image: %s", raw)
	}
	// Original slice must not be mutated.
	if len(msgs[1].Calls) != 1 || msgs[2].Role != "tool" {
		t.Fatalf("flattenToolMessages mutated caller slice: %+v", msgs)
	}
}

func TestClassifyStreamErrorSanitizes(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`{"message":"rate limit hit secret-token"}`, "model HTTP 429: rate limit or quota reached"},
		{`{"message":"maximum context length exceeded private"}`, "model context length exceeded"},
		{`{"message":"messages with role tool without tools definition private"}`, "model rejected tool history"},
		{`{"message":"upstream 503 overloaded private"}`, "model stream error (transient)"},
		{`{"message":"mystery failure private"}`, "invalid model stream"},
	}
	for _, tc := range cases {
		err := classifyStreamError(tc.raw)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("classifyStreamError(%q) = %v, want %q", tc.raw, err, tc.want)
		}
		if strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret") {
			t.Fatalf("leaked raw gateway text: %v", err)
		}
	}
}

func TestChatHTTP400ContextLengthClassified(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"maximum context length exceeded secret-id"}}`)
	}))
	defer srv.Close()
	p := Chat{URL: srv.URL}
	_, err := p.Stream(t.Context(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, func(string) error { return nil })
	if err == nil || err.Error() != "model context length exceeded" {
		t.Fatalf("expected sanitized context-length error, got %v", err)
	}
	if strings.Contains(err.Error(), "secret-id") {
		t.Fatalf("leaked raw HTTP 400 payload: %v", err)
	}
}

func TestKimiDeepSeekWireCompatAndTransformMessages(t *testing.T) {
	var seen []object
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		seen = append(seen, body)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\ndata: [DONE]\n")
	}))
	defer srv.Close()

	// Route via loopback proxy URL (e.g. Magpie) with Kimi model ID.
	p := Chat{URL: srv.URL}
	msgs := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "task"},
		// Empty assistant message must be skipped.
		{Role: "assistant", Content: "   "},
		// Prior-run assistant turn with stripped reasoning and an unanswered tool call.
		{Role: "assistant", Content: "calling read", Calls: []Call{
			{ID: "c_done", Type: "function", Function: Function{Name: "read", Arguments: `{"path":"a.go"}`}},
			{ID: "c_aborted", Type: "function", Function: Function{Name: "edit", Arguments: `{"path":"a.go"}`}},
		}},
		{Role: "tool", CallID: "c_done", Content: "package a"},
		// User clicked Stop and sent "继续": c_aborted must receive synthetic "No result provided" BEFORE "继续".
		{Role: "user", Content: "继续"},
	}

	if _, err := p.Stream(t.Context(), Request{
		Model:           "remote-magpie/kimi/k3.2-flash",
		Effort:          "medium",
		MaxOutputTokens: 4096,
		Messages:        msgs,
	}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}

	if len(seen) != 1 {
		t.Fatalf("expected 1 request, got %d", len(seen))
	}
	body := seen[0]
	if body["max_tokens"] != float64(4096) {
		t.Fatalf("expected max_tokens=4096 for Kimi, got %#v (max_completion_tokens=%#v)", body["max_tokens"], body["max_completion_tokens"])
	}
	if _, hasMaxComp := body["max_completion_tokens"]; hasMaxComp {
		t.Fatalf("must not send max_completion_tokens to Kimi: %#v", body)
	}
	if _, hasEffort := body["reasoning_effort"]; hasEffort {
		t.Fatalf("expected Effort=medium omitted for Kimi default thinking, got %#v", body["reasoning_effort"])
	}
	wireMsgs := body["messages"].([]any)
	// Expected wire order: [system, user("task"), assistant("calling read"), tool(c_done), tool(c_aborted="No result provided"), user("继续")]
	if len(wireMsgs) != 6 {
		t.Fatalf("expected 6 normalized wire messages, got %d: %#v", len(wireMsgs), wireMsgs)
	}
	asst := wireMsgs[2].(map[string]any)
	rc, hasRC := asst["reasoning_content"]
	if !hasRC || rc != "" {
		t.Fatalf("Kimi requires reasoning_content:\"\" on assistant messages with stripped reasoning, got has=%v val=%#v", hasRC, rc)
	}
	synth := wireMsgs[4].(map[string]any)
	if synth["role"] != "tool" || synth["tool_call_id"] != "c_aborted" || synth["content"] != "No result provided" {
		t.Fatalf("expected synthetic tool result for interrupted call before user continuation, got %#v", synth)
	}

	// Explicit Effort="high" IS forwarded on Kimi.
	if _, err := p.Stream(t.Context(), Request{
		Model:    "remote-magpie/kimi/k3.2-flash",
		Effort:   "high",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if seen[1]["reasoning_effort"] != "high" {
		t.Fatalf("expected Effort=high forwarded on Kimi, got %#v", seen[1]["reasoning_effort"])
	}

	// Kimi token limit & HTTP 413 overflow patterns classify to "model context length exceeded".
	for _, rawErr := range []string{
		`{"error":{"message":"Invalid request: Your request exceeded model token limit: 262144 (requested: 270000)"}}`,
		`{"error":{"type":"request_too_large","message":"Request exceeds the available context size"}}`,
	} {
		if got := classifyStreamError(rawErr); got == nil || got.Error() != "model context length exceeded" {
			t.Fatalf("classifyStreamError(%s) = %v, want model context length exceeded", rawErr, got)
		}
	}
}
