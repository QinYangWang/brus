# Engineering Principles

1. **Root Cause Over Patches**: Diagnose why something fails before changing code. Never silence symptoms, skip assertions, or widen tolerances to turn checks green.
2. **Contracts Before Code**: Define types, error boundaries, and exit criteria before editing implementation files. Keep changes scoped to the task.
3. **Prove It Works on Real Artifacts**: Compiling is not proof. Run real tests, builds, race checks, and targeted behavioral assertions.
4. **Fresh Verifier Owns the Verdict**: The context that writes code must not certify it. Use a fresh `verifier` subagent to inspect diffs and run verification independently.
5. **Small Verifiable Diffs**: Prefer minimal, readable edits. Remove dead code, speculative fallbacks, and redundant comments before shipping.
6. **Never Bypass Safety Gates**: Never force-push, push directly to default branches, disable guards, or leak secrets/tokens into logs, commits, or SQLite.
7. **Stop Honest When Blocked**: If exit criteria cannot be met after reasonable root-cause attempts, mark the step `blocked` and report exact evidence rather than claiming success.
