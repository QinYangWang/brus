package ai_test

import (
	"encoding/json"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func TestAgentValidationTruncatesJSONNumberInteger(t *testing.T) {
	tool := agent.Tool{Schema: ai.Schema{
		Name: "setCount",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"n": map[string]any{"type": "integer"},
			},
			"required": []any{"n"},
		},
	}}
	got, err := agent.ValidateToolArguments(tool, `{"n":3.5}`)
	if err != nil {
		t.Fatalf("agent.ValidateToolArguments rejected fractional json.Number: %v", err)
	}
	if got["n"] != float64(3) {
		t.Fatalf("agent validation n = %#v (%T), want float64(3)", got["n"], got["n"])
	}

	direct, err := ai.ValidateToolArguments(ai.Tool{Function: tool.Schema}, map[string]any{"n": json.Number("-2.75")})
	if err != nil {
		t.Fatal(err)
	}
	if direct["n"] != float64(-2) {
		t.Fatalf("direct json.Number truncation = %#v, want float64(-2)", direct["n"])
	}
}
