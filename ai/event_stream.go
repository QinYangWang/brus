package ai

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

const (
	EventStart         = "start"
	EventTextStart     = "text_start"
	EventTextDelta     = "text_delta"
	EventTextEnd       = "text_end"
	EventThinkingStart = "thinking_start"
	EventThinkingDelta = "thinking_delta"
	EventThinkingEnd   = "thinking_end"
	EventToolCallStart = "toolcall_start"
	EventToolCallDelta = "toolcall_delta"
	EventToolCallEnd   = "toolcall_end"
	EventDone          = "done"
	EventError         = "error"
)

type StreamEvent struct {
	Type         string            `json:"type"`
	ContentIndex int               `json:"contentIndex,omitempty"`
	Delta        string            `json:"delta,omitempty"`
	Content      string            `json:"content,omitempty"`
	ToolCall     *ToolCall         `json:"toolCall,omitempty"`
	Partial      *AssistantMessage `json:"partial,omitempty"`
	Reason       StopReason        `json:"reason,omitempty"`
	Message      *AssistantMessage `json:"message,omitempty"`
	Error        *AssistantMessage `json:"error,omitempty"`
	Err          error             `json:"-"`
}

type AssistantMessageEvent = StreamEvent

type EventStream[T any, R any] struct {
	mu         sync.Mutex
	queue      []T
	notify     chan struct{}
	finalCh    chan struct{}
	done       bool
	final      R
	finalSet   bool
	endErr     error
	isComplete func(T) bool
	extract    func(T) (R, error)
}

func NewEventStream[T any, R any](isComplete func(T) bool, extract func(T) (R, error)) *EventStream[T, R] {
	return &EventStream[T, R]{
		notify:     make(chan struct{}, 1),
		finalCh:    make(chan struct{}),
		isComplete: isComplete,
		extract:    extract,
	}
}

func (s *EventStream[T, R]) signalLocked() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *EventStream[T, R]) finishLocked(final R, hasFinal bool, err error) {
	if s.done {
		return
	}
	s.done = true
	if hasFinal {
		s.final = final
		s.finalSet = true
	}
	if err != nil {
		s.endErr = err
	}
	close(s.finalCh)
	s.signalLocked()
}

func (s *EventStream[T, R]) Push(event T) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	s.queue = append(s.queue, event)
	if s.isComplete != nil && s.isComplete(event) {
		var zero R
		final := zero
		hasFinal := false
		var err error
		if s.extract != nil {
			v, e := s.extract(event)
			final = v
			if e == nil {
				hasFinal = true
			} else {
				hasFinal = true
				err = e
			}
		}
		s.finishLocked(final, hasFinal, err)
		return
	}
	s.signalLocked()
}

func (s *EventStream[T, R]) End(result ...R) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var final R
	hasFinal := false
	if len(result) > 0 {
		final, hasFinal = result[0], true
	}
	s.finishLocked(final, hasFinal, nil)
}

func (s *EventStream[T, R]) Next(ctx context.Context) (T, error) {
	var zero T
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		s.mu.Lock()
		if len(s.queue) > 0 {
			ev := s.queue[0]
			s.queue[0] = zero
			s.queue = s.queue[1:]
			s.mu.Unlock()
			return ev, nil
		}
		if s.done {
			s.mu.Unlock()
			return zero, io.EOF
		}
		notify := s.notify
		s.mu.Unlock()
		select {
		case <-notify:
		case <-ctx.Done():
			return zero, ctx.Err()
		}
	}
}

