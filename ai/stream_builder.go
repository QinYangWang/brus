package ai

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

type assistantStreamBuilder struct {
	mu        sync.Mutex
	model     Model
	stream    *AssistantEventStream
	out       AssistantMessage
	started   bool
	finished  bool
	openKind  string
	openIndex int
	ended     map[int]bool
	toolRaw   map[int]*strings.Builder
}

func newAssistantStreamBuilder(model Model, api API) *assistantStreamBuilder {
	if api == "" {
		api = model.API
	}
	return &assistantStreamBuilder{
		model:  model,
		stream: NewAssistantEventStream(),
		out: AssistantMessage{
			Role:       "assistant",
			Content:    []ContentBlock{},
			API:        api,
			Provider:   model.Provider,
			Model:      model.ID,
			StopReason: StopPending,
			Timestamp:  time.Now().UnixMilli(),
		},
		ended:   map[int]bool{},
		toolRaw: map[int]*strings.Builder{},
	}
}

func (b *assistantStreamBuilder) partialLocked() *AssistantMessage {
	p := cloneAssistantMessage(b.out)
	return &p
}

func (b *assistantStreamBuilder) start() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.started || b.finished {
		return
	}
	b.started = true
	b.stream.Push(StreamEvent{Type: EventStart, Partial: b.partialLocked()})
}

func (b *assistantStreamBuilder) emitLocked(ev StreamEvent) {
	if ev.Partial == nil && ev.Type != EventDone && ev.Type != EventError {
		ev.Partial = b.partialLocked()
	}
	b.stream.Push(ev)
}

func (b *assistantStreamBuilder) closeCurrentLocked() {
	if b.openKind == "" {
		return
	}
	idx := b.openIndex
	kind := b.openKind
	b.openKind, b.openIndex = "", -1
	if b.ended[idx] {
		return
	}
	b.ended[idx] = true
	if kind == "text" {
		if tx, ok := asText(b.out.Content[idx]); ok {
			b.emitLocked(StreamEvent{Type: EventTextEnd, ContentIndex: idx, Content: tx.Text})
		}
	} else if kind == "thinking" {
		if th, ok := asThinking(b.out.Content[idx]); ok {
			b.emitLocked(StreamEvent{Type: EventThinkingEnd, ContentIndex: idx, Content: th.Thinking})
		}
	}
}

func (b *assistantStreamBuilder) closeAllBlocksLocked() {
	b.closeCurrentLocked()
	var pending []int
	for i, block := range b.out.Content {
		if b.ended[i] {
			continue
		}
		switch block.BlockType() {
		case "text", "thinking":
			pending = append(pending, i)
		}
	}
	sort.Ints(pending)
	for _, idx := range pending {
		b.ended[idx] = true
		switch v := b.out.Content[idx].(type) {
		case *TextContent:
			b.emitLocked(StreamEvent{Type: EventTextEnd, ContentIndex: idx, Content: v.Text})
		case *ThinkingContent:
			b.emitLocked(StreamEvent{Type: EventThinkingEnd, ContentIndex: idx, Content: v.Thinking})
		}
	}
}

func (b *assistantStreamBuilder) textDelta(delta, signature string) {
	if delta == "" && signature == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished {
		return
	}
	if b.openKind != "text" {
		b.closeCurrentLocked()
		b.out.Content = append(b.out.Content, &TextContent{Type: "text"})
		b.openKind, b.openIndex = "text", len(b.out.Content)-1
		b.emitLocked(StreamEvent{Type: EventTextStart, ContentIndex: b.openIndex})
	}
	block := b.out.Content[b.openIndex].(*TextContent)
	block.Text += delta
	if signature != "" {
		block.TextSignature = signature
	}
	if delta != "" || signature != "" {
		b.emitLocked(StreamEvent{Type: EventTextDelta, ContentIndex: b.openIndex, Delta: delta})
	}
}

func (b *assistantStreamBuilder) thinkingDelta(delta, signature string) {
	if delta == "" && signature == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished {
		return
	}
	if b.openKind != "thinking" {
		b.closeCurrentLocked()
		b.out.Content = append(b.out.Content, &ThinkingContent{Type: "thinking"})
		b.openKind, b.openIndex = "thinking", len(b.out.Content)-1
		b.emitLocked(StreamEvent{Type: EventThinkingStart, ContentIndex: b.openIndex})
	}
	block := b.out.Content[b.openIndex].(*ThinkingContent)
	block.Thinking += delta
	if signature != "" {
		block.ThinkingSignature = signature
	}
	b.emitLocked(StreamEvent{Type: EventThinkingDelta, ContentIndex: b.openIndex, Delta: delta})
}

func (b *assistantStreamBuilder) addTextBlock() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.out.Content = append(b.out.Content, &TextContent{Type: "text"})
	idx := len(b.out.Content) - 1
	b.emitLocked(StreamEvent{Type: EventTextStart, ContentIndex: idx})
	return idx
}

