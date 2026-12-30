// Package testutil provides deterministic offline providers for tests only.
package testutil

import (
	"context"
	"errors"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

// Offline executes a deterministic tool script ("read path",
// "write path text", "delegate ...", "shell ...") for offline tests.
type Offline struct{}

func OfflineStream() ai.StreamFunc { return Offline{}.Stream }

func (Offline) Stream(ctx context.Context, _ ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	if err := ctx.Err(); err != nil {
		return ai.NewImmediateAssistantStream(ai.AssistantMessage{}, err)
	}
	if opts.Context != nil {
		if err := opts.Context.Err(); err != nil {
			return ai.NewImmediateAssistantStream(ai.AssistantMessage{}, err)
		}
	}
	if len(tc.Messages) == 0 {
		return ai.NewImmediateAssistantStream(ai.AssistantMessage{}, errors.New("empty conversation"))
	}
	last := tc.Messages[len(tc.Messages)-1]
	lastText := ai.MessageText(last)
	msg := ai.AssistantMessage{Role: "assistant"}
	if last.GetRole() != "toolResult" {
		name, path := "read", "."
		args := map[string]any{}
		parts := strings.SplitN(strings.TrimSpace(lastText), " ", 3)
		if len(parts) > 1 && parts[0] == "read" {
			path = strings.TrimPrefix(lastText, "read ")
		}
		if len(parts) == 3 && parts[0] == "write" {
			name, path = "write", parts[1]
			args["content"] = parts[2]
		}
		args["path"] = path
		if strings.HasPrefix(lastText, "delegate ") {
			name = "delegate"
			args = map[string]any{"prompt": strings.TrimPrefix(lastText, "delegate ")}
		}
		if strings.HasPrefix(lastText, "shell ") {
			name = "bash"
			args = map[string]any{"command": strings.TrimPrefix(lastText, "shell ")}
		} else if strings.HasPrefix(lastText, "bash ") {
			name = "bash"
			args = map[string]any{"command": strings.TrimPrefix(lastText, "bash ")}
		}
		msg.Content = []ai.ContentBlock{ai.NewToolCall("offline", name, args)}
		msg.StopReason = ai.StopToolUse
		return ai.NewImmediateAssistantStream(msg, nil)
	}
	msg.StopReason = ai.StopStop
	msg.Content = []ai.ContentBlock{ai.TextBlock("**Offline · tool result**\n\n" + lastText)}
	return ai.NewImmediateAssistantStream(msg, nil)
}
