package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type preparedToolCall struct {
	immediate bool
	tool      Tool
	call      ai.Call
	args      map[string]any
	rawArgs   string
	execJSON  string
	result    ToolResult
	isError   bool
}

type finalizedToolCall struct {
	call       ai.Call
	result     ToolResult
	isError    bool
	durationMS int64
	executed   bool
}

type executedToolBatch struct {
	messages  []AgentMessage
	terminate bool
}

func normalizeToolResult(r ToolResult) ToolResult {
	if r.Text == "" && r.Content != "" {
		r.Text = r.Content
	}
	r.Content = r.Text
	return r
}

func errorToolResult(message string) ToolResult {
	return ToolResult{Text: message, Content: message, IsError: true}
}

func findToolByName(tools []Tool, name string) (Tool, bool) {
	for _, t := range tools {
		toolName := t.Schema.Name
		if toolName == "" {
			toolName = t.Label
		}
		if toolName == name {
			return t, true
		}
	}
	return Tool{}, false
}

func (a *Agent) prepareToolCallRun(ctx context.Context, currentContext AgentContext, assistant AgentMessage, call ai.Call, settings runSettings) (preparedToolCall, error) {
	if ctx.Err() != nil {
		return immediatePrepared(call, "Operation aborted"), nil
	}
	tool, ok := findToolByName(currentContext.Tools, call.Function.Name)
	if !ok {
		text := ""
		if settings.missingToolError != nil {
			values, err := invokeHook(settings.missingToolError, ctx, call, call.Function.Name)
			if err != nil {
				return immediatePrepared(call, err.Error()), nil
			}
			text, _ = firstHookValue(values).(string)
		}
		if text == "" {
			text = "Tool " + call.Function.Name + " not found"
		}
		return preparedToolCall{immediate: true, call: call, result: errorToolResult(text), isError: true}, nil
	}
	preparedRaw, parsed, err := prepareToolArguments(tool, call.Function.Arguments)
	if err != nil {
		return preparedToolCall{immediate: true, call: call, result: errorToolResult(err.Error()), isError: true}, nil
	}
	if argsErr := toolCallArgumentsError(assistant, call.ID); argsErr != "" {
		msg := fmt.Errorf("Invalid arguments for tool %q: %s", call.Function.Name, argsErr).Error()
		return preparedToolCall{immediate: true, call: call, result: errorToolResult(msg), isError: true}, nil
	}
	validated, err := validatePreparedToolArguments(tool, parsed)
	if err != nil {
		return preparedToolCall{immediate: true, call: call, result: errorToolResult(err.Error()), isError: true}, nil
	}
	if settings.beforeToolCall != nil {
		input := BeforeToolCallContext{
			AssistantMessage: assistant, ToolCall: call, Args: validated,
			RawArgs: preparedRaw, Context: snapshotAgentContext(currentContext),
		}
		var before BeforeToolCallResult
		if isFuncValue(settings.beforeToolCall) {
			values, hookErr := invokeHook(settings.beforeToolCall, ctx, input)
			if hookErr != nil {
				return preparedToolCall{immediate: true, call: call, result: errorToolResult(hookErr.Error()), isError: true}, nil
			}
			before = parseBeforeToolResult(firstHookValue(values))
		} else {
			before = parseBeforeToolResult(settings.beforeToolCall)
		}
		if ctx.Err() != nil {
			return preparedToolCall{immediate: true, call: call, result: errorToolResult("Operation aborted"), isError: true}, nil
		}
		if before.Block {
			reason := before.Reason
			if reason == "" {
				reason = "Tool execution was blocked"
			}
			res := errorToolResult(reason)
			res.Terminate = before.Terminate
			return preparedToolCall{immediate: true, call: call, result: res, isError: true}, nil
		}
		if before.Args != nil {
			// Go extension: Args override is revalidated; in-place in.Args edits are not.
			updated, vErr := validatePreparedToolArguments(tool, before.Args)
			if vErr != nil {
				return preparedToolCall{immediate: true, call: call, result: errorToolResult(vErr.Error()), isError: true}, nil
			}
			validated = updated
		}
	}
	execJSON, err := json.Marshal(validated)
	if err != nil {
		return preparedToolCall{immediate: true, call: call, result: errorToolResult(err.Error()), isError: true}, nil
	}
	return preparedToolCall{tool: tool, call: call, args: validated, rawArgs: string(execJSON), execJSON: string(execJSON)}, nil
}

