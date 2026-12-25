# Babysit Playbook

1. Call `ship_ci_status` to inspect current PR checks, mergeability, and review decisions via local `gh` CLI.
2. Act on the normalized `ci_state` and review status:
   - `ci_state == "failing"`: call `ship_ci_logs` (pass the failing check's `run_id` if present), diagnose root cause, fix, re-run tests, obtain a fresh `role: "verifier"` PASS verdict, commit with `ship_commit`, push via `ship_pr`, and schedule `ship_babysit`.
   - `review_decision == "CHANGES_REQUESTED"` or valid review comments: address minimally, re-verify, commit, push, and schedule `ship_babysit`.
   - `ci_state == "pending"`: call `ship_babysit` (e.g., 180–300s) and exit cleanly to wait for the next wakeup.
   - `ci_state == "passing"` (or `"none"` with no required checks) and `mergeable != "CONFLICTING"` and no requested changes: call `ship_merge` to complete the autopilot delivery.
   - External infra/auth failure (`gh auth login` needed) or merge conflict requiring human input: report the exact blocker clearly and stop.
3. Never force-push, pass `--admin`, or bypass failing required checks.
