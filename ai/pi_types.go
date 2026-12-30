package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

type API string

const (
	APIOpenAICompletions    API = "openai-completions"
	APIOpenAIResponses      API = "openai-responses"
	APIAzureOpenAIResponses API = "azure-openai-responses"
	APIOpenAICodexResponses API = "openai-codex-responses"
	APIAnthropicMessages    API = "anthropic-messages"
	APIGoogleGenerativeAI   API = "google-generative-ai"
	APIGoogleVertex         API = "google-vertex"
)

type ThinkingLevel string

const (
	ThinkingOff     ThinkingLevel = "off"
	ThinkingMinimal ThinkingLevel = "minimal"
	ThinkingLow     ThinkingLevel = "low"
	ThinkingMedium  ThinkingLevel = "medium"
	ThinkingHigh    ThinkingLevel = "high"
	ThinkingXHigh   ThinkingLevel = "xhigh"
	ThinkingMax     ThinkingLevel = "max"
)

type StopReason string

const (
	StopPending  StopReason = "pending"
	StopStop     StopReason = "stop"
	StopLength   StopReason = "length"
	StopToolUse  StopReason = "toolUse"
	StopError    StopReason = "error"
	StopAborted  StopReason = "aborted"
	StopDeferred StopReason = "deferred"

	StopReasonPending  = StopPending
	StopReasonStop     = StopStop
	StopReasonLength   = StopLength
	StopReasonToolUse  = StopToolUse
	StopReasonError    = StopError
	StopReasonAborted  = StopAborted
	StopReasonDeferred = StopDeferred
)

type ToolChoice string

const (
	ToolChoiceAuto     ToolChoice = "auto"
	ToolChoiceNone     ToolChoice = "none"
	ToolChoiceAny      ToolChoice = "any"
	ToolChoiceRequired ToolChoice = "required"
)

type CacheRetention string

const (
	CacheRetentionNone  CacheRetention = "none"
	CacheRetentionShort CacheRetention = "short"
	CacheRetentionLong  CacheRetention = "long"
)

type CostBreakdown struct {
	Input             float64 `json:"input"`
	Output            float64 `json:"output"`
	CacheRead         float64 `json:"cacheRead"`
	CacheWrite        float64 `json:"cacheWrite"`
	Total             float64 `json:"total"`
	TotalFromProvider bool    `json:"totalFromProvider,omitempty"`
}

type ModelCostRates struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

type ModelCostTier struct {
	Input            float64 `json:"input"`
	Output           float64 `json:"output"`
	CacheRead        float64 `json:"cacheRead"`
	CacheWrite       float64 `json:"cacheWrite"`
	InputTokensAbove int     `json:"inputTokensAbove"`
}

type ModelCost struct {
	Input       float64         `json:"input"`
	Output      float64         `json:"output"`
	CacheRead   float64         `json:"cacheRead"`
	CacheWrite  float64         `json:"cacheWrite"`
	ImageOutput *float64        `json:"imageOutput,omitempty"`
	Tiers       []ModelCostTier `json:"tiers,omitempty"`
}

type ModelPromptCache struct {
	Short float64 `json:"short,omitempty"`
	Long  float64 `json:"long,omitempty"`
}

type ModelImageResizeOptions struct {
	MaxWidth    int `json:"maxWidth,omitempty"`
	MaxHeight   int `json:"maxHeight,omitempty"`
	MaxBytes    int `json:"maxBytes,omitempty"`
	JPEGQuality int `json:"jpegQuality,omitempty"`
}

type ModelImageInputLimits struct {
	Resize        *ModelImageResizeOptions `json:"resize,omitempty"`
	MaxPerMessage int                      `json:"maxPerMessage,omitempty"`
	MaxPerRequest int                      `json:"maxPerRequest,omitempty"`
}

type ModelInputLimits struct {
	MaxRequestBytes int                    `json:"maxRequestBytes,omitempty"`
	Images          *ModelImageInputLimits `json:"images,omitempty"`
}

type ThinkingBudgets struct {
	Minimal int `json:"minimal,omitempty"`
	Low     int `json:"low,omitempty"`
	Medium  int `json:"medium,omitempty"`
	High    int `json:"high,omitempty"`
}

type ContentBlock interface {
	BlockType() string
}

type TextContent struct {
	Type          string `json:"type"`
	Text          string `json:"text"`
	TextSignature string `json:"textSignature,omitempty"`
}

func (c TextContent) BlockType() string {
	if c.Type == "" {
		return "text"
	}
	return c.Type
}

