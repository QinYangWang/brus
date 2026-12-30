package desktop

import (
	"encoding/json"

	"github.com/QinYangWang/brus/ai"
)

func callMsg(id, name, argsJSON string) ai.ToolCall {
	args := map[string]any{}
	if argsJSON != "" {
		_ = json.Unmarshal([]byte(argsJSON), &args)
	}
	return ai.ToolCall{Type: "toolCall", ID: id, Name: name, Arguments: args}
}

func assistantMsg(text string, calls ...ai.ToolCall) ai.ChatMessage {
	return thinkingMsg("", text, calls...)
}

func thinkingMsg(thinking, text string, calls ...ai.ToolCall) ai.ChatMessage {
	var blocks []ai.ContentBlock
	if thinking != "" {
		blocks = append(blocks, ai.ThinkingBlock(thinking))
	}
	if text != "" || len(calls) == 0 {
		blocks = append(blocks, ai.TextBlock(text))
	}
	stop := ai.StopStop
	if len(calls) > 0 {
		stop = ai.StopToolUse
		for _, c := range calls {
			blocks = append(blocks, c)
		}
	}
	return ai.AssistantMessage{Role: "assistant", Content: blocks, StopReason: stop}
}

func toolMsg(callID, text string) ai.ChatMessage {
	return ai.ToolResultMessage{Role: "toolResult", ToolCallID: callID, Content: []ai.ContentBlock{ai.TextBlock(text)}}
}
