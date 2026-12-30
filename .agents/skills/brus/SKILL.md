---
name: brus
description: Architecture, invariants, module contracts, and known boundaries of Brus (Go coding agent runtime plus MyGo desktop). Use when modifying ai providers, agent loop, tools, durable runtime, server/client HTTP API, or desktop UI in the Brus repository.
---

# Brus Architecture and Design

Brus is a Go coding agent stack (`github.com/QinYangWang/brus`) with a native MyGo desktop app and SQLite persistence. This file is the single maintained design document. Do not reintroduce `README.md`, `docs/`, or per-directory `.md` files; keep code comments sparse and explain only non-obvious invariants.

## Module Map

Dependency direction: `ai` <- `agent` <- `tools` / `durable`; `durable` <- `server` / `internal/config` <- `client` <- `desktop`.

- `ai`: model protocols, streaming event builder, tool-argument validation, model registry, OAuth and credential resolution. Target reference is Pi AI (`pi-ai` v1.12.0), with two coexisting API shapes.
- `agent`: two coexisting layers: stateful `Agent` (Pi Agent Core parity) and legacy `Engine` (used by `durable`).
- `tools`: Pi built-in coding tools, Brus default tool set, shell command classification and sandbox policy.
- `durable`: SQLite-backed persistent runtime, crash recovery, steering/queue semantics, session actions, providers and subscriptions.
- `server` / `client`: HTTP transport (`/v1/...`) and embedded/remote client used by desktop and `brus-server`.
- `desktop`: native MyGo GUI (not a browser/Tauri app). Reusable widgets live in `components/` and `desktop/components/`.

## `ai` Package

Two API shapes are intentionally supported:

- Pi-style transcript types: `Model`, `Context`/`TranscriptContext`, `ChatMessage` (`SystemMessage`, `UserMessage`, `AssistantMessage`, `ToolResultMessage`), content blocks (`TextContent`, `ThinkingContent`, `ImageContent`, `ToolCall`), `Stream(model, ctx, opts) *AssistantEventStream`, `StreamSimple`, `Complete`, `CompleteSimple`, `ModelRegistry` (`CreateModels`, `RegisterProvider`, `RegisterModel`, `Stream`/`Complete` methods). Event stream exposes `Events(ctx)` and terminal `Result()`.
- Legacy `Provider` interface: `Stream(context.Context, Request, Emit) (Result, error)` with `ai.Message`/`ai.Call`/`ai.Tool`. Used by `agent.Engine` and `durable`. `NewProviderForAPI(api, args...)` builds a `Provider` for a specific wire protocol; `ProviderRegistration{Backend: ...}` bridges legacy providers into `ModelRegistry` (`stream_legacy.go` preserves `ThinkingBlocks` order, signatures and redacted payloads so bridge replay does not merge blocks).
- `ai.Message` extra wire bookkeeping fields (`IsError`, `ToolName`, `ThinkingBlocks`, `Provider`, `Model`, `API`) carry `json:"-"` so persisted JSON shape is unchanged. Never leak internal-only fields into persisted entries.

Implemented wire protocols (`NewProviderForAPI` and native registry):

- `openai-completions`, `openai-responses`, `azure-openai-responses`, `openai-codex-responses`, `anthropic-messages`, `google-generative-ai`, `google-vertex`.
- Declared constants NOT implemented (return `ErrCodeProvider`): Bedrock Converse Stream, Mistral Conversations, Google Interactions, Pi Messages, image-generation APIs. Built-in curated model catalog is a subset (around 21 models), not Pi's full catalog; custom models and providers can be registered or configured via `ProviderInput`.

Protocol invariants (regression-tested; do not regress):

