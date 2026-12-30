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

func prepareToolArguments(tool Tool, raw string) (string, map[string]any, error) {
	parsed, err := decodeArguments(raw)
	if err != nil {
		return raw, nil, err
	}
	if tool.PrepareArguments != nil {
		values, err := invokeHook(tool.PrepareArguments, parsed, raw)
		if err != nil {
			return raw, nil, err
		}
		if len(values) > 0 && values[0] != nil {
			switch v := values[0].(type) {
			case string:
				raw = v
			case map[string]any:
				if v == nil {
					break
				}
				encoded, err := json.Marshal(v)
				if err != nil {
					return raw, nil, err
				}
				raw = string(encoded)
			}
			parsed, err = decodeArguments(raw)
			if err != nil {
				return raw, nil, err
			}
		}
	}
	return raw, parsed, nil
}

func ValidateArguments(schema map[string]any, raw string) (map[string]any, error) {
	args, err := decodeArguments(raw)
	if err != nil {
		return nil, err
	}
	return ai.ValidateToolArguments(
		ai.Tool{Function: ai.Schema{Parameters: schema}},
		ai.ToolCall{Arguments: args},
	)
}

func ValidateToolArguments(tool Tool, raw string) (map[string]any, error) {
	_, args, err := prepareToolArguments(tool, raw)
	if err != nil {
		return nil, fmt.Errorf("invalid arguments for tool %q: %w", tool.Schema.Name, err)
	}
	return validatePreparedToolArguments(tool, args)
}

func validatePreparedToolArguments(tool Tool, args map[string]any) (map[string]any, error) {
	validated, err := ai.ValidateToolArguments(
		ai.Tool{Function: tool.Schema},
		ai.ToolCall{Name: tool.Schema.Name, Arguments: args},
	)
	if err != nil {
		return nil, err
	}
	if tool.Validate != nil {
		if err := tool.Validate(validated); err != nil {
			return nil, err
		}
	}
	return validated, nil
}
