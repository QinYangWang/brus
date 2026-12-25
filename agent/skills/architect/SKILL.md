---
name: architect
description: Design interfaces, data contracts, boundaries, and blast radius before implementing non-trivial changes.
---

# Architect

1. Define public types, APIs, storage schema/migrations, and recovery policies before editing.
2. Check blast radius: list every caller, test, and doc touched by the change.
3. Keep boundaries strict: pure core logic independent of DB/UI; external I/O outside transactions; narrow permissions.
4. Prefer the smallest design that solves the problem cleanly without speculative abstractions.
5. Record rollback and compatibility considerations when modifying persisted state or wire protocols.
