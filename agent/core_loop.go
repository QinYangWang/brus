package agent

import (
	"context"
	"errors"
	"time"

	"github.com/QinYangWang/brus/ai"
)

func snapshotAgentContext(c AgentContext) AgentContext {
	return AgentContext{Messages: cloneMessages(c.Messages), Tools: append([]Tool(nil), c.Tools...)}
}

func contextFromUpdate(value any, fallback AgentContext) AgentContext {
	switch v := value.(type) {
	case AgentContext:
		return snapshotAgentContext(v)
	case *AgentContext:
		if v != nil {
			return snapshotAgentContext(*v)
		}
	}
	return fallback
}

func normalizedThinking(level string) string {
	if level == "" {
		return "off"
	}
	return level
}

func parseLoopUpdate(values []any) *AgentLoopTurnUpdate {
	if len(values) == 0 || values[0] == nil {
		return nil
	}
	switch v := values[0].(type) {
	case AgentLoopTurnUpdate:
		return &v
	case *AgentLoopTurnUpdate:
		return v
	case map[string]any:
		u := &AgentLoopTurnUpdate{}
		if m, ok := v["model"].(string); ok {
			u.Model = m
		}
		if t, ok := v["thinkingLevel"].(string); ok {
			u.ThinkingLevel = t
		} else if t, ok := v["thinking_level"].(string); ok {
			u.ThinkingLevel = t
		}
		if c, exists := v["context"]; exists {
			u.Context = c
		}
		if m, exists := v["model"]; exists {
			switch mv := m.(type) {
			case string:
				u.Model = mv
			case ai.Model:
				u.ModelSpec = mv
				u.Model = mv.ID
			case *ai.Model:
				if mv != nil {
					u.ModelSpec = *mv
					u.Model = mv.ID
				}
			}
		}
		for _, key := range []string{"modelSpec", "model_spec"} {
			if m, exists := v[key]; exists {
				switch mv := m.(type) {
				case ai.Model:
					u.ModelSpec = mv
					if u.Model == "" {
						u.Model = mv.ID
					}
				case *ai.Model:
					if mv != nil {
						u.ModelSpec = *mv
						if u.Model == "" {
							u.Model = mv.ID
						}
					}
				}
			}
		}
		if msgs, ok := v["messages"].([]AgentMessage); ok {
			u.Messages = msgs
		}
		return u
	}
	return nil
}

func parseTurnDecision(values []any) string {
	v := firstHookValue(values)
	switch d := v.(type) {
	case AgentTurnDecision:
		return d.Action
	case *AgentTurnDecision:
		if d != nil {
			return d.Action
		}
	case string:
		return d
	case map[string]any:
		action, _ := d["action"].(string)
		return action
	}
	return ""
}

func applyModelUpdate(update *AgentLoopTurnUpdate, modelSpec *ai.Model, model *string) {
	if update.ModelSpec.ID != "" || update.ModelSpec.Provider != "" || update.ModelSpec.API != "" {
		*modelSpec = update.ModelSpec
		*model = update.ModelSpec.ID
	} else if update.Model != "" {
		*model = update.Model
		modelSpec.ID = update.Model
	}
}

