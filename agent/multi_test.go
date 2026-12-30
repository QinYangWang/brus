package agent_test

import (
	"context"
	"encoding/json"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type scripted struct{}

func (scripted) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	m := ai.Message{Role: "assistant"}
	if q.Messages[len(q.Messages)-1].Role == "user" {
		for _, name := range []string{"list", "read"} {
			m.Calls = append(m.Calls, ai.Call{ID: name, Type: "function", Function: ai.Function{Name: name, Arguments: `{"path":"."}`}})
		}
	} else {
		m.Content = "done"
	}
	return ai.Result{Message: m}, nil
}
func TestHooksAndMultipleCalls(t *testing.T) {
	n := 0
	e := agent.Engine{Tools: tools.Files(), Providers: map[string]ai.Provider{"script": scripted{}}, Transform: func(m []ai.Message) []ai.Message {
		return append([]ai.Message{{Role: "system", Content: "test"}}, m...)
	}, Before: func(ctx context.Context, q *ai.Request) error {
		if q.Messages[0].Role != "system" {
			t.Fatal("transform")
		}
		n++
		return nil
	}, After: func(ctx context.Context, r *ai.Result) error { n++; return nil }}
	m, err := e.Run(t.Context(), t.TempDir(), "script", []ai.Message{{Role: "user", Content: "run"}}, nil, nil)
	if err != nil || len(m) != 5 || m[2].CallID != "list" || m[3].Content != "error: regular file required" || m[4].Content != "done" || n != 4 {
		t.Fatal(m, n, err)
	}
}

type parallelProvider struct {
	mu    sync.Mutex
	calls int
	order []string
}

func (p *parallelProvider) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	p.calls++
	n := p.calls
	if n == 2 {
		for _, m := range q.Messages {
			if m.Role == "tool" {
				p.order = append(p.order, m.CallID)
			}
		}
	}
	p.mu.Unlock()
	if n == 1 {
		return ai.Result{Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "c1", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"a"}`}},
			{ID: "c2", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"b"}`}},
		}}}, nil
	}
	return ai.Result{Message: ai.Message{Role: "assistant", Content: "done"}, Stop: "stop"}, nil
}

func TestRunParallelSafeTools(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a"), []byte("A"), 0600)
	os.WriteFile(filepath.Join(root, "b"), []byte("B"), 0600)
	started := make(chan string, 2)
	release := make(chan struct{})
	var once sync.Once
	closeRelease := func() { once.Do(func() { close(release) }) }
	defer closeRelease()
	files := tools.Files()
	read := files["read"]
	original := read.Execute
	read.Execute = func(ctx context.Context, dir, raw string) (string, error) {
		var a struct{ Path string }
		_ = json.Unmarshal([]byte(raw), &a)
		started <- a.Path
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return original(ctx, dir, raw)
	}
	files["read"] = read
	e := agent.Engine{Providers: map[string]ai.Provider{"script": &parallelProvider{}}, Tools: files}
	type outcome struct {
		m   []ai.Message
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		m, err := e.Run(t.Context(), root, "script", []ai.Message{{Role: "user", Content: "read both"}}, nil, nil)
		done <- outcome{m, err}
	}()
	seen := map[string]bool{}
	for range 2 {
		select {
		case p := <-started:
			seen[p] = true
		case <-time.After(700 * time.Millisecond):
			closeRelease()
			t.Fatal("safe tools did not start concurrently")
		}
	}
	closeRelease()
	out := <-done
	if out.err != nil || !seen["a"] || !seen["b"] || len(out.m) != 5 {
		t.Fatalf("result=%+v seen=%v err=%v", out.m, seen, out.err)
	}
	if out.m[2].CallID != "c1" || out.m[2].Content != "A" || out.m[3].CallID != "c2" || out.m[3].Content != "B" || out.m[4].Content != "done" {
		t.Fatalf("results out of order: %+v", out.m)
	}
}

func TestRunSkipsCallsAfterLengthStop(t *testing.T) {
	executed := false
	e := agent.Engine{
		Providers: map[string]ai.Provider{"script": &scriptedLength{}},
		Tools: map[string]agent.Tool{"read": {
			Schema: ai.Schema{Name: "read"},
			Replay: agent.Safe,
			Execute: func(context.Context, string, string) (string, error) {
				executed = true
				return "x", nil
			},
		}},
	}
	m, err := e.Run(t.Context(), t.TempDir(), "script", []ai.Message{{Role: "user", Content: "go"}}, nil, nil)
	if err != nil || executed {
		t.Fatalf("err=%v executed=%v messages=%+v", err, executed, m)
	}
	if len(m) != 4 || m[2].Role != "tool" || m[2].CallID != "c1" || !strings.Contains(m[2].Content, "output token limit") || m[3].Content != "done" {
		t.Fatalf("unexpected messages: %+v", m)
	}
}

type scriptedLength struct{ n int }

func (p *scriptedLength) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	p.n++
	if p.n == 1 {
		return ai.Result{Stop: "length", Message: ai.Message{Role: "assistant", Content: "partial", Calls: []ai.Call{{ID: "c1", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"a"}`}}}}}, nil
	}
	return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "done"}}, nil
}
