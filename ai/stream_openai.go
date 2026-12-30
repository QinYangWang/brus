package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

func openAIHeaders(model Model, opts StreamOptions, codex bool) map[string]string {
	headers := MergeHeaders(model.Headers, opts.Headers)
	if _, ok := getHeaderFold(headers, "Authorization"); !ok && opts.APIKey != "" {
		setHeaderFold(headers, "Authorization", "Bearer "+trimOAuthPrefix(opts.APIKey))
	}
	if codex {
		if headers["OpenAI-Beta"] == "" {
			headers["OpenAI-Beta"] = "responses=experimental"
		}
		if headers["originator"] == "" {
			headers["originator"] = "pi"
		}
		if headers["ChatGPT-Account-ID"] == "" {
			claims := jwtClaimPayload(trimOAuthPrefix(opts.APIKey))
			if auth, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
				if id, ok := auth["chatgpt_account_id"].(string); ok && id != "" {
					headers["ChatGPT-Account-ID"] = id
				}
			}
		}
	}
	return headers
}

func streamChatCompletionsPi(model Model, tc TranscriptContext, opts StreamOptions, simple bool) *AssistantEventStream {
	if model.API == "" {
		model.API = APIOpenAICompletions
	}
	b := newAssistantStreamBuilder(model, model.API)
	go func() {
		ctx := opts.Context
		if ctx == nil {
			ctx = context.Background()
		}
		q, _ := legacyRequestForPi(model, tc, opts, simple)
		chat := Chat{URL: chatCompletionsEndpoint(firstNonEmpty(opts.BaseURL, model.BaseURL)), Rate: Rate{Input: model.Cost.Input, Output: model.Cost.Output, CacheRead: model.Cost.CacheRead, CacheWrite: model.Cost.CacheWrite}}
		body, err := chat.buildChatBody(q)
		if err != nil {
			b.fail(err)
			return
		}
		headers := MergeHeaders(model.Headers, opts.Headers)
		if _, ok := getHeaderFold(headers, "Authorization"); !ok && opts.APIKey != "" {
			setHeaderFold(headers, "Authorization", "Bearer "+trimOAuthPrefix(opts.APIKey))
		}
		res, cancel, err := postJSONStream(ctx, chat.URL, bodyBytesToMap(body), model, opts, headers)
		if err != nil {
			b.fail(err)
			return
		}
		defer cancel()
		defer res.Body.Close()
		b.start()
		stop, raw, err := decodeNativeChat(res.Body, opts, model, b)
		if err != nil {
			b.fail(err)
			return
		}
		b.done(stop, raw)
	}()
	return b.stream
}