func (s *EventStream[T, R]) Events(ctx context.Context) <-chan T {
	ch := make(chan T)
	go func() {
		defer close(ch)
		for {
			ev, err := s.Next(ctx)
			if err != nil {
				return
			}
			select {
			case ch <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

func (s *EventStream[T, R]) Result(ctx ...context.Context) (R, error) {
	var zero R
	c := context.Background()
	if len(ctx) > 0 && ctx[0] != nil {
		c = ctx[0]
	}
	select {
	case <-s.finalCh:
	case <-c.Done():
		return zero, c.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.endErr != nil {
		return s.final, s.endErr
	}
	if !s.finalSet {
		return zero, io.ErrUnexpectedEOF
	}
	return s.final, nil
}

type AssistantEventStream struct {
	core        *EventStream[StreamEvent, AssistantMessage]
	startedAt   time.Time
	startedMS   int64
	mu          sync.Mutex
	lastPartial *AssistantMessage
}

type AssistantMessageEventStream = AssistantEventStream

func NewAssistantEventStream() *AssistantEventStream {
	s := &AssistantEventStream{
		startedAt: time.Now(),
		startedMS: time.Now().UnixMilli(),
	}
	s.core = NewEventStream(func(ev StreamEvent) bool {
		return ev.Type == EventDone || ev.Type == EventError
	}, func(ev StreamEvent) (AssistantMessage, error) {
		if ev.Type == EventDone && ev.Message != nil {
			return *ev.Message, nil
		}
		if ev.Type == EventError {
			msg := AssistantMessage{Role: "assistant", StopReason: ev.Reason, ErrorMessage: "model stream error"}
			if ev.Reason == "" {
				msg.StopReason = StopError
			}
			if ev.Error != nil {
				msg = *ev.Error
			}
			if ev.Err != nil {
				return msg, ev.Err
			}
			if msg.ErrorMessage != "" {
				return msg, errors.New(msg.ErrorMessage)
			}
			if msg.StopReason == StopAborted {
				return msg, context.Canceled
			}
			return msg, errors.New("model stream error")
		}
		return AssistantMessage{}, io.ErrUnexpectedEOF
	})
	return s
}

func NewImmediateAssistantStream(msg AssistantMessage, err error) *AssistantEventStream {
	s := NewAssistantEventStream()
	if err == nil {
		if msg.StopReason == "" || msg.StopReason == StopPending {
			msg.StopReason = StopStop
		}
		s.Push(StreamEvent{Type: EventDone, Reason: msg.StopReason, Message: &msg})
		return s
	}
	reason := msg.StopReason
	if reason == "" || reason == StopPending {
		reason = StopError
		if errors.Is(err, context.Canceled) {
			reason = StopAborted
		}
	}
	msg.StopReason = reason
	if msg.ErrorMessage == "" {
		msg.ErrorMessage = err.Error()
	}
	s.Push(StreamEvent{Type: EventError, Reason: reason, Error: &msg, Err: err})
	return s
}

func (s *AssistantEventStream) timeMessage(m *AssistantMessage) {
	if m == nil || m.DurationMS != nil || m.Timestamp < s.startedMS {
		return
	}
	ms := time.Since(s.startedAt).Milliseconds()
	if ms < 0 {
		ms = 0
	}
	m.DurationMS = &ms
}

func (s *AssistantEventStream) Push(ev StreamEvent) {
	if ev.Partial != nil {
		p := cloneAssistantMessage(*ev.Partial)
		ev.Partial = &p
	}
	if ev.Message != nil {
		m := cloneAssistantMessage(*ev.Message)
		ev.Message = &m
	}
	if ev.Error != nil {
		m := cloneAssistantMessage(*ev.Error)
		ev.Error = &m
	}
	if ev.ToolCall != nil {
		tc := *ev.ToolCall
		tc.Arguments = cloneJSONMap(ev.ToolCall.Arguments)
		ev.ToolCall = &tc
	}
	s.mu.Lock()
	if ev.Partial != nil {
		p := cloneAssistantMessage(*ev.Partial)
		s.lastPartial = &p
	}
	s.mu.Unlock()
	if ev.Type == EventDone && ev.Message != nil {
		s.timeMessage(ev.Message)
	}
	if ev.Type == EventError && ev.Error != nil {
		s.timeMessage(ev.Error)
		if ev.Err == nil {
			if ev.Error.ErrorMessage != "" {
				ev.Err = errors.New(ev.Error.ErrorMessage)
			} else if ev.Error.StopReason == StopAborted {
				ev.Err = context.Canceled
			}
		}
	}
	s.core.Push(ev)
}

func (s *AssistantEventStream) End(result ...AssistantMessage) {
	s.mu.Lock()
	if len(result) == 0 && s.lastPartial != nil {
		result = append(result, *s.lastPartial)
	}
	s.mu.Unlock()
	if len(result) > 0 {
		s.timeMessage(&result[0])
		s.core.End(result[0])
		return
	}
	s.core.End()
}

func (s *AssistantEventStream) Next(ctx context.Context) (StreamEvent, error) {
	return s.core.Next(ctx)
}

func (s *AssistantEventStream) Events(ctx context.Context) <-chan StreamEvent {
	return s.core.Events(ctx)
}

func (s *AssistantEventStream) Result(ctx ...context.Context) (AssistantMessage, error) {
	return s.core.Result(ctx...)
}

func (m AssistantMessage) Clone() AssistantMessage {
	return cloneAssistantMessage(m)
}

func cloneAssistantMessage(m AssistantMessage) AssistantMessage {
	out := m
	out.Content = make([]ContentBlock, 0, len(m.Content))
	for _, b := range m.Content {
		if cb := canonicalBlock(b); cb != nil {
			out.Content = append(out.Content, cb)
		}
	}
	if out.Content == nil {
		out.Content = []ContentBlock{}
	}
	if m.Deferred != nil {
		d := *m.Deferred
		out.Deferred = &d
	}
	if m.EndTurn != nil {
		v := *m.EndTurn
		out.EndTurn = &v
	}
	if m.DurationMS != nil {
		v := *m.DurationMS
		out.DurationMS = &v
	}
	if m.Usage.Reasoning != nil {
		v := *m.Usage.Reasoning
		out.Usage.Reasoning = &v
	}
	if m.Usage.ImageOutput != nil {
		v := *m.Usage.ImageOutput
		out.Usage.ImageOutput = &v
	}
	return out
}

func streamErrorMessage(model Model, err error, aborted bool) AssistantMessage {
	reason := StopError
	if aborted || errors.Is(err, context.Canceled) {
		reason = StopAborted
	}
	return AssistantMessage{
		Role:         "assistant",
		Content:      []ContentBlock{},
		API:          model.API,
		Provider:     model.Provider,
		Model:        model.ID,
		Usage:        Usage{},
		StopReason:   reason,
		ErrorMessage: err.Error(),
		Timestamp:    time.Now().UnixMilli(),
	}
}
