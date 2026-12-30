package ai

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

func CreateInitialSystemMessage(systemPrompt string, tools []Tool) *SystemMessage {
	if systemPrompt == "" && len(tools) == 0 {
		return nil
	}
	m := &SystemMessage{Role: "system", Content: systemPrompt, Timestamp: 0}
	if len(tools) > 0 {
		m.ToolsAdded = cloneTools(tools)
	}
	return m
}

func NormalizeContext(context Context) TranscriptContext {
	var out []ChatMessage
	if initial := CreateInitialSystemMessage(context.SystemPrompt, context.Tools); initial != nil {
		out = append(out, initial)
	}
	out = append(out, context.Messages...)
	if out == nil {
		out = []ChatMessage{}
	}
	return TranscriptContext{Messages: out}
}

func GetInitialSystemMessage(messages []ChatMessage) *SystemMessage {
	if len(messages) == 0 {
		return nil
	}
	m, _ := AsSystem(messages[0])
	return m
}

func WithoutInitialSystemMessage(messages []ChatMessage) []ChatMessage {
	if GetInitialSystemMessage(messages) == nil {
		return messages
	}
	return append([]ChatMessage(nil), messages[1:]...)
}

func GetCurrentTools(messages []ChatMessage) []Tool {
	out, _ := getCurrentTools(messages)
	return out
}

func getCurrentTools(messages []ChatMessage) ([]Tool, bool) {
	byName := map[string]Tool{}
	var order []string
	hasToolState := false
	for _, msg := range messages {
		sys, ok := AsSystem(msg)
		if !ok || sys == nil {
			continue
		}
		if sys.ToolsAdded != nil || sys.ToolsRemoved != nil || len(sys.ToolsAdded) > 0 || len(sys.ToolsRemoved) > 0 {
			hasToolState = true
		}
		for _, ref := range sys.ToolsRemoved {
			if _, exists := byName[ref.Name]; exists {
				delete(byName, ref.Name)
				for i, name := range order {
					if name == ref.Name {
						order = append(order[:i], order[i+1:]...)
						break
					}
				}
			}
		}
		for _, tool := range sys.ToolsAdded {
			f := tool.ToolSchema()
			if f.Name == "" {
				continue
			}
			decl := ToToolDeclaration(tool)
			if _, exists := byName[f.Name]; !exists {
				order = append(order, f.Name)
			}
			byName[f.Name] = decl
		}
	}
	out := make([]Tool, 0, len(order))
	for _, name := range order {
		out = append(out, byName[name])
	}
	return out, hasToolState
}

func sectionValue(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, true
	case *string:
		if x == nil {
			return "", false
		}
		return *x, true
	default:
		return fmt.Sprint(v), true
	}
}

func sortedSectionKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func GetSystemMessageText(m *SystemMessage) string {
	if m == nil {
		return ""
	}
	parts := []string{ContentText(m.Content)}
	for _, k := range sortedSectionKeys(m.Sections) {
		if s, ok := sectionValue(m.Sections[k]); ok {
			parts = append(parts, s)
		}
	}
	nonEmpty := parts[:0]
	for _, p := range parts {
		if p != "" {
			nonEmpty = append(nonEmpty, p)
		}
	}
	return strings.Join(nonEmpty, "\n\n")
}

func RenderSystemMessageUpdate(m *SystemMessage) string {
	if m == nil {
		return ""
	}
	var parts []string
	if text := ContentText(m.Content); text != "" {
		parts = append(parts, text)
	}
	for _, k := range sortedSectionKeys(m.Sections) {
		if s, ok := sectionValue(m.Sections[k]); ok {
			parts = append(parts, fmt.Sprintf("Updated system prompt section %q:\n\n%s", k, s))
		} else {
			parts = append(parts, fmt.Sprintf("Removed system prompt section %q.", k))
		}
	}
	return strings.Join(parts, "\n\n")
}

func GetCurrentSystemMessage(messages []ChatMessage) *SystemMessage {
	var content []string
	sections := map[string]any{}
	var timestamp int64
	hasSystem := false
	for _, msg := range messages {
		sys, ok := AsSystem(msg)
		if !ok || sys == nil {
			continue
		}
		if !hasSystem {
			timestamp = sys.Timestamp
			hasSystem = true
		}
		if text := ContentText(sys.Content); text != "" {
			content = append(content, text)
		}
		for k, v := range sys.Sections {
			if s, ok := sectionValue(v); ok {
				sections[k] = s
			} else {
				delete(sections, k)
			}
		}
	}
	tools := GetCurrentTools(messages)
	if !hasSystem && len(tools) == 0 {
		return nil
	}
	out := &SystemMessage{Role: "system", Content: strings.Join(content, "\n\n"), Timestamp: timestamp}
	if len(sections) > 0 {
		out.Sections = sections
	}
	if len(tools) > 0 {
		out.ToolsAdded = tools
	}
	return out
}

func GetCurrentSystemPrompt(messages []ChatMessage) string {
	return GetSystemMessageText(GetCurrentSystemMessage(messages))
}

