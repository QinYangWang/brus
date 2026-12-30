package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type activeRun struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

type listenerEntry struct {
	id uint64
	fn any
}

type runSettings struct {
	engine                     Engine
	model                      string
	modelSpec                  ai.Model
	thinkingLevel              string
	streamFn                   any
	provider                   ai.Provider
	getApiKey                  any
	maxRetryDelay              time.Duration
	sessionID                  string
	thinkingBudgets            ai.ThinkingBudgets
	transport                  string
	onPayload                  any
	onResponse                 any
	onProviderStreamEvent      any
	convertToLLM               any
	transformContext           any
	beforeToolCall             any
	afterToolCall              any
	missingToolError           any
	finishTurn                 any
	prepareRequest             any
	prepareNextTurn            any
	prepareNextTurnWithContext any
	toolExecution              ToolExecutionMode
	root                       string
	maxOutputTokens            int
	maxTurns                   int
	approve                    func(ai.Call) bool
}

type Agent struct {
	mu             sync.Mutex
	emitMu         sync.Mutex
	engine         Engine
	provider       ai.Provider
	state          AgentState
	steering       messageQueue
	followUp       messageQueue
	listeners      []listenerEntry
	nextListenerID uint64
	active         *activeRun
	initErr        error

	ConvertToLLM               any
	TransformContext           any
	BeforeToolCall             any
	AfterToolCall              any
	MissingToolError           any
	FinishTurn                 any
	PrepareRequest             any
	PrepareNextTurn            any
	PrepareNextTurnWithContext any
	ToolExecution              ToolExecutionMode
	MaxOutputTokens            int
	MaxTurns                   int
	Root                       string
	Workspace                  string
	Approve                    func(ai.Call) bool
	StreamFn                   any
	StreamFunction             any
	GetApiKey                  any
	MaxRetryDelay              time.Duration
	MaxRetryDelayMs            int
	SessionID                  string
	ThinkingBudgets            ai.ThinkingBudgets
	Transport                  string
	OnPayload                  any
	OnResponse                 any
	OnProviderStreamEvent      any
}

func NewAgent(args ...any) *Agent {
	opts := AgentOptions{
		SteeringMode:  QueueOneAtATime,
		FollowUpMode:  QueueOneAtATime,
		ToolExecution: ToolExecutionParallel,
	}
	for _, arg := range args {
		switch v := arg.(type) {
		case AgentOption:
			v(&opts)
		case func(*AgentOptions):
			v(&opts)
		case Engine:
			opts.Engine = v
		case *Engine:
			opts.Engine = v
		case AgentOptions:
			mergeOptions(&opts, v)
		case *AgentOptions:
			if v != nil {
				mergeOptions(&opts, *v)
			}
		case nil:
		default:
			if opts.InitialState == nil {
				opts.InitialState = v
			}
		}
	}
	return newAgentFromOptions(opts)
}

func New(args ...any) *Agent { return NewAgent(args...) }

func mergeOptions(dst *AgentOptions, src AgentOptions) {
	dv := reflect.ValueOf(dst).Elem()
	sv := reflect.ValueOf(src)
	for i := 0; i < dv.NumField(); i++ {
		field := sv.Field(i)
		if !field.IsZero() {
			dv.Field(i).Set(field)
		}
	}
}

