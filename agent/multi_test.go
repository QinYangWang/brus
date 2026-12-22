package agent_test

import (
	"context"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
	"testing"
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