func decodeNativeChat(src io.Reader, opts StreamOptions, model Model, b *assistantStreamBuilder) (StopReason, string, error) {
	type toolDelta struct {
		Index    int `json:"index"`
		ID       string
		Type     string
		Function Function
	}
	toolSlots := map[int]int{}
	sawFinish := false
	var stopReason StopReason
	rawStop := ""
	err := forEachSSEData(src, func(data []byte) error {
		if strings.TrimSpace(string(data)) == "[DONE]" {
			return errSSEDone
		}
		var chunk struct {
			Error   json.RawMessage `json:"error"`
			Model   string          `json:"model"`
			Choices []struct {
				Finish string `json:"finish_reason"`
				Delta  struct {
					Content          string      `json:"content"`
					Reasoning        string      `json:"reasoning"`
					ReasoningContent string      `json:"reasoning_content"`
					Calls            []toolDelta `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				TotalTokens      int `json:"total_tokens"`
				PromptDetails    struct {
					CachedTokens int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
				CompletionDetails struct {
					ReasoningTokens *int `json:"reasoning_tokens"`
				} `json:"completion_tokens_details"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(data, &chunk); err != nil {
			return errors.New("invalid model stream")
		}
		if opts.OnProviderStreamEvent != nil {
			var raw map[string]any
			if json.Unmarshal(data, &raw) == nil {
				opts.OnProviderStreamEvent(raw, model)
			}
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			err := classifyStreamError(string(chunk.Error))
			if err.Error() == "invalid model stream" {
				err = errors.New("model stream error")
			}
			return err
		}
		if chunk.Model != "" {
			b.setProviderModel(chunk.Model)
		}
		if u := chunk.Usage; u != nil && (u.PromptTokens > 0 || u.CompletionTokens > 0 || u.TotalTokens > 0) {
			cached := u.PromptDetails.CachedTokens
			input := u.PromptTokens - cached
			if input < 0 {
				input = 0
			}
			total := u.TotalTokens
			if total == 0 {
				total = u.PromptTokens + u.CompletionTokens
			}
			b.updateUsage(Usage{Input: input, Output: u.CompletionTokens, CacheRead: cached, CachedInput: cached, Reasoning: u.CompletionDetails.ReasoningTokens, TotalTokens: total})
		}
		for _, choice := range chunk.Choices {
			think := choice.Delta.ReasoningContent
			if think == "" {
				think = choice.Delta.Reasoning
			}
			if think != "" {
				b.thinkingDelta(think, "")
			}
			if choice.Delta.Content != "" {
				b.textDelta(choice.Delta.Content, "")
			}
			for _, td := range choice.Delta.Calls {
				if td.Index < 0 || td.Index >= 32 {
					return errors.New("invalid tool index")
				}
				idx, exists := toolSlots[td.Index]
				if !exists {
					idx = b.addToolCall(ToolCall{Type: "toolCall", ID: td.ID, Name: td.Function.Name})
					toolSlots[td.Index] = idx
					if td.Function.Arguments != "" {
						b.toolCallDelta(idx, td.Function.Arguments)
					}
					continue
				}
				b.toolCallMeta(idx, td.ID, td.Function.Name)
				if td.Function.Arguments != "" {
					b.toolCallDelta(idx, td.Function.Arguments)
				}
			}
			if choice.Finish != "" {
				sawFinish = true
				rawStop = choice.Finish
				switch choice.Finish {
				case "stop":
					stopReason = StopStop
				case "length":
					stopReason = StopLength
				case "tool_calls":
					stopReason = StopToolUse
				case "content_filter":
					return errors.New("Provider stopped with: content_filter")
				default:
					return fmt.Errorf("unhandled finish reason %q", choice.Finish)
				}
			}
		}
		return nil
	})
	if err != nil {
		return "", rawStop, err
	}
	if !sawFinish {
		return "", rawStop, errors.New("OpenAI stream ended without a finish reason")
	}
	b.mu.Lock()
	var unfinished []int
	for idx, block := range b.out.Content {
		if block != nil && block.BlockType() == "toolCall" && !b.ended[idx] {
			unfinished = append(unfinished, idx)
		}
	}
	b.mu.Unlock()
	for _, idx := range unfinished {
		b.endToolCall(idx, ToolCall{})
	}
	return stopReason, rawStop, nil
}

type responseWireItem struct {
	Type             string `json:"type"`
	ID               string `json:"id"`
	CallID           string `json:"call_id"`
	Name             string `json:"name"`
	Arguments        string `json:"arguments"`
	Input            string `json:"input"`
	Namespace        string `json:"namespace"`
	Phase            string `json:"phase"`
	EncryptedContent string `json:"encrypted_content"`
	Summary          []struct {
		Text string `json:"text"`
	} `json:"summary"`
	Content []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
}

type responseSlot struct {
	kind         string
	contentIndex int
	itemID       string
	callID       string
	name         string
	ended        bool
}

func streamResponsesPi(model Model, tc TranscriptContext, opts StreamOptions, simple bool, azure bool, codex bool) *AssistantEventStream {
	if model.API == "" {
		model.API = APIOpenAIResponses
	}
	b := newAssistantStreamBuilder(model, model.API)
	go func() {
		ctx := opts.Context
		if ctx == nil {
			ctx = context.Background()
		}
		base := firstNonEmpty(opts.BaseURL, model.BaseURL)
		var endpoint string
		if codex {
			endpoint = codexEndpoint(base)
		} else if azure {
			endpoint = azureResponsesEndpoint(base, opts.Env)
			if endpoint == "" {
				b.fail(errors.New("Azure OpenAI base URL is required"))
				return
			}
		} else {
			endpoint = responsesEndpoint(base)
		}
		q, _ := legacyRequestForPi(model, tc, opts, simple)
		chat := Chat{URL: endpoint}
		body, err := chat.buildGenerateBodyForModel(q, false, &model)
		if err != nil {
			b.fail(err)
			return
		}
		payload := bodyBytesToMap(body)
		if maxTokens, ok := payload["max_output_tokens"].(float64); ok && maxTokens > 0 && maxTokens < 16 {
			payload["max_output_tokens"] = 16
		}
		headers := openAIHeaders(model, opts, codex)
		if azure {
			headers = MergeHeaders(model.Headers, opts.Headers)
			trimmed := strings.TrimSpace(opts.APIKey)
			if auth, ok := getHeaderFold(headers, "Authorization"); ok {
				setHeaderFold(headers, "Authorization", auth)
				deleteHeaderFold(headers, "api-key")
			} else {
				if strings.HasPrefix(strings.ToLower(trimmed), "bearer ") {
					setHeaderFold(headers, "Authorization", trimmed)
				} else if isJWTToken(trimmed) {
					setHeaderFold(headers, "Authorization", "Bearer "+trimmed)
				} else if trimmed != "" {
					setHeaderFold(headers, "api-key", trimmed)
				}
			}
		}
		res, cancel, err := postJSONStream(ctx, endpoint, payload, model, opts, headers)
		if err != nil {
			b.fail(err)
			return
		}
		defer cancel()
		defer res.Body.Close()
		b.start()
		stop, raw, err := decodeNativeResponses(res.Body, opts, model, b)
		if err != nil {
			b.fail(err)
			return
		}
		b.done(stop, raw)
	}()
	return b.stream
}

func responseToolCallID(item responseWireItem) string {
	if item.ID != "" && item.CallID != "" {
		return item.CallID + "|" + item.ID
	}
	return firstNonEmpty(item.CallID, item.ID)
}

func responseSignature(item responseWireItem) string {
	payload := map[string]any{"v": 1, "id": item.ID}
	if item.Phase != "" {
		payload["phase"] = item.Phase
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

func decodeNativeResponses(src io.Reader, opts StreamOptions, model Model, b *assistantStreamBuilder) (StopReason, string, error) {
	slots := map[int]responseSlot{}
	reasoningByItemID := map[string]int{}
	createSlot := func(item responseWireItem) responseSlot {
		slot := responseSlot{itemID: item.ID, callID: item.CallID, name: item.Name}
		switch item.Type {
		case "reasoning":
			slot.kind = "thinking"
			slot.contentIndex = b.addThinkingBlock(false)
			if item.EncryptedContent != "" {
				sig, _ := json.Marshal(item)
				b.setThinkingSignature(slot.contentIndex, string(sig))
			}
			if item.ID != "" {
				reasoningByItemID[item.ID] = slot.contentIndex
			}
		case "message":
			slot.kind = "text"
			slot.contentIndex = b.addTextBlock()
		case "function_call", "custom_tool_call":
			slot.kind = "toolCall"
			if item.Type == "custom_tool_call" {
				slot.contentIndex = b.addToolCall(ToolCall{Type: "toolCall", ID: responseToolCallID(item), Name: item.Name, Arguments: map[string]any{"input": item.Input}, Namespace: item.Namespace})
			} else {
				args := map[string]any{}
				if item.Arguments != "" {
					args = ParseStreamingJSON(item.Arguments)
				}
				slot.contentIndex = b.addToolCall(ToolCall{Type: "toolCall", ID: responseToolCallID(item), Name: item.Name, Arguments: args, Namespace: item.Namespace})
				if item.Arguments != "" {
					b.toolCallReplaceArgs(slot.contentIndex, item.Arguments)
				}
			}
		}
		return slot
	}
	ensureSlot := func(outputIndex int, item responseWireItem) responseSlot {
		if slot, ok := slots[outputIndex]; ok {
			return slot
		}
		slot := createSlot(item)
		slots[outputIndex] = slot
		return slot
	}
	finishSlotValue := func(slot responseSlot, item responseWireItem) responseSlot {
		switch item.Type {
		case "reasoning":
			var parts []string
			for _, s := range item.Summary {
				parts = append(parts, s.Text)
			}
			text := strings.Join(parts, "\n\n")
			if text == "" {
				var contentParts []string
				for _, c := range item.Content {
					if c.Text != "" {
						contentParts = append(contentParts, c.Text)
					}
				}
				text = strings.Join(contentParts, "\n\n")
			}
			sigBytes, _ := json.Marshal(item)
			b.endThinkingBlock(slot.contentIndex, text, string(sigBytes))
		case "message":
			var texts []string
			for _, c := range item.Content {
				if c.Type == "output_text" || c.Type == "" {
					texts = append(texts, c.Text)
				} else if c.Type == "refusal" {
					texts = append(texts, c.Refusal)
				}
			}
			b.endTextBlock(slot.contentIndex, strings.Join(texts, ""), responseSignature(item))
		case "function_call":
			if item.Arguments != "" {
				b.toolCallReplaceArgs(slot.contentIndex, item.Arguments)
			}
			b.endToolCall(slot.contentIndex, ToolCall{ID: responseToolCallID(item), Name: item.Name, Namespace: item.Namespace})
		case "custom_tool_call":
			raw, _ := json.Marshal(map[string]any{"input": item.Input})
			b.toolCallReplaceArgs(slot.contentIndex, string(raw))
			b.endToolCall(slot.contentIndex, ToolCall{ID: responseToolCallID(item), Name: item.Name, Namespace: item.Namespace})
		}
		slot.ended = true
		return slot
	}
	finishSlot := func(outputIndex int, item responseWireItem) {
		slot := slots[outputIndex]
		expectedKind := "text"
		if item.Type == "reasoning" {
			expectedKind = "thinking"
		} else if item.Type == "function_call" || item.Type == "custom_tool_call" {
			expectedKind = "toolCall"
		}
		if slot.kind != expectedKind {
			slot = createSlot(item)
		}
		slot = finishSlotValue(slot, item)
		if existing, ok := slots[outputIndex]; !ok || existing.contentIndex == slot.contentIndex {
			slots[outputIndex] = slot
		}
	}

	terminalSeen := false
	stopReason := StopStop
	rawStop := ""
	err := forEachSSEData(src, func(data []byte) error {
		if strings.TrimSpace(string(data)) == "[DONE]" {
			return errSSEDone
		}
		var ev struct {
			Type        string          `json:"type"`
			OutputIndex int             `json:"output_index"`
			Delta       json.RawMessage `json:"delta"`
			Item        json.RawMessage `json:"item"`
			Arguments   string          `json:"arguments"`
			ItemID      string          `json:"item_id"`
			Code        string          `json:"code"`
			Message     string          `json:"message"`
			Response    struct {
				ID                string            `json:"id"`
				Status            string            `json:"status"`
				Output            []json.RawMessage `json:"output"`
				Usage             *counts           `json:"usage"`
				IncompleteDetails struct {
					Reason string `json:"reason"`
				} `json:"incomplete_details"`
				Error *struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			} `json:"response"`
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
		deltaText := ""
		_ = json.Unmarshal(ev.Delta, &deltaText)
		switch ev.Type {
		case "response.created":
			b.setResponseID(ev.Response.ID)
		case "response.output_item.added":
			var item responseWireItem
			if err := json.Unmarshal(ev.Item, &item); err != nil {
				return errors.New("invalid model stream")
			}
			ensureSlot(ev.OutputIndex, item)
		case "response.output_text.delta", "response.refusal.delta":
			slot, ok := slots[ev.OutputIndex]
			if !ok || slot.kind != "text" {
				slot = ensureSlot(ev.OutputIndex, responseWireItem{Type: "message"})
			}
			b.textBlockDelta(slot.contentIndex, deltaText, "")
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			slot, ok := slots[ev.OutputIndex]
			if !ok {
				slot = ensureSlot(ev.OutputIndex, responseWireItem{Type: "reasoning"})
			}
			if slot.kind == "thinking" {
				b.thinkingBlockDelta(slot.contentIndex, deltaText, "")
			}
		case "response.reasoning_summary_part.done":
			if slot, ok := slots[ev.OutputIndex]; ok && slot.kind == "thinking" {
				b.thinkingBlockDelta(slot.contentIndex, "\n\n", "")
			}
		case "response.function_call_arguments.delta":
			if slot, ok := slots[ev.OutputIndex]; ok && slot.kind == "toolCall" {
				b.toolCallDelta(slot.contentIndex, deltaText)
			}
		case "response.function_call_arguments.done":
			if slot, ok := slots[ev.OutputIndex]; ok && slot.kind == "toolCall" {
				b.toolCallReplaceArgs(slot.contentIndex, ev.Arguments)
			}
		case "response.output_item.done":
			var item responseWireItem
			if err := json.Unmarshal(ev.Item, &item); err != nil {
				return errors.New("invalid model stream")
			}
			finishSlot(ev.OutputIndex, item)
		case "response.completed", "response.incomplete":
			terminalSeen = true
			b.setResponseID(ev.Response.ID)
			for _, rawItem := range ev.Response.Output {
				var item responseWireItem
				if json.Unmarshal(rawItem, &item) != nil {
					continue
				}
				matched := false
				for idx, slot := range slots {
					if slot.kind == "" || slot.ended {
						continue
					}
					if item.CallID != "" && (slot.callID == item.CallID || item.ID == slot.itemID) || item.ID != "" && slot.itemID == item.ID {
						finishSlot(idx, item)
						matched = true
						break
					}
				}
				if !matched {
					alreadyPresent := false
					if item.Type == "function_call" {
						id := responseToolCallID(item)
						b.mu.Lock()
						for _, block := range b.out.Content {
							if tc, ok := asToolCall(block); ok && (tc.ID == id || item.CallID != "" && strings.HasPrefix(tc.ID, item.CallID+"|")) {
								alreadyPresent = true
								break
							}
						}
						b.mu.Unlock()
					}
					if !alreadyPresent {
						slot := finishSlotValue(createSlot(item), item)
						slots[1000+len(slots)] = slot
					}
				}
				if item.Type == "reasoning" && item.EncryptedContent != "" {
					if contentIdx, ok := reasoningByItemID[item.ID]; ok {
						sig, _ := json.Marshal(item)
						b.setThinkingSignature(contentIdx, string(sig))
					}
				}
			}
			if u := ev.Response.Usage; u != nil {
				cached := u.InputTokensDetails.CachedTokens
				cacheWrite := u.InputTokensDetails.CacheWriteTokens
				input := u.Input - cached - cacheWrite
				if input < 0 {
					input = 0
				}
				total := u.TotalTokens
				if total == 0 {
					total = u.Input + u.Output
				}
				var reasoning *int
				if u.OutputTokensDetails.ReasoningTokens > 0 {
					r := u.OutputTokensDetails.ReasoningTokens
					reasoning = &r
				}
				b.updateUsage(Usage{Input: input, Output: u.Output, CacheRead: cached, CachedInput: cached, CacheWrite: cacheWrite, Reasoning: reasoning, TotalTokens: total})
			}
			status := ev.Response.Status
			rawStop = status
			switch status {
			case "", "completed", "in_progress", "queued":
				stopReason = StopStop
			case "incomplete":
				if ev.Response.IncompleteDetails.Reason == "max_output_tokens" {
					stopReason = StopLength
					rawStop = "incomplete.max_output_tokens"
				} else {
					reason := ev.Response.IncompleteDetails.Reason
					if reason == "" {
						return errors.New("Response incomplete without a provider reason")
					}
					return fmt.Errorf("Response incomplete: %s", reason)
				}
			case "failed", "cancelled":
				if ev.Response.Error != nil && ev.Response.Error.Code != "" {
					raw, _ := json.Marshal(ev.Response.Error)
					if classified := classifyStreamError(string(raw)); classified.Error() != "invalid model stream" {
						return classified
					}
				}
				return errors.New("OpenAI Responses request failed")
			default:
				return fmt.Errorf("unhandled response status %q", status)
			}
		case "response.failed":
			terminalSeen = true
			raw, _ := json.Marshal(ev.Response.Error)
			if classified := classifyStreamError(string(raw)); classified.Error() != "invalid model stream" {
				return classified
			}
			return errors.New("OpenAI Responses request failed")
		case "error":
			raw, _ := json.Marshal(map[string]any{"code": ev.Code, "message": ev.Message})
			err := classifyStreamError(string(raw))
			if err.Error() == "invalid model stream" {
				err = errors.New("OpenAI Responses stream error")
			}
			return err
		}
		return nil
	})
	if err != nil {
		return "", rawStop, err
	}
	if !terminalSeen {
		return "", rawStop, errors.New("OpenAI Responses stream ended before a terminal response event")
	}
	b.mu.Lock()
	var unfinished []int
	for _, slot := range slots {
		if slot.kind == "toolCall" && !slot.ended {
			unfinished = append(unfinished, slot.contentIndex)
		}
	}
	b.mu.Unlock()
	if stopReason == StopToolUse || len(unfinished) > 0 && stopReason != StopLength {
		if len(unfinished) > 0 {
			return "", rawStop, errors.New("OpenAI Responses stream completed with an unfinished tool call")
		}
	}
	return stopReason, rawStop, nil
}
