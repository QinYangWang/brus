# ADR 001 · Embedded Task State Machine

## Context

The local desktop application needs to invoke Go code directly in-process, while remote clients must be able to disconnect without losing execution state running on another host.

## Decision

Unify embedded and remote modes behind the `client.Client` interface and persist explicit tasks and events inside SQLite transactions. Replay read-only operations from committed cursors and require human verification when writes or external actions are uncertain. Use `modernc.org/sqlite` for zero-CGO builds and MyGo (`v1.0.0-beta.15`, originally prototyped on `v0.11.1`) for native retained-mode UI rendering.

## Alternatives

- Separate workflow orchestrator service: increases operational overhead for local-first users.
- Full deterministic replay: imposes heavy constraints on tool implementations and code upgrades.
- Pure in-memory loop: cannot survive restarts.

## Consequences

One database file supports one active runtime at a time; multi-client access uses server mode. Long histories paginate on demand, and event logs will eventually need a retention policy. External side effects cannot be guaranteed exactly-once.

## References

- [Pi](https://github.com/earendil-works/pi/tree/44c44ee2188c2ff9de33e815408415327e336918/packages) — model types, loop structure, and durable spec guiding stepped execution and cursors.
- [MyGo](https://github.com/egoist/mygo/tree/v1.0.0-beta.15) — native Signal UI, `i18n`, `plugins/screencapture`, and zero-CGO plugin conventions.
- [Herdr](https://herdr.dev/) — inspiration for background sessions and reconnection (consulted 2026-12-22).
- Durable execution references: [go-workflows](https://github.com/cschleiden/go-workflows/tree/48e811947bece0a2a9993d85edcf9a0f3a7e486b), [turbine](https://github.com/YakirOren/turbine/tree/f3f2c0210ab0721fd89e68363db7e79c4ea40d1c), [LangGraph](https://github.com/langchain-ai/langgraph/tree/88bcebd3ffcc98d1ddc0ec80ce65283b8f43e99e), and [Temporal Go](https://github.com/temporalio/sdk-go/tree/61bb4f1ed53e8b4398d87f458ceee3858a9912c3).
