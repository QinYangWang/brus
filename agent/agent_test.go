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