- OpenAI Responses tool calls use composite IDs `call_id|item_id` internally so replay splits `call_id` and `id` (`fc_...` item id guard) on `function_call` and sends bare `call_id` on `function_call_output`. Preserve this in both native and legacy serializers.
- Anthropic assistant replay uses `ThinkingBlocks` when present (preserving block order, per-block `signature`, and `redacted_thinking` `data` in `ThinkingSignature`). Do not concatenate signatures from separate thinking blocks. `Reasoning`/`ReasoningSignature` remain compatibility summaries (`ReasoningSignature` is the first non-empty signature).
- Anthropic user turns merge consecutive `tool` results into one `user` message; failed tool results send `is_error: true`. Cross-model transforms strip thinking/redacted blocks (`TransformMessages`).
- `max_output_tokens` on Responses/Azure is clamped to at least 16 when positive (`0` means omit).
- Named `ToolChoice("some_tool")` (or `Request.ToolChoiceName`) encodes a specific tool on Chat, Responses, Anthropic and Gemini (`auto`/`none` stay enum values).
- Auth on Anthropic: API key sends `x-api-key`; OAuth token containing `sk-ant-oat` (or explicit Bearer auth) sends `Authorization: Bearer` plus `anthropic-beta` containing `oauth-2025-04-20` and no `x-api-key`. Env resolution priority in `AnthropicAPIKeyAuth`: stored credential -> `ANTHROPIC_AUTH_TOKEN` (Bearer) -> `ANTHROPIC_OAUTH_TOKEN` (APIKey/OAuth path) -> `ANTHROPIC_API_KEY`. Azure uses `api-key` or `Authorization` case-insensitively without duplicating headers.
- Gemini native uses `/models` and `x-goog-api-key`; Azure requires an explicit full responses endpoint URL (`BRUS_ENDPOINT` for env-configured `BRUS_API=azure`, `BRUS_API=gemini-native` for Gemini).

Tool argument validation (`ValidateToolArguments`):

- Coercion follows upstream Pi schema coerce semantics: `default` annotations are NOT injected; string/float/`json.Number` integers are coerced with `Math.trunc` (`"3.5"` and `json.Number("3.5")` -> `float64(3)`, checked against `minimum`/`enum` after truncation); `"1"`/`"0"` coerce to booleans. Remote `http(s)` `$ref` is rejected without network fetch; cyclic Go maps and deep nesting fail cleanly with a depth cap.
- OAuth (`oauth.go`, `subscription.go`): Anthropic and OpenAI Codex PKCE authorization URL + token exchange/refresh, plus device-code polling. Browser flow completion takes a pasted code/redirect URL (`CompleteProviderLogin`); there is no automatic loopback HTTP listener. `oauthSleepContext`/`oauthNow` are test hooks.

## `agent` Package

- Stateful `Agent` (`core_agent.go`, `core_loop.go`, `core_tools.go`, `core_types.go`): construct with `NewAgent` (`AgentOptions` / `AgentOption` helpers such as `WithModel`, `WithSystemPrompt`, `WithTools`, `WithStreamFn`). Exposes `State()`, `Messages()`, `Subscribe(listener)`, `Prompt`/`Continue`/`Steer`/`FollowUp`, `ClearSteeringQueue`/`ClearFollowUpQueue`, `Abort()`, and queue modes `QueueMode` (`one-at-a-time` vs `all`).
- Events: `AgentEvent` (`AgentEvent` types cover agent/turn/message/tool lifecycle). Tool execution modes (`parallel` default, `sequential`) preserve source-order results while allowing concurrent execution and partial `onUpdate` emissions. In sequential/parallel pipelines, `tool_execution_end` ordering for parallel calls matches source order in emitted end events where specified by tests.
- Hooks: `BeforeToolCall` can block or rewrite args; `AfterToolCall` merges partial overrides (use `AfterToolCallResult` pointer fields to clear a `true` bool back to `false`; plain struct value fields cannot clear `true`). `PrepareArguments` receives a parsed map and returns a fresh map without mutating the caller's map. `PrepareNextTurn`/`PrepareRequest` can update context/model/effort per turn.
- Tool argument validation uses `json.Decoder` with `UseNumber()` then `ai.ValidateToolArguments`, so `3.5` for integer fields truncates to `3`. Model/parameter `StreamFn` receives cancellation context; `Agent.Abort()` cancels in-flight HTTP requests promptly. Pre-aborted runs still run the pre-turn pipeline without executing tools.
- Legacy `Engine` (`agent.go`, `gate.go`) drives `durable`. `DefaultMaxTurns` is **200** (user-set; cap 500 in durable sessions) — do not revert to 40. `Tool.PolicyFor(args)` maps `Classify`/`Replay` policy (`Safe`, `Verify`, `Never`) and `BeforeToolCall` gates (`GateAllow`, `GateAsk`, `GateBlock`) govern approval. Gate denial produces `"error: permission denied"` or `"error: blocked: <reason>"` and never executes the tool.

## `tools` Package