func (a *Agent) runLoop(ctx context.Context, settings runSettings, initial []AgentMessage, continuation, skipInitialSteering bool) error {
	a.mu.Lock()
	currentContext := AgentContext{Messages: cloneMessages(a.state.Messages), Tools: append([]Tool(nil), a.state.Tools...)}
	a.mu.Unlock()
	modelSpec := settings.modelSpec
	if modelSpec.ID == "" {
		modelSpec.ID = settings.model
	}
	model := modelSpec.ID
	thinkingLevel := normalizedThinking(settings.thinkingLevel)
	newMessages := []AgentMessage{}
	if err := a.emit(ctx, AgentEvent{Type: EventAgentStart}); err != nil {
		return err
	}
	if err := a.emit(ctx, AgentEvent{Type: EventTurnStart}); err != nil {
		return err
	}
	if !continuation {
		for _, msg := range initial {
			if err := a.emit(ctx, AgentEvent{Type: EventMessageStart, Message: msg}); err != nil {
				return err
			}
			if err := a.emit(ctx, AgentEvent{Type: EventMessageEnd, Message: msg}); err != nil {
				return err
			}
			currentContext.Messages = append(currentContext.Messages, cloneMessage(msg))
			newMessages = append(newMessages, cloneMessage(msg))
		}
	}
	var pendingMessages []AgentMessage
	if !skipInitialSteering {
		pendingMessages = a.drainSteering()
	}
	var lastCompletedTurn *AgentTurnContext
	explicitContinuation := false
	providerTurns := 0
	for {
		hasMoreToolCalls := true
		for hasMoreToolCalls || len(pendingMessages) > 0 {
			if settings.maxTurns > 0 && providerTurns >= settings.maxTurns {
				return a.emit(ctx, AgentEvent{Type: EventAgentEnd, Messages: newMessages})
			}
			var preparedMessages []AgentMessage
			if lastCompletedTurn != nil {
				hook := settings.prepareNextTurnWithContext
				if hook == nil {
					hook = settings.prepareNextTurn
				}
				if hook != nil {
					turn := *lastCompletedTurn
					turn.Context = snapshotAgentContext(currentContext)
					turn.NewMessages = cloneMessages(newMessages)
					values, err := invokeHook(hook, ctx, turn)
					if err != nil {
						return err
					}
					if update := parseLoopUpdate(values); update != nil {
						if update.Context != nil {
							currentContext = contextFromUpdate(update.Context, currentContext)
						}
						preparedMessages = cloneMessages(update.Messages)
						applyModelUpdate(update, &modelSpec, &model)
						if update.ThinkingLevel != "" {
							thinkingLevel = normalizedThinking(update.ThinkingLevel)
						}
					}
				}
				if len(pendingMessages) == 0 {
					pendingMessages = a.drainSteering()
				}
				if err := a.emit(ctx, AgentEvent{Type: EventTurnStart}); err != nil {
					return err
				}
			}
			combined := append(cloneMessages(preparedMessages), pendingMessages...)
			for _, message := range declareToolChanges(currentContext.Messages, combined, currentContext.Tools) {
				if err := a.emit(ctx, AgentEvent{Type: EventMessageStart, Message: message}); err != nil {
					return err
				}
				if err := a.emit(ctx, AgentEvent{Type: EventMessageEnd, Message: message}); err != nil {
					return err
				}
				currentContext.Messages = append(currentContext.Messages, cloneMessage(message))
				newMessages = append(newMessages, cloneMessage(message))
			}
			pendingMessages = nil
			if settings.prepareRequest != nil {
				reqCtx := PrepareRequestContext{Context: snapshotAgentContext(currentContext), Model: model, ThinkingLevel: thinkingLevel}
				values, err := invokeHook(settings.prepareRequest, ctx, reqCtx)
				if err != nil {
					return err
				}
				if update := parseLoopUpdate(values); update != nil {
					if update.Context != nil {
						currentContext = contextFromUpdate(update.Context, currentContext)
					}
					applyModelUpdate(update, &modelSpec, &model)
					if update.ThinkingLevel != "" {
						thinkingLevel = normalizedThinking(update.ThinkingLevel)
					}
				}
			}
			reqSettings := settings
			reqSettings.model = model
			reqSettings.modelSpec = modelSpec
			reqSettings.modelSpec.ID = model
			reqSettings.thinkingLevel = thinkingLevel
			message, err := a.streamAssistantResponse(ctx, &currentContext, reqSettings)
			if err != nil {
				return err
			}
			currentContext.Messages = append(currentContext.Messages, cloneMessage(message))
			newMessages = append(newMessages, cloneMessage(message))
			providerTurns++
			if message.StopReason == "error" || message.StopReason == "aborted" {
				turn := AgentTurnContext{Message: message, ToolResults: []AgentMessage{}, Context: snapshotAgentContext(currentContext), NewMessages: cloneMessages(newMessages)}
				if settings.finishTurn != nil {
					if _, err := invokeHook(settings.finishTurn, ctx, turn); err != nil {
						return err
					}
				}
				if err := a.emit(ctx, AgentEvent{Type: EventTurnEnd, Message: message, ToolResults: []AgentMessage{}}); err != nil {
					return err
				}
				return a.emit(ctx, AgentEvent{Type: EventAgentEnd, Messages: newMessages})
			}
			if ctx.Err() != nil {
				if err := a.emit(ctx, AgentEvent{Type: EventTurnEnd, Message: message, ToolResults: []AgentMessage{}}); err != nil {
					return err
				}
				return a.emit(ctx, AgentEvent{Type: EventAgentEnd, Messages: newMessages})
			}
			toolResults := []AgentMessage{}
			hasMoreToolCalls = false
			if len(message.Calls) > 0 {
				batch, err := a.executeToolCalls(ctx, currentContext, message, settings)
				if err != nil {
					return err
				}
				toolResults = batch.messages
				hasMoreToolCalls = !batch.terminate
				for _, result := range toolResults {
					currentContext.Messages = append(currentContext.Messages, cloneMessage(result))
					newMessages = append(newMessages, cloneMessage(result))
				}
			}
			turn := AgentTurnContext{Message: message, ToolResults: cloneMessages(toolResults), Context: snapshotAgentContext(currentContext), NewMessages: cloneMessages(newMessages)}
			decision := ""
			if settings.finishTurn != nil {
				values, err := invokeHook(settings.finishTurn, ctx, turn)
				if err != nil {
					return err
				}
				decision = parseTurnDecision(values)
			}
			lastCompletedTurn = &turn
			if err := a.emit(ctx, AgentEvent{Type: EventTurnEnd, Message: message, ToolResults: toolResults}); err != nil {
				return err
			}
			if decision == TurnActionEnd {
				return a.emit(ctx, AgentEvent{Type: EventAgentEnd, Messages: newMessages})
			}
			explicitContinuation = decision == TurnActionContinue
			pendingMessages = a.drainSteering()
			if hasMoreToolCalls || len(pendingMessages) > 0 {
				explicitContinuation = false
			}
		}
		followUpMessages := a.drainFollowUp()
		if len(followUpMessages) > 0 {
			explicitContinuation = false
			pendingMessages = followUpMessages
			continue
		}
		if explicitContinuation {
			explicitContinuation = false
			continue
		}
		break
	}
	return a.emit(ctx, AgentEvent{Type: EventAgentEnd, Messages: newMessages})
}

