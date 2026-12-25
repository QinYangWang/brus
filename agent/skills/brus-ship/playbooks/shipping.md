# Shipping Playbook

1. Confirm all `update_plan` steps are `done` and `git status` / `git diff` contain only intended changes.
2. Confirm a fresh `role: "verifier"` PASS verdict matches the current code (any edit after verification invalidates the verdict).
3. Apply `@skills/deslop/SKILL.md`: ensure formatting, clean commit message, and zero secrets or temp files staged.
4. Never commit directly to `main` or `master`. Commit cleanly on the task branch using `ship_commit`.
5. Respect delivery autonomy (default `autopilot`):
   - `autopilot` (default): call `ship_pr` (local `gh` CLI, never force-push), check CI via `ship_ci_status`; if failing, inspect with `ship_ci_logs`, fix root cause, re-verify, and push; if pending, schedule `ship_babysit` and follow `@skills/babysit/SKILL.md`; once CI is green and reviews are clean, call `ship_merge`.
   - `pr`: call `ship_pr` with a concise summary and verification evidence, then stop.
   - `local`: stop after a clean task-branch commit and summarize branch, SHA, verification evidence, and merge readiness.