- `PiBuiltins(opts)` returns exactly Pi's 7 tools: `read`, `write`, `edit`, `grep`, `find`, `ls`, `bash`. `Core(opts)` returns Brus's default `read`/`write`/`edit`/`web_fetch`/`bash`, and with `CoreOptions{PiBuiltins: true}` adds `grep`/`find`/`ls` (8 tools total; `BRUS_SHELL=0` replaces `bash` with non-shell listing/search). `internal/config` uses `Core` with `PiBuiltins: true`.
- Pi tool conventions: schemas omit root `additionalProperties: false`; `edit` schema has properties `path`, `edits` and `required: ["path", "edits"]`. `PrepareArguments` accepts legacy `oldText`/`newText` aliases without mutating input, and `edit.Execute` also handles aliases directly. Failed Pi tool results keep the `"error: "` prefix (`IsError=true`) because `durable` and UI tooling rely on it.
- `bash` (Pi): streams/returns tail-truncated output at 2000 lines / 50 KB with full untruncated mirror in a temp `pi-bash-*.log` (deleted when untruncated), `Details` carries `truncation` metadata, empty success output is `(no output)`, timeout `N` seconds yields `Command timed out after N seconds`. Model `timeout` is honored because outer `Tool.Timeout` is very large. Non-Pi `Bash()` retains Brus head+tail `FormatOutput` behavior (durable tests depend on it).
- Shell `Safe` policy (`shell_policy.go`): default-deny posture for anything that can execute hooks or write outside workspace. Environment assignments on a Safe command reject all `GIT_*`, `PAGER`/`MANPAGER`/`SYSTEMD_PAGER`, `EDITOR`/`VISUAL`/`BROWSER`, `LESS*`, `XDG_*`, `PATH`, `HOME`, `RIPGREP_CONFIG_PATH`, `BASH_ENV`/`ENV`, `LD_*`/`DYLD_*` (both direct assignments and `env` wrappers; `env -S` never Safe). `classifyGit` allows only read-only invocations without `--output`, `--ext-diff`, `--textconv`, `--filters`, `--exec`, `-O`, `--config-env`, `-c`, `--exec-path` or pagers (`branch` only listing flags, `tag` only `-l`/`--list`, `stash` only `list`/`show`, `worktree` only `list`, `remote` never Safe). `awk` (program execution), `sed` write/`s///e`/`-i`, `rg --pre` (and `-e` values starting with `-`), `sort -o` are non-Safe. Commands with `>` redirection outside, command substitution in unsafe positions, or path arguments escaping workspace/`workdir` root are non-Safe.
- Path containment resolves symlinks (`EvalSymlinks`) for `root`, `workdir`, and parent directories. When `WorkspaceRoot` is empty, relative `workdir` must exist cleanly under process cwd and must not be a symlink; otherwise policy is non-Safe (`Never` for Pi bash), returning `permission denied` under `approved=false` even before execution-time workdir sandboxing.
- `read`: image decompression budget is 32 megapixels checked via `DecodeConfig` before `image.Decode` (plus BMP/header sanity checks), then resized to Pi limits; text lines above 50 KB are truncated with an explicit notice using a bounded streaming reader (no multi-MB single-line allocation spikes).
- `edit`/`write`: 1 MiB file-size safety cap (intentional Brus guard). `edit` preserves per-line mixed EOL (`\n` vs `\r\n`), keeps Brus fuzzy fallback and `format:true` option (documented differences from Pi exact-match default). `Details.diff` uses Pi numbered display format; `Details.patch` is valid unified diff (`' '` context, `'+'` add, `'-'` delete, 4 context lines per hunk) that applies via `git apply`/`patch` on LF content (CRLF patch normalization to LF matches upstream Pi). Note: `writeTool`'s `ExecuteRich` closure captures the original `Execute`; wrappers overriding behavior must wrap `ExecuteRich`, not copy the struct and replace `.Execute`.

## `durable` Package

- Persistence: SQLite database plus `<db>.lock` held with an exclusive SQLite transaction as a single-writer process lock (released on `Close`). This is single-machine single-writer, not a distributed lease/heartbeat lock. `DefaultMaxTurns` is 200 and session `MaxTurns` is bounded to 500. Check `<db>.lock` tests before changing schema versions (currently schema v6).
- Core invariants: state changes and events are persisted in the same SQLite transaction BEFORE being published/notified. Job claims use atomic state guards; `Verify` checkpoints must match preview before execution. `Safe` policies auto-run within gate rules; `Never` tools can auto-run writes only via `SandboxWrite` + write mode/judge rules; blocked/`GateBlock` tools finish immediately as tool error entries without running. Interrupted run recovery on restart retries at most 3 times (upstream default is 5); `Verify` without a matching checkpoint asks for confirmation rather than silently re-running side effects.
- Steering & queue lifecycle:
  - `Submission{Key, Prompt, Command, Skill, Wake, Steer, Images, Profile}` is idempotent per `Key` (20 concurrent same-key submissions produce exactly 1 model delivery). Different prompt on same key returns `key reused with different prompt`.
  - On run failure/abort, unconsumed user steering rows are detached (`run = NULL`) and a `submission.queue_updated` event is emitted; `child:*` and `process:*` internal messages stay bound to their original run. Next prompt (`beginWithEntry`) inserts detached steering in order before the new prompt and marks `consumed=1, run=<newRun>`.
  - `step.steer` claims `run IS NULL` rows transactionally, so `QueuedInput(take)` and model steering delivery never duplicate a message into both draft recall and model context. `QueuedInput` supports `list`, `take` (budget-bounded batch, at least 1 item, remaining stay queued, deletes by exact table `rowid`), and `first` (requires Key).