func CollapseSystemMessages(tc TranscriptContext) TranscriptContext {
	head := GetCurrentSystemMessage(tc.Messages)
	messages := make([]ChatMessage, 0, len(tc.Messages))
	for _, m := range tc.Messages {
		if m == nil || m.GetRole() == "system" {
			continue
		}
		messages = append(messages, m)
	}
	if head != nil {
		messages = append([]ChatMessage{head}, messages...)
	}
	return TranscriptContext{Messages: messages}
}

func ResolveTranscript(tc TranscriptContext, supportsMidConvoSystemMessages bool) TranscriptContext {
	if supportsMidConvoSystemMessages {
		return tc
	}
	return CollapseSystemMessages(tc)
}

func cloneTools(tools []Tool) []Tool {
	out := make([]Tool, len(tools))
	for i, t := range tools {
		out[i] = ToToolDeclaration(t)
	}
	return out
}

func ToToolDeclaration(tool Tool) Tool {
	f := tool.ToolSchema()
	params := cloneJSONMap(f.Parameters)
	return Tool{
		Name:                f.Name,
		Description:         f.Description,
		Parameters:          params,
		ConstrainedSampling: tool.ConstrainedSampling,
	}
}

func legacyTool(tool Tool) Tool {
	f := tool.ToolSchema()
	return Tool{Type: "function", Function: f}
}

func DeclarationsEqual(left, right Tool) bool {
	lb, _ := json.Marshal(ToToolDeclaration(left))
	rb, _ := json.Marshal(ToToolDeclaration(right))
	return string(lb) == string(rb)
}

type ToolStateChanges struct {
	ToolsAdded   []Tool
	ToolsRemoved []ToolReference
}

func GetToolStateChanges(previous, current []Tool) ToolStateChanges {
	prev := map[string]Tool{}
	for _, t := range previous {
		prev[t.ToolSchema().Name] = t
	}
	curr := map[string]Tool{}
	for _, t := range current {
		curr[t.ToolSchema().Name] = t
	}
	out := ToolStateChanges{}
	for _, t := range current {
		name := t.ToolSchema().Name
		if old, ok := prev[name]; !ok || !DeclarationsEqual(old, t) {
			out.ToolsAdded = append(out.ToolsAdded, ToToolDeclaration(t))
		}
	}
	for _, t := range previous {
		name := t.ToolSchema().Name
		if c, ok := curr[name]; !ok || !DeclarationsEqual(t, c) {
			out.ToolsRemoved = append(out.ToolsRemoved, ToolReference{Name: name})
		}
	}
	return out
}

func GetDeclaredTools(messages []ChatMessage) []Tool {
	seen := map[string]Tool{}
	var order []string
	for _, msg := range messages {
		sys, ok := AsSystem(msg)
		if !ok || sys == nil {
			continue
		}
		for _, t := range sys.ToolsAdded {
			name := t.ToolSchema().Name
			if _, exists := seen[name]; !exists {
				order = append(order, name)
			}
			seen[name] = t
		}
	}
	out := make([]Tool, 0, len(order))
	for _, name := range order {
		out = append(out, seen[name])
	}
	return out
}

func HasToolRedefinitions(messages []ChatMessage) bool {
	declared := map[string]Tool{}
	for _, msg := range messages {
		sys, ok := AsSystem(msg)
		if !ok || sys == nil {
			continue
		}
		for _, t := range sys.ToolsAdded {
			name := t.ToolSchema().Name
			if prev, ok := declared[name]; ok && !DeclarationsEqual(prev, t) {
				return true
			}
			declared[name] = t
		}
	}
	return false
}

func HasNonAdditiveToolChanges(messages []ChatMessage) bool {
	declared := map[string]bool{}
	for _, msg := range messages {
		sys, ok := AsSystem(msg)
		if !ok || sys == nil {
			continue
		}
		if len(sys.ToolsRemoved) > 0 {
			return true
		}
		for _, t := range sys.ToolsAdded {
			name := t.ToolSchema().Name
			if declared[name] {
				return true
			}
			declared[name] = true
		}
	}
	return false
}

type TranscriptToolSupport string

const (
	TranscriptToolsNone      TranscriptToolSupport = "none"
	TranscriptToolsAdditions TranscriptToolSupport = "additions"
	TranscriptToolsChanges   TranscriptToolSupport = "changes"
)

type TranscriptTools struct {
	RequestTools         []Tool
	FoldedSystemMessages int
}

func ResolveTranscriptTools(messages []ChatMessage, support TranscriptToolSupport) TranscriptTools {
	var systemMessages []ChatMessage
	for _, m := range messages {
		if m != nil && m.GetRole() == "system" {
			systemMessages = append(systemMessages, m)
		}
	}
	switch support {
	case TranscriptToolsChanges:
		return TranscriptTools{RequestTools: []Tool{}, FoldedSystemMessages: 0}
	case TranscriptToolsAdditions:
		declared := map[string]bool{}
		lastNonAdditive := -1
		for i, msg := range systemMessages {
			sys, _ := AsSystem(msg)
			if len(sys.ToolsRemoved) > 0 {
				lastNonAdditive = i
			}
			for _, t := range sys.ToolsAdded {
				name := t.ToolSchema().Name
				if declared[name] {
					lastNonAdditive = i
				}
				declared[name] = true
			}
		}
		folded := lastNonAdditive + 1
		if GetInitialSystemMessage(messages) != nil && folded < 1 {
			folded = 1
		}
		return TranscriptTools{RequestTools: GetCurrentTools(systemMessages[:folded]), FoldedSystemMessages: folded}
	default:
		return TranscriptTools{RequestTools: GetCurrentTools(systemMessages), FoldedSystemMessages: len(systemMessages)}
	}
}

