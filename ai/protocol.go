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
	Input            int           `json:"input"`
	Output           int           `json:"output"`
	CachedInput      int           `json:"cachedInput,omitempty"`
	CostUSD          float64       `json:"costUSD,omitempty"`
	CacheRead        int           `json:"cacheRead,omitempty"`
	CacheWrite       int           `json:"cacheWrite,omitempty"`
	CacheWrite1h     int           `json:"cacheWrite1h,omitempty"`
	Reasoning        *int          `json:"reasoning,omitempty"`
	ImageOutput      *int          `json:"imageOutput,omitempty"`
	TotalTokens      int           `json:"totalTokens,omitempty"`
	Cost             CostBreakdown `json:"cost"`
	CostFromProvider bool          `json:"costFromProvider,omitempty"`
}
type Rate struct {
	Input, Output         float64 // USD per million tokens
	CacheRead, CacheWrite float64
}
type object = map[string]any

type chatAuthMode uint8

const (
	chatAuthDefault chatAuthMode = iota
	chatAuthAzure
)

type Responses struct{ Chat }
type Anthropic struct{ Chat }

func (p Responses) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	return p.Chat.generate(ctx, q, emit, false)
}
func (p Anthropic) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	return p.Chat.generate(ctx, q, emit, true)
}
func (p Chat) generate(ctx context.Context, q Request, emit Emit, claude bool) (Result, error) {
	body, err := p.buildGenerateBody(q, claude)
	if err != nil {
		return Result{}, err
	}
	return p.post(ctx, body, claude, func(src io.Reader) (Result, error) { return decodeEvents(src, emit, q.Progress, claude) }, q.CacheKey)
}

func (p Chat) buildGenerateBody(q Request, claude bool) ([]byte, error) {
	return p.buildGenerateBodyForModel(q, claude, nil)
}