func newAgentFromOptions(opts AgentOptions) *Agent {
	var eng Engine
	switch e := opts.Engine.(type) {
	case Engine:
		eng = e
	case *Engine:
		if e != nil {
			eng = *e
		}
	}
	if opts.Providers != nil {
		eng.Providers = opts.Providers
	}
	if eng.Providers == nil {
		eng.Providers = map[string]ai.Provider{}
	}

	initState := AgentInitialState{}
	switch s := opts.InitialState.(type) {
	case AgentInitialState:
		initState = s
	case *AgentInitialState:
		if s != nil {
			initState = *s
		}
	case AgentState:
		initState = AgentInitialState{SystemPrompt: s.SystemPrompt, Model: s.Model, ModelSpec: s.ModelSpec, ThinkingLevel: s.ThinkingLevel, Tools: s.Tools, Messages: s.Messages}
	}
	sysPrompt := initState.SystemPrompt
	if opts.SystemPrompt != "" {
		sysPrompt = opts.SystemPrompt
	}
	var modelSpec ai.Model
	applyModelValue := func(v any) {
		switch mv := v.(type) {
		case string:
			if mv != "" {
				modelSpec.ID = mv
			}
		case ai.Model:
			if mv.ID != "" || mv.Name != "" {
				modelSpec = mv
			}
		case *ai.Model:
			if mv != nil {
				modelSpec = *mv
			}
		}
	}
	if initState.ModelSpec.ID != "" {
		modelSpec = initState.ModelSpec
	}
	applyModelValue(initState.Model)
	if opts.ModelSpec.ID != "" {
		modelSpec = opts.ModelSpec
	}
	applyModelValue(opts.Model)
	thinking := initState.ThinkingLevel
	if opts.ThinkingLevel != "" {
		thinking = opts.ThinkingLevel
	}
	if thinking == "" {
		thinking = "off"
	}
	toolsInput := initState.Tools
	if toolsInput == nil {
		toolsInput = opts.Tools
	}
	var tools []Tool
	var initErr error
	if toolsInput != nil {
		tools, initErr = normalizeTools(toolsInput)
	} else {
		tools = toolsFromMap(eng.Tools)
	}
	messagesInput := initState.Messages
	if messagesInput == nil {
		messagesInput = opts.Messages
	}
	messages, msgErr := normalizeAgentMessages(messagesInput)
	if msgErr != nil && initErr == nil {
		initErr = msgErr
	}
	messages = append([]AgentMessage(nil), messages...)
	if (len(messages) == 0 || messages[0].Role != "system") && (sysPrompt != "" || len(tools) > 0) {
		initialSystem := AgentMessage{Role: "system", Content: sysPrompt, ToolsAdded: toolDeclarations(tools), Timestamp: 0}
		messages = append([]AgentMessage{initialSystem}, messages...)
	}
	if modelSpec.ID == "" && len(eng.Providers) == 1 {
		for name := range eng.Providers {
			modelSpec.ID = name
		}
	}
	provider := opts.Provider
	streamFn := opts.StreamFn
	if streamFn == nil {
		streamFn = opts.StreamFunction
	}
	root := opts.Root
	if root == "" {
		root = opts.Workspace
	}
	if root == "" {
		root = opts.Cwd
	}
	toolMode := opts.ToolExecution
	if opts.ToolExecutionMode != "" {
		toolMode = opts.ToolExecutionMode
	}
	if toolMode == "" {
		toolMode = ToolExecutionParallel
	}
	a := &Agent{
		engine:                     eng,
		steering:                   messageQueue{mode: normalizeQueueMode(opts.SteeringMode)},
		followUp:                   messageQueue{mode: normalizeQueueMode(opts.FollowUpMode)},
		initErr:                    initErr,
		ConvertToLLM:               opts.ConvertToLLM,
		TransformContext:           opts.TransformContext,
		BeforeToolCall:             opts.BeforeToolCall,
		AfterToolCall:              opts.AfterToolCall,
		MissingToolError:           opts.MissingToolError,
		FinishTurn:                 opts.FinishTurn,
		PrepareRequest:             opts.PrepareRequest,
		PrepareNextTurn:            opts.PrepareNextTurn,
		PrepareNextTurnWithContext: opts.PrepareNextTurnWithContext,
		ToolExecution:              toolMode,
		MaxOutputTokens:            opts.MaxOutputTokens,
		MaxTurns:                   opts.MaxTurns,
		Root:                       root,
		Workspace:                  opts.Workspace,
		Approve:                    opts.Approve,
		provider:                   provider,
		StreamFn:                   streamFn,
		GetApiKey:                  opts.GetApiKey,
		MaxRetryDelay:              opts.MaxRetryDelay,
		MaxRetryDelayMs:            opts.MaxRetryDelayMs,
		SessionID:                  opts.SessionID,
		ThinkingBudgets:            opts.ThinkingBudgets,
		Transport:                  opts.Transport,
		OnPayload:                  opts.OnPayload,
		OnResponse:                 opts.OnResponse,
		OnProviderStreamEvent:      opts.OnProviderStreamEvent,
	}
	a.state = AgentState{
		Model: modelSpec.ID, ModelSpec: modelSpec, ThinkingLevel: thinking, Tools: append([]Tool(nil), tools...),
		Messages: messages, PendingToolCalls: map[string]bool{},
	}
	return a
}

func normalizeTools(input any) ([]Tool, error) {
	switch v := input.(type) {
	case []Tool:
		return append([]Tool(nil), v...), nil
	case map[string]Tool:
		return toolsFromMap(v), nil
	case []*Tool:
		out := make([]Tool, 0, len(v))
		for _, t := range v {
			if t != nil {
				out = append(out, *t)
			}
		}
		return out, nil
	case nil:
		return nil, nil
	}
	return nil, fmt.Errorf("unsupported tools value %T", input)
}

