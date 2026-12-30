package ai

import "strings"

type object = map[string]any

type nativeRequestSettings struct {
	effort         string
	maxTokens      int
	cacheKey       string
	thinkingBudget *int
}

func nativeSettingsForModel(model Model, tc TranscriptContext, opts StreamOptions, simple bool) nativeRequestSettings {
	level := opts.ThinkingLevel
	if simple {
		if level == "" {
			level = ThinkingOff
		}
		level = ClampThinkingLevel(model, level)
	}
	effort := string(level)
	if mapped, ok := model.ThinkingLevelMap[level]; ok {
		if mapped == nil {
			effort = ""
		} else {
			effort = *mapped
		}
	} else {
		switch level {
		case "", ThinkingOff:
			effort = ""
		case ThinkingXHigh, ThinkingMax:
			effort = string(ThinkingHigh)
		}
	}
	cacheKey := opts.CacheKey
	if cacheKey == "" && opts.CacheRetention != CacheRetentionNone {
		cacheKey = opts.SessionID
	}
	maxTokens := opts.MaxTokens
	if maxTokens <= 0 {
		maxTokens = model.MaxTokens
	}
	if maxTokens > 0 {
		maxTokens = ClampMaxTokensToContext(model, tc, maxTokens)
	}
	var budgetPtr *int
	if effort != "" && effort != string(ThinkingOff) {
		budget := thinkingBudgetForEffort(effort, nil)
		if opts.ThinkingBudgets != (ThinkingBudgets{}) {
			budget = thinkingBudgetForEffortWithBudgets(effort, &opts.ThinkingBudgets)
		}
		budgetPtr = &budget
	}
	return nativeRequestSettings{effort: effort, maxTokens: maxTokens, cacheKey: cacheKey, thinkingBudget: budgetPtr}
}

func dataURLForImage(im ImageContent) string { return dataURL(im.MimeType, im.Data) }

func defaultObjectSchema(params map[string]any) map[string]any {
	if params == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return params
}

func openAIToolDeclaration(tool Tool) object {
	return object{
		"type":     "function",
		"function": object{"name": tool.Name, "description": tool.Description, "parameters": defaultObjectSchema(tool.Parameters)},
	}
}

func resolveToolChoice(choice ToolChoice, name string) (string, string) {
	if n := strings.TrimSpace(name); n != "" {
		return "tool", n
	}
	raw := strings.TrimSpace(string(choice))
	switch strings.ToLower(raw) {
	case "":
		return "", ""
	case "auto":
		return "auto", ""
	case "none":
		return "none", ""
	case "any":
		return "any", ""
	case "required":
		return "required", ""
	default:
		return "tool", raw
	}
}

func wireChatToolChoice(choice ToolChoice, name string) any {
	kind, toolName := resolveToolChoice(choice, name)
	switch kind {
	case "":
		return nil
	case "tool":
		return object{"type": "function", "function": object{"name": toolName}}
	case "any", "required":
		return "required"
	case "none":
		return "none"
	default:
		return "auto"
	}
}

func wireResponsesToolChoice(choice ToolChoice, name string) any {
	kind, toolName := resolveToolChoice(choice, name)
	switch kind {
	case "":
		return nil
	case "tool":
		return object{"type": "function", "name": toolName}
	case "any", "required":
		return "required"
	case "none":
		return "none"
	default:
		return "auto"
	}
}

func wireAnthropicToolChoice(choice ToolChoice, name string) any {
	kind, toolName := resolveToolChoice(choice, name)
	switch kind {
	case "":
		return nil
	case "tool":
		return object{"type": "tool", "name": toolName}
	case "none":
		return object{"type": "none"}
	case "any", "required":
		return object{"type": "any"}
	default:
		return object{"type": "auto"}
	}
}

type chatWireCompat struct {
	isKimi                   bool
	requiresReasoningContent bool
	useMaxTokens             bool
}

