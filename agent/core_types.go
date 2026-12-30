package agent

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type AgentMessage = ai.ChatMessage

type StreamFunc = ai.StreamFunc

type CustomMessage struct {
	Role      string
	Content   []ai.ContentBlock
	Data      any
	Timestamp int64
}

func (m CustomMessage) GetRole() string { return m.Role }

func NewCustomMessage(role string, text string) CustomMessage {
	var content []ai.ContentBlock
	if text != "" {
		content = append(content, ai.TextBlock(text))
	}
	return CustomMessage{Role: role, Content: content, Timestamp: time.Now().UnixMilli()}
}

func DefaultConvertToLLM(messages []AgentMessage) []ai.ChatMessage {
	out := make([]ai.ChatMessage, 0, len(messages))
	for _, m := range messages {
		if m == nil {
			continue
		}
		switch v := m.(type) {
		case *ai.SystemMessage:
			if v == nil {
				continue
			}
		case *ai.UserMessage:
			if v == nil {
				continue
			}
		case *ai.AssistantMessage:
			if v == nil {
				continue
			}
		case *ai.ToolResultMessage:
			if v == nil {
				continue
			}
		case CustomMessage, *CustomMessage:
			continue
		}
		switch m.GetRole() {
		case "system", "user", "assistant", "toolResult":
			out = append(out, m)
		}
	}
	return out
}

type QueueMode string

const (
	QueueAll        QueueMode = "all"
	QueueOneAtATime QueueMode = "one-at-a-time"
)

type AgentState struct {
	SystemPrompt     string
	Model            ai.Model
	ThinkingLevel    ai.ThinkingLevel
	Tools            []Tool
	Messages         []AgentMessage
	IsStreaming      bool
	StreamingMessage AgentMessage
	PendingToolCalls map[string]bool
	ErrorMessage     string
}

type AgentContext struct {
	Messages []AgentMessage
	Tools    []Tool
}

type AssistantMessageEvent = ai.StreamEvent

type AgentEvent struct {
	Type                  string
	Message               AgentMessage
	Messages              []AgentMessage
	ToolResults           []AgentMessage
	AssistantMessageEvent AssistantMessageEvent
	ToolCallID            string
	ToolName              string
	ToolCall              ai.ToolCall
	Args                  map[string]any
	Result                ToolResult
	PartialResult         ToolResult
	IsError               bool
	DurationMS            int64
	Err                   error
}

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
	ToolCall         ai.ToolCall
	Args             map[string]any
	RawArgs          string
	Context          AgentContext
}

type BeforeToolCallResult struct {
	Block     bool
	Reason    string
	Terminate bool
	Args      map[string]any
}

type AfterToolCallContext struct {
	AssistantMessage AgentMessage
	ToolCall         ai.ToolCall
	Args             map[string]any
	Result           ToolResult
	IsError          bool
	Context          AgentContext
}

type AfterToolCallResult struct {
	Content   *string
	Images    []ai.ImageContent
	Details   any
	Usage     *ai.Usage
	IsError   *bool
	Terminate *bool
}

func StringPtr(s string) *string { return &s }
func BoolPtr(v bool) *bool       { return &v }

type AgentTurnContext struct {
	Message     AgentMessage
	ToolResults []AgentMessage
	Context     AgentContext
	NewMessages []AgentMessage
}

type AgentLoopTurnUpdate struct {
	Messages      []AgentMessage
	Model         ai.Model
	ThinkingLevel ai.ThinkingLevel
}

type PrepareRequestContext struct {
	Context       AgentContext
	Model         ai.Model
	ThinkingLevel ai.ThinkingLevel
}