func toolsFromMap(m map[string]Tool) []Tool {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Tool, 0, len(keys))
	for _, k := range keys {
		t := m[k]
		if t.Schema.Name == "" {
			t.Schema.Name = k
		}
		out = append(out, t)
	}
	return out
}

func toolMap(tools []Tool) map[string]Tool {
	m := make(map[string]Tool, len(tools))
	for _, t := range tools {
		name := t.Schema.Name
		if name == "" {
			name = t.Label
		}
		if name != "" {
			m[name] = t
		}
	}
	return m
}

func toolDeclarations(tools []Tool) []ai.Tool {
	out := make([]ai.Tool, 0, len(tools))
	for _, t := range tools {
		s := t.Schema
		if s.Name == "" {
			s.Name = t.Label
		}
		out = append(out, ai.Tool{Type: "function", Function: s})
	}
	return out
}

func cloneMessage(m AgentMessage) AgentMessage {
	m.Images = append([]ai.Image(nil), m.Images...)
	m.Calls = append([]ai.Call(nil), m.Calls...)
	m.Blocks = append([]ai.ContentBlock(nil), m.Blocks...)
	m.ToolsAdded = append([]ai.Tool(nil), m.ToolsAdded...)
	m.ToolsRemoved = append([]string(nil), m.ToolsRemoved...)
	if m.Usage != nil {
		u := *m.Usage
		m.Usage = &u
	}
	if m.DurationMS != nil {
		d := *m.DurationMS
		m.DurationMS = &d
	}
	if m.Sections != nil {
		s := make(map[string]string, len(m.Sections))
		for k, v := range m.Sections {
			s[k] = v
		}
		m.Sections = s
	}
	return m
}

func cloneMessages(in []AgentMessage) []AgentMessage {
	if len(in) == 0 {
		return nil
	}
	out := make([]AgentMessage, len(in))
	for i, m := range in {
		out[i] = cloneMessage(m)
	}
	return out
}

func (a *Agent) State() AgentState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stateSnapshotLocked()
}

func (a *Agent) GetState() AgentState { return a.State() }

func (a *Agent) stateSnapshotLocked() AgentState {
	s := a.state
	s.SystemPrompt = currentSystemPrompt(a.state.Messages)
	s.Tools = append([]Tool(nil), s.Tools...)
	s.Messages = cloneMessages(s.Messages)
	s.PendingToolCalls = make(map[string]bool, len(a.state.PendingToolCalls))
	for id := range a.state.PendingToolCalls {
		s.PendingToolCalls[id] = true
	}
	if a.state.StreamingMessage != nil {
		m := cloneMessage(*a.state.StreamingMessage)
		s.StreamingMessage = &m
	}
	return s
}

func (a *Agent) Messages() []AgentMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneMessages(a.state.Messages)
}

func (a *Agent) AIMessages() []ai.Message { return DefaultConvertToLLM(a.Messages()) }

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

func (a *Agent) SetTools(input any) error {
	tools, err := normalizeTools(input)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.state.Tools = append([]Tool(nil), tools...)
	a.mu.Unlock()
	return nil
}

func (a *Agent) SetMessages(input any) error {
	messages, err := normalizeAgentMessages(input)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.state.Messages = cloneMessages(messages)
	a.mu.Unlock()
	return nil
}

func (a *Agent) SetModel(model any) {
	a.mu.Lock()
	switch mv := model.(type) {
	case string:
		a.state.Model = mv
		a.state.ModelSpec.ID = mv
	case ai.Model:
		a.state.Model = mv.ID
		a.state.ModelSpec = mv
	case *ai.Model:
		if mv != nil {
			a.state.Model = mv.ID
			a.state.ModelSpec = *mv
		}
	}
	a.mu.Unlock()
}

func (a *Agent) GetModel() ai.Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state.ModelSpec
}

func (a *Agent) SetThinkingLevel(level string) {
	if level == "" {
		level = "off"
	}
	a.mu.Lock()
	a.state.ThinkingLevel = level
	a.mu.Unlock()
}

