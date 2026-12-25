package durable

import "encoding/json"

// EventKind enumerates wire values without preventing forwards-compatible decoding.
type EventKind string

const (
	SessionCreated     EventKind = "session.created"
	SessionUpdated     EventKind = "session.updated"
	SessionForked      EventKind = "session.forked"
	SubmissionAccepted EventKind = "submission.accepted"
	SubmissionQueued   EventKind = "submission.queued"
	SubmissionSteered  EventKind = "submission.steered"
	RunStarted         EventKind = "run.started"
	RunCompleted       EventKind = "run.completed"
	RunFailed          EventKind = "run.failed"
	RunCancelled       EventKind = "run.cancelled"
	MessageStarted     EventKind = "message.started"
	MessageDelta       EventKind = "message.delta"
	MessageCompleted   EventKind = "message.completed"
	ThinkingStarted    EventKind = "thinking.started"
	ThinkingDelta      EventKind = "thinking.delta"
	ThinkingCompleted  EventKind = "thinking.completed"
	ToolRequested      EventKind = "tool.requested"
	ToolStarted        EventKind = "tool.started"
	ToolOutput         EventKind = "tool.output"
	ToolFailed         EventKind = "tool.failed"
	ToolCompleted      EventKind = "tool.completed"
	ToolUnknown        EventKind = "tool.unknown"
	ToolVerified       EventKind = "tool.verified"
	ApprovalRequested  EventKind = "approval.requested"
	ApprovalResolved   EventKind = "approval.resolved"
	TaskCreated        EventKind = "task.created"
	TaskUpdated        EventKind = "task.updated"
	TaskCompleted      EventKind = "task.completed"
	TaskRetrying       EventKind = "task.retrying"
	TaskRecovered      EventKind = "task.recovered"
	ChildStarted       EventKind = "child.started"
	ChildCompleted     EventKind = "child.completed"
	UsageUpdated       EventKind = "usage.updated"
	ContextCompacted   EventKind = "context.compacted"
	PlanUpdated        EventKind = "plan.updated"
	WorktreeCreated    EventKind = "worktree.created"
	WorktreeCleaned    EventKind = "worktree.cleaned"
	VerifyStarted      EventKind = "verify.started"
	VerifyVerdict      EventKind = "verify.verdict"
	DeliveryReady      EventKind = "delivery.ready"
	DeliveryShipped    EventKind = "delivery.shipped"
)

func (e Event) Kind() EventKind         { return EventKind(e.Type) }
func (e Event) Decode(target any) error { return json.Unmarshal([]byte(e.Data), target) }