func immediatePrepared(call ai.Call, message string) preparedToolCall {
	return preparedToolCall{immediate: true, call: call, result: errorToolResult(message), isError: true}
}

func toolCallArgumentsError(assistant AgentMessage, callID string) string {
	for _, b := range assistant.Blocks {
		switch tc := b.(type) {
		case ai.ToolCall:
			if tc.ID == callID && tc.ArgumentsError != "" {
				return tc.ArgumentsError
			}
		case *ai.ToolCall:
			if tc != nil && tc.ID == callID && tc.ArgumentsError != "" {
				return tc.ArgumentsError
			}
		}
	}
	return ""
}

func parseBeforeToolResult(value any) BeforeToolCallResult {
	switch v := value.(type) {
	case BeforeToolCallResult:
		return v
	case *BeforeToolCallResult:
		if v != nil {
			return *v
		}
	case bool:
		return BeforeToolCallResult{Block: v}
	case string:
		return BeforeToolCallResult{Block: true, Reason: v}
	case map[string]any:
		out := BeforeToolCallResult{}
		out.Block, _ = v["block"].(bool)
		out.Reason, _ = v["reason"].(string)
		out.Terminate, _ = v["terminate"].(bool)
		if args, ok := v["args"].(map[string]any); ok {
			out.Args = args
		} else if args, ok := v["arguments"].(map[string]any); ok {
			out.Args = args
		}
		return out
	}
	return BeforeToolCallResult{}
}

func toolResultFromAny(value any) (ToolResult, bool) {
	switch v := value.(type) {
	case ToolResult:
		return normalizeToolResult(v), true
	case *ToolResult:
		if v != nil {
			return normalizeToolResult(*v), true
		}
	case string:
		return normalizeToolResult(ToolResult{Text: v}), true
	case ai.Message:
		return normalizeToolResult(ToolResult{Text: v.Content, Images: v.Images}), true
	case map[string]any:
		r := ToolResult{}
		if c, exists := v["content"]; exists {
			r.Text, r.Images = contentTextAndImages(c)
		}
		if s, ok := v["text"].(string); ok {
			r.Text = s
		}
		r.IsError, _ = v["isError"].(bool)
		if !r.IsError {
			r.IsError, _ = v["is_error"].(bool)
		}
		r.Terminate, _ = v["terminate"].(bool)
		if d, ok := v["details"]; ok {
			r.Details = d
		}
		if sc, ok := v["structuredContent"]; ok {
			r.StructuredContent = sc
		}
		if u, ok := v["usage"].(*ai.Usage); ok {
			r.Usage = u
		} else if u, ok := v["usage"].(ai.Usage); ok {
			r.Usage = &u
		}
		if im, ok := v["images"].([]ai.Image); ok {
			r.Images = append(r.Images, im...)
		}
		return normalizeToolResult(r), true
	}
	return ToolResult{}, false
}

