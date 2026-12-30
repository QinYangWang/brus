package agent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type activeRun struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

type runSettings struct {
	model            ai.Model
	thinkingLevel    ai.ThinkingLevel
	systemPrompt     string
	streamFn         ai.StreamFunc
	root             string
	maxOutputTokens  int
	maxTurns         int
	sessionID        string
	convertToLLM     func([]AgentMessage) []ai.ChatMessage
	transformContext func(context.Context, []AgentMessage) ([]AgentMessage, error)
	beforeToolCall   func(context.Context, BeforeToolCallContext) (BeforeToolCallResult, error)
	afterToolCall    func(context.Context, AfterToolCallContext) (AfterToolCallResult, error)
	prepareRequest   func(context.Context, PrepareRequestContext) (AgentLoopTurnUpdate, error)
	prepareNextTurn  func(context.Context, AgentTurnContext) (AgentLoopTurnUpdate, error)
	toolExecution    ToolExecutionMode
	approve          func(ai.ToolCall) bool
	getAPIKey        func(context.Context, string) (string, error)
	maxRetryDelay    time.Duration
	streamOptions    ai.StreamOptions
}

type Agent struct {
	mu             sync.Mutex
	emitMu         sync.Mutex
	opts           AgentOptions
	state          AgentState
	steering       messageQueue
	followUp       messageQueue
	listeners      []listenerEntry
	nextListenerID uint64
	active         *activeRun
}

type listenerEntry struct {
	id uint64
	fn func(AgentEvent)
}

func NewAgent(opts AgentOptions) *Agent {
	if opts.MaxTurns <= 0 {
		opts.MaxTurns = DefaultMaxTurns
	}
	if opts.ToolExecution != ToolExecutionSequential {
		opts.ToolExecution = ToolExecutionParallel
	}
	if opts.ThinkingLevel == "" {
		opts.ThinkingLevel = ai.ThinkingOff
	}
	if opts.StreamFn == nil {
		opts.StreamFn = func(ctx context.Context, model ai.Model, tc ai.TranscriptContext, streamOpts ai.StreamOptions) *ai.AssistantEventStream {
			streamOpts.Context = ctx
			return ai.Stream(model, tc, streamOpts)
		}
	}
	messages := cloneAgentMessages(opts.Messages)
	systemPrompt := opts.SystemPrompt
	if systemPrompt == "" {
		systemPrompt = ai.GetCurrentSystemPrompt(DefaultConvertToLLM(messages))
	}
	a := &Agent{
		opts:     opts,
		steering: messageQueue{mode: normalizeQueueMode(opts.SteeringMode)},
		followUp: messageQueue{mode: normalizeQueueMode(opts.FollowUpMode)},
		state: AgentState{
			SystemPrompt:     systemPrompt,
			Model:            opts.Model,
			ThinkingLevel:    opts.ThinkingLevel,
			Tools:            append([]Tool(nil), opts.Tools...),
			Messages:         messages,
			PendingToolCalls: map[string]bool{},
		},
	}
	return a
}

func (a *Agent) State() AgentState {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.state
	s.Tools = append([]Tool(nil), a.state.Tools...)
	s.Messages = cloneAgentMessages(a.state.Messages)
	s.StreamingMessage = cloneAgentMessage(a.state.StreamingMessage)
	s.PendingToolCalls = make(map[string]bool, len(a.state.PendingToolCalls))
	for id := range a.state.PendingToolCalls {
		s.PendingToolCalls[id] = true
	}
	return s
}

func (a *Agent) Messages() []AgentMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneAgentMessages(a.state.Messages)
}

func (a *Agent) AIMessages() []ai.ChatMessage { return DefaultConvertToLLM(a.Messages()) }

func (a *Agent) IsStreaming() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state.IsStreaming
}

func (a *Agent) Tools() []Tool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Tool(nil), a.state.Tools...)
}

func (a *Agent) SetTools(tools []Tool) {
	a.mu.Lock()
	a.state.Tools = append([]Tool(nil), tools...)
	a.mu.Unlock()
}

func (a *Agent) SetMessages(msgs []AgentMessage) {
	a.mu.Lock()
	a.state.Messages = cloneAgentMessages(msgs)
	a.mu.Unlock()
}

func (a *Agent) SetModel(model ai.Model) {
	a.mu.Lock()
	a.state.Model = model
	a.mu.Unlock()
}

func (a *Agent) Model() ai.Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state.Model
}

func (a *Agent) SetThinkingLevel(level ai.ThinkingLevel) {
	a.mu.Lock()
	a.state.ThinkingLevel = level
	a.mu.Unlock()
}

func (a *Agent) SetSystemPrompt(prompt string) error {
	a.mu.Lock()
	a.state.SystemPrompt = prompt
	a.mu.Unlock()
	return nil
}