const (
	nonVisionUserImagePlaceholder = "(image omitted: model does not support images)"
	nonVisionToolImagePlaceholder = "(tool image omitted: model does not support images)"
	errorToolImagePlaceholder     = "(image attached after the tool results)"
)

type SplitErrorToolResult struct {
	Content []ContentBlock
	Caption string
	Images  []ImageContent
}

func SplitErrorToolResultImages(msg ToolResultMessage) *SplitErrorToolResult {
	if !msg.IsError {
		return nil
	}
	var images []ImageContent
	for _, b := range msg.Content {
		if im, ok := asImage(b); ok {
			images = append(images, im)
		}
	}
	if len(images) == 0 {
		return nil
	}
	return &SplitErrorToolResult{
		Content: replaceImagesPlaceholder(msg.Content, errorToolImagePlaceholder),
		Caption: fmt.Sprintf("Images from the error result of tool call %s (%s):", msg.ToolCallID, msg.ToolName),
		Images:  images,
	}
}

func replaceImagesPlaceholder(blocks []ContentBlock, placeholder string) []ContentBlock {
	var out []ContentBlock
	previousPlaceholder := false
	for _, b := range blocks {
		if _, ok := asImage(b); ok {
			if !previousPlaceholder {
				out = append(out, TextBlock(placeholder))
			}
			previousPlaceholder = true
			continue
		}
		out = append(out, canonicalBlock(b))
		if t, ok := asText(b); ok {
			previousPlaceholder = t.Text == placeholder
		} else {
			previousPlaceholder = false
		}
	}
	return out
}

func downgradeUnsupportedImages(messages []ChatMessage, model Model) []ChatMessage {
	if model.HasImageInput() {
		return messages
	}
	out := append([]ChatMessage(nil), messages...)
	for i, msg := range out {
		if u, ok := AsUser(msg); ok && u != nil {
			if _, isStr := u.Content.(string); !isStr {
				cp := *u
				cp.Content = replaceImagesPlaceholder(BlocksFromContent(u.Content), nonVisionUserImagePlaceholder)
				out[i] = cp
			}
		}
		if tr, ok := AsToolResult(msg); ok && tr != nil {
			cp := *tr
			cp.Content = replaceImagesPlaceholder(tr.Content, nonVisionToolImagePlaceholder)
			out[i] = cp
		}
	}
	return out
}

var anthropicToolIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func normalizeResponsesIDPart(part string) string {
	var b strings.Builder
	for _, r := range part {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.TrimRight(b.String(), "_")
	if len(out) > 64 {
		out = strings.TrimRight(out[:64], "_")
	}
	if out == "" {
		out = "call"
	}
	return out
}

func DefaultToolCallIDNormalizer(id string, model Model, source AssistantMessage) string {
	if (model.API == APIOpenAIResponses || model.API == APIAzureOpenAIResponses || model.API == APIOpenAICodexResponses) && strings.Contains(id, "|") {
		callPart, itemPart, _ := strings.Cut(id, "|")
		callID := normalizeResponsesIDPart(callPart)
		var itemID string
		if source.Provider != model.Provider || source.API != model.API {
			itemID = fmt.Sprintf("fc_%08x", fnv32a(itemPart))
		} else {
			itemID = normalizeResponsesIDPart(itemPart)
		}
		if !strings.HasPrefix(itemID, "fc_") {
			itemID = normalizeResponsesIDPart("fc_" + itemID)
		}
		return callID + "|" + itemID
	}
	if anthropicToolIDPattern.MatchString(id) && (model.API == APIAnthropicMessages || model.API == APIBedrockConverseStream) {
		return id
	}
	if model.API != APIAnthropicMessages && model.API != APIBedrockConverseStream && len(id) <= 128 && !strings.ContainsAny(id, "| ") {
		return id
	}
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		out = "call"
	}
	if len(out) > 64 {
		h := fnv32a(id)
		suffix := fmt.Sprintf("_%08x", h)
		out = out[:64-len(suffix)] + suffix
	}
	return out
}

