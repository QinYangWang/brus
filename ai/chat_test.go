package ai

import (
	"context"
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
func FuzzStream(f *testing.F) {
	f.Add(sample)
	f.Fuzz(func(t *testing.T, s string) { parse(strings.NewReader(s), func(string) error { return nil }) })
}
func BenchmarkStream(b *testing.B) {
	for b.Loop() {
		parse(strings.NewReader(sample), func(string) error { return nil })
	}
}