- Workspace shell (`Submission.Command`): `include` (`!cmd` in desktop) records a context entry on both execution and refusal; `exclude` (`!!cmd`) never writes the command output into model context. Labels: `[Workspace shell, untrusted output]` when executed, `[Workspace shell, command not executed]` when denied/blocked. `shellCommandNotExecuted` matches only framework prefixes `"error: permission denied"` and `"error: blocked: "` (case-sensitive, never bare `permission denied` output from a real command).
- Session actions (`SessionAction`): `tree`, `fork` (requires `EntryID`), `clone`, `compact`, `import` (up to 32 MiB), `export`, `html`. Branch navigation also via `Branches`/`SwitchBranch`/`BranchState`. Templates are `.md` files read from workspace/global template directories (`ReadDir` batches of 512, sorted, workspace overrides global). Note: `.md` template files in a user's runtime workspace are runtime data, not repo docs.
- Providers & auth: `BuildProvider` supports OpenAI-compatible, Responses, Codex, Anthropic, Gemini (`gemini`/`google-generative-ai`) and Azure (`azure`/`azure-openai-responses`, explicit endpoint). `AddProvider` verifies connectivity when a key is given (for protocols with model-list endpoints); manual model entry via `SetProviderModels` or `ProviderInput.Models` is supported for Azure/Gemini. Subscription OAuth login uses start/status/complete with pasted code.

## `server` and `client` Packages

- HTTP routes in `server/http.go` under `/v1`: health/info, workspaces (`/git/status`, `/git/commit`), sessions CRUD/fork/mode/title, `/sessions/{id}/submissions`, `/action`, `/queue`, `/branches` and `/branch` (switch), `/sessions/{id}/state`, `/runs/{id}/cancel`, `/approvals/{id}/decision`, `/questions/{id}/answer`, `/providers` + catalog/login/models/subscription routes, `/settings`, and SSE/poll event endpoints. `client` exposes a matching `Client` interface (embedded `durable.Runtime` vs `client.Remote` with base URL + bearer token).
- Scoped tokens (`server/access.go`) restrict which routes/scopes a remote client may call; check scope tests when adding new endpoints or client methods. Update `client` and `desktop` fake clients whenever the shared client interface gains a method.

## `desktop` Package

- Native MyGo UI. Boundary rules enforced by tests (`components_boundary_test.go`):
  - Non-test `desktop/*.go` files must NOT directly call `ui.Button`, `ui.Text` or raw hex helpers like `s.Hex`. Compose via `components/...` and `desktop/components/...` primitives and colors from `theme.Colors` / `s.Palette`.
  - `savedPreferences` must stay limited to theme, effort and appearance options (e.g. `HideThinking` goes inside `appearanceOptions`); composer drafts live in `drafts.json`, NOT `savedPreferences`.
  - `loadRuntimeSettings` runs in background with failure backoff (~30s) so `/` key handling and first paint never block on network.
- Slash commands are absorbed into the composer (no dedicated slash commands page):
  - Typing `/token` opens an inline popover anchored to the whole composer card (`SideTop`, `MatchWidth: true`, offset 8) above the input, containing actions, templates (`tpl:` / template items) and skills (`sk:` items). Toolbar `Actions` dialog offers the same graphical commands (`composer_actions.go`, `slash_actions.go`).
  - Inline `/` keyboard rules: bare `Enter` picks highlighted item only when matches exist; with 0 matches (`/zzzz`, `/tmp` paths) it closes the menu and submits text normally. `Alt+Enter` ALWAYS triggers follow-up (`OnFollowUp`) without picking an action, even when the menu is open. `Cmd/Ctrl+Enter` submits normally; `Esc` closes menu/cancels token without submitting.
  - Picking a `sk:` item inserts `@skill:<name> ` via a single `ReplaceText` and sets caret to end of inserted text (`OnInlineInsert`) so subsequent typing lands after the token and `extractSkill` finds it (note `extractSkill` expects draft to start with `@skill:`). Templates expand inline and leave caret at end. Toolbar skill insertion also places caret after `@skill:<name> `.
