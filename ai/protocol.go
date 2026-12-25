package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

type Image struct{ MediaType, Base64 string }
type Usage struct {
	Input, Output, CachedInput int
	CostUSD                    float64
}
type Rate struct{ Input, Output float64 } // USD per million tokens
type object = map[string]any
type Responses struct{ Chat }
type Anthropic struct{ Chat }

func (p Responses) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	return p.Chat.generate(ctx, q, emit, false)
}
func (p Anthropic) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	return p.Chat.generate(ctx, q, emit, true)
}
func (p Chat) generate(ctx context.Context, q Request, emit Emit, claude bool) (Result, error) {
	body := object{"model": q.Model, "stream": true}
	var tools, items []object
	var system []string
	for _, t := range q.Tools {
		f := t.Function
		o := object{"name": f.Name, "description": f.Description}
		if claude {
			o["input_schema"] = f.Parameters
		} else {
			o["type"] = "function"
			o["parameters"] = f.Parameters
			o["strict"] = false
		}
		tools = append(tools, o)
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	anchorSet := map[int]bool{}
	if claude && len(q.CacheAnchors) > 0 {
		for _, idx := range q.CacheAnchors {
			if idx >= 0 && idx < len(q.Messages) {
				anchorSet[idx] = true
			}
		}
	}
	msgToItem := make([]int, len(q.Messages))
	for i := range msgToItem {
		msgToItem[i] = -1
	}
	for mi, m := range q.Messages {
		if m.Role == "system" {
			system = append(system, m.Content)
			continue
		}
		if m.Role == "tool" {
			if claude {
				var content any = m.Content
				if len(m.Images) > 0 {
					blocks := make([]object, 0, len(m.Images)+1)
					if m.Content != "" {
						blocks = append(blocks, object{"type": "text", "text": m.Content})
					}
					for _, im := range m.Images {
						blocks = append(blocks, object{"type": "image", "source": object{"type": "base64", "media_type": im.MediaType, "data": im.Base64}})
					}
					content = blocks
				}
				msgToItem[mi] = len(items)
				items = append(items, object{"role": "user", "content": []object{{"type": "tool_result", "tool_use_id": m.CallID, "content": content}}})
			} else {
				var output any = m.Content
				if len(m.Images) > 0 {
					blocks := make([]object, 0, len(m.Images)+1)
					if m.Content != "" {
						blocks = append(blocks, object{"type": "input_text", "text": m.Content})
					}
					for _, im := range m.Images {
						blocks = append(blocks, object{"type": "input_image", "image_url": im.URL()})
					}
					output = blocks
				}
				msgToItem[mi] = len(items)
				items = append(items, object{"type": "function_call_output", "call_id": m.CallID, "output": output})
			}
			continue
		}
		var parts []object
		if claude && m.Role == "assistant" && m.Reasoning != "" && m.ReasoningSignature != "" {
			parts = append(parts, object{"type": "thinking", "thinking": m.Reasoning, "signature": m.ReasoningSignature})
		}
		if m.Content != "" {
			kind := "text"
			if !claude {
				kind = "input_text"
				if m.Role == "assistant" {
					kind = "output_text"
				}
			}
			parts = append(parts, object{"type": kind, "text": m.Content})
		}
		for _, im := range m.Images {
			if claude {
				parts = append(parts, object{"type": "image", "source": object{"type": "base64", "media_type": im.MediaType, "data": im.Base64}})
			} else {
				parts = append(parts, object{"type": "input_image", "image_url": im.URL()})
			}
		}
		if !claude && len(parts) > 0 {
			msgToItem[mi] = len(items)
			items = append(items, object{"role": m.Role, "content": parts})
		}
		for _, call := range m.Calls {
			if claude {
				parts = append(parts, object{"type": "tool_use", "id": call.ID, "name": call.Function.Name, "input": json.RawMessage(call.Function.Arguments)})
			} else {
				msgToItem[mi] = len(items)
				items = append(items, object{"type": "function_call", "name": call.Function.Name, "call_id": call.ID, "arguments": call.Function.Arguments})
			}
		}
		if claude {
			msgToItem[mi] = len(items)
			items = append(items, object{"role": m.Role, "content": parts})
		}
	}
	if claude {
		// Attach up to 2 ephemeral message cache breakpoints (BP2 & BP3), leaving BP1 for system.
		marked := map[int]bool{}
		bpCount := 0
		for mi := range q.Messages {
			if !anchorSet[mi] || bpCount >= 2 {
				continue
			}
			idx := msgToItem[mi]
			if idx < 0 || marked[idx] {
				continue
			}
			blocks, ok := items[idx]["content"].([]object)
			if !ok || len(blocks) == 0 {
				continue
			}
			blocks[len(blocks)-1]["cache_control"] = object{"type": "ephemeral"}
			marked[idx] = true
			bpCount++
		}
		body["messages"] = items
		body["max_tokens"] = 8192
		if len(system) > 0 {
			sysBlocks := make([]object, 0, len(system))
			for _, s := range system {
				if strings.TrimSpace(s) == "" {
					continue
				}
				sysBlocks = append(sysBlocks, object{"type": "text", "text": s})
			}
			if len(sysBlocks) > 0 {
				sysBlocks[len(sysBlocks)-1]["cache_control"] = object{"type": "ephemeral"}
				body["system"] = sysBlocks
			}
		}
	} else {
		body["store"] = false
		body["input"] = items
		if len(system) > 0 {
			body["instructions"] = strings.Join(system, "\n\n")
		}
		if q.CacheKey != "" {
			body["prompt_cache_key"] = q.CacheKey
		}
		if q.Effort != "" {
			body["reasoning"] = object{"effort": q.Effort, "summary": "auto"}
		}
	}
	b, e := json.Marshal(body)
	if e != nil {
		return Result{}, e
	}
	return p.post(ctx, b, claude, func(src io.Reader) (Result, error) { return decodeEvents(src, emit, q.Progress, claude) }, q.CacheKey)
}
func (i Image) URL() string { return "data:" + i.MediaType + ";base64," + i.Base64 }

type counts struct {
	Input              int `json:"input_tokens"`
	Output             int `json:"output_tokens"`
	CacheRead          int `json:"cache_read_input_tokens"`
	InputTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}
type item struct {
	Type, ID, Name, Arguments string
	CallID                    string `json:"call_id"`
	Input                     json.RawMessage
}

func decodeEvents(src io.Reader, emit Emit, progress Emit, claude bool) (Result, error) {
	var r Result
	r.Message.Role = "assistant"
	scan := bufio.NewScanner(io.LimitReader(src, 32<<20))
	scan.Buffer(nil, 4<<20)
	var text, arguments, reasoning, signature strings.Builder
	var block item
	bad := errors.New("invalid or incomplete provider event")
	add := func(id, name, args string) error {
		if id == "" || name == "" || len(args) > 128<<10 || !json.Valid([]byte(args)) || len(r.Message.Calls) >= 32 {
			return bad
		}
		r.Message.Calls = append(r.Message.Calls, Call{id, "function", Function{name, args}})
		return nil
	}
	for scan.Scan() {
		d, ok := strings.CutPrefix(scan.Text(), "data:")
		if !ok {
			continue
		}
		var ev struct {
			Type     string
			Delta    json.RawMessage
			Item     item
			Block    item `json:"content_block"`
			Usage    counts
			Message  struct{ Usage counts }
			Response struct {
				Usage  counts
				Status string
				Output []item
			}
		}
		if json.Unmarshal([]byte(d), &ev) != nil {
			return r, bad
		}
		var chunk string
		switch ev.Type {
		case "error", "response.failed", "response.incomplete":
			return r, bad
		case "response.output_text.delta":
			if json.Unmarshal(ev.Delta, &chunk) != nil {
				return r, bad
			}
		case "response.reasoning_summary_text.delta":
			var s string
			if json.Unmarshal(ev.Delta, &s) == nil && progress != nil {
				if e := progress(s); e != nil {
					return r, e
				}
			}
		case "response.completed":
			if claude || ev.Response.Status != "completed" {
				return r, bad
			}
			for _, it := range ev.Response.Output {
				if it.Type == "function_call" {
					if e := add(it.CallID, it.Name, it.Arguments); e != nil {
						return r, e
					}
				}
			}
			r.Usage.Input = ev.Response.Usage.Input
			r.Usage.Output = ev.Response.Usage.Output
			if ev.Response.Usage.InputTokensDetails.CachedTokens > 0 {
				r.Usage.CachedInput = ev.Response.Usage.InputTokensDetails.CachedTokens
			}
			r.Stop = "stop"
			if len(r.Message.Calls) > 0 {
				r.Stop = "tool_calls"
			}
		case "message_start":
			r.Usage.Input = ev.Message.Usage.Input
			if ev.Message.Usage.CacheRead > 0 {
				r.Usage.CachedInput = ev.Message.Usage.CacheRead
			}
		case "content_block_start":
			block = ev.Block
			arguments.Reset()
		case "content_block_delta", "message_delta":
			var delta struct {
				Type, Text string
				Thinking   string `json:"thinking"`
				Signature  string `json:"signature"`
				Partial    string `json:"partial_json"`
				Stop       string `json:"stop_reason"`
			}
			if json.Unmarshal(ev.Delta, &delta) != nil {
				return r, bad
			}
			switch delta.Type {
			case "text_delta":
				chunk = delta.Text
			case "thinking_delta":
				if delta.Thinking != "" {
					reasoning.WriteString(delta.Thinking)
					if progress != nil {
						if e := progress(delta.Thinking); e != nil {
							return r, e
						}
					}
				}
			case "signature_delta":
				if delta.Signature != "" {
					signature.WriteString(delta.Signature)
				}
			case "input_json_delta":
				arguments.WriteString(delta.Partial)
			}
			if ev.Type == "message_delta" {
				r.Usage.Output = ev.Usage.Output
				if ev.Usage.CacheRead > 0 {
					r.Usage.CachedInput = ev.Usage.CacheRead
				}
				switch delta.Stop {
				case "end_turn", "stop_sequence":
					r.Stop = "stop"
				case "tool_use":
					r.Stop = "tool_calls"
				case "max_tokens":
					r.Stop = "length"
				default:
					return r, bad
				}
			}
		case "content_block_stop":
			if block.Type == "tool_use" {
				args := arguments.String()
				if args == "" {
					args = string(block.Input)
				}
				if e := add(block.ID, block.Name, args); e != nil {
					return r, e
				}
			}
			block = item{}
		}
		if chunk != "" {
			text.WriteString(chunk)
			if e := emit(chunk); e != nil {
				return r, e
			}
		}
		if ev.Type == "response.completed" || claude && ev.Type == "message_stop" {
			if r.Stop == "" {
				return r, bad
			}
			r.Message.Content = text.String()
			if reasoning.Len() > 0 {
				r.Message.Reasoning = reasoning.String()
				r.Message.ReasoningSignature = signature.String()
			}
			r.Tokens = r.Usage.Input + r.Usage.Output
			return r, nil
		}
	}
	if scan.Err() != nil {
		return r, scan.Err()
	}
	return r, io.ErrUnexpectedEOF
}
