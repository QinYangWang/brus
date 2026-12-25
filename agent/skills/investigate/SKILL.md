---
name: investigate
description: Root-cause investigation before changing code. Reproduce, trace call paths, and prove the cause with evidence.
---

# Investigate

1. Reproduce the symptom with the smallest possible command or test.
2. Read the actual code path end-to-end — do not guess from filenames or error snippets.
3. State one clear root-cause hypothesis and cite the exact file paths and lines that support it.
4. Confirm or falsify the hypothesis before writing any fix.
5. Note any adjacent invariants or callers that could be affected.