func (a *Agent) SetSteeringMode(mode QueueMode) {
	a.mu.Lock()
	a.steering.mode = normalizeQueueMode(mode)
	a.mu.Unlock()
}

func (a *Agent) SteeringMode() QueueMode {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.steering.mode
}

func (a *Agent) SetFollowUpMode(mode QueueMode) {
	a.mu.Lock()
	a.followUp.mode = normalizeQueueMode(mode)
	a.mu.Unlock()
}

func (a *Agent) FollowUpMode() QueueMode {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.followUp.mode
}

func (a *Agent) Steer(msg AgentMessage) error {
	if msg == nil {
		return fmt.Errorf("steering message is nil")
	}
	a.mu.Lock()
	a.steering.push(msg)
	a.mu.Unlock()
	return nil
}

func (a *Agent) FollowUp(msg AgentMessage) error {
	if msg == nil {
		return fmt.Errorf("follow-up message is nil")
	}
	a.mu.Lock()
	a.followUp.push(msg)
	a.mu.Unlock()
	return nil
}

func (a *Agent) ClearSteeringQueue() {
	a.mu.Lock()
	a.steering.clear()
	a.mu.Unlock()
}

func (a *Agent) ClearFollowUpQueue() {
	a.mu.Lock()
	a.followUp.clear()
	a.mu.Unlock()
}

func (a *Agent) ClearAllQueues() {
	a.mu.Lock()
	a.steering.clear()
	a.followUp.clear()
	a.mu.Unlock()
}

func (a *Agent) HasQueuedMessages() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.steering.items) > 0 || len(a.followUp.items) > 0
}

func (a *Agent) PeekQueuedMessages() []AgentMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.steering.items) > 0 {
		return a.steering.peek()
	}
	return a.followUp.peek()
}

func (a *Agent) drainSteering() []AgentMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.steering.drain()
}

func (a *Agent) hasSteeringMessages() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.steering.items) > 0
}

func (a *Agent) drainFollowUp() []AgentMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.followUp.drain()
}

func (a *Agent) Subscribe(listener func(AgentEvent)) func() {
	if listener == nil {
		return func() {}
	}
	a.mu.Lock()
	a.nextListenerID++
	id := a.nextListenerID
	a.listeners = append(a.listeners, listenerEntry{id: id, fn: listener})
	a.mu.Unlock()
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		for i, entry := range a.listeners {
			if entry.id == id {
				a.listeners = append(a.listeners[:i], a.listeners[i+1:]...)
				return
			}
		}
	}
}

func (a *Agent) Signal() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return nil
	}
	return a.active.ctx
}

func (a *Agent) Abort() {
	a.mu.Lock()
	if a.active != nil {
		a.active.cancel()
	}
	a.mu.Unlock()
}

func (a *Agent) Wait(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	run := a.active
	a.mu.Unlock()
	if run == nil {
		return nil
	}
	select {
	case <-run.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *Agent) Prompt(ctx context.Context, input string, images ...ai.ImageContent) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	if a.active != nil {
		a.mu.Unlock()
		return ErrAgentBusy
	}
	run := a.beginRunLocked(ctx)
	a.mu.Unlock()
	a.executeRun(run, []AgentMessage{ai.NewUserMessage(input, images...)}, false, false)
	return nil
}

func (a *Agent) Continue(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	if a.active != nil {
		a.mu.Unlock()
		return ErrAgentBusy
	}
	var last AgentMessage
	for i := len(a.state.Messages) - 1; i >= 0; i-- {
		if a.state.Messages[i] != nil && a.state.Messages[i].GetRole() != "system" {
			last = a.state.Messages[i]
			break
		}
	}
	if last == nil {
		a.mu.Unlock()
		return ErrNoMessages
	}
	if last.GetRole() == "assistant" {
		pending := a.steering.drain()
		if len(pending) == 0 {
			pending = a.followUp.drain()
		}
		if len(pending) == 0 {
			a.mu.Unlock()
			return ErrContinueAssistant
		}
		run := a.beginRunLocked(ctx)
		a.mu.Unlock()
		a.executeRun(run, pending, false, true)
		return nil
	}
	run := a.beginRunLocked(ctx)
	a.mu.Unlock()
	a.executeRun(run, nil, true, false)
	return nil
}

func (a *Agent) beginRunLocked(parent context.Context) *activeRun {
	ctx, cancel := context.WithCancel(parent)
	run := &activeRun{ctx: ctx, cancel: cancel, done: make(chan struct{})}
	a.active = run
	a.state.IsStreaming = true
	a.state.StreamingMessage = nil
	a.state.PendingToolCalls = map[string]bool{}
	a.state.ErrorMessage = ""
	return run
}