func fnv32a(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

type ToolCallIDNormalizer func(id string, model Model, source AssistantMessage) string

func TransformMessages(messages []ChatMessage, model Model, normalizeToolCallID ...ToolCallIDNormalizer) []ChatMessage {
	var normID ToolCallIDNormalizer
	if len(normalizeToolCallID) > 0 {
		normID = normalizeToolCallID[0]
	} else {
		normID = DefaultToolCallIDNormalizer
	}
	idMap := map[string]string{}
	imageAware := downgradeUnsupportedImages(messages, model)
	transformed := make([]ChatMessage, 0, len(imageAware))
	for _, msg := range imageAware {
		switch msg.(type) {
		case nil:
			continue
		}
		if _, ok := AsSystem(msg); ok {
			transformed = append(transformed, msg)
			continue
		}
		if _, ok := AsUser(msg); ok {
			transformed = append(transformed, msg)
			continue
		}
		if tr, ok := AsToolResult(msg); ok {
			cp := *tr
			if mapped, ok := idMap[cp.ToolCallID]; ok {
				cp.ToolCallID = mapped
			}
			transformed = append(transformed, cp)
			continue
		}
		if am, ok := AsAssistant(msg); ok {
			cp := *am
			isSameModel := am.Provider == model.Provider && am.API == model.API && am.Model == model.ID
			var blocks []ContentBlock
			for _, b := range am.Content {
				if th, ok := asThinking(b); ok {
					if !isSameModel {
						continue
					}
					if th.Redacted || th.ThinkingSignature != "" || strings.TrimSpace(th.Thinking) != "" {
						blocks = append(blocks, &th)
					}
					continue
				}
				if tx, ok := asText(b); ok {
					if !isSameModel {
						tx.TextSignature = ""
					}
					blocks = append(blocks, &tx)
					continue
				}
				if tc, ok := asToolCall(b); ok {
					if !isSameModel {
						tc.ThoughtSignature = ""
						nid := normID(tc.ID, model, *am)
						if nid != tc.ID {
							idMap[tc.ID] = nid
							tc.ID = nid
						}
					}
					blocks = append(blocks, &tc)
				}
			}
			cp.Content = blocks
			transformed = append(transformed, cp)
			continue
		}
		transformed = append(transformed, msg)
	}

	now := time.Now().UnixMilli()
	var out []ChatMessage
	var pending []ToolCall
	existingIDs := map[string]bool{}
	var heldSystem []ChatMessage
	closePending := func() {
		for _, tc := range pending {
			if !existingIDs[tc.ID] {
				out = append(out, ToolResultMessage{
					Role:       "toolResult",
					ToolCallID: tc.ID,
					ToolName:   tc.Name,
					Content:    []ContentBlock{TextBlock("No result provided")},
					IsError:    true,
					Timestamp:  now,
				})
			}
		}
		pending = nil
		existingIDs = map[string]bool{}
		out = append(out, heldSystem...)
		heldSystem = nil
	}
	for _, msg := range transformed {
		switch msg.(type) {
		case AssistantMessage, *AssistantMessage:
			closePending()
			am, _ := AsAssistant(msg)
			if am.StopReason == StopError || am.StopReason == StopAborted {
				continue
			}
			calls := am.ToolCalls()
			if len(calls) > 0 {
				pending = calls
				existingIDs = map[string]bool{}
			}
			out = append(out, msg)
		case ToolResultMessage, *ToolResultMessage:
			if tr, ok := AsToolResult(msg); ok {
				existingIDs[tr.ToolCallID] = true
			}
			out = append(out, msg)
		default:
			if msg.GetRole() == "system" {
				if len(pending) > 0 {
					heldSystem = append(heldSystem, msg)
				} else {
					out = append(out, msg)
				}
			} else if msg.GetRole() == "user" {
				closePending()
				out = append(out, msg)
			} else {
				out = append(out, msg)
			}
		}
	}
	closePending()
	if out == nil {
		out = []ChatMessage{}
	}
	return out
}

func PrepareContextHandoff(tc TranscriptContext, target Model, supportsMidConvoSystemMessages ...bool) TranscriptContext {
	supportsMid := false
	if len(supportsMidConvoSystemMessages) > 0 {
		supportsMid = supportsMidConvoSystemMessages[0]
	}
	resolved := ResolveTranscript(tc, supportsMid)
	out := TransformMessages(resolved.Messages, target)
	return TranscriptContext{Messages: out}
}

func HandoffContext(context Context, target Model) Context {
	norm := NormalizeContext(context)
	transformed := TransformMessages(norm.Messages, target)
	tools, hasToolState := getCurrentTools(transformed)
	if !hasToolState {
		tools = append([]Tool(nil), context.Tools...)
	}
	messages := make([]ChatMessage, 0, len(transformed))
	for _, msg := range transformed {
		if msg == nil || msg.GetRole() == "system" {
			continue
		}
		messages = append(messages, msg)
	}
	return Context{
		SystemPrompt: GetCurrentSystemPrompt(transformed),
		Messages:     messages,
		Tools:        tools,
	}
}

func FromLegacyMessages(msgs []Message) []ChatMessage {
	now := time.Now().UnixMilli()
	out := make([]ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case "system":
			out = append(out, SystemMessage{Role: "system", Content: m.Content, Timestamp: now})
		case "user":
			if len(m.Images) == 0 {
				out = append(out, UserMessage{Role: "user", Content: m.Content, Timestamp: now})
			} else {
				var blocks []ContentBlock
				if m.Content != "" {
					blocks = append(blocks, TextBlock(m.Content))
				}
				for _, im := range m.Images {
					blocks = append(blocks, NewImageContent(im.Base64, im.MediaType))
				}
				out = append(out, UserMessage{Role: "user", Content: blocks, Timestamp: now})
			}
		case "assistant":
			am := AssistantMessage{
				Role:       "assistant",
				API:        APIOpenAICompletions,
				Provider:   m.Provider,
				Model:      m.Model,
				Content:    []ContentBlock{},
				StopReason: StopStop,
				Timestamp:  now,
			}
			if m.API != "" {
				am.API = m.API
			}
			if len(m.ThinkingBlocks) > 0 {
				if m.API == "" {
					am.API = APIAnthropicMessages
				}
				for _, th := range m.ThinkingBlocks {
					cp := th
					if cp.Type == "" {
						cp.Type = "thinking"
					}
					am.Content = append(am.Content, &cp)
				}
			} else if m.Reasoning != "" || m.ReasoningSignature != "" {
				am.Content = append(am.Content, &ThinkingContent{Thinking: m.Reasoning, ThinkingSignature: m.ReasoningSignature})
			}
			if m.Content != "" {
				am.Content = append(am.Content, TextBlock(m.Content))
			}
			for _, c := range m.Calls {
				parsed := ParseToolCallArguments(c.Function.Arguments)
				tc := NewToolCall(c.ID, c.Function.Name, parsed.Arguments)
				tc.ArgumentsError = parsed.ArgumentsError
				am.Content = append(am.Content, &tc)
				am.StopReason = StopToolUse
			}
			out = append(out, am)
		case "tool":
			blocks := []ContentBlock{}
			if m.Content != "" || len(m.Images) == 0 {
				blocks = append(blocks, TextBlock(m.Content))
			}
			for _, im := range m.Images {
				blocks = append(blocks, NewImageContent(im.Base64, im.MediaType))
			}
			out = append(out, ToolResultMessage{Role: "toolResult", ToolCallID: m.CallID, ToolName: m.ToolName, Content: blocks, IsError: m.IsError, Timestamp: now})
		default:
			out = append(out, UserMessage{Role: m.Role, Content: m.Content, Timestamp: now})
		}
	}
	return out
}