func (a *Agent) SetSystemPrompt(prompt string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.state.Messages {
		if a.state.Messages[i].Role == "system" {
			m := a.state.Messages[i]
			m.Content = prompt
			a.state.Messages[i] = m
			return nil
		}
	}
	if prompt != "" {
		m := AgentMessage{Role: "system", Content: prompt}
		a.state.Messages = append([]AgentMessage{m}, a.state.Messages...)
	}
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

func (a *Agent) Steer(input any) error {
	messages, err := normalizeAgentMessages(input)
	if err != nil {
		return err
	}
	a.mu.Lock()
	for _, m := range messages {
		a.steering.push(m)
	}
	a.mu.Unlock()
	return nil
}

func (a *Agent) FollowUp(input any) error {
	messages, err := normalizeAgentMessages(input)
	if err != nil {
		return err
	}
	a.mu.Lock()
	for _, m := range messages {
		a.followUp.push(m)
	}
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
		return cloneMessages(a.steering.peek())
	}
	return cloneMessages(a.followUp.peek())
}

func (a *Agent) drainSteering() []AgentMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneMessages(a.steering.drain())
}

func (a *Agent) drainFollowUp() []AgentMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneMessages(a.followUp.drain())
}

func (a *Agent) Subscribe(listener any) func() {
	a.mu.Lock()
	a.nextListenerID++
	id := a.nextListenerID
	a.listeners = append(a.listeners, listenerEntry{id: id, fn: listener})
	a.mu.Unlock()
	return func() {
		a.mu.Lock()
		for i, entry := range a.listeners {
			if entry.id == id {
				a.listeners = append(a.listeners[:i], a.listeners[i+1:]...)
				break
			}
		}
		a.mu.Unlock()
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

func (a *Agent) Wait(ctxs ...context.Context) error {
	ctx := context.Background()
	if len(ctxs) > 0 && ctxs[0] != nil {
		ctx = ctxs[0]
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

func (a *Agent) WaitForIdle(ctxs ...context.Context) error { return a.Wait(ctxs...) }

func (a *Agent) Reset() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active != nil {
		return ErrAgentBusy
	}
	baseline, ok := replaySystemMessage(a.state.Messages)
	if ok {
		a.state.Messages = []AgentMessage{baseline}
	} else {
		a.state.Messages = nil
	}
	a.state.IsStreaming = false
	a.state.StreamingMessage = nil
	a.state.PendingToolCalls = map[string]bool{}
	a.state.ErrorMessage = ""
	a.steering.clear()
	a.followUp.clear()
	return nil
}

func replaySystemMessage(messages []AgentMessage) (AgentMessage, bool) {
	sys := ai.GetCurrentSystemMessage(systemChatMessages(messages))
	if sys == nil {
		return AgentMessage{}, false
	}
	out, _ := AgentMessageFromChatMessage(sys)
	return out, true
}

func currentSystemPrompt(messages []AgentMessage) string {
	return ai.GetCurrentSystemPrompt(systemChatMessages(messages))
}

func systemChatMessages(messages []AgentMessage) []ai.ChatMessage {
	var out []ai.ChatMessage
	for _, m := range messages {
		if m.Role != "system" {
			continue
		}
		if cm, ok := m.ChatMessage(); ok {
			out = append(out, cm)
		}
	}
	return out
}

func joinNonEmpty(parts []string, sep string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func (a *Agent) beginRunLocked(parent context.Context) *activeRun {
	if parent == nil {
		parent = context.Background()
	}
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
	root := a.Root
	if root == "" {
		root = a.Workspace
	}
	toolMode := a.ToolExecution
	if toolMode == "" {
		toolMode = ToolExecutionParallel
	}
	modelSpec := a.state.ModelSpec
	if modelSpec.ID == "" {
		modelSpec.ID = a.state.Model
	}
	maxRetryDelay := a.MaxRetryDelay
	if maxRetryDelay <= 0 && a.MaxRetryDelayMs > 0 {
		maxRetryDelay = time.Duration(a.MaxRetryDelayMs) * time.Millisecond
	}
	streamFn := a.StreamFn
	if streamFn == nil {
		streamFn = a.StreamFunction
	}
	return runSettings{
		engine: a.engine, model: modelSpec.ID, modelSpec: modelSpec, thinkingLevel: a.state.ThinkingLevel,
		streamFn: streamFn, provider: a.provider, getApiKey: a.GetApiKey, maxRetryDelay: maxRetryDelay,
		sessionID: a.SessionID, thinkingBudgets: a.ThinkingBudgets, transport: a.Transport,
		onPayload: a.OnPayload, onResponse: a.OnResponse, onProviderStreamEvent: a.OnProviderStreamEvent,
		convertToLLM: a.ConvertToLLM, transformContext: a.TransformContext,
		beforeToolCall: a.BeforeToolCall, afterToolCall: a.AfterToolCall,
		missingToolError: a.MissingToolError, finishTurn: a.FinishTurn,
		prepareRequest: a.PrepareRequest, prepareNextTurn: a.PrepareNextTurn,
		prepareNextTurnWithContext: a.PrepareNextTurnWithContext,
		toolExecution:              toolMode, root: root,
		maxOutputTokens: a.MaxOutputTokens, maxTurns: a.MaxTurns, approve: a.Approve,
	}
}

func (a *Agent) executeRun(run *activeRun, initial []AgentMessage, continuation, skipInitialSteering bool) (err error) {
	defer func() {
		if r := recover(); r != nil {
			a.handleRunFailure(run.ctx, fmt.Errorf("agent panic: %v", r))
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
	return nil
}

func (a *Agent) handleRunFailure(ctx context.Context, cause error) {
	if cause == nil {
		cause = errors.New("agent run failed")
	}
	stop := "error"
	if ctx.Err() != nil || errors.Is(cause, context.Canceled) {
		stop = "aborted"
	}
	a.mu.Lock()
	ms := a.state.ModelSpec
	a.mu.Unlock()
	u := ai.Usage{}
	failure := AgentMessage{
		Role: "assistant", StopReason: stop, ErrorMessage: cause.Error(), Timestamp: time.Now().UnixMilli(),
		API: ms.API, Provider: ms.Provider, ModelID: ms.ID, Usage: &u,
	}
	a.emitSafe(ctx, AgentEvent{Type: EventMessageStart, Message: failure})
	a.emitSafe(ctx, AgentEvent{Type: EventMessageEnd, Message: failure})
	a.emitSafe(ctx, AgentEvent{Type: EventTurnEnd, Message: failure, ToolResults: []AgentMessage{}})
	a.emitSafe(ctx, AgentEvent{Type: EventAgentEnd, Messages: []AgentMessage{failure}})
}

func (a *Agent) emitEvent(ctx context.Context, ev AgentEvent, propagate bool) error {
	a.emitMu.Lock()
	defer a.emitMu.Unlock()
	a.mu.Lock()
	switch ev.Type {
	case EventMessageStart, EventMessageUpdate:
		m := cloneMessage(ev.Message)
		a.state.StreamingMessage = &m
	case EventMessageEnd:
		a.state.StreamingMessage = nil
		a.state.Messages = append(a.state.Messages, cloneMessage(ev.Message))
	case EventToolExecutionStart:
		if a.state.PendingToolCalls == nil {
			a.state.PendingToolCalls = map[string]bool{}
		}
		a.state.PendingToolCalls[ev.ToolCallID] = true
	case EventToolExecutionEnd:
		delete(a.state.PendingToolCalls, ev.ToolCallID)
	case EventTurnEnd:
		if ev.Message.Role == "assistant" && ev.Message.ErrorMessage != "" {
			a.state.ErrorMessage = ev.Message.ErrorMessage
		}
	case EventAgentEnd:
		a.state.StreamingMessage = nil
	}
	listeners := append([]listenerEntry(nil), a.listeners...)
	a.mu.Unlock()
	for _, entry := range listeners {
		_, err := invokeHook(entry.fn, ev, ctx)
		if err != nil && propagate {
			return err
		}
	}
	return nil
}

func (a *Agent) emit(ctx context.Context, ev AgentEvent) error {
	return a.emitEvent(ctx, ev, true)
}

func (a *Agent) emitSafe(ctx context.Context, ev AgentEvent) {
	_ = a.emitEvent(ctx, ev, false)
}

func (a *Agent) Prompt(args ...any) error {
	ctx := context.Background()
	var values []any
	for _, arg := range args {
		if c, ok := arg.(context.Context); ok && arg != nil {
			ctx = c
		} else {
			values = append(values, arg)
		}
	}
	if len(values) == 0 {
		return errors.New("prompt input is required")
	}
	messages, err := normalizeAgentMessages(values[0])
	if err != nil {
		return err
	}
	for _, extra := range values[1:] {
		switch imgs := extra.(type) {
		case ai.Image:
			if len(messages) > 0 {
				messages[0].Images = append(messages[0].Images, imgs)
			}
		case []ai.Image:
			if len(messages) > 0 {
				messages[0].Images = append(messages[0].Images, imgs...)
			}
		case ai.ImageContent:
			if len(messages) > 0 {
				messages[0].Images = append(messages[0].Images, ai.Image{MediaType: imgs.MimeType, Base64: imgs.Data})
			}
		case []ai.ImageContent:
			if len(messages) > 0 {
				for _, im := range imgs {
					messages[0].Images = append(messages[0].Images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
				}
			}
		case []ai.ContentBlock:
			if len(messages) > 0 {
				for _, b := range imgs {
					switch im := b.(type) {
					case ai.ImageContent:
						messages[0].Images = append(messages[0].Images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
					case *ai.ImageContent:
						if im != nil {
							messages[0].Images = append(messages[0].Images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
						}
					}
				}
			}
		}
	}

	a.mu.Lock()
	if a.active != nil {
		a.mu.Unlock()
		return fmt.Errorf("%w: use Steer or FollowUp to queue messages, or wait for completion", ErrAgentBusy)
	}
	if a.initErr != nil {
		err := a.initErr
		a.mu.Unlock()
		return err
	}
	pending := declareToolChanges(a.state.Messages, messages, a.state.Tools)
	run := a.beginRunLocked(ctx)
	a.mu.Unlock()
	return a.executeRun(run, pending, false, false)
}

func (a *Agent) Continue(ctxs ...context.Context) error {
	ctx := context.Background()
	if len(ctxs) > 0 && ctxs[0] != nil {
		ctx = ctxs[0]
	}
	a.mu.Lock()
	if a.active != nil {
		a.mu.Unlock()
		return ErrAgentBusy
	}
	msgs := a.state.Messages
	allSystem := len(msgs) > 0
	for _, m := range msgs {
		if m.Role != "system" {
			allSystem = false
			break
		}
	}
	if len(msgs) == 0 || allSystem {
		a.mu.Unlock()
		return ErrNoMessages
	}
	last := msgs[len(msgs)-1].Role
	if last == "assistant" {
		steering := a.steering.drain()
		if len(steering) > 0 {
			pending := declareToolChanges(a.state.Messages, steering, a.state.Tools)
			run := a.beginRunLocked(ctx)
			a.mu.Unlock()
			return a.executeRun(run, pending, false, true)
		}
		followUp := a.followUp.drain()
		if len(followUp) > 0 {
			pending := declareToolChanges(a.state.Messages, followUp, a.state.Tools)
			run := a.beginRunLocked(ctx)
			a.mu.Unlock()
			return a.executeRun(run, pending, false, false)
		}
		a.mu.Unlock()
		return ErrContinueAssistant
	}
	run := a.beginRunLocked(ctx)
	a.mu.Unlock()
	return a.executeRun(run, nil, true, false)
}

func declareToolChanges(base []AgentMessage, pending []AgentMessage, tools []Tool) []AgentMessage {
	pending = cloneMessages(pending)
	sysIndex := -1
	for i := len(pending) - 1; i >= 0; i-- {
		if pending[i].Role == "system" {
			sysIndex = i
			break
		}
	}
	baseline := cloneMessages(pending)
	if sysIndex >= 0 {
		baseline[sysIndex].ToolsAdded = nil
		baseline[sysIndex].ToolsRemoved = nil
	}
	combined := append(cloneMessages(base), baseline...)
	previous := ai.GetCurrentTools(systemChatMessages(combined))
	current := toolDeclarations(tools)
	changes := ai.GetToolStateChanges(previous, current)
	added := changes.ToolsAdded
	var removed []string
	for _, ref := range changes.ToolsRemoved {
		removed = append(removed, ref.Name)
	}
	unchanged := len(added) == 0 && len(removed) == 0
	if sysIndex >= 0 {
		if unchanged && len(pending[sysIndex].ToolsAdded) == 0 && len(pending[sysIndex].ToolsRemoved) == 0 {
			return pending
		}
		pending[sysIndex].ToolsAdded = added
		pending[sysIndex].ToolsRemoved = removed
		return pending
	}
	if unchanged {
		return pending
	}
	update := AgentMessage{Role: "system", ToolsAdded: added, ToolsRemoved: removed, Timestamp: time.Now().UnixMilli()}
	idx := len(pending)
	for i, m := range pending {
		if m.Role != "system" {
			idx = i
			break
		}
	}
	out := make([]AgentMessage, 0, len(pending)+1)
	out = append(out, pending[:idx]...)
	out = append(out, update)
	out = append(out, pending[idx:]...)
	return out
}
