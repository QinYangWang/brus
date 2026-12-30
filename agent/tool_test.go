package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

var (
	_ func(agent.AgentOptions) *agent.Agent                                            = agent.NewAgent
	_ func(agent.Tool, context.Context, string, string, func(string)) agent.ToolResult = agent.Tool.ExecuteCall
	_ func(string) string                                                              = agent.TruncatedToolContent
	_ func(agent.Tool, string) (map[string]any, error)                                 = agent.ValidateToolArguments
	_ func([]agent.AgentMessage) []ai.ChatMessage                                      = agent.DefaultConvertToLLM
)

func TestToolDefinitionPolicyAndGates(t *testing.T) {
	tool := agent.Tool{
		Name: "read", Description: "Read a file", Parameters: map[string]any{"type": "object"},
		Replay: agent.Verify, Guidelines: []string{"read carefully"},
	}
	def := tool.Definition()
	if def.Name != "read" || def.Description != "Read a file" || def.Parameters == nil || def.ConstrainedSampling != nil {
		t.Fatalf("unexpected flat definition: %+v", def)
	}
	if tool.PolicyFor(`{}`) != agent.Verify {
		t.Fatalf("expected Replay policy fallback")
	}
	plain := agent.Tool{Name: "x"}
	if plain.PolicyFor(`{}`) != agent.Never {
		t.Fatalf("expected default Never policy")
	}
	tool.Classify = func(raw string) agent.Policy {
		if strings.Contains(raw, "safe") {
			return agent.Safe
		}
		return ""
	}
	if tool.PolicyFor(`{"safe":true}`) != agent.Safe || tool.PolicyFor(`{}`) != agent.Verify {
		t.Fatalf("Classify override/fallback failed")
	}

	g1 := func(context.Context, agent.ToolGateInput) agent.ToolGateResult {
		return agent.ToolGateResult{Decision: agent.GateAllow, Reason: "first", Source: "rule"}
	}
	g2 := func(context.Context, agent.ToolGateInput) agent.ToolGateResult {
		return agent.ToolGateResult{Decision: agent.GateAsk, Reason: "confirm"}
	}
	if got := agent.ChainGates(nil, g1, g2)(context.Background(), agent.ToolGateInput{}); got.Decision != agent.GateAsk || got.Reason != "confirm" {
		t.Fatalf("ChainGates result = %+v", got)
	}
	if agent.ChainGates() != nil {
		t.Fatal("empty ChainGates should be nil")
	}
	if !strings.Contains(agent.TruncatedToolContent("bash"), `"bash"`) || !strings.HasPrefix(agent.TruncatedToolContent("bash"), "error: ") {
		t.Fatalf("unexpected truncation text: %s", agent.TruncatedToolContent("bash"))
	}
}

func TestValidateArgumentsAndIntegerTruncation(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"n":   map[string]any{"type": "integer", "minimum": 1},
			"ok":  map[string]any{"type": "boolean"},
			"tag": map[string]any{"type": "string", "enum": []any{"x", "y"}},
		},
		"required":             []any{"n"},
		"additionalProperties": false,
	}
	got, err := agent.ValidateToolArguments(agent.Tool{Parameters: schema}, `{"n":1.5,"ok":"1"}`)
	if err != nil || got["n"] != float64(1) || got["ok"] != true {
		t.Fatalf("integer truncation/coercion failed: %#v err=%v", got, err)
	}
	raw, err := json.Marshal(got)
	if err != nil || (string(raw) != `{"n":1,"ok":true}` && string(raw) != `{"ok":true,"n":1}`) {
		t.Fatalf("coerced map failed JSON marshal: %s err=%v", raw, err)
	}
	got, err = agent.ValidateToolArguments(agent.Tool{Parameters: schema}, `{"n":"42","tag":"x"}`)
	if err != nil || got["n"] != float64(42) {
		t.Fatalf("string number coercion failed: %#v %v", got, err)
	}
	if got, err := agent.ValidateToolArguments(agent.Tool{Parameters: schema}, ""); err == nil || got != nil {
		t.Fatalf("required field should fail for empty args: %#v %v", got, err)
	}
	open := map[string]any{"type": "object"}
	if got, err := agent.ValidateToolArguments(agent.Tool{Parameters: open}, ""); err != nil || len(got) != 0 {
		t.Fatalf("empty args should decode to {}: %#v %v", got, err)
	}
	for _, raw := range []string{
		`{}`, `{"n":0}`, `{"n":2,"tag":"z"}`, `{"n":2,"extra":1}`,
		`{"n":`, `[1]`, `"text"`, `{"n":1} {"n":2}`, `{"n":1} junk`,
	} {
		if _, err := agent.ValidateToolArguments(agent.Tool{Parameters: schema}, raw); err == nil {
			t.Errorf("expected validation error for %s", raw)
		}
	}
}