func detectChatWireCompat(endpoint, modelID string) chatWireCompat {
	u := strings.ToLower(endpoint)
	m := strings.ToLower(modelID)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(u, s) || strings.Contains(m, s) {
				return true
			}
		}
		return false
	}
	isKimi := has("kimi", "moonshot")
	isDeepSeek := has("deepseek")
	useMaxTokens := isKimi || isDeepSeek || has(
		"bigmodel.cn", "glm-", "z.ai", "together", "chutes",
		"mistral", "dashscope", "qwen", "siliconflow", "minimax",
	)
	return chatWireCompat{isKimi: isKimi, requiresReasoningContent: isKimi || isDeepSeek, useMaxTokens: useMaxTokens}
}

func assistantReasoningText(am *AssistantMessage) string {
	var parts []string
	for _, block := range am.Content {
		if th, ok := asThinking(block); ok && !th.Redacted && th.Type != "redacted_thinking" {
			parts = append(parts, th.Thinking)
		}
	}
	return strings.Join(parts, "")
}

func buildChatCompletionsPayload(model Model, endpoint string, tc TranscriptContext, opts StreamOptions, simple bool) map[string]any {
	prepared := preparedTranscriptForModel(tc, model)
	settings := nativeSettingsForModel(model, prepared, opts, simple)
	compat := detectChatWireCompat(endpoint, model.ID)
	tools := GetCurrentTools(prepared.Messages)
	wire := make([]object, 0, len(prepared.Messages))
	var pendingSystem []string
	var pendingImages []ImageContent
	leadingSystem := true

	flushSystem := func() {
		if len(pendingSystem) == 0 {
			return
		}
		wire = append(wire, object{"role": "system", "content": strings.Join(pendingSystem, "\n\n")})
		pendingSystem = nil
	}
	flushImages := func() {
		if len(pendingImages) == 0 {
			return
		}
		parts := []object{{"type": "text", "text": "Images returned by the preceding tool call(s)."}}
		for _, im := range pendingImages {
			parts = append(parts, object{"type": "image_url", "image_url": object{"url": dataURLForImage(im)}})
		}
		wire = append(wire, object{"role": "user", "content": parts})
		pendingImages = nil
	}

	for _, msg := range prepared.Messages {
		if msg == nil {
			continue
		}
		if sys, ok := AsSystem(msg); ok {
			text := GetSystemMessageText(sys)
			if leadingSystem {
				if text != "" {
					pendingSystem = append(pendingSystem, text)
				}
				continue
			}
			flushImages()
			if text != "" {
				wire = append(wire, object{"role": "system", "content": text})
			}
			continue
		}
		leadingSystem = false
		flushSystem()
		if tr, ok := AsToolResult(msg); ok {
			flushImages()
			text := blocksText(tr.Content)
			var images []ImageContent
			for _, block := range tr.Content {
				if im, ok := asImage(block); ok {
					images = append(images, im)
				}
			}
			if text == "" && len(images) > 0 {
				text = "(see attached image)"
			}
			item := object{"role": "tool", "content": text, "tool_call_id": tr.ToolCallID}
			wire = append(wire, item)
			pendingImages = append(pendingImages, images...)
			continue
		}
		flushImages()
		if u, ok := AsUser(msg); ok {
			var images []ImageContent
			for _, block := range u.Content {
				if im, ok := asImage(block); ok {
					images = append(images, im)
				}
			}
			text := u.Text()
			if len(images) == 0 {
				wire = append(wire, object{"role": "user", "content": text})
			} else {
				parts := []object{{"type": "text", "text": text}}
				for _, im := range images {
					parts = append(parts, object{"type": "image_url", "image_url": object{"url": dataURLForImage(im)}})
				}
				wire = append(wire, object{"role": "user", "content": parts})
			}
			continue
		}
		if am, ok := AsAssistant(msg); ok {
			text := am.Text()
			reasoning := assistantReasoningText(am)
			calls := am.ToolCalls()
			if strings.TrimSpace(text) == "" && reasoning == "" && len(calls) == 0 {
				continue
			}
			item := object{"role": "assistant", "content": text}
			if reasoning != "" {
				item["reasoning_content"] = reasoning
			} else if compat.requiresReasoningContent {
				item["reasoning_content"] = ""
			}
			if len(calls) > 0 {
				toolCalls := make([]object, 0, len(calls))
				for _, call := range calls {
					toolCalls = append(toolCalls, object{
						"id":   call.ID,
						"type": "function",
						"function": object{
							"name":      call.Name,
							"arguments": call.RawArguments(),
						},
					})
				}
				item["tool_calls"] = toolCalls
			}
			wire = append(wire, item)
		}
	}
	flushSystem()
	flushImages()

	body := map[string]any{
		"model":          model.ID,
		"messages":       wire,
		"stream":         true,
		"stream_options": map[string]bool{"include_usage": true},
	}
	if len(tools) > 0 {
		wireTools := make([]object, 0, len(tools))
		for _, tool := range tools {
			wireTools = append(wireTools, openAIToolDeclaration(tool))
		}
		body["tools"] = wireTools
		if choice := wireChatToolChoice(opts.ToolChoice, ""); choice != nil {
			body["tool_choice"] = choice
		}
	}
	if opts.Temperature != nil {
		body["temperature"] = *opts.Temperature
	}
	if settings.maxTokens > 0 {
		if compat.useMaxTokens {
			body["max_tokens"] = settings.maxTokens
		} else {
			body["max_completion_tokens"] = settings.maxTokens
		}
	}
	effort := settings.effort
	if compat.isKimi && (strings.EqualFold(effort, "medium") || strings.EqualFold(effort, "minimal") || strings.EqualFold(effort, "off")) {
		effort = ""
	}
	if effort != "" {
		body["reasoning_effort"] = effort
	}
	return body
}

