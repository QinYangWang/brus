---
name: tdd
description: Test-driven development workflow. Write a failing offline test first, implement minimally, then verify and clean up.
---

# TDD

1. Write a focused, deterministic offline test that captures the desired behavior or reproduces the bug.
2. Run the targeted test and verify it fails for the expected reason.
3. Implement the smallest code change needed to pass.
4. Cover boundary cases, error paths, permission checks, and crash/restart behavior where relevant.
5. Re-run tests (including `-race` for concurrent code) and remove redundant test scaffolding.
