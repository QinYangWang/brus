package ai

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestValidateToolArgumentsFeatures(t *testing.T) {
	tool := Tool{
		Name: "configure",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":     map[string]any{"type": "string", "minLength": 2, "pattern": "^[a-z]+$"},
				"mode":     map[string]any{"enum": []string{"fast", "safe"}},
				"size":     map[string]any{"type": []string{"integer", "null"}},
				"ratio":    map[string]any{"type": "number", "minimum": 0.0, "maximum": 1.0},
				"tags":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1},
				"retries":  map[string]any{"type": "integer", "default": 3},
				"optional": map[string]any{"type": "string"},
				"choice": map[string]any{"anyOf": []any{
					map[string]any{"type": "object", "required": []any{"a"}, "properties": map[string]any{"a": map[string]any{"type": "integer"}}},
					map[string]any{"type": "object", "required": []any{"b"}, "properties": map[string]any{"b": map[string]any{"type": "string"}}},
				}},
			},
			"required":             []any{"name", "mode", "tags", "choice"},
			"additionalProperties": false,
		},
	}
	got, err := ValidateToolArguments(tool, map[string]any{
		"name": "ab", "mode": "fast", "size": "5", "ratio": 0.5, "tags": []any{"a"}, "choice": map[string]any{"a": "7"}, "optional": nil,
	})
	if err != nil {
		t.Fatalf("unexpected validation failure: %v", err)
	}
	if got["size"] != int64(5) && got["size"] != 5 && got["size"] != float64(5) {
		t.Fatalf("expected coerced integer size, got %#v", got["size"])
	}
	if _, exists := got["retries"]; exists {
		t.Fatalf("default annotations must not inject omitted arguments: %#v", got)
	}
	if _, exists := got["optional"]; exists {
		t.Fatalf("expected null non-required optional field dropped, got %#v", got)
	}

	cases := []map[string]any{
		{"mode": "fast", "tags": []any{"a"}, "choice": map[string]any{"a": 1}},
		{"name": "A", "mode": "fast", "tags": []any{"a"}, "choice": map[string]any{"a": 1}},
		{"name": "ab", "mode": "slow", "tags": []any{"a"}, "choice": map[string]any{"a": 1}},
		{"name": "ab", "mode": "fast", "tags": []any{}, "choice": map[string]any{"a": 1}},
		{"name": "ab", "mode": "fast", "tags": []any{"a"}, "ratio": math.NaN(), "choice": map[string]any{"a": 1}},
		{"name": "ab", "mode": "fast", "tags": []any{"a"}, "choice": map[string]any{"a": 1}, "extra": true},
		{"name": "ab", "mode": "fast", "tags": []any{"a"}, "choice": map[string]any{}},
	}
	for i, args := range cases {
		if _, err := ValidateToolArguments(tool, args); err == nil {
			t.Fatalf("case %d expected validation error, got nil", i)
		} else if !strings.Contains(err.Error(), "Validation failed for tool") {
			t.Fatalf("case %d unexpected error format: %v", i, err)
		}
	}
}

func TestValidateToolArgumentsEnvelopesAndRefs(t *testing.T) {
	tool := Tool{
		Name: "refTool",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"val": map[string]any{"$ref": "#/$defs/positive"},
			},
			"required": []any{"val"},
			"$defs": map[string]any{
				"positive": map[string]any{"type": "integer", "exclusiveMinimum": 0},
			},
		},
	}
	args, err := ValidateToolArguments(tool, map[string]any{"val": "4"})
	if err != nil {
		t.Fatalf("coerced string args: %v", err)
	}
	if args["val"] != 4 && args["val"] != int64(4) && args["val"] != float64(4) {
		t.Fatalf("unexpected val %#v", args["val"])
	}
	args, err = ValidateToolArguments(tool, map[string]any{"val": 2})
	if err != nil {
		t.Fatalf("direct args: %v", err)
	}
	if _, err := ValidateToolArguments(tool, map[string]any{"val": -1}); err == nil {
		t.Fatal("expected exclusiveMinimum failure")
	}
	got, err := ValidateToolCall([]Tool{tool}, ToolCall{ID: "c1", Type: "toolCall", Name: "refTool", Arguments: map[string]any{"val": 10}})
	if err != nil || len(got) == 0 {
		t.Fatalf("ValidateToolCall ToolCall: %v %v", got, err)
	}
	numberTool := Tool{Name: "setCount", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{"n": map[string]any{"type": "integer"}}, "required": []any{"n"},
	}}
	numberArgs, err := ValidateToolArguments(numberTool, map[string]any{"n": json.Number("-2.75")})
	if err != nil || numberArgs["n"] != float64(-2) {
		t.Fatalf("json.Number integer truncation: %#v %v", numberArgs, err)
	}
	apTool := Tool{Name: "kv", Parameters: map[string]any{
		"type": "object", "additionalProperties": map[string]any{"type": "integer", "minimum": 1},
	}}
	if _, err := ValidateToolArguments(apTool, map[string]any{"x": "5"}); err != nil {
		t.Fatalf("additionalProperties coerce: %v", err)
	}
	if _, err := ValidateToolArguments(apTool, map[string]any{"x": 0}); err == nil {
		t.Fatal("expected additionalProperties minimum failure")
	}
}

func TestStreamingJSONPartialAndRepair(t *testing.T) {
	v := ParseStreamingJSON(`{"a":"hel`)
	if v["a"] != "hel" {
		t.Fatalf("partial string: %#v", v)
	}
	v = ParseStreamingJSON(`{"nums":[1,2,`)
	arr, ok := v["nums"].([]any)
	if !ok || len(arr) < 2 {
		t.Fatalf("partial array: %#v", v)
	}
	full := ParseToolCallArguments(`{"path":"a\\q"}`)
	if full.ArgumentsError != "" || full.Arguments["path"] != `a\q` {
		t.Fatalf("repair invalid escape: %+v", full)
	}
}
