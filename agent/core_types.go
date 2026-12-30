package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type QueueMode string

const (
	QueueAll            QueueMode = "all"
	QueueOneAtATime     QueueMode = "one-at-a-time"
	QueueModeAll                  = QueueAll
	QueueModeOneAtATime           = QueueOneAtATime
)

type ToolExecutionMode string

const (
	ToolExecutionSequential ToolExecutionMode = "sequential"
	ToolExecutionParallel   ToolExecutionMode = "parallel"
	SequentialExecution                       = ToolExecutionSequential
	ParallelExecution                         = ToolExecutionParallel
)

type AgentTool = Tool
type AgentToolResult = ToolResult

type AgentMessage struct {
	Role               string            `json:"role"`
	Content            string            `json:"content,omitempty"`
	Images             []ai.Image        `json:"images,omitempty"`
	Reasoning          string            `json:"reasoning,omitempty"`
	ReasoningField     string            `json:"reasoning_field,omitempty"`
	ReasoningSignature string            `json:"reasoning_signature,omitempty"`
	Blocks             []ai.ContentBlock `json:"blocks,omitempty"`
	Calls              []ai.Call         `json:"tool_calls,omitempty"`
	CallID             string            `json:"tool_call_id,omitempty"`
	ToolName           string            `json:"tool_name,omitempty"`
	IsError            bool              `json:"is_error,omitempty"`
	StopReason         string            `json:"stop_reason,omitempty"`
	ErrorMessage       string            `json:"error_message,omitempty"`
	API                ai.API            `json:"api,omitempty"`
	Provider           string            `json:"provider,omitempty"`
	ModelID            string            `json:"model_id,omitempty"`
	ThinkingLevel      string            `json:"thinking_level,omitempty"`
	Usage              *ai.Usage         `json:"usage,omitempty"`
	DurationMS         *int64            `json:"duration_ms,omitempty"`
	Timestamp          int64             `json:"timestamp,omitempty"`
	ToolsAdded         []ai.Tool         `json:"tools_added,omitempty"`
	ToolsRemoved       []string          `json:"tools_removed,omitempty"`
	Sections           map[string]string `json:"sections,omitempty"`
	Custom             any               `json:"-"`
	Data               any               `json:"-"`
	Details            any               `json:"details,omitempty"`
}

type CustomMessage struct {
	Role      string
	Content   string
	Data      any
	Timestamp int64
}

func NewCustomMessage(role string, data any) AgentMessage {
	m := AgentMessage{Role: role, Custom: data, Data: data, Timestamp: time.Now().UnixMilli()}
	if s, ok := data.(string); ok {
		m.Content = s
	}
	if c, ok := data.(CustomMessage); ok {
		m.Content = c.Content
		if c.Timestamp != 0 {
			m.Timestamp = c.Timestamp
		}
	}
	return m
}

func MessageFromAI(m ai.Message) AgentMessage {
	role := m.Role
	if role == "toolResult" {
		role = "toolResult"
	}
	return AgentMessage{
		Role: role, Content: m.Content, Images: append([]ai.Image(nil), m.Images...),
		Reasoning: m.Reasoning, ReasoningField: m.ReasoningField, ReasoningSignature: m.ReasoningSignature,
		Calls: append([]ai.Call(nil), m.Calls...), CallID: m.CallID, Timestamp: time.Now().UnixMilli(),
	}
}

func (m AgentMessage) AIMessage() ai.Message {
	role := m.Role
	if role == "toolResult" {
		role = "tool"
	}
	out := ai.Message{
		Role: role, Content: m.Content, Images: append([]ai.Image(nil), m.Images...),
		Reasoning: m.Reasoning, ReasoningField: m.ReasoningField, ReasoningSignature: m.ReasoningSignature,
		Calls: append([]ai.Call(nil), m.Calls...), CallID: m.CallID,
	}
	if len(m.Blocks) > 0 && role == "assistant" && m.Content == "" && m.Reasoning == "" && len(m.Calls) == 0 {
		tmp := m.ToAssistantMessage()
		legacy := ai.ToLegacyMessages([]ai.ChatMessage{tmp})
		if len(legacy) > 0 {
			legacy[0].Role = role
			return legacy[0]
		}
	}
	return out
}

