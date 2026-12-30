package durable

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

func testModel() ai.Model {
	return ai.Model{ID: "test-model", Name: "test-model", API: ai.APIOpenAICompletions, Reasoning: true, MaxTokens: 8192}
}

func callBlock(id, name, rawArgs string) ai.ToolCall {
	tc := ai.ToolCall{Type: "toolCall", ID: id, Name: name, Arguments: map[string]any{}}
	if strings.TrimSpace(rawArgs) == "" {
		return tc
	}
	if err := json.Unmarshal([]byte(rawArgs), &tc.Arguments); err != nil {
		tc.Arguments = map[string]any{}
		tc.ArgumentsError = err.Error()
	} else if tc.Arguments == nil {
		tc.Arguments = map[string]any{}
	}
	return tc
}

func modelEndpointFunc(fn func(context.Context, ai.TranscriptContext, ai.StreamOptions) (ai.AssistantMessage, error)) ModelEndpoint {
	return ModelEndpoint{
		Model: testModel(),
		Stream: func(ctx context.Context, _ ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
			msg, err := fn(ctx, tc, opts)
			return ai.NewImmediateAssistantStream(msg, err)
		},
	}
}

func streamEndpoint(fn ai.StreamFunc) ModelEndpoint {
	return ModelEndpoint{Model: testModel(), Stream: fn}
}

func namedStreamEndpoint(modelID string, fn ai.StreamFunc) ModelEndpoint {
	m := testModel()
	m.ID = modelID
	m.Name = modelID
	return ModelEndpoint{Model: m, Stream: fn}
}

func finishAssistantStream(s *ai.AssistantEventStream, msg ai.AssistantMessage, err error) *ai.AssistantEventStream {
	if msg.Role == "" {
		msg.Role = "assistant"
	}
	if err != nil {
		reason := ai.StopError
		if errors.Is(err, context.Canceled) {
			reason = ai.StopAborted
		}
		msg.StopReason = reason
		msg.ErrorMessage = err.Error()
		s.Push(ai.StreamEvent{Type: ai.EventError, Reason: reason, Error: &msg, Err: err})
		return s
	}
	if msg.StopReason == "" {
		msg.StopReason = ai.StopStop
	}
	s.Push(ai.StreamEvent{Type: ai.EventDone, Reason: msg.StopReason, Message: &msg})
	return s
}

func thinkingText(m ai.ChatMessage) string {
	am, ok := ai.AsAssistant(m)
	if !ok || am == nil {
		return ""
	}
	var b strings.Builder
	for _, blk := range am.Content {
		switch th := blk.(type) {
		case ai.ThinkingContent:
			b.WriteString(th.Thinking)
		case *ai.ThinkingContent:
			if th != nil {
				b.WriteString(th.Thinking)
			}
		}
	}
	return b.String()
}

func toolCallID(m ai.ChatMessage) string {
	if tr, ok := ai.AsToolResult(m); ok && tr != nil {
		return tr.ToolCallID
	}
	return ""
}

func toolResultName(m ai.ChatMessage) string {
	if tr, ok := ai.AsToolResult(m); ok && tr != nil {
		return tr.ToolName
	}
	return ""
}

func toolResultIsError(m ai.ChatMessage) bool {
	tr, ok := ai.AsToolResult(m)
	return ok && tr != nil && tr.IsError
}

func testFileTools() map[string]agent.Tool {
	return tools.Builtins(tools.Options{})
}

func testBashTool() agent.Tool {
	return tools.Builtins(tools.Options{})["bash"]
}

func toolResultFromText(text string, err error) (agent.ToolResult, error) {
	res := agent.ToolResult{Content: text}
	if err != nil {
		res.IsError = true
		if res.Content == "" {
			res.Content = err.Error()
		}
	}
	return res, err
}

func nativeChatEndpoint(baseURL string) ModelEndpoint {
	return ModelEndpoint{
		Model:   ai.Model{ID: "http-model", Name: "http-model", API: ai.APIOpenAICompletions, BaseURL: baseURL, MaxTokens: 4096},
		Options: ai.StreamOptions{BaseURL: baseURL},
	}
}

func withThinking(m ai.AssistantMessage, thinking string) ai.AssistantMessage {
	out := []ai.ContentBlock{ai.ThinkingContent{Type: "thinking", Thinking: thinking}}
	for _, b := range m.Content {
		switch b.(type) {
		case ai.ThinkingContent, *ai.ThinkingContent:
			continue
		default:
			out = append(out, b)
		}
	}
	m.Content = out
	return m
}

func runEndpointToStream(ctx context.Context, ep ModelEndpoint, model ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions, emit func(string) error) (ai.AssistantMessage, error) {
	fn := ep.Stream
	if fn == nil {
		fn = defaultEndpointStream
	}
	st := fn(ctx, model, tc, opts)
	for ev := range st.Events(ctx) {
		if ev.Type == ai.EventTextDelta && emit != nil {
			_ = emit(ev.Delta)
		}
	}
	return st.Result(ctx)
}

func toolCallBlocks(calls []ai.ToolCall) []ai.ContentBlock {
	out := make([]ai.ContentBlock, 0, len(calls))
	for _, c := range calls {
		out = append(out, c)
	}
	return out
}
