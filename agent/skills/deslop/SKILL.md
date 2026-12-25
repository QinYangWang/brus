---
name: deslop
description: Clean up AI fluff, redundant comments, dead code, speculative wrappers, and unrelated edits before verification.
---

# Deslop

Review your current diff line-by-line and remove:

1. Unrelated edits, formatting churn, or accidental temp files.
2. Redundant comments that restate what code already says (keep only non-obvious invariants or "why").
3. Dead code, unused parameters, premature abstractions, or speculative fallbacks.
4. Defensive swallowing of errors that should fail explicitly.
5. Verbose prose or buzzwords in docs, commit messages, and summaries.

Re-run affected tests after cleanup.