func contentTextAndImages(content any) (string, []ai.Image) {
	var images []ai.Image
	for _, b := range ai.BlocksFromContent(content) {
		switch im := b.(type) {
		case ai.ImageContent:
			images = append(images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
		case *ai.ImageContent:
			if im != nil {
				images = append(images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
			}
		}
	}
	return ai.ContentText(content), images
}

func (a *Agent) executePreparedToolCall(ctx context.Context, currentContext AgentContext, assistant AgentMessage, prep preparedToolCall, settings runSettings, emitEvent func(AgentEvent) error) (finalizedToolCall, error) {
	if ctx.Err() != nil {
		return finalizedToolCall{call: prep.call, result: errorToolResult("Operation aborted"), isError: true}, nil
	}
	if emitEvent == nil {
		emitEvent = func(ev AgentEvent) error { return a.emit(ctx, ev) }
	}
	started := time.Now()
	var updateMu sync.Mutex
	accepting := true
	var updateWG sync.WaitGroup
	var updateErr error
	emitUpdate := func(res ToolResult) error {
		res = normalizeToolResult(res)
		parsed, _ := decodeArguments(prep.call.Function.Arguments)
		err := emitEvent(AgentEvent{
			Type: EventToolExecutionUpdate, ToolCallID: prep.call.ID, ToolCallId: prep.call.ID,
			ToolName: prep.call.Function.Name, ToolCall: prep.call,
			Args: parsed, PartialResult: res, Result: res, Arguments: prep.call.Function.Arguments,
		})
		if err != nil {
			updateMu.Lock()
			if updateErr == nil {
				updateErr = err
			}
			updateMu.Unlock()
		}
		return err
	}
	onUpdate := func(res ToolResult) {
		updateMu.Lock()
		if !accepting {
			updateMu.Unlock()
			return
		}
		updateWG.Add(1)
		updateMu.Unlock()
		_ = emitUpdate(res)
		updateWG.Done()
	}
	onUpdateSync := func(res ToolResult) error {
		updateMu.Lock()
		if !accepting {
			updateMu.Unlock()
			return nil
		}
		updateMu.Unlock()
		return emitUpdate(res)
	}
	stopUpdates := func() {
		updateMu.Lock()
		accepting = false
		updateMu.Unlock()
		updateWG.Wait()
	}

	execCtx := ctx
	if prep.tool.Timeout > 0 {
		var cancel context.CancelFunc
		execCtx, cancel = context.WithTimeout(ctx, prep.tool.Timeout)
		defer cancel()
	}

	approved := true
	if settings.approve != nil {
		approved = settings.approve(prep.call)
	}
	var result ToolResult
	var isError bool
	if !approved {
		result = errorToolResult("permission denied")
		isError = true
	} else if prep.tool.ExecuteAgent != nil {
		values, err := invokeHook(prep.tool.ExecuteAgent, prep.call.ID, prep.args, execCtx, onUpdate, onUpdateSync, prep.rawArgs)
		if err != nil {
			result = errorToolResult(err.Error())
			isError = true
		} else if len(values) > 0 {
			if parsedResult, ok := toolResultFromAny(values[0]); ok {
				result = parsedResult
				isError = result.IsError
			} else {
				result = ToolResult{}
			}
		} else {
			result = ToolResult{}
		}
	} else {
		var textMu sync.Mutex
		var streamed strings.Builder
		send := func(chunk string) error {
			if execCtx.Err() != nil {
				return execCtx.Err()
			}
			textMu.Lock()
			streamed.WriteString(chunk)
			partial := streamed.String()
			textMu.Unlock()
			_ = emitUpdate(ToolResult{Text: partial, Content: partial})
			return execCtx.Err()
		}
		var err error
		switch {
		case prep.tool.ExecuteRich != nil:
			result, err = prep.tool.ExecuteRich(execCtx, settings.root, prep.execJSON, send)
		case prep.tool.Stream != nil:
			var text string
			text, err = prep.tool.Stream(execCtx, settings.root, prep.execJSON, send)
			result = ToolResult{Text: text}
		case prep.tool.Execute != nil:
			var text string
			text, err = prep.tool.Execute(execCtx, settings.root, prep.execJSON)
			result = ToolResult{Text: text}
		default:
			err = errors.New("tool not executable")
		}
		if err != nil {
			result = errorToolResult(err.Error())
			isError = true
		} else {
			result = normalizeToolResult(result)
			isError = result.IsError
		}
	}
	if prep.tool.ExecuteAgent != nil {
		if execCtx.Err() != nil && result.Text == "" {
			result = errorToolResult("Operation aborted")
			isError = true
		}
	}
	duration := time.Since(started)
	stopUpdates()
	updateMu.Lock()
	uErr := updateErr
	updateMu.Unlock()
	if uErr != nil {
		result = errorToolResult(uErr.Error())
		isError = true
	}

	if settings.afterToolCall != nil {
		input := AfterToolCallContext{
			AssistantMessage: assistant, ToolCall: prep.call, Args: prep.args,
			Result: result, IsError: isError, Context: snapshotAgentContext(currentContext),
		}
		if isFuncValue(settings.afterToolCall) {
			values, err := invokeHook(settings.afterToolCall, ctx, input)
			if err != nil {
				result = errorToolResult(err.Error())
				isError = true
			} else {
				applyAfterResult(firstHookValue(values), &result, &isError)
			}
		} else {
			applyAfterResult(settings.afterToolCall, &result, &isError)
		}
	}
	result = normalizeToolResult(result)
	result.IsError = isError
	return finalizedToolCall{
		call: prep.call, result: result, isError: isError,
		durationMS: duration.Milliseconds(), executed: true,
	}, nil
}

func applyAfterResult(value any, result *ToolResult, isError *bool) {
	if value == nil {
		return
	}
	switch v := value.(type) {
	case string:
		result.Text = v
		result.Content = v
		return
	case ToolResult:
		applyToolResultPatch(v, result, isError)
		return
	case *ToolResult:
		if v != nil {
			applyToolResultPatch(*v, result, isError)
		}
		return
	}
	applyField := func(text *string, images *[]ai.Image, clearImages bool, details, structured, usage any, errFlag, termFlag *bool) {
		if text != nil {
			result.Text = *text
			result.Content = *text
		}
		if images != nil {
			result.Images = *images
		} else if clearImages {
			result.Images = nil
		}
		if details != nil {
			result.Details = details
		}
		if structured != nil {
			result.StructuredContent = structured
		} else if text != nil {
			result.StructuredContent = nil
		}
		if usage != nil {
			if u, ok := usage.(*ai.Usage); ok && u != nil {
				uc := *u
				result.Usage = &uc
			} else if u, ok := usage.(ai.Usage); ok {
				uc := u
				result.Usage = &uc
			}
		}
		if errFlag != nil {
			*isError = *errFlag
			result.IsError = *errFlag
		}
		if termFlag != nil {
			result.Terminate = *termFlag
		}
	}
	switch v := value.(type) {
	case AfterToolCallResult:
		text := v.Text
		if text == nil {
			text = v.Content
		}
		var images *[]ai.Image
		if v.Images != nil {
			images = &v.Images
		}
		applyField(text, images, text != nil, v.Details, v.StructuredContent, v.Usage, v.IsError, v.Terminate)
	case *AfterToolCallResult:
		if v != nil {
			applyAfterResult(*v, result, isError)
		}
	case map[string]any:
		var text *string
		var images *[]ai.Image
		clearImages := false
		if c, exists := v["content"]; exists {
			s, ims := contentTextAndImages(c)
			text = &s
			images = &ims
			clearImages = true
		}
		if s, ok := v["text"].(string); ok {
			text = &s
		}
		if raw, ok := v["images"]; ok {
			im := imagesFromAny(raw)
			images = &im
		}
		var errFlag, termFlag *bool
		if b, ok := v["isError"].(bool); ok {
			errFlag = &b
		} else if b, ok := v["is_error"].(bool); ok {
			errFlag = &b
		}
		if b, ok := v["terminate"].(bool); ok {
			termFlag = &b
		}
		applyField(text, images, clearImages, v["details"], v["structuredContent"], v["usage"], errFlag, termFlag)
	}
}

func applyToolResultPatch(replacement ToolResult, result *ToolResult, isError *bool) {
	text := replacement.Text
	if text == "" {
		text = replacement.Content
	}
	textChanged := text != ""
	if textChanged {
		result.Text = text
		result.Content = text
	}
	if replacement.Images != nil {
		result.Images = replacement.Images
	} else if textChanged {
		result.Images = nil
	}
	if replacement.Details != nil {
		result.Details = replacement.Details
	}
	if replacement.StructuredContent != nil {
		result.StructuredContent = replacement.StructuredContent
	} else if textChanged {
		result.StructuredContent = nil
	}
	if replacement.Usage != nil {
		u := *replacement.Usage
		result.Usage = &u
	}
	if replacement.IsError {
		*isError = true
		result.IsError = true
	}
	if replacement.Terminate {
		result.Terminate = true
	}
}

func imagesFromAny(raw any) []ai.Image {
	switch im := raw.(type) {
	case []ai.Image:
		return im
	case []any:
		out := make([]ai.Image, 0, len(im))
		for _, item := range im {
			switch m := item.(type) {
			case ai.Image:
				out = append(out, m)
			case map[string]any:
				mediaType, _ := m["mediaType"].(string)
				if mediaType == "" {
					mediaType, _ = m["mimeType"].(string)
				}
				if mediaType == "" {
					mediaType, _ = m["mime_type"].(string)
				}
				data, _ := m["data"].(string)
				if data == "" {
					data, _ = m["base64"].(string)
				}
				out = append(out, ai.Image{MediaType: mediaType, Base64: data})
			}
		}
		return out
	}
	return nil
}

func isFuncValue(v any) bool {
	if v == nil {
		return false
	}
	return reflect.ValueOf(v).Kind() == reflect.Func
}

func emitToolExecutionStart(ctx context.Context, a *Agent, call ai.Call) error {
	parsed, _ := decodeArguments(call.Function.Arguments)
	return a.emit(ctx, AgentEvent{
		Type: EventToolExecutionStart, ToolCallID: call.ID, ToolCallId: call.ID,
		ToolName: call.Function.Name, ToolCall: call, Args: parsed, Arguments: call.Function.Arguments,
	})
}

func emitToolExecutionEnd(ctx context.Context, a *Agent, fin finalizedToolCall) error {
	return a.emit(ctx, AgentEvent{
		Type: EventToolExecutionEnd, ToolCallID: fin.call.ID, ToolCallId: fin.call.ID,
		ToolName: fin.call.Function.Name, ToolCall: fin.call, Result: fin.result,
		IsError: fin.isError, DurationMS: fin.durationMS, Duration: time.Duration(fin.durationMS) * time.Millisecond,
	})
}

func emitToolResultMessages(ctx context.Context, a *Agent, fin finalizedToolCall) (AgentMessage, error) {
	msg := AgentMessage{
		Role: "toolResult", CallID: fin.call.ID, ToolName: fin.call.Function.Name,
		Content: fin.result.Text, Images: append([]ai.Image(nil), fin.result.Images...),
		IsError: fin.isError, Timestamp: time.Now().UnixMilli(), Details: fin.result.Details,
	}
	if fin.result.Usage != nil {
		u := *fin.result.Usage
		msg.Usage = &u
	}
	if fin.executed {
		d := fin.durationMS
		msg.DurationMS = &d
	}
	if err := a.emit(ctx, AgentEvent{Type: EventMessageStart, Message: msg}); err != nil {
		return AgentMessage{}, err
	}
	if err := a.emit(ctx, AgentEvent{Type: EventMessageEnd, Message: msg}); err != nil {
		return AgentMessage{}, err
	}
	return msg, nil
}

func shouldTerminateBatch(finalized []finalizedToolCall) bool {
	if len(finalized) == 0 {
		return false
	}
	for _, fin := range finalized {
		if !fin.result.Terminate {
			return false
		}
	}
	return true
}

func (a *Agent) executeToolCalls(ctx context.Context, currentContext AgentContext, assistant AgentMessage, settings runSettings) (executedToolBatch, error) {
	if assistant.StopReason == "length" {
		return a.failTruncatedToolCalls(ctx, assistant.Calls)
	}
	sequential := settings.toolExecution == ToolExecutionSequential
	if !sequential {
		for _, call := range assistant.Calls {
			if t, ok := findToolByName(currentContext.Tools, call.Function.Name); ok && t.ExecutionMode == ToolExecutionSequential {
				sequential = true
				break
			}
		}
	}
	if sequential {
		return a.executeToolCallsSequential(ctx, currentContext, assistant, settings)
	}
	return a.executeToolCallsParallel(ctx, currentContext, assistant, settings)
}

func (a *Agent) failTruncatedToolCalls(ctx context.Context, calls []ai.Call) (executedToolBatch, error) {
	out := executedToolBatch{terminate: false}
	for _, call := range calls {
		if err := emitToolExecutionStart(ctx, a, call); err != nil {
			return executedToolBatch{}, err
		}
		text := "Tool call \"" + call.Function.Name + "\" was not executed: the response hit the output token limit, so its arguments may be truncated. Re-issue the tool call with complete arguments."
		fin := finalizedToolCall{call: call, result: errorToolResult(text), isError: true}
		if err := emitToolExecutionEnd(ctx, a, fin); err != nil {
			return executedToolBatch{}, err
		}
		msg, err := emitToolResultMessages(ctx, a, fin)
		if err != nil {
			return executedToolBatch{}, err
		}
		out.messages = append(out.messages, msg)
	}
	return out, nil
}

func (a *Agent) executeToolCallsSequential(ctx context.Context, currentContext AgentContext, assistant AgentMessage, settings runSettings) (executedToolBatch, error) {
	var finalized []finalizedToolCall
	var messages []AgentMessage
	for _, call := range assistant.Calls {
		if err := emitToolExecutionStart(ctx, a, call); err != nil {
			return executedToolBatch{}, err
		}
		prep, err := a.prepareToolCallRun(ctx, currentContext, assistant, call, settings)
		if err != nil {
			return executedToolBatch{}, err
		}
		var fin finalizedToolCall
		if prep.immediate {
			fin = finalizedToolCall{call: prep.call, result: prep.result, isError: prep.isError}
		} else {
			fin, err = a.executePreparedToolCall(ctx, currentContext, assistant, prep, settings, nil)
			if err != nil {
				return executedToolBatch{}, err
			}
		}
		if err := emitToolExecutionEnd(ctx, a, fin); err != nil {
			return executedToolBatch{}, err
		}
		msg, err := emitToolResultMessages(ctx, a, fin)
		if err != nil {
			return executedToolBatch{}, err
		}
		finalized = append(finalized, fin)
		messages = append(messages, msg)
	}
	return executedToolBatch{messages: messages, terminate: shouldTerminateBatch(finalized)}, nil
}

func (a *Agent) executeToolCallsParallel(ctx context.Context, currentContext AgentContext, assistant AgentMessage, settings runSettings) (executedToolBatch, error) {
	calls := assistant.Calls
	prepared := make([]preparedToolCall, len(calls))
	runFlags := make([]bool, len(calls))
	finalized := make([]finalizedToolCall, len(calls))
	for i, call := range calls {
		if err := emitToolExecutionStart(ctx, a, call); err != nil {
			return executedToolBatch{}, err
		}
		prep, err := a.prepareToolCallRun(ctx, currentContext, assistant, call, settings)
		if err != nil {
			return executedToolBatch{}, err
		}
		prepared[i] = prep
		if prep.immediate {
			finalized[i] = finalizedToolCall{call: prep.call, result: prep.result, isError: prep.isError}
			if err := emitToolExecutionEnd(ctx, a, finalized[i]); err != nil {
				return executedToolBatch{}, err
			}
		} else {
			runFlags[i] = true
		}
	}
	var wg sync.WaitGroup
	runErrs := make([]error, len(calls))
	endErrs := make([]error, len(calls))
	for i := range calls {
		if !runFlags[i] {
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if ctx.Err() != nil {
				fin := finalizedToolCall{call: prepared[i].call, result: errorToolResult("Operation aborted"), isError: true}
				finalized[i] = fin
				endErrs[i] = emitToolExecutionEnd(ctx, a, fin)
				return
			}
			fin, err := a.executePreparedToolCall(ctx, currentContext, assistant, prepared[i], settings, nil)
			if err != nil {
				runErrs[i] = err
				return
			}
			finalized[i] = fin
			endErrs[i] = emitToolExecutionEnd(ctx, a, fin)
		}(i)
	}
	wg.Wait()
	for i := range calls {
		if runErrs[i] != nil {
			return executedToolBatch{}, runErrs[i]
		}
		if endErrs[i] != nil {
			return executedToolBatch{}, endErrs[i]
		}
	}
	messages := make([]AgentMessage, 0, len(finalized))
	for _, fin := range finalized {
		msg, err := emitToolResultMessages(ctx, a, fin)
		if err != nil {
			return executedToolBatch{}, err
		}
		messages = append(messages, msg)
	}
	return executedToolBatch{messages: messages, terminate: shouldTerminateBatch(finalized)}, nil
}

type RunToolCallOptions struct {
	Tools            []Tool
	AssistantMessage AgentMessage
	Context          AgentContext
	BeforeToolCall   any
	AfterToolCall    any
	MissingToolError any
	OnUpdate         any
}

// RunToolCall runs one call through preparation, hooks, and execution without emitting events.
func (a *Agent) RunToolCall(ctx context.Context, call ai.Call, options ...RunToolCallOptions) AgentToolCallOutcome {
	a.mu.Lock()
	currentContext := AgentContext{Messages: cloneMessages(a.state.Messages), Tools: append([]Tool(nil), a.state.Tools...)}
	settings := a.snapshotSettingsLocked()
	a.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	assistant := AgentMessage{Role: "assistant", Timestamp: time.Now().UnixMilli()}
	var opt RunToolCallOptions
	if len(options) > 0 {
		opt = options[0]
	}
	if opt.Tools != nil {
		currentContext.Tools = opt.Tools
	}
	if opt.Context.Messages != nil {
		currentContext.Messages = cloneMessages(opt.Context.Messages)
	}
	if opt.Context.Tools != nil {
		currentContext.Tools = append([]Tool(nil), opt.Context.Tools...)
	}
	if opt.AssistantMessage.Role != "" {
		assistant = opt.AssistantMessage
	}
	if opt.BeforeToolCall != nil {
		settings.beforeToolCall = opt.BeforeToolCall
	}
	if opt.AfterToolCall != nil {
		settings.afterToolCall = opt.AfterToolCall
	}
	if opt.MissingToolError != nil {
		settings.missingToolError = opt.MissingToolError
	}
	prep, err := a.prepareToolCallRun(ctx, currentContext, assistant, call, settings)
	if err != nil {
		res := errorToolResult(err.Error())
		return AgentToolCallOutcome{ToolCall: call, Result: res, IsError: true}
	}
	if prep.immediate {
		return AgentToolCallOutcome{ToolCall: call, Result: prep.result, IsError: prep.isError}
	}
	emitFn := func(ev AgentEvent) error {
		if opt.OnUpdate != nil && ev.Type == EventToolExecutionUpdate {
			_, err := invokeHook(opt.OnUpdate, ev.PartialResult, ctx)
			return err
		}
		return nil
	}
	fin, err := a.executePreparedToolCall(ctx, currentContext, assistant, prep, settings, emitFn)
	if err != nil || errors.Is(err, context.Canceled) {
		res := errorToolResult("Operation aborted")
		return AgentToolCallOutcome{ToolCall: call, Result: res, IsError: true}
	}
	return AgentToolCallOutcome{ToolCall: fin.call, Result: fin.result, IsError: fin.isError, DurationMS: fin.durationMS}
}
