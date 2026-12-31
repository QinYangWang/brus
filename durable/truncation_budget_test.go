package durable

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QinYangWang/brus/ai"
)

func TestStopLengthAtMaxTurnsPersistsTruncationToolResults(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"model\":\"m\",\"choices\":[{\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call_len\",\"type\":\"function\",\"function\":{\"name\":\"Read\",\"arguments\":\"{\\\"path\\\":\\\"demo\\\"}\"}}]}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"model\":\"m\",\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":50,\"total_tokens\":60}}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := config(t)
	c.MaxTurns = 1
	c.Models["test-model"] = ModelEndpoint{
		Model:   ai.Model{ID: "m", Name: "m", API: ai.APIOpenAICompletions, BaseURL: srv.URL + "/v1", ContextWindow: 128000, MaxTokens: 64},
		Options: ai.StreamOptions{BaseURL: srv.URL + "/v1", APIKey: "sk-test"},
	}
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "k1", "read demo"); err != nil {
		t.Fatal(err)
	}
	snap := wait(t, r, id, "completed")
	toolResults := 0
	for _, e := range snap.Entries {
		if tr, ok := ai.AsToolResult(e.Message); ok {
			toolResults++
			if !tr.IsError || !strings.Contains(ai.MessageText(tr), "output token limit") {
				t.Fatalf("unexpected truncation tool result: %+v", tr)
			}
			if tr.ToolCallID != "call_len" || tr.ToolName != "Read" {
				t.Fatalf("wrong tool call linkage: %+v", tr)
			}
		}
	}
	if toolResults != 1 {
		t.Fatalf("expected 1 synthetic truncation tool result, got %d (entries=%d, err=%s)", toolResults, len(snap.Entries), snap.Error)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("expected exactly 1 model request within budget, got %d", got)
	}
}