func ToLegacyMessages(messages []ChatMessage) []Message {
	out := make([]Message, 0, len(messages))
	for _, msg := range messages {
		if sys, ok := AsSystem(msg); ok {
			text := GetSystemMessageText(sys)
			if text != "" {
				out = append(out, Message{Role: "system", Content: text})
			}
			continue
		}
		if u, ok := AsUser(msg); ok {
			legacy := Message{Role: "user", Content: ContentText(u.Content)}
			for _, b := range BlocksFromContent(u.Content) {
				if im, ok := asImage(b); ok {
					legacy.Images = append(legacy.Images, Image{MediaType: im.MimeType, Base64: im.Data})
				}
			}
			out = append(out, legacy)
			continue
		}
		if am, ok := AsAssistant(msg); ok {
			legacy := Message{Role: "assistant", Content: am.Text(), Provider: am.Provider, Model: am.Model, API: am.API}
			var reasoning strings.Builder
			for _, b := range am.Content {
				if th, ok := asThinking(b); ok {
					if th.Redacted || th.Type == "redacted_thinking" {
						if th.ThinkingSignature != "" {
							legacy.ThinkingBlocks = append(legacy.ThinkingBlocks, th)
						}
						continue
					}
					if strings.TrimSpace(th.Thinking) != "" || th.ThinkingSignature != "" {
						legacy.ThinkingBlocks = append(legacy.ThinkingBlocks, th)
						reasoning.WriteString(th.Thinking)
						if th.ThinkingSignature != "" {
							legacy.ReasoningSignature = th.ThinkingSignature
						}
					}
				}
				if tc, ok := asToolCall(b); ok {
					args := "{}"
					if bts, err := json.Marshal(tc.Arguments); err == nil {
						args = string(bts)
					}
					legacy.Calls = append(legacy.Calls, Call{ID: tc.ID, Type: "function", Function: Function{Name: tc.Name, Arguments: args}})
				}
			}
			legacy.Reasoning = reasoning.String()
			if legacy.Reasoning != "" {
				legacy.ReasoningField = "reasoning_content"
			}
			out = append(out, legacy)
			continue
		}
		if tr, ok := AsToolResult(msg); ok {
			legacy := Message{Role: "tool", CallID: tr.ToolCallID, ToolName: tr.ToolName, IsError: tr.IsError, Content: ContentText(tr.Content)}
			for _, b := range tr.Content {
				if im, ok := asImage(b); ok {
					legacy.Images = append(legacy.Images, Image{MediaType: im.MimeType, Base64: im.Data})
				}
			}
			out = append(out, legacy)
			continue
		}
	}
	return out
}

func ContextFromRequest(q Request) Context {
	return Context{Messages: FromLegacyMessages(q.Messages), Tools: append([]Tool(nil), q.Tools...)}
}