func (p Chat) buildGenerateBodyForModel(q Request, claude bool, targetModel *Model) ([]byte, error) {
	q.Messages = normalizeTranscript(q.Messages)
	if q.DisableTools {
		q.Messages = flattenToolMessages(q.Messages)
	}
	body := object{"model": q.Model, "stream": true}
	var tools, items []object
	var system []string
	for _, t := range q.Tools {
		if q.DisableTools {
			break
		}
		f := t.ToolSchema()
		o := object{"name": f.Name, "description": f.Description}
		if claude {
			params := f.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			o["input_schema"] = params
		} else {
			o["type"] = "function"
			params := f.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			o["parameters"] = params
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
	prevPlainUser := false
	for mi, m := range q.Messages {
		if m.Role == "system" {
			system = append(system, m.Content)
			continue
		}
		if m.Role == "tool" {
			prevPlainUser = false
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
				toolBlock := object{"type": "tool_result", "tool_use_id": m.CallID, "content": content}
				if m.IsError {
					toolBlock["is_error"] = true
				}
				if mi > 0 && q.Messages[mi-1].Role == "tool" {
					idx := msgToItem[mi-1]
					if idx >= 0 && idx < len(items) {
						if blocks, ok := items[idx]["content"].([]object); ok {
							items[idx]["content"] = append(blocks, toolBlock)
							msgToItem[mi] = idx
							continue
						}
					}
				}
				msgToItem[mi] = len(items)
				items = append(items, object{"role": "user", "content": []object{toolBlock}})
			} else {
				callID, _, _ := strings.Cut(m.CallID, "|")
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
				items = append(items, object{"type": "function_call_output", "call_id": callID, "output": output})
			}
			continue
		}
		var parts []object
		if claude && m.Role == "assistant" {
			if len(m.ThinkingBlocks) > 0 {
				for _, th := range m.ThinkingBlocks {
					if th.Redacted || th.Type == "redacted_thinking" {
						parts = append(parts, object{"type": "redacted_thinking", "data": th.ThinkingSignature})
						continue
					}
					if strings.TrimSpace(th.Thinking) == "" && th.ThinkingSignature == "" {
						continue
					}
					blk := object{"type": "thinking", "thinking": th.Thinking}
					if th.ThinkingSignature != "" {
						blk["signature"] = th.ThinkingSignature
					}
					parts = append(parts, blk)
				}
			} else if m.Reasoning != "" {
				blk := object{"type": "thinking", "thinking": m.Reasoning}
				if m.ReasoningSignature != "" {
					blk["signature"] = m.ReasoningSignature
				}
				parts = append(parts, blk)
			}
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
				callID, itemID, hasItem := strings.Cut(call.ID, "|")
				fc := object{"type": "function_call", "name": call.Function.Name, "call_id": callID, "arguments": call.Function.Arguments}
				if hasItem && strings.HasPrefix(itemID, "fc_") {
					isDifferentModel := targetModel != nil && m.Provider != "" && m.API != "" &&
						m.Provider == targetModel.Provider && m.API == targetModel.API && m.Model != targetModel.ID
					if !isDifferentModel {
						fc["id"] = itemID
					}
				}
				items = append(items, fc)
			}
		}
		if claude {
			if len(parts) == 0 {
				continue
			}
			if m.Role == "user" && prevPlainUser && len(items) > 0 {
				lastIdx := len(items) - 1
				if existing, ok := items[lastIdx]["content"].([]object); ok {
					items[lastIdx]["content"] = append(existing, parts...)
					msgToItem[mi] = lastIdx
					continue
				}
			}
			msgToItem[mi] = len(items)
			items = append(items, object{"role": m.Role, "content": parts})
			prevPlainUser = m.Role == "user"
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
		if q.MaxOutputTokens > 0 {
			body["max_tokens"] = q.MaxOutputTokens
		}
		if len(tools) > 0 {
			if tc := wireAnthropicToolChoice(q.ToolChoice, q.ToolChoiceName); tc != nil {
				body["tool_choice"] = tc
			}
		}
		thinkingEnabled := q.Effort != "" && q.Effort != string(ThinkingOff)
		if thinkingEnabled {
			budget := thinkingBudgetForEffort(q.Effort, q.ThinkingBudget)
			maxTokens := body["max_tokens"].(int)
			if maxTokens < budget+MinAnswerTokens {
				maxTokens = budget + MinAnswerTokens
				body["max_tokens"] = maxTokens
			}
			body["thinking"] = object{"type": "enabled", "budget_tokens": budget}
			body["temperature"] = 1
		} else if q.Temperature != nil {
			body["temperature"] = *q.Temperature
		}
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
		if q.MaxOutputTokens > 0 {
			maxTokens := q.MaxOutputTokens
			if maxTokens < 16 {
				maxTokens = 16
			}
			body["max_output_tokens"] = maxTokens
		}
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
		if len(tools) > 0 {
			if tc := wireResponsesToolChoice(q.ToolChoice, q.ToolChoiceName); tc != nil {
				body["tool_choice"] = tc
			}
		}
		if q.Temperature != nil {
			body["temperature"] = *q.Temperature
		}
	}
	return json.Marshal(body)
}
func (i Image) URL() string { return "data:" + i.MediaType + ";base64," + i.Base64 }

type counts struct {
	Input               int `json:"input_tokens"`
	Output              int `json:"output_tokens"`
	TotalTokens         int `json:"total_tokens"`
	CacheWrite          int `json:"cache_creation_input_tokens"`
	CacheRead           int `json:"cache_read_input_tokens"`
	OutputTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
	InputTokensDetails struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"input_tokens_details"`
}
type item struct {
	Type, ID, Name, Arguments string
	CallID                    string `json:"call_id"`
	Input                     json.RawMessage
	Thinking                  string `json:"thinking"`
	Signature                 string `json:"signature"`
	Data                      string `json:"data"`
}

func legacyFunctionCallID(it item) string {
	if it.CallID != "" && it.ID != "" {
		return it.CallID + "|" + it.ID
	}
	return firstNonEmpty(it.CallID, it.ID)
}

func decodeEvents(src io.Reader, emit Emit, progress Emit, claude bool) (Result, error) {
	var r Result
	r.Message.Role = "assistant"
	scan := bufio.NewScanner(io.LimitReader(src, 32<<20))
	scan.Buffer(nil, 4<<20)
	var text, arguments, reasoning, signature strings.Builder
	var block item
	activeThinking := -1
	seenCallIDs := map[string]bool{}
	callArgBufs := map[int]*strings.Builder{}
	bad := errors.New("invalid or incomplete provider event")
	add := func(id, name, args string) error {
		if seenCallIDs[id] && id != "" {
			return nil
		}
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		if !json.Valid([]byte(args)) {
			parsed := ParseToolCallArguments(args)
			if parsed.ArgumentsError != "" {
				return bad
			}
			if fixed, err := json.Marshal(parsed.Arguments); err == nil {
				args = string(fixed)
			}
		}
		if id == "" || name == "" || len(args) > 128<<10 || len(r.Message.Calls) >= 32 {
			return bad
		}
		seenCallIDs[id] = true
		r.Message.Calls = append(r.Message.Calls, Call{id, "function", Function{name, args}})
		return nil
	}
	for scan.Scan() {
		d, ok := strings.CutPrefix(scan.Text(), "data:")
		if !ok {
			continue
		}
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		var ev struct {
			Type        string
			OutputIndex int
			Arguments   string
			Delta       json.RawMessage
			Item        item
			Block       item `json:"content_block"`
			Usage       counts
			Message     struct{ Usage counts }
			Response    struct {
				Usage             counts
				Status            string
				Output            []item
				IncompleteDetails struct {
					Reason string `json:"reason"`
				}
			}
		}
		if json.Unmarshal([]byte(d), &ev) != nil {
			return r, bad
		}
		var chunk string
		switch ev.Type {
		case "error", "response.failed":
			if err := classifyStreamError(d); err.Error() != "invalid model stream" {
				return r, err
			}
			return r, bad
		case "response.incomplete":
			if ev.Response.IncompleteDetails.Reason != "max_output_tokens" {
				if err := classifyStreamError(d); err.Error() != "invalid model stream" {
					return r, err
				}
				return r, bad
			}
			for _, it := range ev.Response.Output {
				if it.Type == "function_call" {
					if e := add(legacyFunctionCallID(it), it.Name, it.Arguments); e != nil {
						r.Message.Calls = append(r.Message.Calls, Call{ID: it.CallID, Type: "function", Function: Function{Name: it.Name, Arguments: it.Arguments}})
					}
				}
			}
			r.Usage.Input = ev.Response.Usage.Input
			r.Usage.Output = ev.Response.Usage.Output
			r.Usage.CacheRead = ev.Response.Usage.InputTokensDetails.CachedTokens
			r.Usage.CachedInput = r.Usage.CacheRead
			r.Usage.TotalTokens = r.Usage.Input + r.Usage.Output
			r.Stop = "length"
			r.Message.Content = text.String()
			r.Tokens = r.Usage.Input + r.Usage.Output
			return r, nil
		case "response.output_text.delta":
			if json.Unmarshal(ev.Delta, &chunk) != nil {
				return r, bad
			}
		case "response.output_item.added":
			if ev.Item.Type == "function_call" && ev.Item.Arguments != "" {
				buf := &strings.Builder{}
				buf.WriteString(ev.Item.Arguments)
				callArgBufs[ev.OutputIndex] = buf
			}
		case "response.function_call_arguments.delta":
			var s string
			if json.Unmarshal(ev.Delta, &s) == nil {
				buf := callArgBufs[ev.OutputIndex]
				if buf == nil {
					buf = &strings.Builder{}
					callArgBufs[ev.OutputIndex] = buf
				}
				buf.WriteString(s)
			}
		case "response.function_call_arguments.done":
			if ev.Arguments != "" {
				buf := &strings.Builder{}
				buf.WriteString(ev.Arguments)
				callArgBufs[ev.OutputIndex] = buf
			}
		case "response.output_item.done":
			if !claude && ev.Item.Type == "function_call" {
				args := ev.Item.Arguments
				if args == "" && callArgBufs[ev.OutputIndex] != nil {
					args = callArgBufs[ev.OutputIndex].String()
				}
				if e := add(legacyFunctionCallID(ev.Item), ev.Item.Name, args); e != nil {
					return r, e
				}
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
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
					if e := add(legacyFunctionCallID(it), it.Name, it.Arguments); e != nil {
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
			if ev.Response.Status == "incomplete" {
				r.Stop = "length"
			}
			if len(r.Message.Calls) > 0 {
				r.Stop = "tool_calls"
			}
		case "message_start":
			r.Usage.Input = ev.Message.Usage.Input
			r.Usage.CacheWrite = ev.Message.Usage.CacheWrite
			r.Usage.CacheRead = ev.Message.Usage.CacheRead
			if ev.Message.Usage.CacheRead > 0 {
				r.Usage.CachedInput = ev.Message.Usage.CacheRead
			}
		case "content_block_start":
			block = ev.Block
			activeThinking = -1
			if claude && (block.Type == "thinking" || block.Type == "redacted_thinking") {
				th := ThinkingContent{Type: "thinking", Redacted: block.Type == "redacted_thinking"}
				if th.Redacted {
					th.ThinkingSignature = block.Data
				} else {
					th.Thinking = block.Thinking
					th.ThinkingSignature = block.Signature
					if block.Thinking != "" {
						reasoning.WriteString(block.Thinking)
						if progress != nil {
							if e := progress(block.Thinking); e != nil {
								return r, e
							}
						}
					}
				}
				r.Message.ThinkingBlocks = append(r.Message.ThinkingBlocks, th)
				activeThinking = len(r.Message.ThinkingBlocks) - 1
			}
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
					if claude && activeThinking >= 0 && activeThinking < len(r.Message.ThinkingBlocks) {
						r.Message.ThinkingBlocks[activeThinking].Thinking += delta.Thinking
					}
					if progress != nil {
						if e := progress(delta.Thinking); e != nil {
							return r, e
						}
					}
				}
			case "signature_delta":
				if delta.Signature != "" {
					signature.WriteString(delta.Signature)
					if claude && activeThinking >= 0 && activeThinking < len(r.Message.ThinkingBlocks) {
						r.Message.ThinkingBlocks[activeThinking].ThinkingSignature += delta.Signature
					}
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
			activeThinking = -1
			block = item{}
		}
		if chunk != "" {
			text.WriteString(chunk)
			if emit != nil {
				if e := emit(chunk); e != nil {
					return r, e
				}
			}
		}
		if ev.Type == "response.completed" || claude && ev.Type == "message_stop" {
			if r.Stop == "" {
				return r, bad
			}
			r.Message.Content = text.String()
			if reasoning.Len() > 0 {
				r.Message.Reasoning = reasoning.String()
			}
			if claude && len(r.Message.ThinkingBlocks) > 0 {
				for _, th := range r.Message.ThinkingBlocks {
					if !th.Redacted && th.ThinkingSignature != "" {
						r.Message.ReasoningSignature = th.ThinkingSignature
						break
					}
				}
			}
			if r.Message.ReasoningSignature == "" && signature.Len() > 0 {
				r.Message.ReasoningSignature = signature.String()
			}
			r.Tokens = r.Usage.Input + r.Usage.Output
			if r.Usage.TotalTokens == 0 {
				r.Usage.TotalTokens = r.Tokens
			}
			return r, nil
		}
	}
	if scan.Err() != nil {
		return r, scan.Err()
	}
	return r, io.ErrUnexpectedEOF
}
