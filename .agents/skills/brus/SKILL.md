---
name: brus
description: Architecture, invariants, module contracts, and scope boundaries of Brus (Pi-style Go coding agent runtime, SQLite durable execution, and native MyGo desktop). Use when modifying ai providers, agent loop, tools, durable runtime, server/client HTTP API, or desktop UI in the Brus repository.
---

# Brus Design and Contracts

Brus (`github.com/QinYangWang/brus`) is a Go coding agent stack with a native MyGo desktop GUI and SQLite-backed durable execution. Design contracts live only in this skill: this `SKILL.md` (map, global rules, build/verification) plus `.agents/skills/brus/references/*.md` (per-module contracts). Do not create `README.md`, `docs/`, or per-directory `.md` files in source packages. Keep code comments sparse and limited to non-obvious invariants. There are no legacy compatibility layers or dual API paths: use only the typed contracts in these files. When intentionally changing a contract, update the matching file under `.agents/skills/brus/` rather than creating new docs.

## Module Map and Required Reading

Dependency direction: `ai` <- `agent` <- `tools` / `durable`; `durable` <- `server` / `internal/config` <- `client` <- `desktop`.

Before modifying a module, read its reference file below first. Links and paths are relative to this skill directory (`.agents/skills/brus/` in the repo; inside Brus's `Read` tool use `@skills/brus/<relative-path>`, e.g. `@skills/brus/references/ai.md`). For cross-module changes read every affected module's reference; do not load references unrelated to the task. Each reference file ends with its module's intentional scope boundaries.

| Module | Reference (read before editing) | Covers |
| --- | --- | --- |
| `ai` | [references/ai.md](references/ai.md) | Typed model messages, native wire protocols and SSE streaming, tool-argument schema validation, model registry, OAuth and credential resolution. |
| `agent` | [references/agent.md](references/agent.md) | One stateful `Agent` loop (Pi Agent Core parity) and one `Tool` definition/execution contract. |
| `tools` | [references/tools.md](references/tools.md) | Seven built-in coding tools plus optional extension/runtime tools, shell safety classification, Beagle/Judge gates. |
| `durable` | [references/durable.md](references/durable.md) | SQLite v7 persistent runtime, model endpoints, crash recovery, steering/queue semantics, approvals and policy gates, session tree actions. |
| `internal/config` / `server` / `client` | [references/server-client.md](references/server-client.md) | Host runtime/config wiring, HTTP JSON/SSE transport (`/v1/...`) and embedded/remote client, `BRUS_*` and auth env vars. |
| `desktop` | [references/desktop.md](references/desktop.md) | Native MyGo GUI (not browser/Tauri). Composes `components/`; composer menus, model selector, context meter, drafts/navigation. |
| `components` / `internal/uicatalog` / `cmd/brus-ui` | [references/ui.md](references/ui.md) | Single component tree, shared demo registry, and MyGo WebAssembly showcase site deployed to GitHub Pages. |

## Cross-Module Invariants

- Message serialization and shape: persist or transport `ai.ChatMessage` only via `ai.MarshalMessage` / `ai.UnmarshalMessage` (and `durable.Entry` JSON methods), never raw `encoding/json` on `[]ai.ChatMessage`. In-memory `ContentBlock` type switches must handle both value and pointer forms; use `ai.AsAssistant`/`AsUser`/`AsSystem`/`AsToolResult` or `ai.MessageText` (details in [references/ai.md](references/ai.md)).
- Tool failure and naming contract: failed tools always return `IsError=true` with a non-empty `"error: "` prefix (`agent` normalization, `tools` builtins, `durable` permission/checkpoint denials all rely on it). The shell tool name is always `"Bash"` across `tools`, `agent` prompt guidelines, Judge/Beagle classification, `durable` `!`/`!!` workspace shell, and `desktop` trace rows (details in [references/tools.md](references/tools.md) and [references/durable.md](references/durable.md)).
- Single component tree: shared UI widgets and Brus composites live in root `components` and `components/...` subpackages, imported identically by `desktop`, `components/catalog`, and Wasm previews — never `desktop/components` or reimplemented widgets in `desktop` (details in [references/ui.md](references/ui.md) and [references/desktop.md](references/desktop.md)).
- One `ai.StreamFunc` signature everywhere (package funcs, `*ModelRegistry`, `agent.Agent`, `durable.ModelEndpoint`, `testutil.Offline`); `Stream` dispatches by `model.API`, never a `Provider` backend object (details in [references/ai.md](references/ai.md)).

## Build, Test and Verification

- Build: `make build` (`CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/ ./cmd/...` -> `brus`, `brus-desktop`, `brus-server`, `brus-render`), `make cross` (Windows amd64, Darwin arm64).
- Verification: `gofmt -l` clean, `go vet ./...`, `go test ./...`, `go test -race ./... -count=1`. Render desktop previews to `/tmp` via `BRUS_PREVIEW_DIR=/tmp/shots go test ./desktop -count=1` and inspect PNGs. Offline tests use `testutil.Offline{}.Stream` (`ai.StreamFunc`) or `testutil.OfflineStream()` in `ModelEndpoint` (script prompts `read path`, `write path text`, `delegate ...`, `bash ...`/`shell ...` mapped to the corresponding named tools; `toolResult` reply -> `"**Offline · tool result**\n\n"+text`). No automated tests use live paid model keys.
- Environment variables (`BRUS_*` config vars and provider auth envs): see [references/server-client.md](references/server-client.md).
