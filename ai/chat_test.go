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
		fmt.Fprint(w, sample)
	}))
	defer s.Close()
	p := Chat{URL: s.URL}
	r, e := p.Stream(t.Context(), Request{}, func(string) error { return nil })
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