func (m AgentMessage) ToAI() ai.Message { return m.AIMessage() }

func (m AgentMessage) GetRole() string { return m.Role }

func normalizeStopReason(stop string, hasCalls bool) string {
	switch stop {
	case string(ai.StopPending):
		return string(ai.StopPending)
	case string(ai.StopToolUse), "tool_calls":
		return string(ai.StopToolUse)
	case string(ai.StopStop):
		return string(ai.StopStop)
	case string(ai.StopLength):
		return string(ai.StopLength)
	case string(ai.StopError):
		return string(ai.StopError)
	case string(ai.StopAborted):
		return string(ai.StopAborted)
	}
	if hasCalls {
		return string(ai.StopToolUse)
	}
	return string(ai.StopStop)
}

func AgentMessageFromAIAssistant(m ai.AssistantMessage) AgentMessage {
	am := m
	if am.Role == "" {
		am.Role = "assistant"
	}
	content := am.Text()
	var reasoning strings.Builder
	var reasoningSig string
	calls := make([]ai.Call, 0)
	for _, b := range ai.BlocksFromContent(am.Content) {
		switch v := b.(type) {
		case ai.ThinkingContent:
			reasoning.WriteString(v.Thinking)
			if v.ThinkingSignature != "" {
				reasoningSig = v.ThinkingSignature
			}
		case *ai.ThinkingContent:
			if v != nil {
				reasoning.WriteString(v.Thinking)
				if v.ThinkingSignature != "" {
					reasoningSig = v.ThinkingSignature
				}
			}
		}
	}
	for _, tc := range am.ToolCalls() {
		args := "{}"
		if raw, err := json.Marshal(tc.Arguments); err == nil && raw != nil {
			args = string(raw)
		}
		typ := tc.Type
		if typ == "" {
			typ = "function"
		}
		calls = append(calls, ai.Call{ID: tc.ID, Type: typ, Function: ai.Function{Name: tc.Name, Arguments: args}})
	}
	u := am.Usage
	ts := am.Timestamp
	if ts == 0 {
		ts = time.Now().UnixMilli()
	}
	level := string(am.ThinkingLevel)
	out := AgentMessage{
		Role: "assistant", Content: content, Reasoning: reasoning.String(),
		ReasoningSignature: reasoningSig,
		Blocks:             append([]ai.ContentBlock(nil), am.Content...),
		Calls:              calls, StopReason: normalizeStopReason(string(am.StopReason), len(calls) > 0),
		ErrorMessage: am.ErrorMessage, API: am.API, Provider: am.Provider, ModelID: am.Model,
		ThinkingLevel: level, Usage: &u, Timestamp: ts, DurationMS: am.DurationMS,
	}
	if out.Reasoning != "" {
		out.ReasoningField = "reasoning_content"
	}
	return out
}

func (m AgentMessage) ToAssistantMessage() ai.AssistantMessage {
	var content []ai.ContentBlock
	if len(m.Blocks) > 0 {
		content = append([]ai.ContentBlock(nil), m.Blocks...)
	} else {
		if m.Reasoning != "" || m.ReasoningSignature != "" {
			content = append(content, &ai.ThinkingContent{Type: "thinking", Thinking: m.Reasoning, ThinkingSignature: m.ReasoningSignature})
		}
		if m.Content != "" {
			content = append(content, ai.TextBlock(m.Content))
		}
		for _, c := range m.Calls {
			tc := ai.ParseToolCallArguments(c.Function.Arguments)
			block := ai.NewToolCall(c.ID, c.Function.Name, tc.Arguments)
			block.ArgumentsError = tc.ArgumentsError
			content = append(content, &block)
		}
	}
	level := ai.ThinkingLevel(m.ThinkingLevel)
	usage := ai.Usage{}
	if m.Usage != nil {
		usage = *m.Usage
	}
	return ai.AssistantMessage{
		Role: "assistant", Content: content, API: m.API, Provider: m.Provider, Model: m.ModelID,
		ThinkingLevel: level, Usage: usage, StopReason: ai.StopReason(normalizeStopReason(m.StopReason, len(m.Calls) > 0)),
		ErrorMessage: m.ErrorMessage, Timestamp: m.Timestamp, DurationMS: m.DurationMS,
	}
}

