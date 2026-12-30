package agent

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type StreamFn func(model ai.Model, context ai.TranscriptContext, options *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error)

var defaultStreamFnHolder struct {
	sync.RWMutex
	fn any
}

func SetDefaultStreamFn(fn any) {
	defaultStreamFnHolder.Lock()
	defaultStreamFnHolder.fn = fn
	defaultStreamFnHolder.Unlock()
}

func DefaultStreamFn() any {
	defaultStreamFnHolder.RLock()
	defer defaultStreamFnHolder.RUnlock()
	return defaultStreamFnHolder.fn
}

func GetDefaultStreamFn() StreamFn {
	raw := DefaultStreamFn()
	if raw == nil {
		return nil
	}
	return func(model ai.Model, tc ai.TranscriptContext, opts *ai.SimpleStreamOptions) (*ai.AssistantEventStream, error) {
		ctx := context.Background()
		if opts != nil && opts.Context != nil {
			ctx = opts.Context
		}
		return invokeStreamFn(ctx, raw, model, tc, opts, nil)
	}
}

func invokeStreamFn(ctx context.Context, fn any, model ai.Model, tc ai.TranscriptContext, opts *ai.SimpleStreamOptions, legacyMsgs []ai.Message) (*ai.AssistantEventStream, error) {
	if fn == nil {
		return nil, errors.New("no stream function configured")
	}
	if ctx == nil {
		if opts != nil && opts.Context != nil {
			ctx = opts.Context
		} else {
			ctx = context.Background()
		}
	}
	var optVal ai.SimpleStreamOptions
	if opts != nil {
		optVal = *opts
	} else {
		optVal = ai.SimpleStreamOptions{}
	}
	optPtr := &optVal
	legacyCtx := ai.Context{Messages: tc.Messages}
	candidates := []any{
		ctx, model, &model, tc, &tc, optVal, optPtr,
		legacyCtx, legacyMsgs, model.ID, model.Provider,
	}
	values, err := invokeHook(fn, candidates...)
	if err != nil {
		return nil, err
	}
	for _, v := range values {
		if v == nil {
			continue
		}
		switch s := v.(type) {
		case *ai.AssistantEventStream:
			return s, nil
		case ai.AssistantEventStream:
			return &s, nil
		case <-chan ai.StreamEvent:
			return pumpStreamChannel(ctx, s), nil
		case chan ai.StreamEvent:
			return pumpStreamChannel(ctx, (<-chan ai.StreamEvent)(s)), nil
		case []ai.StreamEvent:
			es := ai.NewAssistantEventStream()
			for _, ev := range s {
				es.Push(ev)
			}
			es.End()
			return es, nil
		}
	}
	return nil, errors.New("stream function did not return an assistant event stream")
}

func pumpStreamChannel(ctx context.Context, ch <-chan ai.StreamEvent) *ai.AssistantEventStream {
	es := ai.NewAssistantEventStream()
	go func() {
		for {
			select {
			case <-ctx.Done():
				es.End()
				return
			case ev, ok := <-ch:
				if !ok {
					es.End()
					return
				}
				es.Push(ev)
				if ev.Type == ai.EventDone || ev.Type == ai.EventError {
					return
				}
			}
		}
	}()
	return es
}

