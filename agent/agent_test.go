package agent_test

import (
	"context"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/internal/testutil"
	"github.com/QinYangWang/brus/tools"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLoop(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(root+"/x", []byte("original"), 0600)
	e := agent.Engine{Providers: map[string]ai.Provider{"test-model": testutil.Offline{}}, Tools: tools.Files()}
	var m []ai.Message
	for _, s := range []string{"write x no", "read x"} {
		var err error
		m, err = e.Run(t.Context(), root, "test-model", append(m, ai.Message{Role: "user", Content: s}), func(string) error { return nil }, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(m) != 8 || !strings.Contains(m[2].Content, "denied") || m[6].Content != "original" {
		t.Fatal(m)
	}
}

func TestInvokeRichTool(t *testing.T) {
	e := agent.Engine{
		Tools: map[string]agent.Tool{
			"snap": {
				Schema: ai.Schema{Name: "snap"},
				Replay: agent.Safe,
				ExecuteRich: func(context.Context, string, string, ai.Emit) (agent.ToolResult, error) {
					return agent.ToolResult{
						Text:   "captured",
						Images: []ai.Image{{MediaType: "image/jpeg", Base64: "AA=="}, {MediaType: "", Base64: "skip"}},
					}, nil
				},
			},
			"too_many": {
				Schema: ai.Schema{Name: "too_many"},
				Replay: agent.Safe,
				ExecuteRich: func(context.Context, string, string, ai.Emit) (agent.ToolResult, error) {
					return agent.ToolResult{Images: make([]ai.Image, 5)}, nil
				},
			},
			"too_big": {
				Schema: ai.Schema{Name: "too_big"},
				Replay: agent.Safe,
				ExecuteRich: func(context.Context, string, string, ai.Emit) (agent.ToolResult, error) {
					return agent.ToolResult{Images: []ai.Image{{MediaType: "image/jpeg", Base64: strings.Repeat("A", (4<<20)+1)}}}, nil
				},
			},
		},
	}
	msg := e.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "c1", Function: ai.Function{Name: "snap", Arguments: "{}"}}, false)
	if msg.Role != "tool" || msg.CallID != "c1" || msg.Content != "captured" || len(msg.Images) != 1 || msg.Images[0].MediaType != "image/jpeg" {
		t.Fatalf("unexpected rich tool message: %+v", msg)
	}
	if bad := e.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "c2", Function: ai.Function{Name: "too_many", Arguments: "{}"}}, false); !strings.Contains(bad.Content, "too many tool images") || len(bad.Images) != 0 {
		t.Fatalf("expected image count cap error, got %+v", bad)
	}
	if big := e.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "c3", Function: ai.Function{Name: "too_big", Arguments: "{}"}}, false); !strings.Contains(big.Content, "too large") || len(big.Images) != 0 {
		t.Fatalf("expected image size cap error, got %+v", big)
	}
}

func TestToolClassifyAndTimeout(t *testing.T) {
	e := agent.Engine{
		Tools: map[string]agent.Tool{
			"dyn": {
				Schema: ai.Schema{Name: "dyn"},
				Replay: agent.Never,
				Classify: func(raw string) agent.Policy {
					if strings.Contains(raw, `"ro":true`) {
						return agent.Safe
					}
					return agent.Never
				},
				Execute: func(context.Context, string, string) (string, error) {
					return "ran", nil
				},
			},
			"slow": {
				Schema:  ai.Schema{Name: "slow"},
				Replay:  agent.Safe,
				Timeout: 40 * time.Millisecond,
				Execute: func(ctx context.Context, _ string, _ string) (string, error) {
					select {
					case <-time.After(time.Second):
						return "late", nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				},
			},
		},
	}
	if got := e.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "1", Function: ai.Function{Name: "dyn", Arguments: `{"ro":true}`}}, false).Content; got != "ran" {
		t.Fatalf("expected classified Safe call to run unapproved, got %q", got)
	}
	if got := e.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "2", Function: ai.Function{Name: "dyn", Arguments: `{"ro":false}`}}, false).Content; !strings.Contains(got, "denied") {
		t.Fatalf("expected classified Never call to be denied unapproved, got %q", got)
	}
	if got := e.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "3", Function: ai.Function{Name: "slow", Arguments: `{}`}}, false).Content; !strings.Contains(got, "deadline exceeded") {
		t.Fatalf("expected custom Tool.Timeout deadline exceeded, got %q", got)
	}
}

type loopingProvider struct {
	calls        int
	disabledLast bool
}

func (p *loopingProvider) Stream(_ context.Context, q ai.Request, _ ai.Emit) (ai.Result, error) {
	p.calls++
	if q.DisableTools {
		p.disabledLast = true
		return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "wrapped up"}}, nil
	}
	return ai.Result{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{{ID: "c", Type: "function", Function: ai.Function{Name: "noop", Arguments: "{}"}}}}}, nil
}

func TestRunGracefulWindDown(t *testing.T) {
	p := &loopingProvider{}
	e := agent.Engine{
		MaxTurns:  3,
		Providers: map[string]ai.Provider{"loop": p},
		Tools:     map[string]agent.Tool{"noop": {Schema: ai.Schema{Name: "noop"}, Replay: agent.Safe, Execute: func(context.Context, string, string) (string, error) { return "ok", nil }}},
	}
	msgs, err := e.Run(t.Context(), t.TempDir(), "loop", []ai.Message{{Role: "user", Content: "go"}}, nil, nil)
	if err != nil || !p.disabledLast || p.calls != 3 || msgs[len(msgs)-1].Content != "wrapped up" {
		t.Fatalf("expected graceful wind-down: calls=%d disabled=%v err=%v last=%+v", p.calls, p.disabledLast, err, msgs[len(msgs)-1])
	}
}