func buildResponsesPayload(model Model, tc TranscriptContext, opts StreamOptions, simple bool) map[string]any {
	prepared := preparedTranscriptForModel(tc, model)
	settings := nativeSettingsForModel(model, prepared, opts, simple)
	tools := GetCurrentTools(prepared.Messages)
	items := make([]object, 0, len(prepared.Messages))
	var systemParts []string
	for _, msg := range prepared.Messages {
		if msg == nil {
			continue
		}
		if sys, ok := AsSystem(msg); ok {
			if text := GetSystemMessageText(sys); strings.TrimSpace(text) != "" {
				systemParts = append(systemParts, text)
			}
			continue
		}
		if tr, ok := AsToolResult(msg); ok {
			text := blocksText(tr.Content)
			var images []ImageContent
			for _, block := range tr.Content {
				if im, ok := asImage(block); ok {
					images = append(images, im)
				}
			}
			var output any = text
			if len(images) > 0 {
				blocks := make([]object, 0, len(images)+1)
				if text != "" {
					blocks = append(blocks, object{"type": "input_text", "text": text})
				}
				for _, im := range images {
					blocks = append(blocks, object{"type": "input_image", "image_url": dataURLForImage(im)})
				}
				output = blocks
			}
			callID, _, _ := strings.Cut(tr.ToolCallID, "|")
			items = append(items, object{"type": "function_call_output", "call_id": callID, "output": output})
			continue
		}
		if u, ok := AsUser(msg); ok {
			parts := make([]object, 0, len(u.Content))
			for _, block := range u.Content {
				if tx, ok := asText(block); ok {
					parts = append(parts, object{"type": "input_text", "text": tx.Text})
				} else if im, ok := asImage(block); ok {
					parts = append(parts, object{"type": "input_image", "image_url": dataURLForImage(im)})
				}
			}
			if len(parts) > 0 {
				items = append(items, object{"role": "user", "content": parts})
			}
			continue
		}
		if am, ok := AsAssistant(msg); ok {
			parts := make([]object, 0, len(am.Content))
			for _, block := range am.Content {
				if tx, ok := asText(block); ok && tx.Text != "" {
					parts = append(parts, object{"type": "output_text", "text": tx.Text})
				} else if im, ok := asImage(block); ok {
					parts = append(parts, object{"type": "input_image", "image_url": dataURLForImage(im)})
				}
			}
			if len(parts) > 0 {
				items = append(items, object{"role": "assistant", "content": parts})
			}
			for _, call := range am.ToolCalls() {
				callID, itemID, hasItem := strings.Cut(call.ID, "|")
				fc := object{"type": "function_call", "name": call.Name, "call_id": callID, "arguments": call.RawArguments()}
				if hasItem && strings.HasPrefix(itemID, "fc_") {
					isDifferentModel := am.Provider != "" && am.API != "" && am.Provider == model.Provider && am.API == model.API && am.Model != model.ID
					if !isDifferentModel {
						fc["id"] = itemID
					}
				}
				items = append(items, fc)
			}
		}
	}
	body := map[string]any{
		"model":  model.ID,
		"stream": true,
		"store":  false,
		"input":  items,
	}
	if len(systemParts) > 0 {
		body["instructions"] = strings.Join(systemParts, "\n\n")
	}
	if settings.maxTokens > 0 {
		maxTokens := settings.maxTokens
		if maxTokens < 16 {
			maxTokens = 16
		}
		body["max_output_tokens"] = maxTokens
	}
	if settings.cacheKey != "" {
		body["prompt_cache_key"] = settings.cacheKey
	}
	if settings.effort != "" {
		body["reasoning"] = object{"effort": settings.effort, "summary": "auto"}
	}
	if opts.Temperature != nil {
		body["temperature"] = *opts.Temperature
	}
	if len(tools) > 0 {
		wireTools := make([]object, 0, len(tools))
		for _, tool := range tools {
			wireTools = append(wireTools, object{
				"type":        "function",
				"name":        tool.Name,
				"description": tool.Description,
				"parameters":  defaultObjectSchema(tool.Parameters),
				"strict":      false,
			})
		}
		body["tools"] = wireTools
		if choice := wireResponsesToolChoice(opts.ToolChoice, ""); choice != nil {
			body["tool_choice"] = choice
		}
	}
	return body
}

