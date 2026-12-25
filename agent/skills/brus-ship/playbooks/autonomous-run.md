# Autonomous Run Playbook

Use this playbook when running unattended until an explicit exit predicate is satisfied.

1. Define concrete, machine-checkable `exit_criteria` in `update_plan`. Every step must map to verifiable evidence.
2. Keep the loop predicate-driven: do not stop after a fixed number of edits or because the code compiles.
3. After each implementation slice, run targeted checks immediately. On failure, diagnose the root cause instead of repeating the same edit.
4. If the same failure repeats twice, stop guessing: re-read the failing path and run `@skills/investigate/SKILL.md`.
5. Keep context lean by delegating broad read-only exploration to `role: "researcher"` and isolated write slices to `role: "implementer"` when appropriate.
6. Before concluding, clean the diff (`@skills/deslop/SKILL.md`), pass all verification commands, and obtain a fresh `role: "verifier"` PASS verdict against the current workspace fingerprint.
7. If blocked by missing credentials, external outages, or conflicting requirements, mark the step `blocked` with exact evidence.