func LegacyRequestFromContext(tc TranscriptContext, model Model, opts StreamOptions) Request {
	messages := ToLegacyMessages(tc.Messages)
	tools := GetCurrentTools(tc.Messages)
	wireTools := make([]Tool, 0, len(tools))
	for _, t := range tools {
		wireTools = append(wireTools, legacyTool(t))
	}
	effort := opts.ThinkingLevel
	if mapped, ok := model.ThinkingLevelMap[effort]; ok {
		if mapped == nil {
			effort = ""
		} else {
			effort = ThinkingLevel(*mapped)
		}
	} else {
		switch effort {
		case "", ThinkingOff:
			effort = ""
		case ThinkingXHigh, ThinkingMax:
			effort = ThinkingHigh
		}
	}
	cacheKey := opts.CacheKey
	if cacheKey == "" && opts.CacheRetention != CacheRetentionNone {
		cacheKey = opts.SessionID
	}
	maxTokens := opts.MaxTokens
	if maxTokens <= 0 && model.MaxTokens > 0 {
		maxTokens = model.MaxTokens
	}
	if maxTokens > 0 {
		maxTokens = ClampMaxTokensToContext(model, tc, maxTokens)
	}
	var thinkingBudget *int
	if effort != "" && effort != ThinkingOff {
		b := thinkingBudgetForEffort(string(effort), nil)
		if opts.ThinkingBudgets != (ThinkingBudgets{}) {
			b = thinkingBudgetForEffortWithBudgets(string(effort), &opts.ThinkingBudgets)
		}
		thinkingBudget = &b
	}
	return Request{
		Model:           model.ID,
		Messages:        messages,
		Tools:           wireTools,
		MaxOutputTokens: maxTokens,
		Effort:          string(effort),
		Temperature:     opts.Temperature,
		ToolChoice:      opts.ToolChoice,
		ThinkingBudget:  thinkingBudget,
		CacheKey:        cacheKey,
		CacheAnchors:    append([]int(nil), opts.CacheAnchors...),
	}
}

func CalculateContextTokens(usage Usage) int {
	if usage.TotalTokens != 0 {
		return usage.TotalTokens
	}
	cacheRead := usage.CacheRead
	if cacheRead == 0 {
		cacheRead = usage.CachedInput
	}
	return usage.Input + usage.Output + cacheRead + usage.CacheWrite
}

func EstimateTextTokens(text string) int {
	n := len([]rune(text))
	if n == 0 {
		return 0
	}
	return (n*10 + 34) / 35
}

func estimateContentChars(content any) int {
	if s, ok := content.(string); ok {
		return len([]rune(s))
	}
	chars := 0
	for _, b := range BlocksFromContent(content) {
		if t, ok := asText(b); ok {
			chars += len([]rune(t.Text))
		} else if _, ok := asImage(b); ok {
			chars += 4800
		}
	}
	return chars
}

func EstimateTextAndImageContentTokens(content any) int {
	chars := estimateContentChars(content)
	if chars == 0 {
		return 0
	}
	return (chars*10 + 34) / 35
}

func messagePlainText(m ChatMessage) string {
	switch m.(type) {
	case SystemMessage, *SystemMessage:
		s, _ := AsSystem(m)
		return GetSystemMessageText(s)
	case UserMessage, *UserMessage:
		u, _ := AsUser(m)
		return ContentText(u.Content)
	case AssistantMessage, *AssistantMessage:
		a, _ := AsAssistant(m)
		var b strings.Builder
		for _, block := range a.Content {
			if t, ok := asText(block); ok {
				b.WriteString(t.Text)
			} else if th, ok := asThinking(block); ok {
				b.WriteString(th.Thinking)
			} else if tc, ok := asToolCall(block); ok {
				raw, _ := json.Marshal(tc.Arguments)
				b.WriteString(tc.Name)
				b.Write(raw)
			}
			b.WriteByte('\n')
		}
		return b.String()
	case ToolResultMessage, *ToolResultMessage:
		tr, _ := AsToolResult(m)
		return tr.ToolName + "\n" + ContentText(tr.Content)
	default:
		return ""
	}
}

func EstimateMessageTokens(message ChatMessage) int {
	if message == nil {
		return 0
	}
	if sys, ok := AsSystem(message); ok {
		toolsJSON, _ := json.Marshal(sys.ToolsAdded)
		remJSON, _ := json.Marshal(sys.ToolsRemoved)
		return EstimateTextTokens(GetSystemMessageText(sys)) + EstimateTextTokens(string(toolsJSON)) + EstimateTextTokens(string(remJSON))
	}
	if u, ok := AsUser(message); ok {
		return EstimateTextAndImageContentTokens(u.Content)
	}
	if tr, ok := AsToolResult(message); ok {
		return EstimateTextAndImageContentTokens(tr.Content)
	}
	chars := 0
	if am, ok := AsAssistant(message); ok {
		for _, block := range am.Content {
			if t, ok := asText(block); ok {
				chars += len([]rune(t.Text))
			} else if th, ok := asThinking(block); ok {
				chars += len([]rune(th.Thinking))
			} else if tc, ok := asToolCall(block); ok {
				raw, _ := json.Marshal(tc.Arguments)
				chars += len([]rune(tc.Name)) + len(raw)
			}
		}
	}
	return (chars*10 + 34) / 35
}

type ContextUsageEstimate struct {
	Tokens         int
	UsageTokens    int
	TrailingTokens int
	LastUsageIndex *int
}

