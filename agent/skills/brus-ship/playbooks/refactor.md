# Refactor Playbook

1. Capture current behavior with passing baseline tests before moving code.
2. Map all callers and boundaries (`@skills/architect/SKILL.md`). Keep public contracts unchanged unless requested.
3. Call `update_plan` with incremental steps and invariant `exit_criteria`.
4. Refactor in small, reversible steps, running tests after each meaningful move.
5. Apply `@skills/deslop/SKILL.md` to eliminate leftover compatibility shims or dead code.
6. Run `delegate` with `role: "verifier"` (`@skills/verify/SKILL.md`) to prove behavior is preserved and diff is clean.
7. Proceed to `@skills/brus-ship/playbooks/shipping.md`.
