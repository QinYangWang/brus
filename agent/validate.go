package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

func decodeArguments(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("invalid trailing data after tool arguments: %w", err)
		}
		return nil, errors.New("unexpected trailing JSON after tool arguments")
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("tool arguments must be a JSON object")
	}
	return obj, nil
}

func jsonMarshalArguments(args map[string]any) (string, error) {
	if args == nil {
		args = map[string]any{}
	}
	encoded, err := json.Marshal(args)
	return string(encoded), err
}

func cloneArgumentMap(args map[string]any) map[string]any {
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = v
	}
	return out
}

func applyPrepareArguments(tool Tool, args map[string]any) map[string]any {
	out := cloneArgumentMap(args)
	if tool.PrepareArguments != nil {
		out = tool.PrepareArguments(out)
	}
	return out
}

func validatePreparedArguments(tool Tool, args map[string]any) (map[string]any, error) {
	return ai.ValidateToolArguments(tool.Definition(), args)
}

func prepareToolCallArguments(tool Tool, raw string) (map[string]any, error) {
	parsed, err := decodeArguments(raw)
	if err != nil {
		return nil, err
	}
	return validatePreparedArguments(tool, applyPrepareArguments(tool, parsed))
}

func ValidateToolArguments(tool Tool, raw string) (map[string]any, error) {
	args, err := prepareToolCallArguments(tool, raw)
	if err != nil {
		return nil, fmt.Errorf("invalid arguments for tool %q: %w", tool.Name, err)
	}
	return args, nil
}