func EstimateContextTokens(input any) ContextUsageEstimate {
	var messages []ChatMessage
	switch v := input.(type) {
	case TranscriptContext:
		messages = v.Messages
	case *TranscriptContext:
		if v != nil {
			messages = v.Messages
		}
	case Context:
		messages = v.Messages
	case []ChatMessage:
		messages = v
	}
	latestPrefixTS := int64(-1 << 62)
	bestIdx := -1
	var bestUsage Usage
	for i, msg := range messages {
		if am, ok := AsAssistant(msg); ok {
			if am.Timestamp >= latestPrefixTS && am.StopReason != StopAborted && am.StopReason != StopError && CalculateContextTokens(am.Usage) > 0 {
				bestIdx = i
				bestUsage = am.Usage
			}
		}
		if msg != nil {
			var ts int64
			switch m := msg.(type) {
			case SystemMessage:
				ts = m.Timestamp
			case *SystemMessage:
				ts = m.Timestamp
			case UserMessage:
				ts = m.Timestamp
			case *UserMessage:
				ts = m.Timestamp
			case AssistantMessage:
				ts = m.Timestamp
			case *AssistantMessage:
				ts = m.Timestamp
			case ToolResultMessage:
				ts = m.Timestamp
			case *ToolResultMessage:
				ts = m.Timestamp
			}
			if ts > latestPrefixTS {
				latestPrefixTS = ts
			}
		}
	}
	if bestIdx >= 0 {
		usageTokens := CalculateContextTokens(bestUsage)
		trailing := 0
		for i := bestIdx + 1; i < len(messages); i++ {
			trailing += EstimateMessageTokens(messages[i])
		}
		return ContextUsageEstimate{Tokens: usageTokens + trailing, UsageTokens: usageTokens, TrailingTokens: trailing, LastUsageIndex: IntPtr(bestIdx)}
	}
	total := 0
	for _, m := range messages {
		total += EstimateMessageTokens(m)
	}
	return ContextUsageEstimate{Tokens: total, UsageTokens: 0, TrailingTokens: total, LastUsageIndex: nil}
}

const (
	MinAnswerTokens          = 1024
	contextSafetyTokens      = 4096
	contextSafetyRatio       = 0.15
	minOutputWithRatioMargin = 32768
)

var DefaultThinkingBudgets = ThinkingBudgets{Minimal: 1024, Low: 2048, Medium: 8192, High: 16384}

