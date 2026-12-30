package agent

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/QinYangWang/brus/ai"
)

func (a *Agent) runLoop(ctx context.Context, settings runSettings, initial []AgentMessage, continuation, skipInitialSteering bool) error {
	currentContext := AgentContext{Messages: a.Messages(), Tools: a.Tools()}
	model := settings.model
	thinking := settings.thinkingLevel
	if thinking == "" {
		thinking = ai.ThinkingOff
	}
	newMessages := []AgentMessage{}

	a.emit(AgentEvent{Type: EventAgentStart})
	a.emit(AgentEvent{Type: EventTurnStart})
	if !continuation {
		appendLoopMessages(a, &currentContext, &newMessages, initial)
	}
	pending := []AgentMessage{}
	if !skipInitialSteering {
		pending = a.drainSteering()
	}
	var lastTurn *AgentTurnContext
	providerTurns := 0

	for {
		if lastTurn != nil {
			if settings.prepareNextTurn != nil {
				nextTurn := *lastTurn
				nextTurn.Context = snapshotAgentContext(currentContext)
				nextTurn.NewMessages = cloneAgentMessages(newMessages)
				update, err := settings.prepareNextTurn(ctx, nextTurn)
				if err != nil {
					return err
				}
				applyLoopTurnUpdate(a, &currentContext, &model, &thinking, update)
			}
			pending = append(pending, a.drainSteering()...)
			a.emit(AgentEvent{Type: EventTurnStart})
		}
		if len(pending) > 0 {
			appendLoopMessages(a, &currentContext, &newMessages, pending)
			pending = nil
		}
		currentContext.Tools = a.Tools()
		if settings.prepareRequest != nil {
			update, err := settings.prepareRequest(ctx, PrepareRequestContext{
				Context:       snapshotAgentContext(currentContext),
				Model:         model,
				ThinkingLevel: thinking,
			})
			if err != nil {
				return err
			}
			applyLoopTurnUpdate(a, &currentContext, &model, &thinking, update)
		}

		disableTools := settings.maxTurns > 0 && providerTurns+1 >= settings.maxTurns
		assistant, err := a.streamAssistantResponse(ctx, currentContext, model, thinking, settings, disableTools)
		if err != nil {
			return err
		}
		currentContext.Messages = append(currentContext.Messages, assistant)
		newMessages = append(newMessages, assistant)
		providerTurns++

		if assistant.StopReason == ai.StopError || assistant.StopReason == ai.StopAborted || ctx.Err() != nil {
			a.emit(AgentEvent{Type: EventTurnEnd, Message: assistant, ToolResults: []AgentMessage{}})
			break
		}

		toolResults := []AgentMessage{}
		hasToolCalls := false
		terminate := false
		calls := assistant.ToolCalls()
		if len(calls) > 0 && !disableTools {
			batch := a.executeToolCalls(ctx, currentContext, assistant, settings)
			toolResults = batch.messages
			terminate = batch.terminate
			for _, result := range toolResults {
				currentContext.Messages = append(currentContext.Messages, cloneAgentMessage(result))
				newMessages = append(newMessages, cloneAgentMessage(result))
			}
			hasToolCalls = true
		}

		turn := AgentTurnContext{
			Message:     assistant,
			ToolResults: cloneAgentMessages(toolResults),
			Context:     snapshotAgentContext(currentContext),
			NewMessages: cloneAgentMessages(newMessages),
		}
		lastTurn = &turn
		a.emit(AgentEvent{Type: EventTurnEnd, Message: assistant, ToolResults: cloneAgentMessages(toolResults)})

		if terminate || disableTools || ctx.Err() != nil {
			break
		}
		if a.hasSteeringMessages() || hasToolCalls {
			continue
		}
		pending = a.drainFollowUp()
		if len(pending) > 0 {
			continue
		}
		break
	}

	a.emit(AgentEvent{Type: EventAgentEnd, Messages: cloneAgentMessages(newMessages)})
	return nil
}

func appendLoopMessages(a *Agent, currentContext *AgentContext, newMessages *[]AgentMessage, messages []AgentMessage) {
	for _, message := range messages {
		if message == nil {
			continue
		}
		a.emit(AgentEvent{Type: EventMessageStart, Message: cloneAgentMessage(message)})
		a.emit(AgentEvent{Type: EventMessageEnd, Message: cloneAgentMessage(message)})
		currentContext.Messages = append(currentContext.Messages, cloneAgentMessage(message))
		*newMessages = append(*newMessages, cloneAgentMessage(message))
	}
}