func TestValidateToolArgumentsPreparesWithoutMutatingInput(t *testing.T) {
	var seen map[string]any
	tool := agent.Tool{
		Name: "t",
		Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"n": map[string]any{"type": "integer"}}, "required": []any{"n"},
		},
		PrepareArguments: func(args map[string]any) map[string]any {
			seen = args
			args["n"] = args["old"]
			delete(args, "old")
			return args
		},
	}
	got, err := agent.ValidateToolArguments(tool, `{"old":"3.9"}`)
	if err != nil || got["n"] != float64(3) || seen == nil {
		t.Fatalf("PrepareArguments + validation failed: %#v seen=%#v err=%v", got, seen, err)
	}
	if _, exists := seen["old"]; exists {
		t.Fatalf("PrepareArguments map should be a fresh working copy")
	}
}

func TestToolExecuteCallPipeline(t *testing.T) {
	executed := false
	tool := agent.Tool{
		Name: "calc",
		Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"n": map[string]any{"type": "integer"}}, "required": []any{"n"},
		},
		PrepareArguments: func(args map[string]any) map[string]any {
			out := map[string]any{"n": args["value"]}
			return out
		},
		Execute: func(ctx context.Context, root string, argsJSON string, emit func(string)) (agent.ToolResult, error) {
			executed = true
			if root != "/work" {
				t.Errorf("root = %q", root)
			}
			var decoded map[string]any
			dec := json.NewDecoder(strings.NewReader(argsJSON))
			dec.UseNumber()
			if err := dec.Decode(&decoded); err != nil {
				t.Errorf("execute args invalid JSON: %v", err)
			}
			emit("half")
			emit(" full")
			return agent.ToolResult{Content: "n=" + string(argsJSON), Details: map[string]any{"ok": true}}, nil
		},
	}
	var streamed string
	res := tool.ExecuteCall(context.Background(), "/work", `{"value":2.7}`, func(s string) { streamed += s })
	if !executed || res.IsError || res.Content != `n={"n":2}` || streamed != "half full" {
		t.Fatalf("unexpected ExecuteCall result: %+v streamed=%q", res, streamed)
	}

	executed = false
	res = tool.ExecuteCall(context.Background(), "/work", `{"value":"not-a-number"}`, nil)
	if executed || !res.IsError || !strings.HasPrefix(res.Content, "error: ") {
		t.Fatalf("invalid args executed or bad error result: %+v executed=%v", res, executed)
	}
	for _, bad := range []string{`{`, `[1,2]`, `"str"`, `{"value":1} {"value":2}`} {
		executed = false
		res = tool.ExecuteCall(context.Background(), "/work", bad, nil)
		if executed || !res.IsError || !strings.HasPrefix(res.Content, "error: ") {
			t.Fatalf("bad input %q produced %+v executed=%v", bad, res, executed)
		}
	}
}

func TestToolExecuteCallErrorsAndTimeout(t *testing.T) {
	cases := []struct {
		name    string
		returns agent.ToolResult
		err     error
		want    string
	}{
		{"empty error", agent.ToolResult{}, errors.New("boom"), "error: boom"},
		{"partial error", agent.ToolResult{Content: "partial"}, errors.New("boom"), "error: partial"},
		{"flag error", agent.ToolResult{IsError: true, Content: "bad flag"}, nil, "error: bad flag"},
		{"prefixed", agent.ToolResult{IsError: true, Content: "error: already"}, nil, "error: already"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool := agent.Tool{Name: "e", Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
				return tc.returns, tc.err
			}}
			got := tool.ExecuteCall(context.Background(), "", "", nil)
			if !got.IsError || got.Content != tc.want {
				t.Fatalf("got %+v, want Content %q", got, tc.want)
			}
		})
	}

	sawDefaultDeadline := false
	defaultTool := agent.Tool{Timeout: 0, Execute: func(ctx context.Context, _ string, _ string, _ func(string)) (agent.ToolResult, error) {
		if d, ok := ctx.Deadline(); ok {
			remaining := time.Until(d)
			sawDefaultDeadline = remaining > 29*time.Second && remaining <= 30*time.Second
		}
		return agent.ToolResult{Content: "ok"}, nil
	}}
	defaultTool.ExecuteCall(context.Background(), "", "", nil)
	if !sawDefaultDeadline {
		t.Fatal("expected default 30s timeout context")
	}

	timeoutTool := agent.Tool{
		Timeout: 25 * time.Millisecond,
		Execute: func(ctx context.Context, _ string, _ string, _ func(string)) (agent.ToolResult, error) {
			<-ctx.Done()
			return agent.ToolResult{}, ctx.Err()
		},
	}
	start := time.Now()
	res := timeoutTool.ExecuteCall(context.Background(), "", "", nil)
	if time.Since(start) > time.Second || !res.IsError || !strings.Contains(res.Content, context.DeadlineExceeded.Error()) {
		t.Fatalf("timeout behavior wrong: %+v", res)
	}

	nilExec := agent.Tool{Name: "nil"}
	if got := nilExec.ExecuteCall(context.Background(), "", "", nil); !got.IsError || !strings.HasPrefix(got.Content, "error: ") {
		t.Fatalf("nil Execute should return error result: %+v", got)
	}
}
