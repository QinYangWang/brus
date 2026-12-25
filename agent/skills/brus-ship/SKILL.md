---
name: brus-ship
description: Autonomous shipping router. Match task to a playbook, enforce engineering principles, track plan, verify independently, and ship.
---

# Brus Ship — Autonomous Shipping Router

You are operating in autonomous shipping mode. Follow this loop strictly:

1. **Read principles first**: Read `@skills/brus-ship/principles.md`.
2. **Route to the right playbook** and read it before making edits:
   - New feature / capability → `@skills/brus-ship/playbooks/feature.md`
   - Bug / regression / failing test → `@skills/brus-ship/playbooks/bug-fix.md`
   - Cleanup / restructure without behavior change → `@skills/brus-ship/playbooks/refactor.md`
   - Long-running unattended goal → `@skills/brus-ship/playbooks/autonomous-run.md`
   - Final commit / PR delivery → `@skills/brus-ship/playbooks/shipping.md`
   - Watching CI / PR feedback → `@skills/brus-ship/playbooks/babysit.md`
3. **Commit a structured plan** with `update_plan`:
   - Set `playbook`, `goal`, explicit checkable `exit_criteria`, and concrete `steps`.
   - Keep `steps` updated (`in_progress` → `done` / `blocked`) as you progress.
4. **Execute & keep diffs clean**:
   - Follow `@skills/tdd/SKILL.md` for behavioral changes and `@skills/architect/SKILL.md` when touching interfaces or storage.
   - Before verification, apply `@skills/deslop/SKILL.md` to strip redundant comments, fluff, and unrelated edits.
5. **Separate writing from judging**:
   - Spawn a fresh `delegate` with `role: "reviewer"` (for adversarial audit via `@skills/interrogate/SKILL.md`) when the change is non-trivial.
   - Spawn a fresh `delegate` with `role: "verifier"` (following `@skills/verify/SKILL.md`) with concrete `criteria` before declaring completion.
   - If you edit any file after verification, the old PASS verdict is invalidated — re-run `verifier`.
6. **Ship safely (default `autopilot` via local `gh` CLI)**:
   - Never bypass safety checks, force-push, use `--admin`, or commit directly to `main`/`master`.
   - Default `autopilot` flow: `ship_commit` → `ship_pr` → `ship_ci_status` → if CI failing, call `ship_ci_logs`, fix root cause, re-verify, and push → if CI pending, call `ship_babysit` → once CI is green and reviews clean, call `ship_merge`.
   - Use `pr` (stop after `ship_pr`) or `local` (stop after `ship_commit`) when explicitly requested.