- Shell in composer: leading `!cmd` runs `Command:"include"`, `!!cmd` runs `Command:"exclude"` with `Submission.Prompt` equal to command only (never a model prompt). Bare `!`/`!!` show a notice and keep draft. When busy or client is nil, `!` input never falls back to model prompt. Stop can recall queued input (`stopAndRecall`), Alt+Enter queues follow-up, Alt+Up recalls queued input to draft.
- Drafts and navigation (`drafts.go`, `navigation.go`):
  - Keys: session drafts `Local|<id>` / `<host>|<id>` and new-chat drafts `<host>|new|<workspace>` — new-chat drafts are workspace-scoped with NO cross-workspace fallback.
  - `drafts.json` cap is 200 entries evicting least-recently-written keys by monotonic sequence (never the just-written key). `writeDraftFile` enforces directory `0700` and `0600` file permissions. `restoreDrafts()` must be called in tests before asserting on-disk persistence.
  - `goBack`/`goForward` (`Cmd+[`/`Cmd+]`) read current `draftFor` state rather than stale history snapshots. `Alt+Left` and mouse `KeyBack`/`KeyForward` are not bound to history navigation.
- File mentions and Find:
  - `@` menu merges workspace file candidates (up to 100 rendered matches) with mention items and routes file picks to `OnFileRef` attachments.
  - Find bar (`Cmd/Ctrl+F`, rebindable `find` action) counts/wraps/Esc-restores focus. `computeFindMatches` searches conversation text, reasoning, live outputs and persisted `Task.Output` (mapped via `attachLiveOutputs`). `revealFindMatch` expands the target drawer/trace fold (including `Kind: "tool"` and `"output"`) before scrolling. Match highlight is a 2px left accent bar on bubble/text (theme `WarningSolid` for current, `BrandSolid` for others), not an overflowing full-row background block.
- Tool expansion: `expand-all` (`toolExpandMode == 1`) forces newly mounted tool drawers and trace folds open (marking `traceUserToggled` so completion watcher does not auto-collapse them); collapse mode keeps new rows collapsed.
- Provider form: supports manual model/deployment name input (`Add` button or Enter inside model field) rendered with `ModelChips` for all protocols including Azure and Gemini Native; manual additions populate both `formModels` and `formModelsAvail` so strict `AddProvider` validation passes. Candidate dropdown renders top 100 matches.

## Build, Test and Configuration

- Build: `make build` (`CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/ ./cmd/...`, binaries `brus`, `brus-desktop`, `brus-server`, `brus-render`), `make cross` (Windows amd64 and Darwin arm64).
- Verification: `go vet ./...`, `go test ./...`, `go test -race ./...`. Desktop previews can be rendered to PNG with `BRUS_PREVIEW_DIR=/tmp/shots go test ./desktop -count=1` and inspected visually.
- Key environment variables: `BRUS_DB`, `BRUS_ROOTS`, `BRUS_MODEL`, `BRUS_API` (`magpie`, `openai`, `anthropic`, `responses`, `gemini-native`, `azure`, etc.), `BRUS_ENDPOINT` (required full URL for `azure`), `BRUS_URL`/`BRUS_TOKEN` (remote server), `BRUS_SHELL=0`, `BRUS_SKILLS`, `BRUS_CONFIG`, `BRUS_PROVIDERS_FILE`. Anthropic env auth: `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_OAUTH_TOKEN`; Gemini: `GEMINI_API_KEY`/`GOOGLE_API_KEY`; Azure: `AZURE_API_KEY`.

## Explicit Scope Boundaries (Known Differences from References)

- `ai` does not implement Bedrock/Mistral/Google Interactions/image-generation wire protocols; built-in model catalog is curated rather than Pi's full registry; OAuth browser redirect completion is manual paste.
- `tools` keeps Brus `error:` failure prefixes, head+tail formatting for non-Pi `Bash`, 1 MiB edit/write cap, fuzzy edit fallback and optional `format:true`; image EXIF orientation is not applied; CRLF patches normalize to LF like upstream.
- `durable` uses local exclusive lock rather than distributed leases, restart retry cap is 3 (upstream 5), and `Verify` without checkpoint confirmation is conservative.
- `desktop` is a native MyGo desktop app, not OpenCode's web/Tauri UI: OpenCode browser-embedded preview panes, Office document preview and TS plugin hot-reload are outside scope. Slash commands are composer-integrated by design. No automated tests use live paid model API keys, and GUI cross-platform runs on physical Windows/Linux hardware have not been performed by CI here.