func ClampMaxTokensToContext(model Model, tc TranscriptContext, maxTokens int) int {
	if maxTokens < 1 {
		maxTokens = 1
	}
	if model.ContextWindow <= 0 {
		return maxTokens
	}
	input := EstimateContextTokens(tc).Tokens
	margin := contextSafetyTokens
	if ratioMargin := int(float64(input)*contextSafetyRatio + 0.9999); ratioMargin > margin {
		margin = ratioMargin
	}
	room := model.ContextWindow - input - margin
	if room < minOutputWithRatioMargin {
		room = minInt(minOutputWithRatioMargin, model.ContextWindow-input-contextSafetyTokens)
	}
	return minInt(maxTokens, maxInt(1, room))
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func ResolveSamplingParams(model Model, level ThinkingLevel, requestParams map[string]any) map[string]any {
	effective := ClampThinkingLevel(model, level)
	thinkingParams := model.SamplingParamsByThinkingLevel[effective]
	if model.SamplingParams == nil && thinkingParams == nil && requestParams == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range model.SamplingParams {
		out[k] = v
	}
	for k, v := range thinkingParams {
		out[k] = v
	}
	for k, v := range requestParams {
		out[k] = v
	}
	return out
}

func ClampReasoning(effort ThinkingLevel) ThinkingLevel {
	if effort == ThinkingXHigh || effort == ThinkingMax {
		return ThinkingHigh
	}
	return effort
}

func ThinkingBudgetForLevel(level ThinkingLevel, custom ...ThinkingBudgets) int {
	b := DefaultThinkingBudgets
	if len(custom) > 0 {
		c := custom[0]
		if c.Minimal != 0 {
			b.Minimal = c.Minimal
		}
		if c.Low != 0 {
			b.Low = c.Low
		}
		if c.Medium != 0 {
			b.Medium = c.Medium
		}
		if c.High != 0 {
			b.High = c.High
		}
	}
	switch ClampReasoning(level) {
	case ThinkingMinimal:
		return b.Minimal
	case ThinkingLow:
		return b.Low
	case ThinkingMedium:
		return b.Medium
	default:
		return b.High
	}
}

func ClampThinkingBudgetToAnswerRoom(thinkingBudget, ceiling int) int {
	return minInt(thinkingBudget, maxInt(0, ceiling-MinAnswerTokens))
}

func AdjustMaxTokensForThinking(baseMaxTokens int, modelMaxTokens int, level ThinkingLevel, custom ...ThinkingBudgets) (int, int) {
	budget := ThinkingBudgetForLevel(level, custom...)
	maxTokens := modelMaxTokens
	if baseMaxTokens > 0 {
		maxTokens = minInt(baseMaxTokens+budget, modelMaxTokens)
	}
	if maxTokens <= budget {
		budget = ClampThinkingBudgetToAnswerRoom(budget, maxTokens)
	}
	return maxTokens, budget
}

func GetPromptCacheTTL(model Model, options *SimpleStreamOptions) (time.Duration, bool) {
	retention := CacheRetentionShort
	if options != nil {
		if options.CacheRetention != "" {
			retention = options.CacheRetention
		} else if v := options.Env["PI_CACHE_RETENTION"]; v == "long" {
			retention = CacheRetentionLong
		} else if v := options.Env["PI_CACHE_RETENTION"]; v == "" && os.Getenv("PI_CACHE_RETENTION") == "long" {
			retention = CacheRetentionLong
		}
	} else if os.Getenv("PI_CACHE_RETENTION") == "long" {
		retention = CacheRetentionLong
	}
	if retention == CacheRetentionNone || model.PromptCache == nil {
		return 0, false
	}
	var seconds float64
	if retention == CacheRetentionLong {
		seconds = model.PromptCache.Long
	} else {
		seconds = model.PromptCache.Short
	}
	if seconds <= 0 {
		return 0, false
	}
	return time.Duration(seconds * float64(time.Second)), true
}

var overflowPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)prompt (?:is )?too long`),
	regexp.MustCompile(`(?i)prompt exceeds max length`),
	regexp.MustCompile(`(?i)\brequest_too_large\b`),
	regexp.MustCompile(`(?i)decoded body exceeds \d+ bytes`),
	regexp.MustCompile(`(?i)input is too long for requested model`),
	regexp.MustCompile(`(?i)exceeds the context window`),
	regexp.MustCompile(`(?i)exceeds (?:the )?(?:model'?s )?maximum context length(?: of [\d,]+ tokens?|\s*\([\d,]+\))`),
	regexp.MustCompile(`(?i)context window exceeded`),
	regexp.MustCompile(`(?i)input token count.*exceeds the maximum`),
	regexp.MustCompile(`(?i)maximum prompt length is \d+`),
	regexp.MustCompile(`(?i)reduce the length of the messages`),
	regexp.MustCompile(`(?i)maximum context length is \d+ tokens`),
	regexp.MustCompile(`(?i)exceeds (?:the )?maximum allowed input length of [\d,]+ tokens?`),
	regexp.MustCompile(`(?i)input \(\d+ tokens\) is longer than the model'?s context length \(\d+ tokens\)`),
	regexp.MustCompile(`(?i)exceeds the limit of \d+`),
	regexp.MustCompile(`(?i)exceeds the available context size`),
	regexp.MustCompile(`(?i)greater than the context length`),
	regexp.MustCompile(`(?i)context window exceeds limit`),
	regexp.MustCompile(`(?i)exceeded model token limit`),
	regexp.MustCompile(`(?i)too large for model with \d+ maximum context length`),
	regexp.MustCompile(`(?i)prompt has [\d,]+ tokens?, but the configured context size is [\d,]+ tokens?`),
	regexp.MustCompile(`(?i)model_context_window_exceeded`),
	regexp.MustCompile(`(?i)prompt too long; exceeded (?:max )?context length`),
	regexp.MustCompile(`(?i)range of input length should be`),
	regexp.MustCompile(`(?i)context[_ ]length[_ ]exceeded`),
	regexp.MustCompile(`(?i)too many tokens`),
	regexp.MustCompile(`(?i)token limit exceeded`),
	regexp.MustCompile(`(?i)^(?:[\w -]+ API error \(413\):|413(?:\s|:|$))`),
	regexp.MustCompile(`(?i)^model context length exceeded$`),
}

var nonOverflowPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^(?:Throttling error|Service unavailable):`),
	regexp.MustCompile(`(?i)rate limit`),
	regexp.MustCompile(`(?i)too many requests`),
}

var cerebrasBodylessOverflow = regexp.MustCompile(`(?i)^4(?:00|13)\s*(?:status code)?\s*\(no body\)`)

func IsContextOverflow(message AssistantMessage, contextWindow ...int) bool {
	if message.StopReason == StopError && message.ErrorMessage != "" {
		nonOverflow := false
		for _, p := range nonOverflowPatterns {
			if p.MatchString(message.ErrorMessage) {
				nonOverflow = true
				break
			}
		}
		if !nonOverflow {
			for _, p := range overflowPatterns {
				if p.MatchString(message.ErrorMessage) {
					return true
				}
			}
			if message.Provider == "cerebras" && cerebrasBodylessOverflow.MatchString(message.ErrorMessage) {
				return true
			}
		}
	}
	cw := 0
	if len(contextWindow) > 0 {
		cw = contextWindow[0]
	}
	cacheRead := message.Usage.CacheRead
	if cacheRead == 0 {
		cacheRead = message.Usage.CachedInput
	}
	if cw > 0 && message.StopReason == StopStop {
		if message.Usage.Input+cacheRead > cw {
			return true
		}
	}
	if cw > 0 && message.StopReason == StopLength && message.Usage.Output == 0 {
		if float64(message.Usage.Input+cacheRead) >= float64(cw)*0.99 {
			return true
		}
	}
	return false
}

func IsRecoverableLength(message AssistantMessage, desiredMaxOutput int) bool {
	return message.StopReason == StopLength && desiredMaxOutput > 0 && message.Usage.Output < desiredMaxOutput
}

func GetOverflowPatterns() []*regexp.Regexp {
	return append([]*regexp.Regexp(nil), overflowPatterns...)
}
