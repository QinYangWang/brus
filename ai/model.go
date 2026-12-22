// Package ai defines provider-neutral streaming turns.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type Call struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}
type Message struct {
	Images  []Image `json:"images,omitempty"`
	Role    string  `json:"role"`
	Content string  `json:"content"`
	Calls   []Call  `json:"tool_calls,omitempty"`
	CallID  string  `json:"tool_call_id,omitempty"`
}
type Schema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}
type Tool struct {
	Type     string `json:"type"`
	Function Schema `json:"function"`
}
type Request struct {
	Effort   string    `json:"reasoning_effort,omitempty"`
	Progress Emit      `json:"-"`
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Tools    []Tool    `json:"tools,omitempty"`
}
type Result struct {
	Usage   Usage
	Message Message
	Tokens  int
	Stop    string
}
type Emit func(string) error
type Provider interface {
	Stream(context.Context, Request, Emit) (Result, error)
}

// Fake accepts "read path" or "write path text". Other prompts inspect README.md.
type Fake struct{}

func (Fake) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	var r Result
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
		r.Message.Calls = []Call{{"offline", "function", Function{name, string(b)}}}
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
