package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type finalizedToolCall struct {
	call       ai.ToolCall
	result     ToolResult
	durationMS int64
	executed   bool
}

type executedToolBatch struct {
	messages  []AgentMessage
	terminate bool
}

func findToolByName(tools []Tool, name string) (Tool, bool) {
	for _, t := range tools {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

func (a *Agent) runToolCall(ctx context.Context, currentContext AgentContext, assistant AgentMessage, call ai.ToolCall, settings runSettings) finalizedToolCall {
	if ctx.Err() != nil {
		return finalizedToolCall{call: call, result: errorToolResult("Operation aborted")}
	}
	tool, ok := findToolByName(currentContext.Tools, call.Name)
	if !ok {
		return finalizedToolCall{call: call, result: errorToolResult(fmt.Sprintf("Tool %s not found", call.Name))}
	}
	if call.ArgumentsError != "" {
		return finalizedToolCall{call: call, result: errorToolResult(fmt.Sprintf("Invalid arguments for tool %q: %s", call.Name, call.ArgumentsError))}
	}
	rawArgs := call.RawArguments()
	validated, err := prepareToolCallArguments(tool, rawArgs)
	if err != nil {
		return finalizedToolCall{call: call, result: errorToolResult(err.Error())}
	}
	if settings.beforeToolCall != nil {
		before, hookErr := settings.beforeToolCall(ctx, BeforeToolCallContext{
			AssistantMessage: assistant,
			ToolCall:         call,
			Args:             validated,
			RawArgs:          rawArgs,
			Context:          snapshotAgentContext(currentContext),
		})
		if hookErr != nil {
			return finalizedToolCall{call: call, result: errorToolResult(hookErr.Error())}
		}
		if ctx.Err() != nil {
			return finalizedToolCall{call: call, result: errorToolResult("Operation aborted")}
		}
		if before.Block {
			reason := before.Reason
			if reason == "" {
				reason = "Tool execution was blocked"
			}
			res := errorToolResult(reason)
			res.Terminate = before.Terminate
			return finalizedToolCall{call: call, result: res}
		}
		if before.Args != nil {
			updated, vErr := validatePreparedArguments(tool, cloneArgumentMap(before.Args))
			if vErr != nil {
				return finalizedToolCall{call: call, result: errorToolResult(vErr.Error())}
			}
			validated = updated
		}
	}
	if settings.approve != nil && !settings.approve(call) {
		return finalizedToolCall{call: call, result: errorToolResult("permission denied")}
	}
	if ctx.Err() != nil {
		return finalizedToolCall{call: call, result: errorToolResult("Operation aborted")}
	}

	started := time.Now()
	var updateMu sync.Mutex
	settled := false
	var partial strings.Builder
	emit := func(chunk string) {
		updateMu.Lock()
		defer updateMu.Unlock()
		if settled {
			return
		}
		partial.WriteString(chunk)
		res := ToolResult{Content: partial.String()}
		a.emit(AgentEvent{
			Type: EventToolExecutionUpdate, ToolCallID: call.ID, ToolName: call.Name,
			ToolCall: call, Args: cloneArgumentMap(call.Arguments), PartialResult: res, Result: res,
		})
	}
	res := executeValidatedTool(ctx, tool, settings.root, validated, emit)
	durationMS := time.Since(started).Milliseconds()
	updateMu.Lock()
	settled = true
	updateMu.Unlock()

	isError := res.IsError
	if settings.afterToolCall != nil {
		after, hookErr := settings.afterToolCall(ctx, AfterToolCallContext{
			AssistantMessage: assistant,
			ToolCall:         call,
			Args:             cloneArgumentMap(validated),
			Result:           res,
			IsError:          isError,
			Context:          snapshotAgentContext(currentContext),
		})
		if hookErr != nil {
			res = errorToolResult(hookErr.Error())
		} else {
			if after.Content != nil {
				res.Content = *after.Content
			}
			if after.Images != nil {
				res.Images = append([]ai.ImageContent(nil), after.Images...)
			}
			if after.Details != nil {
				res.Details = after.Details
			}
			if after.Usage != nil {
				u := *after.Usage
				res.Usage = &u
			}
			if after.IsError != nil {
				res.IsError = *after.IsError
			}
			if after.Terminate != nil {
				res.Terminate = *after.Terminate
			}
		}
	}
	if res.IsError {
		res = ensureErrorContent(res)
	}
	return finalizedToolCall{call: call, result: res, durationMS: durationMS, executed: true}
}

func (a *Agent) emitToolExecutionStart(call ai.ToolCall) {
	a.emit(AgentEvent{
		Type: EventToolExecutionStart, ToolCallID: call.ID, ToolName: call.Name,
		ToolCall: call, Args: cloneArgumentMap(call.Arguments),
	})
}

func (a *Agent) emitToolExecutionEnd(fin finalizedToolCall) {
	a.emit(AgentEvent{
		Type: EventToolExecutionEnd, ToolCallID: fin.call.ID, ToolName: fin.call.Name,
		ToolCall: fin.call, Args: cloneArgumentMap(fin.call.Arguments),
		Result: fin.result, IsError: fin.result.IsError, DurationMS: fin.durationMS,
	})
}

func (a *Agent) emitToolResultMessage(fin finalizedToolCall) AgentMessage {
	blocks := make([]ai.ContentBlock, 0, 1+len(fin.result.Images))
	if fin.result.Content != "" || len(fin.result.Images) == 0 {
		blocks = append(blocks, ai.TextBlock(fin.result.Content))
	}
	for _, im := range fin.result.Images {
		if im.Type == "" {
			im.Type = "image"
		}
		blocks = append(blocks, im)
	}
	var durationMS *int64
	if fin.executed {
		d := fin.durationMS
		durationMS = &d
	}
	var usage *ai.Usage
	if fin.result.Usage != nil {
		u := *fin.result.Usage
		usage = &u
	}
	msg := ai.ToolResultMessage{
		Role: "toolResult", ToolCallID: fin.call.ID, ToolName: fin.call.Name,
		Content: blocks, Details: fin.result.Details, Usage: usage, IsError: fin.result.IsError,
		Timestamp: time.Now().UnixMilli(), DurationMS: durationMS,
	}
	a.emit(AgentEvent{Type: EventMessageStart, Message: msg})
	a.emit(AgentEvent{Type: EventMessageEnd, Message: msg})
	return msg
}

func shouldTerminateBatch(results []finalizedToolCall) bool {
	if len(results) == 0 {
		return false
	}
	for _, fin := range results {
		if !fin.result.Terminate {
			return false
		}
	}
	return true
}

func (a *Agent) executeToolCalls(ctx context.Context, currentContext AgentContext, assistant ai.AssistantMessage, settings runSettings) executedToolBatch {
	calls := assistant.ToolCalls()
	if assistant.StopReason == ai.StopLength {
		return a.failTruncatedToolCalls(calls)
	}
	sequential := settings.toolExecution == ToolExecutionSequential
	for _, call := range calls {
		if t, ok := findToolByName(currentContext.Tools, call.Name); ok && t.ExecutionMode == ToolExecutionSequential {
			sequential = true
		}
	}
	if sequential {
		return a.executeToolCallsSequential(ctx, currentContext, assistant, calls, settings)
	}
	return a.executeToolCallsParallel(ctx, currentContext, assistant, calls, settings)
}

func (a *Agent) failTruncatedToolCalls(calls []ai.ToolCall) executedToolBatch {
	out := executedToolBatch{}
	for _, call := range calls {
		a.emitToolExecutionStart(call)
		fin := finalizedToolCall{call: call, result: errorToolResult(TruncatedToolContent(call.Name))}
		a.emitToolExecutionEnd(fin)
		out.messages = append(out.messages, a.emitToolResultMessage(fin))
	}
	out.terminate = false
	return out
}

func (a *Agent) executeToolCallsSequential(ctx context.Context, currentContext AgentContext, assistant ai.AssistantMessage, calls []ai.ToolCall, settings runSettings) executedToolBatch {
	out := executedToolBatch{}
	finalized := make([]finalizedToolCall, 0, len(calls))
	for _, call := range calls {
		a.emitToolExecutionStart(call)
		fin := a.runToolCall(ctx, currentContext, assistant, call, settings)
		a.emitToolExecutionEnd(fin)
		out.messages = append(out.messages, a.emitToolResultMessage(fin))
		finalized = append(finalized, fin)
	}
	out.terminate = shouldTerminateBatch(finalized)
	return out
}

func (a *Agent) executeToolCallsParallel(ctx context.Context, currentContext AgentContext, assistant ai.AssistantMessage, calls []ai.ToolCall, settings runSettings) executedToolBatch {
	for _, call := range calls {
		a.emitToolExecutionStart(call)
	}
	type completedCall struct {
		index int
		fin   finalizedToolCall
	}
	completed := make(chan completedCall, len(calls))
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Add(1)
		go func(i int, call ai.ToolCall) {
			defer wg.Done()
			completed <- completedCall{index: i, fin: a.runToolCall(ctx, currentContext, assistant, call, settings)}
		}(i, call)
	}
	finalized := make([]finalizedToolCall, len(calls))
	for range calls {
		item := <-completed
		finalized[item.index] = item.fin
		a.emitToolExecutionEnd(item.fin)
	}
	wg.Wait()
	out := executedToolBatch{messages: make([]AgentMessage, 0, len(finalized)), terminate: shouldTerminateBatch(finalized)}
	for _, fin := range finalized {
		out.messages = append(out.messages, a.emitToolResultMessage(fin))
	}
	return out
}
