// Package testutil provides deterministic offline providers for tests only.
package testutil

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
)

// Offline executes a deterministic tool script ("read path",
// "write path text", "delegate ...", "shell ...") for offline tests.
type Offline struct{}

func (Offline) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	var r ai.Result
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if len(q.Messages) == 0 {
		return r, errors.New("empty conversation")
	}
	last := q.Messages[len(q.Messages)-1]
	r.Message.Role = "assistant"
	if last.Role != "tool" {
		name, path := "read", "README.md"
		args := map[string]string{}
		parts := strings.SplitN(strings.TrimSpace(last.Content), " ", 3)
		if len(parts) > 1 && parts[0] == "read" {
			path = strings.TrimPrefix(last.Content, "read ")
		}
		if len(parts) == 3 && parts[0] == "write" {
			name, path = "write", parts[1]
			args["content"] = parts[2]
		}
		args["path"] = path
		if strings.HasPrefix(last.Content, "delegate ") {
			name = "delegate"
			args = map[string]string{"prompt": strings.TrimPrefix(last.Content, "delegate ")}
		}
		if strings.HasPrefix(last.Content, "shell ") {
			name = "shell"
			args = map[string]string{"command": strings.TrimPrefix(last.Content, "shell ")}
		}
		b, _ := json.Marshal(args)
		r.Message.Calls = []ai.Call{{ID: "offline", Type: "function", Function: ai.Function{Name: name, Arguments: string(b)}}}
		r.Stop = "tool_calls"
		return r, nil
	}
	r.Stop = "stop"
	r.Message.Content = "**Offline · tool result**\n\n" + last.Content
	buf := []rune(r.Message.Content)
	for len(buf) > 0 {
		n := min(len(buf), 256)
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
		if err := emit(string(buf[:n])); err != nil {
			return r, err
		}
		buf = buf[n:]
	}
	return r, nil
}