func (a *Agent) streamAssistantResponse(ctx context.Context, currentContext *AgentContext, settings runSettings) (AgentMessage, error) {
	messages := cloneMessages(currentContext.Messages)
	if settings.transformContext != nil {
		values, err := invokeHook(settings.transformContext, ctx, messages)
		if err != nil {
			return AgentMessage{}, err
		}
		if len(values) > 0 && values[0] != nil {
			if transformed, tErr := normalizeAgentMessages(values[0]); tErr == nil {
				messages = transformed
			}
		}
	}
	var llmMessages []ai.Message
	var chatMessages []ai.ChatMessage
	if settings.convertToLLM == nil {
		llmMessages = DefaultConvertToLLM(messages)
		chatMessages = agentMessagesToChat(messages)
	} else {
		values, err := invokeHook(settings.convertToLLM, ctx, messages)
		if err != nil {
			return AgentMessage{}, err
		}
		if len(values) == 0 || values[0] == nil {
			llmMessages = nil
			chatMessages = nil
		} else {
			switch converted := values[0].(type) {
			case []ai.Message:
				llmMessages = converted
				chatMessages = legacyMessagesToChat(converted, messages)
			case []ai.ChatMessage:
				chatMessages = converted
				llmMessages = ai.ToLegacyMessages(converted)
			case []AgentMessage:
				llmMessages = DefaultConvertToLLM(converted)
				chatMessages = agentMessagesToChat(converted)
			default:
				if normalized, nErr := normalizeAgentMessages(converted); nErr == nil {
					llmMessages = DefaultConvertToLLM(normalized)
					chatMessages = agentMessagesToChat(normalized)
				}
			}
		}
	}

	modelSpec := settings.modelSpec
	if modelSpec.ID == "" {
		modelSpec.ID = settings.model
	}
	reasoning := ai.ThinkingOff
	if settings.thinkingLevel != "" && settings.thinkingLevel != "off" {
		reasoning = ai.ThinkingLevel(settings.thinkingLevel)
	}
	maxTokens := settings.maxOutputTokens
	if maxTokens <= 0 {
		maxTokens = modelSpec.MaxTokens
	}
	transport := settings.transport
	if transport == "" {
		transport = "auto"
	}
	streamOpts := &ai.SimpleStreamOptions{
		Reasoning: reasoning, MaxTokens: maxTokens, SessionID: settings.sessionID,
		MaxRetryDelay: settings.maxRetryDelay, Transport: transport, ThinkingBudgets: settings.thinkingBudgets,
		Context: ctx,
	}
	if settings.onPayload != nil {
		if fn, ok := settings.onPayload.(func(map[string]any, ai.Model) (map[string]any, error)); ok {
			streamOpts.OnPayload = fn
		}
	}
	if settings.onResponse != nil {
		if fn, ok := settings.onResponse.(func(ai.ProviderResponse, ai.Model)); ok {
			streamOpts.OnResponse = fn
		}
	}
	if settings.onProviderStreamEvent != nil {
		if fn, ok := settings.onProviderStreamEvent.(func(any, ai.Model)); ok {
			streamOpts.OnProviderStreamEvent = fn
		}
	}
	if settings.getApiKey != nil {
		providerName := modelSpec.Provider
		values, err := invokeHook(settings.getApiKey, ctx, providerName)
		if err != nil {
			return AgentMessage{}, err
		}
		if len(values) > 0 {
			if key, ok := values[0].(string); ok {
				streamOpts.APIKey = key
			}
		}
	}

	tc := ai.TranscriptContext{Messages: chatMessages}
	streamRaw := settings.streamFn
	if streamRaw == nil {
		if settings.provider != nil {
			streamRaw = contextProviderStreamFn(settings.provider, nil)
		} else if def := DefaultStreamFn(); def != nil {
			streamRaw = def
		} else if len(settings.engine.Providers) > 0 {
			genEngine := settings.engine
			genEngine.Tools = toolMap(currentContext.Tools)
			streamRaw = contextProviderStreamFn(nil, &genEngine)
		} else {
			return AgentMessage{}, errors.New("No default stream function configured. Pass streamFn explicitly or call SetDefaultStreamFn().")
		}
	}
	es, err := invokeStreamFn(ctx, streamRaw, modelSpec, tc, streamOpts, llmMessages)
	if err != nil {
		return AgentMessage{}, err
	}
	if es == nil {
		return AgentMessage{}, errors.New("stream function returned nil event stream")
	}
	return consumeAssistantStream(ctx, es, modelSpec, settings.thinkingLevel, func(ev AgentEvent) error {
		return a.emit(ctx, ev)
	})
}