func (a *Agent) snapshotSettingsLocked() runSettings {
	return runSettings{
		model:            a.state.Model,
		thinkingLevel:    a.state.ThinkingLevel,
		systemPrompt:     a.state.SystemPrompt,
		streamFn:         a.opts.StreamFn,
		root:             a.opts.Root,
		maxOutputTokens:  a.opts.MaxOutputTokens,
		maxTurns:         a.opts.MaxTurns,
		sessionID:        a.opts.SessionID,
		convertToLLM:     a.opts.ConvertToLLM,
		transformContext: a.opts.TransformContext,
		beforeToolCall:   a.opts.BeforeToolCall,
		afterToolCall:    a.opts.AfterToolCall,
		prepareRequest:   a.opts.PrepareRequest,
		prepareNextTurn:  a.opts.PrepareNextTurn,
		toolExecution:    a.opts.ToolExecution,
		approve:          a.opts.Approve,
		getAPIKey:        a.opts.GetAPIKey,
		maxRetryDelay:    a.opts.MaxRetryDelay,
		streamOptions:    a.opts.StreamOptions,
	}
}

func (a *Agent) executeRun(run *activeRun, initial []AgentMessage, continuation, skipInitialSteering bool) {
	defer func() {
		if r := recover(); r != nil {
			if err, ok := r.(error); ok {
				a.handleRunFailure(run.ctx, err)
			} else {
				a.handleRunFailure(run.ctx, fmt.Errorf("%v", r))
			}
		}
		a.mu.Lock()
		if a.active == run {
			a.state.IsStreaming = false
			a.state.StreamingMessage = nil
			a.state.PendingToolCalls = map[string]bool{}
			a.active = nil
		}
		close(run.done)
		a.mu.Unlock()
		run.cancel()
	}()
	a.mu.Lock()
	settings := a.snapshotSettingsLocked()
	a.mu.Unlock()
	if err := a.runLoop(run.ctx, settings, initial, continuation, skipInitialSteering); err != nil {
		a.handleRunFailure(run.ctx, err)
	}
}

func (a *Agent) handleRunFailure(ctx context.Context, cause error) {
	if cause == nil {
		cause = context.Canceled
	}
	stop := ai.StopError
	if ctx.Err() != nil || errors.Is(cause, context.Canceled) {
		stop = ai.StopAborted
	}
	a.mu.Lock()
	model := a.state.Model
	a.mu.Unlock()
	msg := ai.AssistantMessage{
		Role: "assistant", Content: []ai.ContentBlock{}, API: model.API, Provider: model.Provider,
		Model: model.ID, StopReason: stop, ErrorMessage: cause.Error(), Timestamp: time.Now().UnixMilli(),
	}
	a.emit(AgentEvent{Type: EventMessageStart, Message: msg})
	a.emit(AgentEvent{Type: EventMessageEnd, Message: msg})
	a.emit(AgentEvent{Type: EventTurnEnd, Message: msg, ToolResults: []AgentMessage{}})
	a.emit(AgentEvent{Type: EventAgentEnd, Messages: []AgentMessage{msg}})
}

func (a *Agent) emit(ev AgentEvent) {
	a.emitMu.Lock()
	defer a.emitMu.Unlock()
	a.mu.Lock()
	switch ev.Type {
	case EventMessageStart, EventMessageUpdate:
		a.state.StreamingMessage = cloneAgentMessage(ev.Message)
	case EventMessageEnd:
		a.state.StreamingMessage = nil
		if ev.Message != nil {
			a.state.Messages = append(a.state.Messages, cloneAgentMessage(ev.Message))
		}
	case EventToolExecutionStart:
		if a.state.PendingToolCalls == nil {
			a.state.PendingToolCalls = map[string]bool{}
		}
		a.state.PendingToolCalls[ev.ToolCallID] = true
	case EventToolExecutionEnd:
		delete(a.state.PendingToolCalls, ev.ToolCallID)
	case EventTurnEnd:
		if am, ok := ai.AsAssistant(ev.Message); ok && am != nil && am.ErrorMessage != "" {
			a.state.ErrorMessage = am.ErrorMessage
		}
	case EventAgentEnd:
		a.state.StreamingMessage = nil
	}
	listeners := append([]listenerEntry(nil), a.listeners...)
	a.mu.Unlock()
	for _, entry := range listeners {
		func() {
			defer func() { _ = recover() }()
			entry.fn(ev)
		}()
	}
}

func (a *Agent) replaceContextMessages(messages []AgentMessage) {
	cloned := cloneAgentMessages(messages)
	a.mu.Lock()
	a.state.Messages = cloned
	a.mu.Unlock()
}
