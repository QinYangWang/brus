# Bug Fix Playbook

1. Follow `@skills/investigate/SKILL.md`: reproduce the failure first and identify the exact root cause.
2. Call `update_plan` with the root-cause hypothesis, regression test, fix, and verification `exit_criteria`.
3. Add a focused regression test that fails on the current code before editing production logic.
4. Apply the smallest root-cause fix — avoid surface guards or special cases that mask the bug.
5. Confirm the regression test and affected package suites pass offline.
6. Run `@skills/deslop/SKILL.md` on the diff.
7. Run `delegate` with `role: "verifier"` (`@skills/verify/SKILL.md`) to independently prove the fix holds.
8. Proceed to `@skills/brus-ship/playbooks/shipping.md`.
