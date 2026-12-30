package durable

import (
	"encoding/json"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

func messageRole(m ai.ChatMessage) string {
	if m == nil {
		return ""
	}
	return m.GetRole()
}

func messageText(m ai.ChatMessage) string { return ai.MessageText(m) }

func assistantToolCalls(m ai.ChatMessage) []ai.ToolCall {
	am, ok := ai.AsAssistant(m)
	if !ok || am == nil {
		return nil
	}
	return am.ToolCalls()
}

func assistantTextMessage(text string) ai.AssistantMessage {
	return ai.AssistantMessage{Role: "assistant", StopReason: ai.StopStop, Content: textBlocks(text)}
}

func assistantToolMessage(calls ...ai.ToolCall) ai.AssistantMessage {
	blocks := make([]ai.ContentBlock, 0, len(calls))
	for _, c := range calls {
		c.Type = "toolCall"
		blocks = append(blocks, c)
	}
	return ai.AssistantMessage{Role: "assistant", StopReason: ai.StopToolUse, Content: blocks}
}

func textBlocks(text string) []ai.ContentBlock {
	if text == "" {
		return []ai.ContentBlock{}
	}
	return []ai.ContentBlock{ai.TextBlock(text)}
}

func toolResultMessage(callID, toolName, text string, isError bool) ai.ToolResultMessage {
	return ai.ToolResultMessage{
		Role:       "toolResult",
		ToolCallID: callID,
		ToolName:   toolName,
		Content:    textBlocks(text),
		IsError:    isError || strings.HasPrefix(text, "error:"),
	}
}

func userTextMessage(text string, images ...ai.ImageContent) ai.UserMessage {
	return ai.NewUserMessage(text, images...)
}

func messageImages(m ai.ChatMessage) []ai.ImageContent {
	var blocks []ai.ContentBlock
	switch v := m.(type) {
	case ai.UserMessage:
		blocks = v.Content
	case *ai.UserMessage:
		if v == nil {
			return nil
		}
		blocks = v.Content
	case ai.ToolResultMessage:
		blocks = v.Content
	case *ai.ToolResultMessage:
		if v == nil {
			return nil
		}
		blocks = v.Content
	default:
		return nil
	}
	var out []ai.ImageContent
	for _, b := range blocks {
		switch im := b.(type) {
		case ai.ImageContent:
			out = append(out, im)
		case *ai.ImageContent:
			if im != nil {
				out = append(out, *im)
			}
		}
	}
	return out
}

func hasImages(m ai.ChatMessage) bool { return len(messageImages(m)) > 0 }

func unmarshalChatMessage(raw []byte) (ai.ChatMessage, error) {
	return ai.UnmarshalMessage(raw)
}

func marshalChatMessage(m ai.ChatMessage) ([]byte, error) {
	return ai.MarshalMessage(m)
}

func nonTextBlocks(blocks []ai.ContentBlock) []ai.ContentBlock {
	out := make([]ai.ContentBlock, 0, len(blocks))
	for _, b := range blocks {
		switch b.(type) {
		case ai.TextContent, *ai.TextContent:
			continue
		default:
			out = append(out, b)
		}
	}
	return out
}

func replaceMessageText(m ai.ChatMessage, text string) ai.ChatMessage {
	switch v := m.(type) {
	case ai.SystemMessage:
		v.Content = text
		return v
	case *ai.SystemMessage:
		if v == nil {
			return nil
		}
		cp := *v
		cp.Content = text
		return &cp
	case ai.UserMessage:
		v.Content = append(textBlocks(text), nonTextBlocks(v.Content)...)
		return v
	case *ai.UserMessage:
		if v == nil {
			return nil
		}
		cp := *v
		cp.Content = append(textBlocks(text), nonTextBlocks(v.Content)...)
		return &cp
	case ai.AssistantMessage:
		others := nonTextBlocks(v.Content)
		blocks := make([]ai.ContentBlock, 0, len(others)+1)
		for _, b := range others {
			if _, ok := toolCallBlock(b); ok {
				blocks = append(blocks, textBlocks(text)...)
				text = ""
			}
			blocks = append(blocks, b)
		}
		blocks = append(blocks, textBlocks(text)...)
		v.Content = blocks
		return v
	case *ai.AssistantMessage:
		if v == nil {
			return nil
		}
		cp := *v
		return replaceMessageText(cp, text)
	case ai.ToolResultMessage:
		v.Content = append(textBlocks(text), nonTextBlocks(v.Content)...)
		return v
	case *ai.ToolResultMessage:
		if v == nil {
			return nil
		}
		cp := *v
		cp.Content = append(textBlocks(text), nonTextBlocks(v.Content)...)
		return &cp
	default:
		return m
	}
}

func toolCallBlock(b ai.ContentBlock) (ai.ToolCall, bool) {
	switch tc := b.(type) {
	case ai.ToolCall:
		return tc, true
	case *ai.ToolCall:
		if tc != nil {
			return *tc, true
		}
	}
	return ai.ToolCall{}, false
}

func stripUnsignedThinking(m ai.ChatMessage) ai.ChatMessage {
	am, ok := ai.AsAssistant(m)
	if !ok || am == nil {
		return m
	}
	blocks := make([]ai.ContentBlock, 0, len(am.Content))
	for _, b := range am.Content {
		switch th := b.(type) {
		case ai.ThinkingContent:
			if th.ThinkingSignature == "" && !th.Redacted {
				continue
			}
		case *ai.ThinkingContent:
			if th != nil && th.ThinkingSignature == "" && !th.Redacted {
				continue
			}
		}
		blocks = append(blocks, b)
	}
	cp := *am
	cp.Content = blocks
	return cp
}

func messageEstChars(m ai.ChatMessage) (chars, images int) {
	chars = len(ai.MessageText(m))
	switch v := m.(type) {
	case ai.ToolResultMessage:
		images = countImageBlocks(v.Content)
	case *ai.ToolResultMessage:
		if v != nil {
			images = countImageBlocks(v.Content)
		}
	case ai.UserMessage:
		images = countImageBlocks(v.Content)
	case *ai.UserMessage:
		if v != nil {
			images = countImageBlocks(v.Content)
		}
	}
	if am, ok := ai.AsAssistant(m); ok && am != nil {
		for _, b := range am.Content {
			switch x := b.(type) {
			case ai.ThinkingContent:
				chars += len(x.Thinking) + len(x.ThinkingSignature)
			case *ai.ThinkingContent:
				if x != nil {
					chars += len(x.Thinking) + len(x.ThinkingSignature)
				}
			case ai.ImageContent, *ai.ImageContent:
				images++
			}
		}
	}
	for _, tc := range assistantToolCalls(m) {
		chars += len(tc.ID) + len(tc.Name) + len(tc.RawArguments())
	}
	if tr, ok := ai.AsToolResult(m); ok && tr != nil {
		chars += len(tr.ToolCallID) + len(tr.ToolName)
	}
	return chars, images
}

func countImageBlocks(blocks []ai.ContentBlock) (n int) {
	for _, b := range blocks {
		switch b.(type) {
		case ai.ImageContent, *ai.ImageContent:
			n++
		}
	}
	return n
}

func callArgumentsMap(c ai.ToolCall) map[string]any {
	if c.Arguments == nil {
		return map[string]any{}
	}
	return c.Arguments
}

func parseToolCall(raw string) (ai.ToolCall, error) {
	var c ai.ToolCall
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return c, err
	}
	if c.Arguments == nil {
		c.Arguments = map[string]any{}
	}
	return c, nil
}
