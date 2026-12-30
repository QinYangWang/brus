package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

type anthropicWireBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Signature string          `json:"signature"`
	Data      string          `json:"data"`
	Input     json.RawMessage `json:"input"`
}

func anthropicHeaders(model Model, opts StreamOptions) map[string]string {
	headers := MergeHeaders(model.Headers, opts.Headers)
	key := strings.TrimSpace(opts.APIKey)
	isOAuth := strings.HasPrefix(key, "oauth:") || strings.HasPrefix(key, "sk-ant-oat")
	if auth, ok := getHeaderFold(headers, "Authorization"); ok {
		setHeaderFold(headers, "Authorization", auth)
	} else {
		if isOAuth {
			setHeaderFold(headers, "Authorization", "Bearer "+trimOAuthPrefix(key))
		} else if key != "" {
			setHeaderFold(headers, "x-api-key", key)
		}
	}
	if isOAuth && headers["anthropic-beta"] == "" {
		setHeaderFold(headers, "anthropic-beta", "oauth-2025-04-20")
	}
	if headers["anthropic-version"] == "" {
		setHeaderFold(headers, "anthropic-version", "2023-06-01")
	}
	if auth, ok := getHeaderFold(headers, "Authorization"); ok && auth != "" {
		deleteHeaderFold(headers, "x-api-key")
	}
	return headers
}

func streamAnthropicPi(model Model, tc TranscriptContext, opts StreamOptions, simple bool) *AssistantEventStream {
	if model.API == "" {
		model.API = APIAnthropicMessages
	}
	b := newAssistantStreamBuilder(model, model.API)
	go func() {
		ctx := opts.Context
		if ctx == nil {
			ctx = context.Background()
		}
		endpoint := anthropicEndpoint(firstNonEmpty(opts.BaseURL, model.BaseURL))
		q, _ := legacyRequestForPi(model, tc, opts, simple)
		chat := Chat{URL: endpoint}
		body, err := chat.buildGenerateBody(q, true)
		if err != nil {
			b.fail(err)
			return
		}
		res, cancel, err := postJSONStream(ctx, endpoint, bodyBytesToMap(body), model, opts, anthropicHeaders(model, opts))
		if err != nil {
			b.fail(err)
			return
		}
		defer cancel()
		defer res.Body.Close()
		b.start()
		stop, raw, err := decodeNativeAnthropic(ctx, res.Body, opts, model, b)
		if err != nil {
			b.fail(err)
			return
		}
		b.done(stop, raw)
	}()
	return b.stream
}