func (b *assistantStreamBuilder) addThinkingBlock(redacted bool) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.out.Content = append(b.out.Content, &ThinkingContent{Type: "thinking", Redacted: redacted})
	idx := len(b.out.Content) - 1
	b.emitLocked(StreamEvent{Type: EventThinkingStart, ContentIndex: idx})
	return idx
}

func (b *assistantStreamBuilder) textBlockDelta(idx int, delta, signature string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished || idx < 0 || idx >= len(b.out.Content) {
		return
	}
	block, ok := b.out.Content[idx].(*TextContent)
	if !ok {
		return
	}
	block.Text += delta
	if signature != "" {
		block.TextSignature = signature
	}
	b.emitLocked(StreamEvent{Type: EventTextDelta, ContentIndex: idx, Delta: delta})
}

func (b *assistantStreamBuilder) thinkingBlockDelta(idx int, delta, signature string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished || idx < 0 || idx >= len(b.out.Content) {
		return
	}
	block, ok := b.out.Content[idx].(*ThinkingContent)
	if !ok {
		return
	}
	block.Thinking += delta
	if signature != "" {
		block.ThinkingSignature += signature
	}
	b.emitLocked(StreamEvent{Type: EventThinkingDelta, ContentIndex: idx, Delta: delta})
}

func (b *assistantStreamBuilder) endTextBlock(idx int, finalText, signature string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if idx < 0 || idx >= len(b.out.Content) {
		return
	}
	if block, ok := b.out.Content[idx].(*TextContent); ok {
		if finalText != "" {
			block.Text = finalText
		}
		if signature != "" {
			block.TextSignature = signature
		}
		if !b.ended[idx] {
			b.ended[idx] = true
			b.emitLocked(StreamEvent{Type: EventTextEnd, ContentIndex: idx, Content: block.Text})
		}
	}
}

func (b *assistantStreamBuilder) endThinkingBlock(idx int, finalText, signature string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if idx < 0 || idx >= len(b.out.Content) {
		return
	}
	if block, ok := b.out.Content[idx].(*ThinkingContent); ok {
		if finalText != "" {
			block.Thinking = finalText
		}
		if signature != "" {
			block.ThinkingSignature = signature
		}
		if !b.ended[idx] {
			b.ended[idx] = true
			b.emitLocked(StreamEvent{Type: EventThinkingEnd, ContentIndex: idx, Content: block.Thinking})
		}
	}
}

func (b *assistantStreamBuilder) addImageBlock(im ImageContent) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closeCurrentLocked()
	im.Type = "image"
	b.out.Content = append(b.out.Content, &im)
}

func (b *assistantStreamBuilder) setThinkingSignature(idx int, sig string) {
	if sig == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if idx >= 0 && idx < len(b.out.Content) {
		if block, ok := b.out.Content[idx].(*ThinkingContent); ok {
			block.ThinkingSignature = sig
		}
	}
}

func (b *assistantStreamBuilder) setLastThinkingSignature(sig string) {
	if sig == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := len(b.out.Content) - 1; i >= 0; i-- {
		if block, ok := b.out.Content[i].(*ThinkingContent); ok {
			block.ThinkingSignature = sig
			return
		}
	}
}

func (b *assistantStreamBuilder) toolCallMeta(idx int, idDelta, nameDelta string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if idx < 0 || idx >= len(b.out.Content) {
		return
	}
	if tc, ok := b.out.Content[idx].(*ToolCall); ok {
		tc.ID += idDelta
		tc.Name += nameDelta
	}
}

func (b *assistantStreamBuilder) accumulatedTextThinking() (string, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var text, thinking strings.Builder
	for _, block := range b.out.Content {
		if tx, ok := asText(block); ok {
			text.WriteString(tx.Text)
		} else if th, ok := asThinking(block); ok {
			thinking.WriteString(th.Thinking)
		}
	}
	return text.String(), thinking.String()
}

func (b *assistantStreamBuilder) addToolCall(tc ToolCall) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closeCurrentLocked()
	if tc.Type == "" {
		tc.Type = "toolCall"
	}
	if tc.Arguments == nil {
		tc.Arguments = map[string]any{}
	}
	b.out.Content = append(b.out.Content, &tc)
	idx := len(b.out.Content) - 1
	b.toolRaw[idx] = &strings.Builder{}
	b.emitLocked(StreamEvent{Type: EventToolCallStart, ContentIndex: idx})
	return idx
}

func (b *assistantStreamBuilder) toolCallDelta(idx int, delta string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished || delta == "" || idx < 0 || idx >= len(b.out.Content) {
		return
	}
	tc, ok := b.out.Content[idx].(*ToolCall)
	if !ok {
		return
	}
	raw := b.toolRaw[idx]
	raw.WriteString(delta)
	tc.Arguments = ParseStreamingJSON(raw.String())
	b.emitLocked(StreamEvent{Type: EventToolCallDelta, ContentIndex: idx, Delta: delta})
}

