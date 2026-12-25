# Feature Playbook

1. Read relevant docs, architecture notes, and existing tests. Use `@skills/architect/SKILL.md` for interfaces and blast radius.
2. Call `update_plan` with concrete steps and verifiable `exit_criteria`.
3. Write or extend offline tests first (`@skills/tdd/SKILL.md`) covering core behavior, edge cases, and failure/permission boundaries.
4. Implement the minimal change to pass tests cleanly.
5. Run `@skills/deslop/SKILL.md` over your diff to remove unused helpers, dead branches, and noisy comments.
6. For non-trivial changes, run `delegate` with `role: "reviewer"` (`@skills/interrogate/SKILL.md`) and address real findings.
7. Run `delegate` with `role: "verifier"` (`@skills/verify/SKILL.md`) to independently verify all exit criteria.
8. Proceed to `@skills/brus-ship/playbooks/shipping.md`.