func anthropicUserContent(blocks []ContentBlock) []object {
	parts := make([]object, 0, len(blocks))
	for _, block := range blocks {
		if tx, ok := asText(block); ok {
			parts = append(parts, object{"type": "text", "text": tx.Text})
		} else if im, ok := asImage(block); ok {
			parts = append(parts, object{
				"type":   "image",
				"source": object{"type": "base64", "media_type": im.MimeType, "data": im.Data},
			})
		}
	}
	return parts
}

func buildAnthropicPayload(model Model, tc TranscriptContext, opts StreamOptions, simple bool) map[string]any {
	prepared := preparedTranscriptForModel(tc, model)
	settings := nativeSettingsForModel(model, prepared, opts, simple)
	tools := GetCurrentTools(prepared.Messages)
	messages := make([]object, 0, len(prepared.Messages))
	var system []string
	msgToItem := make([]int, len(prepared.Messages))
	for i := range msgToItem {
		msgToItem[i] = -1
	}
	prevPlainUser := false
	for mi, msg := range prepared.Messages {
		if msg == nil {
			continue
		}
		if sys, ok := AsSystem(msg); ok {
			if text := GetSystemMessageText(sys); strings.TrimSpace(text) != "" {
				system = append(system, text)
			}
			continue
		}
		if tr, ok := AsToolResult(msg); ok {
			prevPlainUser = false
			text := blocksText(tr.Content)
			var images []ImageContent
			for _, block := range tr.Content {
				if im, ok := asImage(block); ok {
					images = append(images, im)
				}
			}
			var content any = text
			if len(images) > 0 {
				blocks := make([]object, 0, len(images)+1)
				if text != "" {
					blocks = append(blocks, object{"type": "text", "text": text})
				}
				for _, im := range images {
					blocks = append(blocks, object{
						"type":   "image",
						"source": object{"type": "base64", "media_type": im.MimeType, "data": im.Data},
					})
				}
				content = blocks
			}
			toolBlock := object{"type": "tool_result", "tool_use_id": tr.ToolCallID, "content": content}
			if tr.IsError {
				toolBlock["is_error"] = true
			}
			if mi > 0 {
				prevIdx := msgToItem[mi-1]
				if prevIdx >= 0 && prevIdx < len(messages) {
					if prevRole, _ := messages[prevIdx]["role"].(string); prevRole == "user" {
						if blocks, ok := messages[prevIdx]["content"].([]object); ok && len(blocks) > 0 {
							if first := blocks[0]; first["type"] == "tool_result" {
								messages[prevIdx]["content"] = append(blocks, toolBlock)
								msgToItem[mi] = prevIdx
								continue
							}
						}
					}
				}
			}
			msgToItem[mi] = len(messages)
			messages = append(messages, object{"role": "user", "content": []object{toolBlock}})
			continue
		}
		if am, ok := AsAssistant(msg); ok {
			parts := make([]object, 0, len(am.Content))
			for _, block := range am.Content {
				if th, ok := asThinking(block); ok {
					if th.Redacted || th.Type == "redacted_thinking" {
						if th.ThinkingSignature != "" {
							parts = append(parts, object{"type": "redacted_thinking", "data": th.ThinkingSignature})
						}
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
				} else if tx, ok := asText(block); ok && tx.Text != "" {
					parts = append(parts, object{"type": "text", "text": tx.Text})
				} else if im, ok := asImage(block); ok {
					parts = append(parts, object{
						"type":   "image",
						"source": object{"type": "base64", "media_type": im.MimeType, "data": im.Data},
					})
				} else if call, ok := asToolCall(block); ok {
					args := call.Arguments
					if args == nil {
						args = map[string]any{}
					}
					parts = append(parts, object{"type": "tool_use", "id": call.ID, "name": call.Name, "input": args})
				}
			}
			if len(parts) > 0 {
				msgToItem[mi] = len(messages)
				messages = append(messages, object{"role": "assistant", "content": parts})
			}
			prevPlainUser = false
			continue
		}
		if u, ok := AsUser(msg); ok {
			parts := anthropicUserContent(u.Content)
			if len(parts) == 0 {
				continue
			}
			if prevPlainUser && len(messages) > 0 {
				lastIdx := len(messages) - 1
				if existing, ok := messages[lastIdx]["content"].([]object); ok {
					messages[lastIdx]["content"] = append(existing, parts...)
					msgToItem[mi] = lastIdx
					prevPlainUser = true
					continue
				}
			}
			msgToItem[mi] = len(messages)
			messages = append(messages, object{"role": "user", "content": parts})
			prevPlainUser = true
		}
	}

	body := map[string]any{
		"model":      model.ID,
		"stream":     true,
		"messages":   messages,
		"max_tokens": settings.maxTokens,
	}
	if body["max_tokens"].(int) <= 0 {
		body["max_tokens"] = 8192
	}
	anchorSet := map[int]bool{}
	for _, idx := range opts.CacheAnchors {
		if idx >= 0 && idx < len(msgToItem) {
			anchorSet[idx] = true
		}
	}
	marked := map[int]bool{}
	bpCount := 0
	for mi := range prepared.Messages {
		if !anchorSet[mi] || bpCount >= 2 {
			continue
		}
		idx := msgToItem[mi]
		if idx < 0 || marked[idx] {
			continue
		}
		if blocks, ok := messages[idx]["content"].([]object); ok && len(blocks) > 0 {
			blocks[len(blocks)-1]["cache_control"] = object{"type": "ephemeral"}
			marked[idx] = true
			bpCount++
		}
	}
	if len(tools) > 0 {
		wireTools := make([]object, 0, len(tools))
		for _, tool := range tools {
			wireTools = append(wireTools, object{
				"name":         tool.Name,
				"description":  tool.Description,
				"input_schema": defaultObjectSchema(tool.Parameters),
			})
		}
		body["tools"] = wireTools
		if choice := wireAnthropicToolChoice(opts.ToolChoice, ""); choice != nil {
			body["tool_choice"] = choice
		}
	}
	if settings.effort != "" && settings.effort != string(ThinkingOff) && settings.thinkingBudget != nil {
		budget := *settings.thinkingBudget
		maxTokens := body["max_tokens"].(int)
		if maxTokens < budget+MinAnswerTokens {
			maxTokens = budget + MinAnswerTokens
			body["max_tokens"] = maxTokens
		}
		body["thinking"] = object{"type": "enabled", "budget_tokens": budget}
		body["temperature"] = 1
	} else if opts.Temperature != nil {
		body["temperature"] = *opts.Temperature
	}
	if len(system) > 0 {
		sysBlocks := make([]object, 0, len(system))
		for _, text := range system {
			sysBlocks = append(sysBlocks, object{"type": "text", "text": text})
		}
		sysBlocks[len(sysBlocks)-1]["cache_control"] = object{"type": "ephemeral"}
		body["system"] = sysBlocks
	}
	return body
}
