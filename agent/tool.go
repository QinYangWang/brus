package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type Policy string

const (
	Safe   Policy = "safe"
	Verify Policy = "verify"
	Never  Policy = "never"
)

type ToolExecutionMode string

const (
	ToolExecutionSequential ToolExecutionMode = "sequential"
	ToolExecutionParallel   ToolExecutionMode = "parallel"
)

const DefaultMaxTurns = 200

type ToolResult struct {
	Content   string            `json:"content,omitempty"`
	Images    []ai.ImageContent `json:"images,omitempty"`
	Details   any               `json:"details,omitempty"`
	Usage     *ai.Usage         `json:"usage,omitempty"`
	IsError   bool              `json:"isError"`
	Terminate bool              `json:"terminate,omitempty"`
}

type Tool struct {
	Name             string
	Description      string
	Parameters       map[string]any
	Guidelines       []string
	Replay           Policy
	ExecutionMode    ToolExecutionMode
	Timeout          time.Duration
	Classify         func(argsJSON string) Policy
	SandboxWrite     func(argsJSON string) bool
	PrepareArguments func(args map[string]any) map[string]any
	Execute          func(ctx context.Context, root string, argsJSON string, emit func(string)) (ToolResult, error)
}

func (t Tool) Definition() ai.Tool {
	return ai.Tool{Name: t.Name, Description: t.Description, Parameters: t.Parameters}
}

func (t Tool) PolicyFor(raw string) Policy {
	if t.Classify != nil {
		if p := t.Classify(raw); p != "" {
			return p
		}
	}
	if t.Replay != "" {
		return t.Replay
	}
	return Never
}

func (t Tool) ExecuteCall(ctx context.Context, root string, argsJSON string, emit func(string)) ToolResult {
	validated, err := prepareToolCallArguments(t, argsJSON)
	if err != nil {
		return errorToolResult(err.Error())
	}
	return executeValidatedTool(ctx, t, root, validated, emit)
}

func TruncatedToolContent(name string) string {
	return fmt.Sprintf("error: tool call %q was not executed: the response hit the output token limit, so its arguments may be truncated. Re-issue the tool call with complete arguments.", name)
}

func executeValidatedTool(ctx context.Context, tool Tool, root string, validated map[string]any, emit func(string)) ToolResult {
	execJSON, err := jsonMarshalArguments(validated)
	if err != nil {
		return errorToolResult(err.Error())
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if emit == nil {
		emit = func(string) {}
	}
	timeout := tool.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if tool.Execute == nil {
		return errorToolResult("tool not executable")
	}
	res, err := tool.Execute(execCtx, root, execJSON, emit)
	if err == nil && execCtx.Err() != nil {
		err = execCtx.Err()
	}
	if err != nil {
		res.IsError = true
		if res.Content == "" {
			res.Content = err.Error()
		}
	}
	if res.IsError {
		res = ensureErrorContent(res)
	}
	return res
}

func errorToolResult(message string) ToolResult {
	return ensureErrorContent(ToolResult{Content: message, IsError: true})
}

func ensureErrorContent(res ToolResult) ToolResult {
	res.IsError = true
	if strings.TrimSpace(res.Content) == "" {
		res.Content = "error: tool execution failed"
	} else if !strings.HasPrefix(res.Content, "error: ") {
		res.Content = "error: " + res.Content
	}
	return res
}