func consumeAssistantStream(ctx context.Context, es *ai.AssistantEventStream, modelSpec ai.Model, thinkingLevel string, emit func(AgentEvent) error) (AgentMessage, error) {
	level := normalizedThinking(thinkingLevel)
	var partial *AgentMessage
	addedPartial := false
	var final ai.AssistantMessage
	gotFinal := false

	updatePartialFromEvent := func(ev ai.StreamEvent) {
		if ev.Partial != nil {
			pm := AgentMessageFromAIAssistant(*ev.Partial)
			if pm.ThinkingLevel == "" {
				pm.ThinkingLevel = level
			}
			partial = &pm
			return
		}
		if partial == nil {
			return
		}
		switch ev.Type {
		case ai.EventTextDelta:
			partial.Content += ev.Delta
		case ai.EventThinkingDelta:
			partial.Reasoning += ev.Delta
		}
	}

	for {
		ev, err := es.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				if f, _ := es.Result(context.Background()); f.Timestamp != 0 || f.Content != nil || f.StopReason != "" {
					final, gotFinal = f, true
				}
			} else if ctx.Err() != nil {
				if partial != nil {
					final = partial.ToAssistantMessage()
				} else {
					final = ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, Timestamp: time.Now().UnixMilli()}
				}
				final.StopReason = ai.StopAborted
				final.ErrorMessage = ctx.Err().Error()
				gotFinal = true
			}
			break
		}
		switch ev.Type {
		case ai.EventStart:
			pm := AgentMessage{}
			if ev.Partial != nil {
				pm = AgentMessageFromAIAssistant(*ev.Partial)
			} else {
				pm = AgentMessage{Role: "assistant", Timestamp: time.Now().UnixMilli()}
			}
			pm.ThinkingLevel = level
			partial = &pm
			addedPartial = true
			if err := emit(AgentEvent{Type: EventMessageStart, Message: cloneMessage(pm)}); err != nil {
				return AgentMessage{}, err
			}
		case ai.EventTextStart, ai.EventTextDelta, ai.EventTextEnd,
			ai.EventThinkingStart, ai.EventThinkingDelta, ai.EventThinkingEnd,
			ai.EventToolCallStart, ai.EventToolCallDelta, ai.EventToolCallEnd:
			updatePartialFromEvent(ev)
			if partial == nil {
				continue
			}
			msg := cloneMessage(*partial)
			ame := AssistantMessageEvent{
				Type: ev.Type, ContentIndex: ev.ContentIndex, Delta: ev.Delta, Content: ev.Content,
				ToolCall: ev.ToolCall, Reason: string(ev.Reason), Err: ev.Err,
			}
			ame.Partial = &msg
			if err := emit(AgentEvent{Type: EventMessageUpdate, Message: msg, AssistantMessageEvent: ame, Delta: ev.Delta}); err != nil {
				return AgentMessage{}, err
			}
		case ai.EventDone:
			if ev.Message != nil {
				final = *ev.Message
			} else if f, rerr := es.Result(context.Background()); rerr == nil || f.Timestamp != 0 {
				final = f
			} else if partial != nil {
				final = partial.ToAssistantMessage()
			}
			gotFinal = true
		case ai.EventError:
			if ev.Error != nil {
				final = *ev.Error
			} else if ev.Message != nil {
				final = *ev.Message
			} else if partial != nil {
				final = partial.ToAssistantMessage()
			} else {
				final = ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, Timestamp: time.Now().UnixMilli()}
			}
			if final.StopReason == "" || final.StopReason == ai.StopPending {
				if ev.Reason != "" {
					final.StopReason = ev.Reason
				} else if ctx.Err() != nil || errors.Is(ev.Err, context.Canceled) {
					final.StopReason = ai.StopAborted
				} else {
					final.StopReason = ai.StopError
				}
			}
			if final.ErrorMessage == "" {
				if ev.Err != nil {
					final.ErrorMessage = ev.Err.Error()
				} else if ctx.Err() != nil {
					final.ErrorMessage = ctx.Err().Error()
				} else if final.StopReason == ai.StopAborted {
					final.ErrorMessage = context.Canceled.Error()
				} else {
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
		if f, _ := es.Result(context.Background()); f.Timestamp != 0 || f.Content != nil || f.StopReason != "" {
			final = f
		} else if partial != nil {
			final = partial.ToAssistantMessage()
		} else {
			final = ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, Timestamp: time.Now().UnixMilli()}
		}
		if ctx.Err() != nil && final.StopReason != ai.StopError {
			final.StopReason = ai.StopAborted
			if final.ErrorMessage == "" {
				final.ErrorMessage = ctx.Err().Error()
			}
		}
	}
	if final.Timestamp == 0 {
		final.Timestamp = time.Now().UnixMilli()
	}
	if final.Content == nil {
		final.Content = []ai.ContentBlock{}
	}
	final.ThinkingLevel = ai.ThinkingLevel(level)
	if final.Model == "" {
		final.Model = modelSpec.ID
	}
	if final.Provider == "" {
		final.Provider = modelSpec.Provider
	}
	if final.API == "" {
		final.API = modelSpec.API
	}
	finalMsg := AgentMessageFromAIAssistant(final)
	if !addedPartial {
		if err := emit(AgentEvent{Type: EventMessageStart, Message: cloneMessage(finalMsg)}); err != nil {
			return AgentMessage{}, err
		}
	}
	if err := emit(AgentEvent{Type: EventMessageEnd, Message: cloneMessage(finalMsg)}); err != nil {
		return AgentMessage{}, err
	}
	return finalMsg, nil
}