func decodeNativeAnthropic(ctx context.Context, src interface{ Read([]byte) (int, error) }, opts StreamOptions, model Model, b *assistantStreamBuilder) (StopReason, string, error) {
	type slotInfo struct {
		kind  string
		index int
		tool  ToolCall
		ended bool
	}
	slots := map[int]slotInfo{}
	usage := Usage{}
	rawStop := ""
	var stopReason StopReason

	endSlot := func(s slotInfo) {
		if s.ended {
			return
		}
		switch s.kind {
		case "text":
			b.endTextBlock(s.index, "", "")
		case "thinking":
			b.endThinkingBlock(s.index, "", "")
		case "toolCall":
			b.endToolCall(s.index, s.tool)
		}
	}

	err := forEachSSEData(src, func(data []byte) error {
		var ev struct {
			Type         string             `json:"type"`
			Index        int                `json:"index"`
			Delta        json.RawMessage    `json:"delta"`
			ContentBlock anthropicWireBlock `json:"content_block"`
			Usage        *counts            `json:"usage"`
			Message      struct {
				Usage *counts `json:"usage"`
			} `json:"message"`
		}
		if err := json.Unmarshal(data, &ev); err != nil {
			return errors.New("invalid model stream")
		}
		if opts.OnProviderStreamEvent != nil {
			var raw map[string]any
			if json.Unmarshal(data, &raw) == nil {
				opts.OnProviderStreamEvent(raw, model)
			}
		}
		switch ev.Type {
		case "message_start":
			if u := ev.Message.Usage; u != nil {
				usage.Input = u.Input
				usage.CacheRead = u.CacheRead
				usage.CachedInput = u.CacheRead
				usage.CacheWrite = u.CacheWrite
				b.updateUsage(usage)
			}
		case "content_block_start":
			blk := ev.ContentBlock
			s := slotInfo{}
			switch blk.Type {
			case "text":
				s.kind, s.index = "text", b.addTextBlock()
				if blk.Text != "" {
					b.textBlockDelta(s.index, blk.Text, "")
				}
			case "thinking":
				s.kind, s.index = "thinking", b.addThinkingBlock(false)
				if blk.Thinking != "" || blk.Signature != "" {
					b.thinkingBlockDelta(s.index, blk.Thinking, blk.Signature)
				}
			case "redacted_thinking":
				s.kind, s.index = "thinking", b.addThinkingBlock(true)
				sig := firstNonEmpty(blk.Data, blk.Signature)
				b.thinkingBlockDelta(s.index, blk.Thinking, sig)
			case "tool_use":
				args := map[string]any{}
				if len(blk.Input) > 0 {
					_ = json.Unmarshal(blk.Input, &args)
					if args == nil {
						args = map[string]any{}
					}
				}
				tool := ToolCall{Type: "toolCall", ID: blk.ID, Name: blk.Name, Arguments: args}
				s.kind, s.index, s.tool = "toolCall", b.addToolCall(tool), tool
			}
			slots[ev.Index] = s
		case "content_block_delta":
			var delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJSON string `json:"partial_json"`
			}
			if err := json.Unmarshal(ev.Delta, &delta); err != nil {
				return errors.New("invalid model stream")
			}
			s, ok := slots[ev.Index]
			if !ok {
				switch delta.Type {
				case "text_delta":
					s = slotInfo{kind: "text", index: b.addTextBlock()}
				case "thinking_delta", "signature_delta":
					s = slotInfo{kind: "thinking", index: b.addThinkingBlock(false)}
				case "input_json_delta":
					s = slotInfo{kind: "toolCall", index: b.addToolCall(ToolCall{Type: "toolCall", Arguments: map[string]any{}})}
				}
				slots[ev.Index] = s
			}
			switch delta.Type {
			case "text_delta":
				b.textBlockDelta(s.index, delta.Text, "")
			case "thinking_delta":
				b.thinkingBlockDelta(s.index, delta.Thinking, "")
			case "signature_delta":
				b.thinkingBlockDelta(s.index, "", delta.Signature)
			case "input_json_delta":
				b.toolCallDelta(s.index, delta.PartialJSON)
			}
		case "content_block_stop":
			if s, ok := slots[ev.Index]; ok {
				endSlot(s)
				s.ended = true
				slots[ev.Index] = s
			}
		case "message_delta":
			var delta struct {
				StopReason string `json:"stop_reason"`
			}
			if len(ev.Delta) > 0 {
				_ = json.Unmarshal(ev.Delta, &delta)
			}
			if ev.Usage != nil {
				if ev.Usage.Output > 0 || usage.Output == 0 {
					usage.Output = ev.Usage.Output
				}
				if ev.Usage.Input > 0 {
					usage.Input = ev.Usage.Input
				}
				if ev.Usage.CacheRead > 0 {
					usage.CacheRead, usage.CachedInput = ev.Usage.CacheRead, ev.Usage.CacheRead
				}
				if ev.Usage.CacheWrite > 0 {
					usage.CacheWrite = ev.Usage.CacheWrite
				}
				b.updateUsage(usage)
			}
			if delta.StopReason != "" {
				rawStop = delta.StopReason
				switch delta.StopReason {
				case "end_turn", "stop_sequence", "pause_turn":
					stopReason = StopStop
				case "max_tokens":
					stopReason = StopLength
				case "tool_use":
					stopReason = StopToolUse
				case "refusal":
					return errors.New("The model refused to complete the request")
				case "sensitive":
					return errors.New("Provider stopped with: sensitive")
				case "schema_enforcement_failed":
					return errors.New("Claude's output did not match a strict schema (schema_enforcement_failed)")
				default:
					return errors.New("unhandled Anthropic stop reason")
				}
			}
		case "error":
			err := classifyStreamError(string(data))
			if err.Error() == "invalid model stream" {
				err = errors.New("Anthropic stream error")
			}
			return err
		}
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return "", rawStop, ctx.Err()
		}
		return "", rawStop, err
	}
	if stopReason == "" || stopReason == StopPending {
		return "", rawStop, errors.New("Anthropic stream ended without a stop reason")
	}
	for _, s := range slots {
		endSlot(s)
	}
	return stopReason, rawStop, nil
}