type AgentOptions struct {
	Model            ai.Model
	StreamFn         ai.StreamFunc
	SystemPrompt     string
	ThinkingLevel    ai.ThinkingLevel
	Tools            []Tool
	Messages         []AgentMessage
	Root             string
	MaxOutputTokens  int
	MaxTurns         int
	SessionID        string
	ConvertToLLM     func([]AgentMessage) []ai.ChatMessage
	TransformContext func(context.Context, []AgentMessage) ([]AgentMessage, error)
	BeforeToolCall   func(context.Context, BeforeToolCallContext) (BeforeToolCallResult, error)
	AfterToolCall    func(context.Context, AfterToolCallContext) (AfterToolCallResult, error)
	PrepareRequest   func(context.Context, PrepareRequestContext) (AgentLoopTurnUpdate, error)
	PrepareNextTurn  func(context.Context, AgentTurnContext) (AgentLoopTurnUpdate, error)
	SteeringMode     QueueMode
	FollowUpMode     QueueMode
	ToolExecution    ToolExecutionMode
	Approve          func(ai.ToolCall) bool
	GetAPIKey        func(context.Context, string) (string, error)
	MaxRetryDelay    time.Duration
	StreamOptions    ai.StreamOptions
}

var (
	ErrAgentBusy         = errors.New("agent is already processing")
	ErrNoMessages        = errors.New("no messages to continue from")
	ErrContinueAssistant = errors.New("cannot continue from message role: assistant")
)

func normalizeQueueMode(mode QueueMode) QueueMode {
	if strings.TrimSpace(string(mode)) == string(QueueAll) {
		return QueueAll
	}
	return QueueOneAtATime
}

type messageQueue struct {
	items []AgentMessage
	mode  QueueMode
}

func (q *messageQueue) push(m AgentMessage) { q.items = append(q.items, cloneAgentMessage(m)) }

func (q *messageQueue) peek() []AgentMessage {
	if len(q.items) == 0 {
		return nil
	}
	n := 1
	if q.mode == QueueAll {
		n = len(q.items)
	}
	return cloneAgentMessages(q.items[:n])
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

func cloneAgentMessage(m AgentMessage) AgentMessage {
	if m == nil {
		return nil
	}
	if s, ok := ai.AsSystem(m); ok && s != nil {
		cp := *s
		cp.ToolsAdded = append([]ai.Tool(nil), s.ToolsAdded...)
		cp.ToolsRemoved = append([]ai.ToolReference(nil), s.ToolsRemoved...)
		if s.Sections != nil {
			cp.Sections = make(map[string]any, len(s.Sections))
			for k, v := range s.Sections {
				cp.Sections[k] = v
			}
		}
		return cp
	}
	if u, ok := ai.AsUser(m); ok && u != nil {
		cp := *u
		cp.Content = append([]ai.ContentBlock(nil), u.Content...)
		return cp
	}
	if a, ok := ai.AsAssistant(m); ok && a != nil {
		cp := a.Clone()
		return cp
	}
	if tr, ok := ai.AsToolResult(m); ok && tr != nil {
		cp := *tr
		cp.Content = append([]ai.ContentBlock(nil), tr.Content...)
		if tr.Usage != nil {
			u := *tr.Usage
			cp.Usage = &u
		}
		if tr.DurationMS != nil {
			d := *tr.DurationMS
			cp.DurationMS = &d
		}
		return cp
	}
	switch c := m.(type) {
	case CustomMessage:
		c.Content = append([]ai.ContentBlock(nil), c.Content...)
		return c
	case *CustomMessage:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Content = append([]ai.ContentBlock(nil), c.Content...)
		return cp
	default:
		return m
	}
}

func cloneAgentMessages(in []AgentMessage) []AgentMessage {
	if in == nil {
		return nil
	}
	out := make([]AgentMessage, 0, len(in))
	for _, m := range in {
		if c := cloneAgentMessage(m); c != nil {
			out = append(out, c)
		}
	}
	return out
}

func snapshotAgentContext(c AgentContext) AgentContext {
	return AgentContext{Messages: cloneAgentMessages(c.Messages), Tools: append([]Tool(nil), c.Tools...)}
}