func (c TextContent) MarshalJSON() ([]byte, error) {
	type plain TextContent
	v := c
	if v.Type == "" {
		v.Type = "text"
	}
	return json.Marshal(plain(v))
}

type ThinkingContent struct {
	Type              string `json:"type"`
	Thinking          string `json:"thinking"`
	ThinkingSignature string `json:"thinkingSignature,omitempty"`
	Redacted          bool   `json:"redacted,omitempty"`
}

func (c ThinkingContent) BlockType() string {
	if c.Type == "" {
		return "thinking"
	}
	return c.Type
}

func (c ThinkingContent) MarshalJSON() ([]byte, error) {
	type plain ThinkingContent
	v := c
	if v.Type == "" {
		v.Type = "thinking"
	}
	return json.Marshal(plain(v))
}

type ImageContent struct {
	Type     string `json:"type"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

func (c ImageContent) BlockType() string {
	if c.Type == "" {
		return "image"
	}
	return c.Type
}

func (c ImageContent) MarshalJSON() ([]byte, error) {
	type plain ImageContent
	v := c
	if v.Type == "" {
		v.Type = "image"
	}
	return json.Marshal(plain(v))
}

type ToolCall struct {
	Type             string         `json:"type"`
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Arguments        map[string]any `json:"arguments"`
	ThoughtSignature string         `json:"thoughtSignature,omitempty"`
	Namespace        string         `json:"namespace,omitempty"`
	ArgumentsError   string         `json:"argumentsError,omitempty"`
}

func (c ToolCall) BlockType() string {
	if c.Type == "" {
		return "toolCall"
	}
	return c.Type
}

func (c ToolCall) MarshalJSON() ([]byte, error) {
	type plain ToolCall
	v := c
	if v.Type == "" {
		v.Type = "toolCall"
	}
	if v.Arguments == nil {
		v.Arguments = map[string]any{}
	}
	return json.Marshal(plain(v))
}

func (c ToolCall) RawArguments() string {
	if c.Arguments == nil {
		return "{}"
	}
	raw, err := json.Marshal(c.Arguments)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func dataURL(mime, data string) string { return "data:" + mime + ";base64," + data }

func ImageURL(mime, base64Data string) string { return dataURL(mime, base64Data) }

type Tool struct {
	Name                string         `json:"name"`
	Description         string         `json:"description"`
	Parameters          map[string]any `json:"parameters"`
	ConstrainedSampling any            `json:"constrainedSampling,omitempty"`
}

func TextBlock(text string) TextContent { return TextContent{Type: "text", Text: text} }
func ThinkingBlock(text string) ThinkingContent {
	return ThinkingContent{Type: "thinking", Thinking: text}
}
func NewImageContent(data, mimeType string) ImageContent {
	return ImageContent{Type: "image", Data: data, MimeType: mimeType}
}
func NewToolCall(id, name string, args map[string]any) ToolCall {
	if args == nil {
		args = map[string]any{}
	}
	return ToolCall{Type: "toolCall", ID: id, Name: name, Arguments: args}
}

func StringPtr(v string) *string    { return &v }
func IntPtr(v int) *int             { return &v }
func Int64Ptr(v int64) *int64       { return &v }
func Float64Ptr(v float64) *float64 { return &v }
func BoolPtr(v bool) *bool          { return &v }

func canonicalBlock(b ContentBlock) ContentBlock {
	switch v := b.(type) {
	case nil:
		return nil
	case TextContent:
		v.Type = "text"
		return &v
	case *TextContent:
		if v == nil {
			return nil
		}
		c := *v
		c.Type = "text"
		return &c
	case ThinkingContent:
		v.Type = "thinking"
		return &v
	case *ThinkingContent:
		if v == nil {
			return nil
		}
		c := *v
		c.Type = "thinking"
		return &c
	case ImageContent:
		v.Type = "image"
		return &v
	case *ImageContent:
		if v == nil {
			return nil
		}
		c := *v
		c.Type = "image"
		return &c
	case ToolCall:
		v.Type = "toolCall"
		v.Arguments = cloneJSONMap(v.Arguments)
		return &v
	case *ToolCall:
		if v == nil {
			return nil
		}
		c := *v
		c.Type = "toolCall"
		c.Arguments = cloneJSONMap(v.Arguments)
		return &c
	default:
		return b
	}
}

func NormalizeBlocks(blocks []ContentBlock) []ContentBlock {
	out := make([]ContentBlock, 0, len(blocks))
	for _, b := range blocks {
		if cb := canonicalBlock(b); cb != nil {
			out = append(out, cb)
		}
	}
	return out
}

func decodeBlock(raw json.RawMessage) (ContentBlock, error) {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, err
	}
	switch head.Type {
	case "text":
		var v TextContent
		err := json.Unmarshal(raw, &v)
		return v, err
	case "thinking":
		var v ThinkingContent
		err := json.Unmarshal(raw, &v)
		return v, err
	case "image":
		var v ImageContent
		err := json.Unmarshal(raw, &v)
		return v, err
	case "toolCall", "tool_call":
		var v ToolCall
		err := json.Unmarshal(raw, &v)
		v.Type = "toolCall"
		return v, err
	default:
		return nil, fmt.Errorf("unknown content block type %q", head.Type)
	}
}

func UnmarshalBlocks(data []byte) ([]ContentBlock, error) {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return nil, err
	}
	out := make([]ContentBlock, 0, len(raws))
	for _, raw := range raws {
		b, err := decodeBlock(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, canonicalBlock(b))
	}
	return out, nil
}

func cloneJSONMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = deepCopyValue(v)
	}
	return out
}

func deepCopyValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneJSONMap(x)
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = deepCopyValue(x[i])
		}
		return out
	default:
		return v
	}
}

func blocksText(blocks []ContentBlock) string {
	var texts []string
	for _, b := range blocks {
		if t, ok := asText(b); ok {
			texts = append(texts, t.Text)
		}
	}
	return strings.Join(texts, "\n")
}

type ChatMessage interface {
	GetRole() string
}

type SystemMessage struct {
	Role         string          `json:"role"`
	Content      string          `json:"content"`
	Sections     map[string]any  `json:"sections,omitempty"`
	ToolsAdded   []Tool          `json:"toolsAdded,omitempty"`
	ToolsRemoved []ToolReference `json:"toolsRemoved,omitempty"`
	Timestamp    int64           `json:"timestamp"`
}

func (m SystemMessage) GetRole() string { return "system" }
func (m SystemMessage) Text() string    { return m.Content }

type ToolReference struct {
	Name string `json:"name"`
}

type UserMessage struct {
	Role      string         `json:"role"`
	Content   []ContentBlock `json:"content"`
	Timestamp int64          `json:"timestamp"`
}

func (m UserMessage) GetRole() string { return "user" }

func NewUserMessage(text string, images ...ImageContent) UserMessage {
	blocks := make([]ContentBlock, 0, 1+len(images))
	if text != "" {
		blocks = append(blocks, TextBlock(text))
	}
	for _, im := range images {
		im.Type = "image"
		blocks = append(blocks, im)
	}
	return UserMessage{Role: "user", Content: blocks, Timestamp: time.Now().UnixMilli()}
}

func (m UserMessage) Text() string { return blocksText(m.Content) }

type DeferredHandle struct {
	Provider    string `json:"provider"`
	ModelID     string `json:"modelId"`
	API         string `json:"api"`
	ID          string `json:"id"`
	ExpiresAt   int64  `json:"expiresAt,omitempty"`
	PollAfterMS int64  `json:"pollAfterMs,omitempty"`
	Data        any    `json:"data,omitempty"`
}

type AssistantMessage struct {
	Role                  string          `json:"role"`
	Content               []ContentBlock  `json:"content"`
	API                   API             `json:"api"`
	Provider              string          `json:"provider"`
	Model                 string          `json:"model"`
	ResponseModel         string          `json:"responseModel,omitempty"`
	ResponseID            string          `json:"responseId,omitempty"`
	ProviderThinkingLevel string          `json:"providerThinkingLevel,omitempty"`
	ThinkingLevel         ThinkingLevel   `json:"thinkingLevel,omitempty"`
	Usage                 Usage           `json:"usage"`
	StopReason            StopReason      `json:"stopReason"`
	Deferred              *DeferredHandle `json:"deferred,omitempty"`
	ErrorMessage          string          `json:"errorMessage,omitempty"`
	RawStopReason         string          `json:"rawStopReason,omitempty"`
	EndTurn               *bool           `json:"endTurn,omitempty"`
	Timestamp             int64           `json:"timestamp"`
	DurationMS            *int64          `json:"durationMs,omitempty"`
}

func (m AssistantMessage) GetRole() string { return "assistant" }

func (m AssistantMessage) Text() string {
	var parts []string
	for _, b := range m.Content {
		if t, ok := asText(b); ok {
			parts = append(parts, t.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (m AssistantMessage) ToolCalls() []ToolCall {
	var calls []ToolCall
	for _, b := range m.Content {
		if tc, ok := asToolCall(b); ok {
			calls = append(calls, tc)
		}
	}
	return calls
}

type ToolResultMessage struct {
	Role       string         `json:"role"`
	ToolCallID string         `json:"toolCallId"`
	ToolName   string         `json:"toolName"`
	Content    []ContentBlock `json:"content"`
	Details    any            `json:"details,omitempty"`
	Usage      *Usage         `json:"usage,omitempty"`
	IsError    bool           `json:"isError"`
	Timestamp  int64          `json:"timestamp"`
	DurationMS *int64         `json:"durationMs,omitempty"`
}

func (m ToolResultMessage) GetRole() string { return "toolResult" }

func (m *AssistantMessage) UnmarshalJSON(data []byte) error {
	type wireAssistant struct {
		Role                  string          `json:"role"`
		Content               json.RawMessage `json:"content"`
		API                   API             `json:"api"`
		Provider              string          `json:"provider"`
		Model                 string          `json:"model"`
		ResponseModel         string          `json:"responseModel,omitempty"`
		ResponseID            string          `json:"responseId,omitempty"`
		ProviderThinkingLevel string          `json:"providerThinkingLevel,omitempty"`
		ThinkingLevel         ThinkingLevel   `json:"thinkingLevel,omitempty"`
		Usage                 Usage           `json:"usage"`
		StopReason            StopReason      `json:"stopReason"`
		Deferred              *DeferredHandle `json:"deferred,omitempty"`
		ErrorMessage          string          `json:"errorMessage,omitempty"`
		RawStopReason         string          `json:"rawStopReason,omitempty"`
		EndTurn               *bool           `json:"endTurn,omitempty"`
		Timestamp             int64           `json:"timestamp"`
		DurationMS            *int64          `json:"durationMs,omitempty"`
	}
	var w wireAssistant
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	blocks, err := UnmarshalBlocks(w.Content)
	if err != nil && string(w.Content) != "null" && string(w.Content) != "" {
		return err
	}
	m.Role = w.Role
	m.Content = blocks
	m.API = w.API
	m.Provider = w.Provider
	m.Model = w.Model
	m.ResponseModel = w.ResponseModel
	m.ResponseID = w.ResponseID
	m.ProviderThinkingLevel = w.ProviderThinkingLevel
	m.ThinkingLevel = w.ThinkingLevel
	m.Usage = w.Usage
	m.StopReason = w.StopReason
	m.Deferred = w.Deferred
	m.ErrorMessage = w.ErrorMessage
	m.RawStopReason = w.RawStopReason
	m.EndTurn = w.EndTurn
	m.Timestamp = w.Timestamp
	m.DurationMS = w.DurationMS
	return nil
}

func decodeMessageBlocks(raw json.RawMessage) ([]ContentBlock, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []ContentBlock{}, nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		if text == "" {
			return []ContentBlock{}, nil
		}
		return []ContentBlock{TextBlock(text)}, nil
	}
	return UnmarshalBlocks(raw)
}

func (m *SystemMessage) UnmarshalJSON(data []byte) error {
	type alias SystemMessage
	var w struct {
		Content json.RawMessage `json:"content"`
		*alias
	}
	w.alias = (*alias)(m)
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	var text string
	if err := json.Unmarshal(w.Content, &text); err == nil {
		m.Content = text
		return nil
	}
	blocks, err := UnmarshalBlocks(w.Content)
	if err != nil {
		return err
	}
	m.Content = blocksText(blocks)
	return nil
}

func (m *UserMessage) UnmarshalJSON(data []byte) error {
	type alias UserMessage
	var w struct {
		Content json.RawMessage `json:"content"`
		*alias
	}
	w.alias = (*alias)(m)
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	blocks, err := decodeMessageBlocks(w.Content)
	if err != nil {
		return err
	}
	m.Content = blocks
	return nil
}

func (m *ToolResultMessage) UnmarshalJSON(data []byte) error {
	type alias ToolResultMessage
	var w struct {
		Content json.RawMessage `json:"content"`
		*alias
	}
	w.alias = (*alias)(m)
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	blocks, err := decodeMessageBlocks(w.Content)
	if err != nil {
		return err
	}
	m.Content = blocks
	return nil
}

func MessageText(m ChatMessage) string {
	switch v := m.(type) {
	case SystemMessage:
		return GetSystemMessageText(&v)
	case *SystemMessage:
		if v == nil {
			return ""
		}
		return GetSystemMessageText(v)
	case UserMessage:
		return v.Text()
	case *UserMessage:
		if v == nil {
			return ""
		}
		return v.Text()
	case AssistantMessage:
		return v.Text()
	case *AssistantMessage:
		if v == nil {
			return ""
		}
		return v.Text()
	case ToolResultMessage:
		return blocksText(v.Content)
	case *ToolResultMessage:
		if v == nil {
			return ""
		}
		return blocksText(v.Content)
	default:
		return ""
	}
}

func asText(b ContentBlock) (TextContent, bool) {
	switch v := b.(type) {
	case TextContent:
		return v, true
	case *TextContent:
		if v != nil {
			return *v, true
		}
	}
	return TextContent{}, false
}

func asThinking(b ContentBlock) (ThinkingContent, bool) {
	switch v := b.(type) {
	case ThinkingContent:
		return v, true
	case *ThinkingContent:
		if v != nil {
			return *v, true
		}
	}
	return ThinkingContent{}, false
}

func asImage(b ContentBlock) (ImageContent, bool) {
	switch v := b.(type) {
	case ImageContent:
		return v, true
	case *ImageContent:
		if v != nil {
			return *v, true
		}
	}
	return ImageContent{}, false
}

func asToolCall(b ContentBlock) (ToolCall, bool) {
	switch v := b.(type) {
	case ToolCall:
		if v.Arguments == nil {
			v.Arguments = map[string]any{}
		}
		return v, true
	case *ToolCall:
		if v != nil {
			c := *v
			if c.Arguments == nil {
				c.Arguments = map[string]any{}
			}
			return c, true
		}
	}
	return ToolCall{}, false
}

func AsAssistant(msg ChatMessage) (*AssistantMessage, bool) {
	switch m := msg.(type) {
	case AssistantMessage:
		return &m, true
	case *AssistantMessage:
		return m, m != nil
	}
	return nil, false
}

func AsSystem(msg ChatMessage) (*SystemMessage, bool) {
	switch m := msg.(type) {
	case SystemMessage:
		return &m, true
	case *SystemMessage:
		return m, m != nil
	}
	return nil, false
}

func AsUser(msg ChatMessage) (*UserMessage, bool) {
	switch m := msg.(type) {
	case UserMessage:
		return &m, true
	case *UserMessage:
		return m, m != nil
	}
	return nil, false
}

func AsToolResult(msg ChatMessage) (*ToolResultMessage, bool) {
	switch m := msg.(type) {
	case ToolResultMessage:
		return &m, true
	case *ToolResultMessage:
		return m, m != nil
	}
	return nil, false
}

func MarshalMessages(messages []ChatMessage) ([]byte, error) {
	raws := make([]json.RawMessage, 0, len(messages))
	for _, msg := range messages {
		raw, err := MarshalMessage(msg)
		if err != nil {
			return nil, err
		}
		raws = append(raws, raw)
	}
	return json.Marshal(raws)
}

func MarshalMessage(msg ChatMessage) ([]byte, error) {
	switch m := msg.(type) {
	case SystemMessage:
		if m.Role == "" {
			m.Role = "system"
		}
		return json.Marshal(m)
	case *SystemMessage:
		if m == nil {
			return nil, errors.New("cannot marshal nil system message")
		}
		cp := *m
		return MarshalMessage(cp)
	case UserMessage:
		if m.Role == "" {
			m.Role = "user"
		}
		if m.Content == nil {
			m.Content = []ContentBlock{}
		}
		return json.Marshal(m)
	case *UserMessage:
		if m == nil {
			return nil, errors.New("cannot marshal nil user message")
		}
		cp := *m
		return MarshalMessage(cp)
	case AssistantMessage:
		if m.Role == "" {
			m.Role = "assistant"
		}
		return json.Marshal(m)
	case *AssistantMessage:
		if m == nil {
			return nil, errors.New("cannot marshal nil assistant message")
		}
		cp := *m
		return MarshalMessage(cp)
	case ToolResultMessage:
		if m.Role == "" {
			m.Role = "toolResult"
		}
		if m.Content == nil {
			m.Content = []ContentBlock{}
		}
		return json.Marshal(m)
	case *ToolResultMessage:
		if m == nil {
			return nil, errors.New("cannot marshal nil tool result message")
		}
		cp := *m
		return MarshalMessage(cp)
	default:
		return nil, fmt.Errorf("unsupported chat message type %T", msg)
	}
}

func UnmarshalMessage(data []byte) (ChatMessage, error) {
	var head struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, err
	}
	switch head.Role {
	case "system":
		var m SystemMessage
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return m, nil
	case "user":
		var m UserMessage
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return m, nil
	case "assistant":
		var m AssistantMessage
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return m, nil
	case "toolResult":
		var m ToolResultMessage
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return m, nil
	default:
		return nil, fmt.Errorf("unsupported message role %q", head.Role)
	}
}

func UnmarshalMessages(data []byte) ([]ChatMessage, error) {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return nil, err
	}
	out := make([]ChatMessage, 0, len(raws))
	for _, raw := range raws {
		msg, err := UnmarshalMessage(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, nil
}

type Context struct {
	SystemPrompt string        `json:"systemPrompt,omitempty"`
	Messages     []ChatMessage `json:"messages"`
	Tools        []Tool        `json:"tools,omitempty"`
}

type TranscriptContext struct {
	Messages []ChatMessage `json:"messages"`
}

type Model struct {
	ID                            string                           `json:"id"`
	Name                          string                           `json:"name"`
	API                           API                              `json:"api"`
	Provider                      string                           `json:"provider"`
	BaseURL                       string                           `json:"baseUrl"`
	Type                          string                           `json:"type,omitempty"`
	Input                         []string                         `json:"input"`
	InputLimits                   *ModelInputLimits                `json:"inputLimits,omitempty"`
	Cost                          ModelCost                        `json:"cost"`
	Headers                       map[string]string                `json:"headers,omitempty"`
	Rank                          int                              `json:"rank,omitempty"`
	Label                         string                           `json:"label,omitempty"`
	Reasoning                     bool                             `json:"reasoning"`
	ThinkingLevelMap              map[ThinkingLevel]*string        `json:"thinkingLevelMap,omitempty"`
	PromptCache                   *ModelPromptCache                `json:"promptCache,omitempty"`
	ContextWindow                 int                              `json:"contextWindow"`
	MaxTokens                     int                              `json:"maxTokens"`
	SamplingParams                map[string]any                   `json:"samplingParams,omitempty"`
	SamplingParamsByThinkingLevel map[ThinkingLevel]map[string]any `json:"samplingParamsByThinkingLevel,omitempty"`
	Compat                        map[string]any                   `json:"compat,omitempty"`
}

func (m Model) ModelType() string {
	if m.Type == "" {
		return "chat"
	}
	return m.Type
}

func (m Model) HasImageInput() bool {
	for _, in := range m.Input {
		if in == "image" {
			return true
		}
	}
	return false
}

func (m Model) CompatBool(key string) (bool, bool) {
	if m.Compat == nil {
		return false, false
	}
	b, ok := m.Compat[key].(bool)
	return b, ok
}

func ModelsAreEqual(a, b *Model) bool {
	if a == nil || b == nil {
		return false
	}
	return a.ModelType() == b.ModelType() && a.ID == b.ID && a.Provider == b.Provider
}

func HasAPI(model Model, api API) bool {
	return model.ModelType() == "chat" && model.API == api
}

func CalculateCost(model Model, usage *Usage) CostBreakdown {
	inputTokens := usage.Input + usage.CacheRead + usage.CacheWrite
	rates := model.Cost
	matchedThreshold := -1
	for _, tier := range model.Cost.Tiers {
		if inputTokens > tier.InputTokensAbove && tier.InputTokensAbove > matchedThreshold {
			rates = ModelCost{Input: tier.Input, Output: tier.Output, CacheRead: tier.CacheRead, CacheWrite: tier.CacheWrite}
			matchedThreshold = tier.InputTokensAbove
		}
	}
	longWrite := usage.CacheWrite1h
	if longWrite > usage.CacheWrite {
		longWrite = usage.CacheWrite
	}
	shortWrite := usage.CacheWrite - longWrite
	imageTokens := 0
	if model.Cost.ImageOutput != nil {
		imageTokens = usage.Output
		if usage.ImageOutput != nil {
			imageTokens = *usage.ImageOutput
		}
		if imageTokens > usage.Output {
			imageTokens = usage.Output
		}
		if imageTokens < 0 {
			imageTokens = 0
		}
	}
	providerBilled := usage.CostFromProvider && usage.Cost.Total > 0
	providerTotal := usage.Cost.Total
	cost := CostBreakdown{
		Input:      rates.Input / 1e6 * float64(usage.Input),
		Output:     (rates.Output*float64(usage.Output-imageTokens) + rateOrZero(model.Cost.ImageOutput)*float64(imageTokens)) / 1e6,
		CacheRead:  rates.CacheRead / 1e6 * float64(usage.CacheRead),
		CacheWrite: (rates.CacheWrite*float64(shortWrite) + rates.Input*2*float64(longWrite)) / 1e6,
	}
	cost.Total = cost.Input + cost.Output + cost.CacheRead + cost.CacheWrite
	if providerBilled {
		cost.Total = providerTotal
		cost.TotalFromProvider = true
	}
	usage.Cost = cost
	usage.CostUSD = cost.Total
	if usage.CachedInput == 0 {
		usage.CachedInput = usage.CacheRead
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.Input + usage.Output + usage.CacheRead + usage.CacheWrite
	}
	return cost
}

func rateOrZero(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

var extendedThinkingLevels = []ThinkingLevel{ThinkingOff, ThinkingMinimal, ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingXHigh, ThinkingMax}

func GetSupportedThinkingLevels(model Model) []ThinkingLevel {
	if !model.Reasoning {
		return []ThinkingLevel{ThinkingOff}
	}
	out := make([]ThinkingLevel, 0, len(extendedThinkingLevels))
	for _, level := range extendedThinkingLevels {
		mapped, present := model.ThinkingLevelMap[level]
		if present && mapped == nil {
			continue
		}
		if level == ThinkingXHigh || level == ThinkingMax {
			if present && mapped != nil {
				out = append(out, level)
			}
			continue
		}
		out = append(out, level)
	}
	return out
}

func ClampThinkingLevel(model Model, level ThinkingLevel) ThinkingLevel {
	available := GetSupportedThinkingLevels(model)
	for _, l := range available {
		if l == level {
			return level
		}
	}
	indexOf := func(l ThinkingLevel) int {
		for i, v := range extendedThinkingLevels {
			if v == l {
				return i
			}
		}
		return -1
	}
	reqIdx := indexOf(level)
	if reqIdx == -1 {
		if len(available) > 0 {
			return available[0]
		}
		return ThinkingOff
	}
	for i := reqIdx; i < len(extendedThinkingLevels); i++ {
		for _, l := range available {
			if l == extendedThinkingLevels[i] {
				return l
			}
		}
	}
	for i := reqIdx - 1; i >= 0; i-- {
		for _, l := range available {
			if l == extendedThinkingLevels[i] {
				return l
			}
		}
	}
	if len(available) > 0 {
		return available[0]
	}
	return ThinkingOff
}

type ProviderResponse struct {
	Status  int
	Headers map[string]string
}

type ProviderHeaders = map[string]string
type SamplingParams = map[string]any

type StreamOptions struct {
	Context               context.Context
	APIKey                string
	Headers               map[string]string
	BaseURL               string
	Env                   map[string]string
	HTTPClient            *http.Client
	Temperature           *float64
	SamplingParams        map[string]any
	MaxTokens             int
	MaxRetries            int
	Timeout               time.Duration
	MaxRetryDelay         time.Duration
	Transport             string
	CacheRetention        CacheRetention
	SessionID             string
	CacheKey              string
	CacheAnchors          []int
	DisableContinuation   bool
	Metadata              map[string]any
	ToolChoice            ToolChoice
	ThinkingLevel         ThinkingLevel
	ThinkingBudgets       ThinkingBudgets
	OnPayload             func(payload map[string]any, model Model) (map[string]any, error)
	OnResponse            func(response ProviderResponse, model Model)
	OnProviderStreamEvent func(data any, model Model)
	TransformHeaders      func(headers map[string]string) map[string]string
}

type SimpleStreamOptions struct {
	Context               context.Context
	APIKey                string
	Headers               map[string]string
	BaseURL               string
	Env                   map[string]string
	HTTPClient            *http.Client
	Temperature           *float64
	SamplingParams        map[string]any
	MaxTokens             int
	MaxRetries            int
	Timeout               time.Duration
	MaxRetryDelay         time.Duration
	Transport             string
	CacheRetention        CacheRetention
	SessionID             string
	CacheKey              string
	CacheAnchors          []int
	DisableContinuation   bool
	Metadata              map[string]any
	ToolChoice            ToolChoice
	ThinkingLevel         ThinkingLevel
	ThinkingBudgets       ThinkingBudgets
	Deferred              bool
	DeferredWindow        string
	OnPayload             func(payload map[string]any, model Model) (map[string]any, error)
	OnResponse            func(response ProviderResponse, model Model)
	OnProviderStreamEvent func(data any, model Model)
	TransformHeaders      func(headers map[string]string) map[string]string
}

func (o SimpleStreamOptions) ToStreamOptions() StreamOptions {
	return StreamOptions{
		Context: o.Context,
		APIKey:  o.APIKey, Headers: o.Headers, BaseURL: o.BaseURL, Env: o.Env, HTTPClient: o.HTTPClient,
		Temperature: o.Temperature, SamplingParams: o.SamplingParams, MaxTokens: o.MaxTokens,
		MaxRetries: o.MaxRetries, Timeout: o.Timeout, MaxRetryDelay: o.MaxRetryDelay,
		Transport: o.Transport, CacheRetention: o.CacheRetention, SessionID: o.SessionID,
		CacheKey: o.CacheKey, CacheAnchors: o.CacheAnchors, DisableContinuation: o.DisableContinuation,
		Metadata: o.Metadata, ToolChoice: o.ToolChoice, ThinkingLevel: o.ThinkingLevel, ThinkingBudgets: o.ThinkingBudgets,
		OnPayload: o.OnPayload, OnResponse: o.OnResponse, OnProviderStreamEvent: o.OnProviderStreamEvent,
		TransformHeaders: o.TransformHeaders,
	}
}

func SimpleOptionsFromStream(o StreamOptions) SimpleStreamOptions {
	level := o.ThinkingLevel
	if level == "" {
		level = ThinkingOff
	}
	return SimpleStreamOptions{
		Context: o.Context,
		APIKey:  o.APIKey, Headers: o.Headers, BaseURL: o.BaseURL, Env: o.Env, HTTPClient: o.HTTPClient,
		Temperature: o.Temperature, SamplingParams: o.SamplingParams, MaxTokens: o.MaxTokens,
		MaxRetries: o.MaxRetries, Timeout: o.Timeout, MaxRetryDelay: o.MaxRetryDelay,
		Transport: o.Transport, CacheRetention: o.CacheRetention, SessionID: o.SessionID,
		CacheKey: o.CacheKey, CacheAnchors: o.CacheAnchors, DisableContinuation: o.DisableContinuation,
		Metadata: o.Metadata, ToolChoice: o.ToolChoice, ThinkingLevel: level, ThinkingBudgets: o.ThinkingBudgets,
		OnPayload: o.OnPayload, OnResponse: o.OnResponse, OnProviderStreamEvent: o.OnProviderStreamEvent,
		TransformHeaders: o.TransformHeaders,
	}
}

type ModelsErrorCode string

const (
	ErrCodeModelSource     ModelsErrorCode = "model_source"
	ErrCodeModelValidation ModelsErrorCode = "model_validation"
	ErrCodeProvider        ModelsErrorCode = "provider"
	ErrCodeStream          ModelsErrorCode = "stream"
	ErrCodeAuth            ModelsErrorCode = "auth"
	ErrCodeOAuth           ModelsErrorCode = "oauth"
)

type ModelsError struct {
	Code    ModelsErrorCode
	Message string
	Cause   error
}

func (e *ModelsError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *ModelsError) Unwrap() error { return e.Cause }

func NewModelsError(code ModelsErrorCode, msg string, cause ...error) *ModelsError {
	err := &ModelsError{Code: code, Message: msg}
	if len(cause) > 0 {
		err.Cause = cause[0]
	}
	return err
}

func modelsErrorCode(err error) ModelsErrorCode {
	var me *ModelsError
	if errors.As(err, &me) {
		return me.Code
	}
	return ""
}

func mergeStringMaps(base, override map[string]string) map[string]string {
	if base == nil && override == nil {
		return nil
	}
	merged := make(map[string]string, len(base)+len(override))
	lowerKeys := make(map[string]string, len(base)+len(override))
	for k, v := range base {
		merged[k] = v
		lowerKeys[strings.ToLower(k)] = k
	}
	for k, v := range override {
		lk := strings.ToLower(k)
		if existing, ok := lowerKeys[lk]; ok && existing != k {
			delete(merged, existing)
		}
		merged[k] = v
		lowerKeys[lk] = k
	}
	return merged
}

func MergeHeaders(base, override map[string]string) map[string]string {
	out := mergeStringMaps(base, override)
	if out == nil {
		out = make(map[string]string)
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