func contextProviderStreamFn(p ai.Provider, engine *Engine) any {
	return func(ctx context.Context, model ai.Model, tc ai.TranscriptContext, opts *ai.SimpleStreamOptions) *ai.AssistantEventStream {
		es := ai.NewAssistantEventStream()
		optVal := ai.SimpleStreamOptions{}
		if opts != nil {
			optVal = *opts
		}
		go runProviderIntoStream(ctx, p, engine, model, tc, optVal, es)
		return es
	}
}

func runProviderIntoStream(ctx context.Context, p ai.Provider, engine *Engine, model ai.Model, tc ai.TranscriptContext, opts ai.SimpleStreamOptions, es *ai.AssistantEventStream) {
	if ctx == nil {
		ctx = context.Background()
	}
	partialBlocks := make([]ai.ContentBlock, 0)
	thinkingOpen := false
	thinkingIdx := -1
	textOpen := false
	textIdx := -1
	level := opts.Reasoning
	if level == "" {
		level = ai.ThinkingOff
	}
	buildPartial := func() ai.AssistantMessage {
		return ai.AssistantMessage{
			Role: "assistant", Content: append([]ai.ContentBlock(nil), partialBlocks...),
			API: model.API, Provider: model.Provider, Model: model.ID,
			ThinkingLevel: level, StopReason: ai.StopPending, Timestamp: time.Now().UnixMilli(),
		}
	}
	pushUpdate := func(typ string, idx int, delta string, content string, tcBlock *ai.ToolCall) {
		pm := buildPartial()
		ev := ai.StreamEvent{Type: typ, ContentIndex: idx, Delta: delta, Content: content, Partial: &pm}
		if tcBlock != nil {
			cp := *tcBlock
			ev.ToolCall = &cp
		}
		es.Push(ev)
	}

	initialPartial := buildPartial()
	es.Push(ai.StreamEvent{Type: ai.EventStart, Partial: &initialPartial})

	emitThinking := func(d string) error {
		if d == "" {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !thinkingOpen {
			thinkingOpen = true
			thinkingIdx = len(partialBlocks)
			partialBlocks = append(partialBlocks, &ai.ThinkingContent{Type: "thinking"})
			pushUpdate(ai.EventThinkingStart, thinkingIdx, "", "", nil)
		}
		if th, ok := partialBlocks[thinkingIdx].(*ai.ThinkingContent); ok {
			th.Thinking += d
		}
		pushUpdate(ai.EventThinkingDelta, thinkingIdx, d, "", nil)
		return nil
	}
	emitText := func(d string) error {
		if d == "" {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !textOpen {
			textOpen = true
			textIdx = len(partialBlocks)
			partialBlocks = append(partialBlocks, ai.TextBlock(""))
			pushUpdate(ai.EventTextStart, textIdx, "", "", nil)
		}
		switch tb := partialBlocks[textIdx].(type) {
		case *ai.TextContent:
			tb.Text += d
		case ai.TextContent:
			tb.Text += d
			partialBlocks[textIdx] = &tb
		}
		pushUpdate(ai.EventTextDelta, textIdx, d, "", nil)
		return nil
	}

	streamOpts := opts.ToStreamOptions()
	req := ai.LegacyRequestFromContext(tc, model, streamOpts)
	if req.Model == "" {
		req.Model = model.ID
	}
	if req.MaxOutputTokens == 0 && opts.MaxTokens > 0 {
		req.MaxOutputTokens = opts.MaxTokens
	}
	req.Progress = emitThinking
	req.CacheKey = opts.CacheKey
	if req.CacheKey == "" && opts.SessionID != "" {
		req.CacheKey = opts.SessionID
	}

	var res ai.Result
	var err error
	if engine != nil {
		res, err = engine.Generate(ctx, req, emitText)
	} else {
		res, err = p.Stream(ctx, req, emitText)
	}

	if thinkingOpen {
		thinkingEndContent := ""
		if th, ok := partialBlocks[thinkingIdx].(*ai.ThinkingContent); ok {
			thinkingEndContent = th.Thinking
		}
		pushUpdate(ai.EventThinkingEnd, thinkingIdx, "", thinkingEndContent, nil)
	}
	if textOpen {
		textEndContent := ""
		switch tb := partialBlocks[textIdx].(type) {
		case *ai.TextContent:
			textEndContent = tb.Text
		case ai.TextContent:
			textEndContent = tb.Text
		}
		pushUpdate(ai.EventTextEnd, textIdx, "", textEndContent, nil)
	}

	finalContent := make([]ai.ContentBlock, 0, len(res.Message.Calls)+len(partialBlocks))
	for _, b := range partialBlocks {
		switch v := b.(type) {
		case *ai.ThinkingContent:
			if v.Thinking != "" {
				finalContent = append(finalContent, ai.ThinkingContent{Type: "thinking", Thinking: v.Thinking, ThinkingSignature: v.ThinkingSignature, Redacted: v.Redacted})
			}
		case *ai.TextContent:
			if v.Text != "" {
				finalContent = append(finalContent, ai.TextContent{Type: "text", Text: v.Text, TextSignature: v.TextSignature})
			}
		}
	}
	if assistantText := res.Message.Content; assistantText != "" {
		hasText := false
		for _, b := range finalContent {
			switch tb := b.(type) {
			case ai.TextContent:
				if tb.Text != "" {
					hasText = true
				}
			case *ai.TextContent:
				if tb != nil && tb.Text != "" {
					hasText = true
				}
			}
		}
		if !hasText {
			finalContent = append(finalContent, ai.TextContent{Type: "text", Text: assistantText})
		}
	}

	stop := ai.StopReason(normalizeStopReason(res.Stop, len(res.Message.Calls) > 0))
	errMsg := ""
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		stop = ai.StopAborted
		if ctx.Err() != nil {
			errMsg = ctx.Err().Error()
		} else {
			errMsg = err.Error()
		}
	} else if err != nil {
		stop = ai.StopError
		errMsg = err.Error()
	}
	if stop == ai.StopError || stop == ai.StopAborted {
		if errMsg == "" {
			if res.Stop == "aborted" {
				stop = ai.StopAborted
			}
			errMsg = res.Stop
			if errMsg == "" || errMsg == "error" {
				errMsg = "model stream error"
			}
		}
	}

	for _, c := range res.Message.Calls {
		parsed := ai.ParseToolCallArguments(c.Function.Arguments)
		tcb := ai.NewToolCall(c.ID, c.Function.Name, parsed.Arguments)
		tcb.ArgumentsError = parsed.ArgumentsError
		idx := len(finalContent)
		finalContent = append(finalContent, tcb)
		pm := ai.AssistantMessage{
			Role: "assistant", Content: append([]ai.ContentBlock(nil), finalContent...),
			API: model.API, Provider: model.Provider, Model: model.ID,
			ThinkingLevel: level, StopReason: ai.StopToolUse, Timestamp: time.Now().UnixMilli(),
		}
		es.Push(ai.StreamEvent{Type: ai.EventToolCallStart, ContentIndex: idx, ToolCall: &tcb, Partial: &pm})
		rawArgs := c.Function.Arguments
		if rawArgs == "" {
			rawArgs = "{}"
		}
		es.Push(ai.StreamEvent{Type: ai.EventToolCallDelta, ContentIndex: idx, Delta: rawArgs, ToolCall: &tcb, Partial: &pm})
		es.Push(ai.StreamEvent{Type: ai.EventToolCallEnd, ContentIndex: idx, ToolCall: &tcb, Partial: &pm})
	}

	u := res.Usage
	final := ai.AssistantMessage{
		Role: "assistant", Content: finalContent, API: model.API, Provider: model.Provider, Model: model.ID,
		Usage: u, StopReason: stop, ErrorMessage: errMsg, Timestamp: time.Now().UnixMilli(), ThinkingLevel: level,
	}
	if res.Message.Role != "" {
		final.Model = model.ID
	}
	if errMsg != "" || stop == ai.StopError || stop == ai.StopAborted {
		if final.ErrorMessage == "" {
			final.ErrorMessage = errMsg
		}
		if final.StopReason != ai.StopError && final.StopReason != ai.StopAborted {
			final.StopReason = stop
		}
		if final.ErrorMessage != "" || final.StopReason == ai.StopError || final.StopReason == ai.StopAborted {
			es.Push(ai.StreamEvent{Type: ai.EventError, Reason: final.StopReason, Error: &final, Message: &final, Err: err})
			return
		}
	}
	es.Push(ai.StreamEvent{Type: ai.EventDone, Reason: final.StopReason, Message: &final})
}