func applyLoopTurnUpdate(a *Agent, currentContext *AgentContext, model *ai.Model, thinking *ai.ThinkingLevel, update AgentLoopTurnUpdate) {
	if update.Messages != nil {
		currentContext.Messages = cloneAgentMessages(update.Messages)
		a.replaceContextMessages(currentContext.Messages)
	}
	if update.Model.ID != "" {
		*model = update.Model
		a.mu.Lock()
		a.state.Model = update.Model
		a.mu.Unlock()
	}
	if update.ThinkingLevel != "" {
		*thinking = update.ThinkingLevel
		a.mu.Lock()
		a.state.ThinkingLevel = update.ThinkingLevel
		a.mu.Unlock()
	}
}

func toolDefinitions(tools []Tool) []ai.Tool {
	out := make([]ai.Tool, 0, len(tools))
	for _, tool := range tools {
		if tool.Name != "" {
			out = append(out, tool.Definition())
		}
	}
	return out
}

func (a *Agent) streamAssistantResponse(ctx context.Context, currentContext AgentContext, model ai.Model, thinking ai.ThinkingLevel, settings runSettings, disableTools bool) (ai.AssistantMessage, error) {
	messages := cloneAgentMessages(currentContext.Messages)
	if settings.transformContext != nil {
		transformed, err := settings.transformContext(ctx, messages)
		if err != nil {
			return ai.AssistantMessage{}, err
		}
		messages = transformed
	}
	var chat []ai.ChatMessage
	if settings.convertToLLM != nil {
		chat = settings.convertToLLM(cloneAgentMessages(messages))
	} else {
		chat = DefaultConvertToLLM(messages)
	}

	nonSystem := make([]ai.ChatMessage, 0, len(chat))
	for _, m := range chat {
		if m != nil && m.GetRole() != "system" {
			nonSystem = append(nonSystem, m)
		}
	}
	systemPrompt := settings.systemPrompt
	chatSystemPrompt := ai.GetCurrentSystemPrompt(chat)
	if systemPrompt == "" {
		systemPrompt = chatSystemPrompt
	}
	defs := toolDefinitions(currentContext.Tools)
	if disableTools {
		defs = nil
	}
	tc := ai.NormalizeContext(ai.Context{SystemPrompt: systemPrompt, Tools: defs, Messages: nonSystem})

	streamOpts := settings.streamOptions
	streamOpts.Context = ctx
	streamOpts.ThinkingLevel = thinking
	if settings.maxOutputTokens > 0 {
		streamOpts.MaxTokens = settings.maxOutputTokens
	} else if streamOpts.MaxTokens <= 0 && model.MaxTokens > 0 {
		streamOpts.MaxTokens = model.MaxTokens
	}
	if settings.sessionID != "" {
		streamOpts.SessionID = settings.sessionID
	}
	if settings.maxRetryDelay > 0 {
		streamOpts.MaxRetryDelay = settings.maxRetryDelay
	}
	if disableTools {
		streamOpts.ToolChoice = ai.ToolChoiceNone
	}
	if settings.getAPIKey != nil {
		key, err := settings.getAPIKey(ctx, model.Provider)
		if err != nil {
			return ai.AssistantMessage{}, err
		}
		streamOpts.APIKey = key
	}

	es := settings.streamFn(ctx, model, tc, streamOpts)
	if es == nil {
		return ai.AssistantMessage{}, errors.New("stream function returned nil event stream")
	}
	return consumeAssistantStream(ctx, es, model, thinking, a.emit)
}