func (b *assistantStreamBuilder) toolCallReplaceArgs(idx int, full string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if idx < 0 || idx >= len(b.out.Content) {
		return
	}
	tc, ok := b.out.Content[idx].(*ToolCall)
	if !ok {
		return
	}
	raw := b.toolRaw[idx]
	cur := raw.String()
	delta := ""
	if strings.HasPrefix(full, cur) {
		delta = full[len(cur):]
		raw.WriteString(delta)
	} else if full != cur {
		raw.Reset()
		raw.WriteString(full)
		delta = full
	}
	tc.Arguments = ParseStreamingJSON(full)
	if delta != "" {
		b.emitLocked(StreamEvent{Type: EventToolCallDelta, ContentIndex: idx, Delta: delta})
	}
}

func (b *assistantStreamBuilder) endToolCall(idx int, final ToolCall) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended[idx] || idx < 0 || idx >= len(b.out.Content) {
		return
	}
	if _, ok := b.out.Content[idx].(*ToolCall); !ok {
		return
	}
	prev := b.out.Content[idx].(*ToolCall)
	if final.ID == "" {
		final.ID = prev.ID
	}
	if final.Name == "" {
		final.Name = prev.Name
	}
	raw := b.toolRaw[idx].String()
	parsed := ParseToolCallArguments(raw)
	if strings.TrimSpace(raw) == "" {
		if prev.Arguments != nil {
			final.Arguments = cloneJSONMap(prev.Arguments)
			final.ArgumentsError = prev.ArgumentsError
		} else if final.Arguments == nil {
			final.Arguments = map[string]any{}
		}
	} else {
		final.Arguments = parsed.Arguments
		final.ArgumentsError = parsed.ArgumentsError
	}
	final.Type = "toolCall"
	b.out.Content[idx] = &final
	b.ended[idx] = true
	tcCopy := final
	b.emitLocked(StreamEvent{Type: EventToolCallEnd, ContentIndex: idx, ToolCall: &tcCopy})
}

func (b *assistantStreamBuilder) emitWholeToolCall(tc ToolCall) {
	if tc.Arguments == nil {
		tc.Arguments = map[string]any{}
	}
	rawBytes, _ := json.Marshal(tc.Arguments)
	raw := string(rawBytes)
	idx := b.addToolCall(tc)
	b.toolCallDelta(idx, raw)
	b.endToolCall(idx, tc)
}

func (b *assistantStreamBuilder) updateUsage(u Usage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if u.CacheRead == 0 {
		u.CacheRead = u.CachedInput
	}
	CalculateCost(b.model, &u)
	if b.model.Cost.Input == 0 && b.model.Cost.Output == 0 && b.model.Cost.CacheRead == 0 && u.CostUSD > 0 {
		u.Cost.Total = u.CostUSD
		u.Cost.TotalFromProvider = true
		u.CostUSD = u.Cost.Total
	}
	b.out.Usage = u
}

func (b *assistantStreamBuilder) setResponseID(id string) {
	if id == "" {
		return
	}
	b.mu.Lock()
	if b.out.ResponseID == "" {
		b.out.ResponseID = id
	}
	b.mu.Unlock()
}

func (b *assistantStreamBuilder) setProviderModel(id string) {
	if id == "" {
		return
	}
	b.mu.Lock()
	b.out.ResponseModel = id
	b.mu.Unlock()
}

func (b *assistantStreamBuilder) hasToolCallsLocked() bool {
	for _, block := range b.out.Content {
		if block != nil && block.BlockType() == "toolCall" {
			return true
		}
	}
	return false
}

func (b *assistantStreamBuilder) done(reason StopReason, rawReason string) AssistantMessage {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished {
		return cloneAssistantMessage(b.out)
	}
	b.closeAllBlocksLocked()
	if reason == "" || reason == StopPending {
		reason = StopStop
	}
	if reason == StopStop && b.hasToolCallsLocked() {
		reason = StopToolUse
	}
	b.out.StopReason = reason
	if rawReason != "" {
		b.out.RawStopReason = rawReason
	}
	CalculateCost(b.model, &b.out.Usage)
	b.finished = true
	final := cloneAssistantMessage(b.out)
	msgCopy := final.Clone()
	b.stream.Push(StreamEvent{Type: EventDone, Reason: reason, Message: &msgCopy})
	return final
}

func (b *assistantStreamBuilder) fail(err error) AssistantMessage {
	if err == nil {
		err = errors.New("model stream failed")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished {
		return cloneAssistantMessage(b.out)
	}
	reason := StopError
	msg := err.Error()
	if errors.Is(err, context.Canceled) {
		reason = StopAborted
		msg = "Request was aborted"
	}
	b.out.StopReason = reason
	b.out.ErrorMessage = msg
	b.finished = true
	final := cloneAssistantMessage(b.out)
	errCopy := final.Clone()
	b.stream.Push(StreamEvent{Type: EventError, Reason: reason, Error: &errCopy, Err: err})
	return final
}