func AgentMessageFromChatMessage(msg ai.ChatMessage) (AgentMessage, bool) {
	if msg == nil {
		return AgentMessage{}, false
	}
	if sys, ok := ai.AsSystem(msg); ok && sys != nil {
		m := AgentMessage{Role: "system", Content: ai.ContentText(sys.Content), Timestamp: sys.Timestamp}
		if len(sys.Sections) > 0 {
			m.Sections = make(map[string]string, len(sys.Sections))
			for k, v := range sys.Sections {
				if s, ok := v.(string); ok {
					m.Sections[k] = s
				} else if v == nil {
					continue
				} else {
					m.Sections[k] = fmt.Sprint(v)
				}
			}
		}
		m.ToolsAdded = append([]ai.Tool(nil), sys.ToolsAdded...)
		for _, ref := range sys.ToolsRemoved {
			m.ToolsRemoved = append(m.ToolsRemoved, ref.Name)
		}
		return m, true
	}
	if u, ok := ai.AsUser(msg); ok && u != nil {
		m := AgentMessage{Role: "user", Content: ai.ContentText(u.Content), Timestamp: u.Timestamp}
		for _, b := range ai.BlocksFromContent(u.Content) {
			switch im := b.(type) {
			case ai.ImageContent:
				m.Images = append(m.Images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
			case *ai.ImageContent:
				if im != nil {
					m.Images = append(m.Images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
				}
			}
		}
		return m, true
	}
	if a, ok := ai.AsAssistant(msg); ok && a != nil {
		return AgentMessageFromAIAssistant(*a), true
	}
	if tr, ok := ai.AsToolResult(msg); ok && tr != nil {
		m := AgentMessage{
			Role: "toolResult", CallID: tr.ToolCallID, ToolName: tr.ToolName,
			Content: ai.ContentText(tr.Content), Blocks: append([]ai.ContentBlock(nil), tr.Content...),
			Details: tr.Details, Usage: tr.Usage, IsError: tr.IsError, Timestamp: tr.Timestamp,
			DurationMS: tr.DurationMS,
		}
		for _, b := range tr.Content {
			switch im := b.(type) {
			case ai.ImageContent:
				m.Images = append(m.Images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
			case *ai.ImageContent:
				if im != nil {
					m.Images = append(m.Images, ai.Image{MediaType: im.MimeType, Base64: im.Data})
				}
			}
		}
		return m, true
	}
	return AgentMessage{Role: msg.GetRole(), Content: fmt.Sprint(msg), Timestamp: time.Now().UnixMilli()}, true
}

func (m AgentMessage) ChatMessage() (ai.ChatMessage, bool) {
	switch m.Role {
	case "system":
		sections := make(map[string]any, len(m.Sections))
		for k, v := range m.Sections {
			sections[k] = v
		}
		refs := make([]ai.ToolReference, 0, len(m.ToolsRemoved))
		for _, name := range m.ToolsRemoved {
			refs = append(refs, ai.ToolReference{Name: name})
		}
		return ai.SystemMessage{
			Role: "system", Content: m.Content, Sections: sections,
			ToolsAdded: append([]ai.Tool(nil), m.ToolsAdded...), ToolsRemoved: refs, Timestamp: m.Timestamp,
		}, true
	case "user":
		content := any(m.Content)
		if len(m.Images) > 0 {
			blocks := make([]ai.ContentBlock, 0, len(m.Images)+1)
			if m.Content != "" {
				blocks = append(blocks, ai.TextBlock(m.Content))
			}
			for _, im := range m.Images {
				blocks = append(blocks, ai.NewImageContent(im.Base64, im.MediaType))
			}
			content = blocks
		}
		return ai.UserMessage{Role: "user", Content: content, Timestamp: m.Timestamp}, true
	case "assistant":
		am := m.ToAssistantMessage()
		return am, true
	case "tool", "toolResult":
		blocks := make([]ai.ContentBlock, 0, len(m.Images)+1)
		if m.Content != "" || len(m.Images) == 0 {
			blocks = append(blocks, ai.TextBlock(m.Content))
		}
		for _, im := range m.Images {
			blocks = append(blocks, ai.NewImageContent(im.Base64, im.MediaType))
		}
		if len(m.Blocks) > 0 {
			blocks = append([]ai.ContentBlock(nil), m.Blocks...)
		}
		return ai.ToolResultMessage{
			Role: "toolResult", ToolCallID: m.CallID, ToolName: m.ToolName,
			Content: blocks, Details: m.Details, Usage: m.Usage, IsError: m.IsError,
			Timestamp: m.Timestamp, DurationMS: m.DurationMS,
		}, true
	}
	return nil, false
}

func agentMessagesToChat(messages []AgentMessage) []ai.ChatMessage {
	out := make([]ai.ChatMessage, 0, len(messages))
	for _, m := range messages {
		if cm, ok := m.ChatMessage(); ok {
			out = append(out, cm)
		}
	}
	return out
}

func DefaultConvertToLLM(messages []AgentMessage) []ai.Message {
	out := make([]ai.Message, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case "system", "user", "assistant", "tool", "toolResult":
			out = append(out, m.AIMessage())
		}
	}
	return out
}

func normalizeAgentMessages(input any) ([]AgentMessage, error) {
	switch v := input.(type) {
	case nil:
		return nil, nil
	case string:
		return []AgentMessage{{Role: "user", Content: v, Timestamp: time.Now().UnixMilli()}}, nil
	case AgentMessage:
		if v.Timestamp == 0 {
			v.Timestamp = time.Now().UnixMilli()
		}
		return []AgentMessage{v}, nil
	case *AgentMessage:
		if v == nil {
			return nil, errors.New("nil agent message")
		}
		return normalizeAgentMessages(*v)
	case ai.Message:
		return []AgentMessage{MessageFromAI(v)}, nil
	case ai.ChatMessage:
		if m, ok := AgentMessageFromChatMessage(v); ok {
			if m.Timestamp == 0 {
				m.Timestamp = time.Now().UnixMilli()
			}
			return []AgentMessage{m}, nil
		}
		return nil, fmt.Errorf("unsupported chat message %T", input)
	case *ai.Message:
		if v == nil {
			return nil, errors.New("nil ai message")
		}
		return []AgentMessage{MessageFromAI(*v)}, nil
	case CustomMessage:
		m := NewCustomMessage(v.Role, v.Data)
		if v.Content != "" {
			m.Content = v.Content
		}
		if v.Timestamp != 0 {
			m.Timestamp = v.Timestamp
		}
		return []AgentMessage{m}, nil
	case *CustomMessage:
		if v == nil {
			return nil, errors.New("nil custom message")
		}
		return normalizeAgentMessages(*v)
	case []AgentMessage:
		out := append([]AgentMessage(nil), v...)
		for i := range out {
			if out[i].Timestamp == 0 {
				out[i].Timestamp = time.Now().UnixMilli()
			}
		}
		return out, nil
	case []*AgentMessage:
		out := make([]AgentMessage, 0, len(v))
		for _, item := range v {
			if item == nil {
				return nil, errors.New("nil agent message")
			}
			out = append(out, *item)
		}
		return out, nil
	case []ai.Message:
		out := make([]AgentMessage, len(v))
		for i, m := range v {
			out[i] = MessageFromAI(m)
		}
		return out, nil
	case []ai.ChatMessage:
		out := make([]AgentMessage, 0, len(v))
		for _, m := range v {
			am, ok := AgentMessageFromChatMessage(m)
			if ok {
				out = append(out, am)
			}
		}
		return out, nil
	case []CustomMessage:
		out := make([]AgentMessage, 0, len(v))
		for _, item := range v {
			ms, _ := normalizeAgentMessages(item)
			out = append(out, ms...)
		}
		return out, nil
	case []string:
		out := make([]AgentMessage, len(v))
		for i, s := range v {
			out[i] = AgentMessage{Role: "user", Content: s, Timestamp: time.Now().UnixMilli()}
		}
		return out, nil
	case map[string]any:
		return normalizeMapMessage(v)
	case []any:
		var out []AgentMessage
		for _, item := range v {
			ms, err := normalizeAgentMessages(item)
			if err != nil {
				return nil, err
			}
			out = append(out, ms...)
		}
		return out, nil
	}
	rv := reflect.ValueOf(input)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		var out []AgentMessage
		for i := 0; i < rv.Len(); i++ {
			ms, err := normalizeAgentMessages(rv.Index(i).Interface())
			if err != nil {
				return nil, err
			}
			out = append(out, ms...)
		}
		return out, nil
	}
	if rv.Kind() == reflect.Struct {
		return normalizeStructMessage(rv)
	}
	return nil, fmt.Errorf("unsupported message input %T", input)
}

func normalizeMapMessage(v map[string]any) ([]AgentMessage, error) {
	role, _ := v["role"].(string)
	if role == "" {
		return nil, errors.New("custom message map requires role")
	}
	m := AgentMessage{Role: role, Custom: v, Data: v, Timestamp: time.Now().UnixMilli()}
	if s, ok := v["content"].(string); ok {
		m.Content = s
	}
	return []AgentMessage{m}, nil
}

func normalizeStructMessage(rv reflect.Value) ([]AgentMessage, error) {
	field := func(names ...string) reflect.Value {
		for _, name := range names {
			if f := rv.FieldByName(name); f.IsValid() && f.CanInterface() {
				return f
			}
		}
		return reflect.Value{}
	}
	roleVal := field("Role")
	if !roleVal.IsValid() {
		return nil, errors.New("struct message requires Role")
	}
	role, _ := roleVal.Interface().(string)
	m := AgentMessage{Role: role, Custom: rv.Interface(), Data: rv.Interface(), Timestamp: time.Now().UnixMilli()}
	if c := field("Content"); c.IsValid() {
		if s, ok := c.Interface().(string); ok {
			m.Content = s
		}
	}
	return []AgentMessage{m}, nil
}

type AgentState struct {
	SystemPrompt     string
	Model            string
	ModelSpec        ai.Model
	ThinkingLevel    string
	Tools            []Tool
	Messages         []AgentMessage
	IsStreaming      bool
	StreamingMessage *AgentMessage
	PendingToolCalls map[string]bool
	ErrorMessage     string
}

type State = AgentState

type AgentContext struct {
	Messages []AgentMessage
	Tools    []Tool
}

type AssistantMessageEvent struct {
	Type         string
	ContentIndex int
	Delta        string
	Content      string
	ToolCall     *ai.ToolCall
	Partial      *AgentMessage
	Reason       string
	Message      *AgentMessage
	Err          error
}

type AgentEvent struct {
	Type                  string
	Message               AgentMessage
	Messages              []AgentMessage
	ToolResults           []AgentMessage
	AssistantMessageEvent AssistantMessageEvent
	Delta                 string
	ToolCallID            string
	ToolCallId            string
	ToolName              string
	ToolCall              ai.Call
	Args                  map[string]any
	Arguments             string
	Result                ToolResult
	PartialResult         ToolResult
	IsError               bool
	DurationMS            int64
	Duration              time.Duration
	Err                   error
}

type Event = AgentEvent

const (
	EventAgentStart          = "agent_start"
	EventAgentEnd            = "agent_end"
	EventTurnStart           = "turn_start"
	EventTurnEnd             = "turn_end"
	EventMessageStart        = "message_start"
	EventMessageUpdate       = "message_update"
	EventMessageEnd          = "message_end"
	EventToolExecutionStart  = "tool_execution_start"
	EventToolExecutionUpdate = "tool_execution_update"
	EventToolExecutionEnd    = "tool_execution_end"
)

type BeforeToolCallContext struct {
	AssistantMessage AgentMessage
	ToolCall         ai.Call
	Args             map[string]any
	RawArgs          string
	Context          AgentContext
}

type BeforeToolCallResult struct {
	Block     bool
	Reason    string
	Terminate bool
	// Args is a Go extension: overrides are revalidated, while in-place in.Args edits are not.
	Args map[string]any
}

type AfterToolCallContext struct {
	AssistantMessage AgentMessage
	ToolCall         ai.Call
	Args             map[string]any
	Result           ToolResult
	IsError          bool
	Context          AgentContext
}

type AfterToolCallResult struct {
	Text              *string
	Content           *string
	Images            []ai.Image
	Details           any
	StructuredContent any
	Usage             *ai.Usage
	IsError           *bool
	Terminate         *bool
}

func StringPtr(s string) *string { return &s }
func BoolPtr(v bool) *bool       { return &v }

type AgentTurnContext struct {
	Message     AgentMessage
	ToolResults []AgentMessage
	Context     AgentContext
	NewMessages []AgentMessage
}

type PrepareNextTurnContext = AgentTurnContext

type AgentTurnDecision struct {
	Action string
}

const (
	TurnActionContinue = "continue"
	TurnActionEnd      = "end"
	ActionContinue     = TurnActionContinue
	ActionEnd          = TurnActionEnd
)

type AgentLoopTurnUpdate struct {
	Context       any
	Messages      []AgentMessage
	Model         string
	ModelSpec     ai.Model
	ThinkingLevel string
}

type AgentRequestUpdate = AgentLoopTurnUpdate

type PrepareRequestContext struct {
	Context       AgentContext
	Model         string
	ThinkingLevel string
}

type AgentToolCallOutcome struct {
	ToolCall   ai.Call
	Result     ToolResult
	IsError    bool
	DurationMS int64
}

type AgentInitialState struct {
	SystemPrompt  string
	Model         any
	ModelSpec     ai.Model
	ThinkingLevel string
	Tools         any
	Messages      any
}

type InitialState = AgentInitialState
type AgentConfig = AgentOptions

type AgentOption func(*AgentOptions)

type AgentOptions struct {
	Engine                     any
	Providers                  map[string]ai.Provider
	Provider                   ai.Provider
	StreamFn                   any
	StreamFunction             any
	InitialState               any
	SystemPrompt               string
	Model                      any
	ModelSpec                  ai.Model
	ThinkingLevel              string
	Tools                      any
	Messages                   any
	Root                       string
	Workspace                  string
	Cwd                        string
	MaxOutputTokens            int
	MaxTurns                   int
	SessionID                  string
	ConvertToLLM               any
	TransformContext           any
	BeforeToolCall             any
	AfterToolCall              any
	MissingToolError           any
	FinishTurn                 any
	PrepareRequest             any
	PrepareNextTurn            any
	PrepareNextTurnWithContext any
	SteeringMode               QueueMode
	FollowUpMode               QueueMode
	ToolExecution              ToolExecutionMode
	ToolExecutionMode          ToolExecutionMode
	Approve                    func(ai.Call) bool
	GetApiKey                  any
	MaxRetryDelay              time.Duration
	MaxRetryDelayMs            int
	ThinkingBudgets            ai.ThinkingBudgets
	Transport                  string
	OnPayload                  any
	OnResponse                 any
	OnProviderStreamEvent      any
}

func WithModel(model any) AgentOption { return func(o *AgentOptions) { o.Model = model } }
func WithThinkingLevel(level string) AgentOption {
	return func(o *AgentOptions) { o.ThinkingLevel = level }
}
func WithSystemPrompt(prompt string) AgentOption {
	return func(o *AgentOptions) { o.SystemPrompt = prompt }
}
func WithTools(tools []Tool) AgentOption { return func(o *AgentOptions) { o.Tools = tools } }
func WithStreamFn(fn any) AgentOption    { return func(o *AgentOptions) { o.StreamFn = fn } }
func WithProvider(p ai.Provider) AgentOption {
	return func(o *AgentOptions) { o.Provider = p }
}
func WithConvertToLLM(fn any) AgentOption {
	return func(o *AgentOptions) { o.ConvertToLLM = fn }
}
func WithTransformContext(fn any) AgentOption {
	return func(o *AgentOptions) { o.TransformContext = fn }
}
func WithBeforeToolCall(fn any) AgentOption {
	return func(o *AgentOptions) { o.BeforeToolCall = fn }
}
func WithAfterToolCall(fn any) AgentOption {
	return func(o *AgentOptions) { o.AfterToolCall = fn }
}
func WithGetApiKey(fn any) AgentOption { return func(o *AgentOptions) { o.GetApiKey = fn } }
func WithMaxRetryDelay(d time.Duration) AgentOption {
	return func(o *AgentOptions) { o.MaxRetryDelay = d }
}
func WithToolExecution(mode ToolExecutionMode) AgentOption {
	return func(o *AgentOptions) { o.ToolExecution = mode }
}
func WithSteeringMode(mode QueueMode) AgentOption {
	return func(o *AgentOptions) { o.SteeringMode = mode }
}
func WithFollowUpMode(mode QueueMode) AgentOption {
	return func(o *AgentOptions) { o.FollowUpMode = mode }
}

var (
	ErrAgentBusy         = errors.New("agent is already processing")
	ErrNoMessages        = errors.New("no messages to continue from")
	ErrContinueAssistant = errors.New("cannot continue from message role: assistant")
)

type messageQueue struct {
	items []AgentMessage
	mode  QueueMode
}

func normalizeQueueMode(mode QueueMode) QueueMode {
	switch strings.ToLower(strings.TrimSpace(string(mode))) {
	case "all":
		return QueueAll
	case "one-at-a-time", "one_at_a_time":
		return QueueOneAtATime
	default:
		return QueueOneAtATime
	}
}

func (q *messageQueue) push(m AgentMessage) { q.items = append(q.items, m) }

func (q *messageQueue) peek() []AgentMessage {
	if len(q.items) == 0 {
		return nil
	}
	n := 1
	if q.mode == QueueAll {
		n = len(q.items)
	}
	return append([]AgentMessage(nil), q.items[:n]...)
}

func (q *messageQueue) drain() []AgentMessage {
	out := q.peek()
	q.items = q.items[len(out):]
	if len(q.items) == 0 {
		q.items = nil
	}
	return out
}

func (q *messageQueue) clear() { q.items = nil }

var contextType = reflect.TypeOf((*context.Context)(nil)).Elem()
var errorType = reflect.TypeOf((*error)(nil)).Elem()

func invokeHook(fn any, candidates ...any) (values []any, err error) {
	if fn == nil {
		return nil, nil
	}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	rv := reflect.ValueOf(fn)
	if rv.Kind() != reflect.Func || rv.IsNil() {
		return nil, fmt.Errorf("hook %T is not a function", fn)
	}
	rt := rv.Type()
	if rt.IsVariadic() {
		return nil, errors.New("variadic hooks are not supported")
	}
	used := make([]bool, len(candidates))
	in := make([]reflect.Value, rt.NumIn())
	for i := 0; i < rt.NumIn(); i++ {
		pt := rt.In(i)
		if pt.Implements(contextType) || pt == contextType {
			found := -1
			for j, c := range candidates {
				if c == nil {
					continue
				}
				if reflect.TypeOf(c).Implements(contextType) {
					found = j
					break
				}
			}
			if found < 0 {
				return nil, errors.New("hook context parameter cannot be satisfied")
			}
			used[found] = true
			in[i] = reflect.ValueOf(candidates[found])
			continue
		}
		best := -1
		bestScore := -1
		for j, c := range candidates {
			if used[j] || c == nil {
				continue
			}
			ct := reflect.TypeOf(c)
			score := 0
			switch {
			case ct == pt:
				score = 4
			case ct.AssignableTo(pt):
				score = 3
			case ct.Kind() == reflect.Pointer && ct.Elem() == pt:
				score = 2
			case pt.Kind() == reflect.Pointer && ct.AssignableTo(pt.Elem()):
				score = 2
			}
			if score > bestScore {
				best, bestScore = j, score
			}
		}
		if best < 0 {
			return nil, fmt.Errorf("hook parameter %d (%s) has no matching value", i, pt)
		}
		used[best] = true
		v := reflect.ValueOf(candidates[best])
		switch {
		case v.Type() == pt || v.Type().AssignableTo(pt):
			in[i] = v
		case v.Kind() == reflect.Pointer:
			in[i] = v.Elem()
		default:
			p := reflect.New(pt.Elem())
			p.Elem().Set(v)
			in[i] = p
		}
	}
	out := rv.Call(in)
	if len(out) > 0 && out[len(out)-1].Type().Implements(errorType) {
		last := out[len(out)-1]
		out = out[:len(out)-1]
		switch last.Kind() {
		case reflect.Interface, reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func:
			if !last.IsNil() {
				return nil, last.Interface().(error)
			}
		default:
			return nil, last.Interface().(error)
		}
	}
	values = make([]any, 0, len(out))
	for _, v := range out {
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
			if v.IsNil() {
				values = append(values, nil)
				continue
			}
		}
		values = append(values, v.Interface())
	}
	return values, nil
}

func firstHookValue(values []any) any {
	if len(values) == 0 {
		return nil
	}
	return values[0]
}