func consumeAssistantStream(ctx context.Context, es *ai.AssistantEventStream, model ai.Model, thinking ai.ThinkingLevel, emit func(AgentEvent)) (ai.AssistantMessage, error) {
	basePartial := func() ai.AssistantMessage {
		return ai.AssistantMessage{
			Role: "assistant", Content: []ai.ContentBlock{}, API: model.API, Provider: model.Provider,
			Model: model.ID, ThinkingLevel: thinking, StopReason: ai.StopPending, Timestamp: time.Now().UnixMilli(),
		}
	}
	var partial ai.AssistantMessage
	havePartial := false
	started := false
	var final ai.AssistantMessage
	gotFinal := false

	ensureStarted := func(m ai.AssistantMessage) {
		if started {
			return
		}
		m = normalizeAssistantMessage(m, model, thinking)
		if m.StopReason == ai.StopStop && m.Content == nil {
			m.StopReason = ai.StopPending
		}
		emit(AgentEvent{Type: EventMessageStart, Message: m})
		started = true
	}

	for {
		ev, err := es.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				if result, resultErr := es.Result(context.Background()); resultErr == nil && result.StopReason != "" {
					final, gotFinal = result, true
				} else if havePartial {
					final, gotFinal = partial, true
				}
				break
			}
			if ctx.Err() != nil {
				if havePartial {
					final = partial
				} else {
					final = basePartial()
				}
				final.StopReason = ai.StopAborted
				final.ErrorMessage = ctx.Err().Error()
			} else {
				final = basePartial()
				final.StopReason = ai.StopError
				final.ErrorMessage = err.Error()
			}
			gotFinal = true
			break
		}

		switch ev.Type {
		case ai.EventStart:
			if ev.Partial != nil {
				partial = normalizeAssistantMessage(*ev.Partial, model, thinking)
			} else {
				partial = basePartial()
			}
			havePartial = true
			ensureStarted(partial)
		case ai.EventTextStart, ai.EventTextDelta, ai.EventTextEnd,
			ai.EventThinkingStart, ai.EventThinkingDelta, ai.EventThinkingEnd,
			ai.EventToolCallStart, ai.EventToolCallDelta, ai.EventToolCallEnd:
			if ev.Partial != nil {
				partial = normalizeAssistantMessage(*ev.Partial, model, thinking)
				havePartial = true
			} else if havePartial {
				partial = applyPartialDelta(partial, ev)
			} else {
				partial = applyPartialDelta(basePartial(), ev)
				havePartial = true
			}
			ensureStarted(partial)
			emit(AgentEvent{
				Type: EventMessageUpdate, Message: partial, AssistantMessageEvent: ev,
			})
		case ai.EventDone:
			if ev.Message != nil {
				final = *ev.Message
			} else if result, resultErr := es.Result(context.Background()); resultErr == nil {
				final = result
			} else if havePartial {
				final = partial
			}
			if final.StopReason == "" || final.StopReason == ai.StopPending {
				if ev.Reason != "" {
					final.StopReason = ev.Reason
				} else if len(final.ToolCalls()) > 0 {
					final.StopReason = ai.StopToolUse
				} else {
					final.StopReason = ai.StopStop
				}
			}
			gotFinal = true
		case ai.EventError:
			if ev.Error != nil {
				final = *ev.Error
			} else if ev.Message != nil {
				final = *ev.Message
			} else if havePartial {
				final = partial
			} else {
				final = basePartial()
			}
			if final.StopReason == "" || final.StopReason == ai.StopPending {
				switch {
				case ev.Reason != "":
					final.StopReason = ev.Reason
				case ctx.Err() != nil || errors.Is(ev.Err, context.Canceled):
					final.StopReason = ai.StopAborted
				default:
					final.StopReason = ai.StopError
				}
			}
			if final.ErrorMessage == "" {
				switch {
				case ev.Err != nil:
					final.ErrorMessage = ev.Err.Error()
				case ctx.Err() != nil:
					final.ErrorMessage = ctx.Err().Error()
				case final.StopReason == ai.StopAborted:
					final.ErrorMessage = context.Canceled.Error()
				default:
					final.ErrorMessage = "model stream error"
				}
			}
			gotFinal = true
		}
		if gotFinal {
			break
		}
	}

	if !gotFinal {
		if havePartial {
			final = partial
		} else {
			final = basePartial()
		}
	}
	final = normalizeAssistantMessage(final, model, thinking)
	if ctx.Err() != nil && final.StopReason != ai.StopError {
		final.StopReason = ai.StopAborted
		if final.ErrorMessage == "" {
			final.ErrorMessage = ctx.Err().Error()
		}
	}
	if final.StopReason == ai.StopAborted && final.ErrorMessage == "" {
		final.ErrorMessage = context.Canceled.Error()
	}
	if !started {
		emit(AgentEvent{Type: EventMessageStart, Message: final})
	}
	emit(AgentEvent{Type: EventMessageEnd, Message: final})
	return final, nil
}

func normalizeAssistantMessage(m ai.AssistantMessage, model ai.Model, thinking ai.ThinkingLevel) ai.AssistantMessage {
	m.Role = "assistant"
	if m.Content == nil {
		m.Content = []ai.ContentBlock{}
	}
	if m.Timestamp == 0 {
		m.Timestamp = time.Now().UnixMilli()
	}
	if m.API == "" {
		m.API = model.API
	}
	if m.Provider == "" {
		m.Provider = model.Provider
	}
	if m.Model == "" {
		m.Model = model.ID
	}
	if m.ThinkingLevel == "" {
		m.ThinkingLevel = thinking
	}
	return m
}

func applyPartialDelta(partial ai.AssistantMessage, ev ai.StreamEvent) ai.AssistantMessage {
	switch ev.Type {
	case ai.EventTextDelta:
		idx := ev.ContentIndex
		if idx >= 0 && idx < len(partial.Content) {
			if tc, ok := partial.Content[idx].(ai.TextContent); ok {
				tc.Text += ev.Delta
				partial.Content[idx] = tc
				return partial
			}
		}
		partial.Content = append(partial.Content, ai.TextBlock(ev.Delta))
	case ai.EventThinkingDelta:
		idx := ev.ContentIndex
		if idx >= 0 && idx < len(partial.Content) {
			if th, ok := partial.Content[idx].(ai.ThinkingContent); ok {
				th.Thinking += ev.Delta
				partial.Content[idx] = th
				return partial
			}
		}
		partial.Content = append(partial.Content, ai.ThinkingBlock(ev.Delta))
	}
	return partial
}
