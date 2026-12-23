# Crash Recovery

`pending` tasks wait for scheduling; `waiting` tasks preserve pending approvals across restarts. Interrupted `safe` tasks are re-queued when `attempt < 3` (model calls may be billed again). `preparing` tasks regenerate their change preview.

Interrupted `verify` writes and `never` actions (such as `shell`, `mcp_*`, and `computer_action`) transition to `unknown`. For file writes, if on-disk content matches the persisted proposal byte-for-byte, the outcome is automatically confirmed; otherwise an operator must inspect the result and either approve (confirming it took effect) or deny (cancelling). Neither case auto-replays external side effects. Cancellation cannot undo effects that already happened.

On storage errors, inspect disk health and free space before restarting. Recovery tests cover both injected post-claim database state (`TestInterrupted`, `TestComputerActionNeverPolicyRecoversToUnknown`) and real child-process termination (`TestRealCrash`, which fails if a replaced file is written a second time on restart).
