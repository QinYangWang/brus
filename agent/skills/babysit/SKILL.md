---
name: babysit
description: Monitor PR CI checks and review comments, fix failures, re-verify, and reschedule checks until merge-ready.
---

# Babysit

1. Call `ship_ci_status` to check normalized `ci_state`, `failed_checks`, mergeability, and review feedback via local `gh` CLI.
2. If `ci_state == "pending"`, call `ship_babysit` to schedule the next polling wakeup and exit cleanly.
3. If `ci_state == "failing"`, call `ship_ci_logs` (using `failed_checks[].run_id` when available) to inspect failed CI output; fix root cause, run tests, obtain a fresh `role: "verifier"` PASS verdict, commit with `ship_commit`, push via `ship_pr`, and re-schedule `ship_babysit`.
4. If review comments request valid fixes, address them minimally and re-verify.
5. If `ci_state == "passing"` (or `"none"` with no blocking checks), `mergeable != "CONFLICTING"`, and no requested changes, call `ship_merge` (never `--admin`).
6. If blocked by external infrastructure, missing `gh auth login`, or merge conflicts needing human judgment, report clearly and stop without force-pushing.
