package ai

import (
	"context"
	"errors"
	"strings"
	"sync"
)

func streamFromLegacyProvider(model Model, tc TranscriptContext, opts StreamOptions, backend Provider, simple bool) *AssistantEventStream {
	if model.API == "" {
		model.API = APIOpenAICompletions
	}
	b := newAssistantStreamBuilder(model, model.API)
	go func() {
		ctx := opts.Context
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			b.fail(err)
			return
		}
		q, _ := legacyRequestForPi(model, tc, opts, simple)
		var trackMu sync.Mutex
		var textBuf, thinkBuf strings.Builder
		b.start()
		q.Progress = func(thought string) error {
			if thought == "" {
				return nil
			}
			trackMu.Lock()
			thinkBuf.WriteString(thought)
			trackMu.Unlock()
			b.thinkingDelta(thought, "")
			return ctx.Err()
		}
		res, err := backend.Stream(ctx, q, func(text string) error {
			if text == "" {
				return nil
			}
			trackMu.Lock()
			textBuf.WriteString(text)
			trackMu.Unlock()
			b.textDelta(text, "")
			return ctx.Err()
		})
		if err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			b.fail(err)
			return
		}
		if len(res.Message.ThinkingBlocks) > 0 {
			b.mu.Lock()
			kept := make([]ContentBlock, 0, len(b.out.Content))
			for _, blk := range b.out.Content {
				if _, ok := blk.(*ThinkingContent); !ok {
					kept = append(kept, blk)
				}
			}
			rebuilt := make([]ContentBlock, 0, len(kept)+len(res.Message.ThinkingBlocks))
			for i := range res.Message.ThinkingBlocks {
				th := res.Message.ThinkingBlocks[i]
				if th.Type == "" {
					th.Type = "thinking"
				}
				rebuilt = append(rebuilt, &th)
			}
			rebuilt = append(rebuilt, kept...)
			b.out.Content = rebuilt
			b.openKind, b.openIndex = "", -1
			b.ended = make(map[int]bool)
			b.mu.Unlock()
		} else if res.Message.Reasoning != "" {
			trackMu.Lock()
			already := thinkBuf.String()
			trackMu.Unlock()
			if strings.HasPrefix(res.Message.Reasoning, already) {
				if rest := res.Message.Reasoning[len(already):]; rest != "" {
					b.thinkingDelta(rest, "")
				}
			} else if already == "" {
				b.thinkingDelta(res.Message.Reasoning, "")
			}
			b.setLastThinkingSignature(res.Message.ReasoningSignature)
		}
		trackMu.Lock()
		emittedText := textBuf.String()
		trackMu.Unlock()
		if res.Message.Content != "" && !strings.HasPrefix(emittedText, res.Message.Content) {
			if strings.HasPrefix(res.Message.Content, emittedText) {
				b.textDelta(res.Message.Content[len(emittedText):], "")
			} else if emittedText == "" {
				b.textDelta(res.Message.Content, "")
			}
		}
		for _, call := range res.Message.Calls {
			parsed := ParseToolCallArguments(call.Function.Arguments)
			tcBlock := ToolCall{Type: "toolCall", ID: call.ID, Name: call.Function.Name, Arguments: parsed.Arguments}
			idx := b.addToolCall(tcBlock)
			raw := call.Function.Arguments
			if strings.TrimSpace(raw) != "" {
				b.toolCallDelta(idx, raw)
			}
			b.endToolCall(idx, tcBlock)
		}
		u := res.Usage
		if u.CacheRead == 0 {
			u.CacheRead = u.CachedInput
		}
		switch model.API {
		case APIOpenAICompletions, APIOpenAIResponses, APIOpenAICodexResponses, APIAzureOpenAIResponses:
			if u.Input >= u.CacheRead {
				u.Input -= u.CacheRead
			}
		}
		u.CachedInput = u.CacheRead
		if u.TotalTokens == 0 {
			u.TotalTokens = res.Tokens
		}
		b.updateUsage(u)
		reason := StopReason("")
		switch res.Stop {
		case "", "stop", "end_turn":
			reason = StopStop
		case "length", "max_tokens":
			reason = StopLength
		case "tool_calls", "toolUse", "tool_use":
			reason = StopToolUse
		case "aborted":
			b.fail(context.Canceled)
			return
		case "content_filter":
			b.fail(errors.New("Provider stopped with: content_filter"))
			return
		default:
			reason = StopReason(res.Stop)
		}
		b.done(reason, res.Stop)
	}()
	return b.stream
}