// legacyMessagesToChat converts legacy []ai.Message values, recovering metadata that ai.Message
// cannot carry (API, Provider, Model, Usage, StopReason, Timestamp) from matching source messages.
func legacyMessagesToChat(msgs []ai.Message, sources []AgentMessage) []ai.ChatMessage {
	now := time.Now().UnixMilli()
	used := make([]bool, len(sources))
	roleMatches := func(mRole, sRole string) bool {
		if mRole == "tool" {
			return sRole == "tool" || sRole == "toolResult"
		}
		return mRole == sRole
	}
	out := make([]ai.ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		matchIdx := -1
		for j, src := range sources {
			if !used[j] && roleMatches(m.Role, src.Role) && src.Content == m.Content && (m.CallID == "" || src.CallID == m.CallID) {
				matchIdx = j
				break
			}
		}
		if matchIdx < 0 {
			for j, src := range sources {
				if !used[j] && roleMatches(m.Role, src.Role) {
					matchIdx = j
					break
				}
			}
		}
		var src *AgentMessage
		if matchIdx >= 0 {
			used[matchIdx] = true
			s := sources[matchIdx]
			src = &s
		}

		switch m.Role {
		case "system":
			if src != nil && m.Content == src.Content {
				if cm, ok := src.ChatMessage(); ok {
					out = append(out, cm)
					continue
				}
			}
			ts := now
			if src != nil && src.Timestamp != 0 {
				ts = src.Timestamp
			}
			out = append(out, ai.SystemMessage{Role: "system", Content: m.Content, Timestamp: ts})
		case "user":
			content := any(m.Content)
			if len(m.Images) > 0 {
				blocks := make([]ai.ContentBlock, 0, len(m.Images)+1)
				if m.Content != "" {
					blocks = append(blocks, ai.TextBlock(m.Content))
				}
				for _, im := range m.Images {
					blocks = append(blocks, ai.NewImageContent(im.Base64, im.MediaType))
				}
				content = blocks
			}
			ts := now
			if src != nil && src.Timestamp != 0 {
				ts = src.Timestamp
			}
			out = append(out, ai.UserMessage{Role: "user", Content: content, Timestamp: ts})
		case "assistant":
			blocks := make([]ai.ContentBlock, 0, len(m.Calls)+2)
			if m.Reasoning != "" || m.ReasoningSignature != "" {
				blocks = append(blocks, ai.ThinkingContent{Type: "thinking", Thinking: m.Reasoning, ThinkingSignature: m.ReasoningSignature})
			}
			if m.Content != "" {
				blocks = append(blocks, ai.TextBlock(m.Content))
			}
			for _, c := range m.Calls {
				parsed := ai.ParseToolCallArguments(c.Function.Arguments)
				tc := ai.NewToolCall(c.ID, c.Function.Name, parsed.Arguments)
				tc.ArgumentsError = parsed.ArgumentsError
				blocks = append(blocks, &tc)
			}
			stop := ai.StopReason(ai.StopStop)
			if len(m.Calls) > 0 {
				stop = ai.StopToolUse
			}
			am := ai.AssistantMessage{
				Role: "assistant", Content: blocks, StopReason: stop, Timestamp: now,
			}
			if src != nil {
				base := src.ToAssistantMessage()
				am.API, am.Provider, am.Model = base.API, base.Provider, base.Model
				am.Usage, am.ThinkingLevel, am.DurationMS = base.Usage, base.ThinkingLevel, base.DurationMS
				if base.Timestamp != 0 {
					am.Timestamp = base.Timestamp
				}
				sameContent := m.Content == src.Content && m.Reasoning == src.Reasoning && len(m.Calls) == len(src.Calls)
				if base.StopReason != "" && sameContent {
					am.StopReason = base.StopReason
				}
				if sameContent && len(base.Content) > 0 {
					am.Content = base.Content
				}
			}
			out = append(out, am)
		case "tool", "toolResult":
			blocks := make([]ai.ContentBlock, 0, len(m.Images)+1)
			if m.Content != "" || len(m.Images) == 0 {
				blocks = append(blocks, ai.TextBlock(m.Content))
			}
			for _, im := range m.Images {
				blocks = append(blocks, ai.NewImageContent(im.Base64, im.MediaType))
			}
			tr := ai.ToolResultMessage{
				Role: "toolResult", ToolCallID: m.CallID, Content: blocks, Timestamp: now,
			}
			if src != nil {
				if base, ok := src.ChatMessage(); ok {
					if btr, ok := ai.AsToolResult(base); ok && btr != nil {
						tr.ToolName, tr.Details, tr.Usage, tr.IsError = btr.ToolName, btr.Details, btr.Usage, btr.IsError
						tr.DurationMS = btr.DurationMS
						if btr.Timestamp != 0 {
							tr.Timestamp = btr.Timestamp
						}
					}
				}
			}
			out = append(out, tr)
		default:
			role := m.Role
			out = append(out, ai.UserMessage{Role: role, Content: m.Content, Timestamp: now})
		}
	}
	return out
}
