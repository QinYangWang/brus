# Events

Each event carries `Sequence`, `Session`, `Run`, `Task`, `Type`, and `Data`. Sequences increase monotonically across the database (per-session streams may have gaps). `Snapshot` returns a consistent `Sequence`; subsequent reads fetch events strictly greater than that cursor. Pages return up to 64 events so slow clients can catch up safely.

- Lifecycle: `session.created`, `submission.accepted`, `run.started`, `run.completed`, `run.failed`, `run.cancelled`.
- Output & usage: `message.started` begins or resets a draft, `message.delta` appends text, and `message.completed` finalizes the snapshot. `usage.updated` reports cumulative token counts. Deltas are coalesced every 60 ms or 4,096 bytes and flushed at completion.
- Tasks & tools: `task.created`, `task.completed`, `task.recovered`, `tool.requested`, `tool.started`, `tool.completed`, `tool.failed`, `tool.unknown`, `tool.verified`. `tool.failed` is also recorded for each call skipped because a model response hit the output token limit (`length`).
- Approvals & questions: `approval.requested` carries the call JSON; `approval.resolved` carries the boolean decision text; `tool.judged` carries `agent.ToolGateResult` JSON (`decision`, `risk`, `reason`, `source`); `question.asked` carries the `ask_user` arguments JSON; `question.answered` carries the submitted answer string. Approval and question IDs equal the task ID.

`session.updated` commits before run termination events. `session.forked` records the source session ID. `submission.queued` and `submission.steered` distinguish queued vs. mid-run steering submissions. `task.updated`, `task.retrying`, `child.started`, and `child.completed` record retries and delegation. `tool.output` streams incremental tool output. `thinking.started`, `thinking.delta`, and `thinking.completed` carry public reasoning summaries. In Go, use `Event.Kind()` for typed comparisons and `Event.Decode` for JSON payloads.
