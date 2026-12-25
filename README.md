# Brus

A local-first coding agent written in Go. One runtime powers a native MyGo desktop app, CLI, standalone HTTP/SSE server, and embedded SDK.

## Quick Start

Install Go 1.27.5 and optionally run Magpie locally (`http://127.0.0.1:3425/v1`). The first build downloads Go modules.

```sh
export MAGPIE_API_KEY=magpie
go run ./cmd/brus chat "Read README.md and summarize the key points"
go run ./cmd/brus list
go run ./cmd/brus-desktop
```

The desktop app uses MyGo Native UI (`v1.0.0-beta.15`) and requires a graphical desktop environment. On first launch, no default `local` workspace is created—click **Add project** in the empty state or use `+` in the **Projects** section (or open **Settings → Projects**) to pick an authorized workspace. Press `Ctrl/Cmd+N` to start a new chat and switch project, model, and reasoning effort along the bottom of the composer. New desktop chats default directly to Pi-style `trust` mode with no project-trust confirmation step (policy blocks and read-only sessions still apply). Press `Enter` or `Ctrl/Cmd+Enter` to send, and `Shift+Enter` for a new line. Pressing `Enter` while a run is active queues the submission. The first message creates the session. Use the search icon in the sidebar header or `Ctrl/Cmd+K` to search session titles and projects. The collapse/expand button toggles the sidebar, whose 1px divider spans the full window height. **Earlier messages** loads history in pages. The top-right toolbar keeps only **Summary** and **Right sidebar** (mutually exclusive): Summary shows a compact overview card (status, change stats, token usage, workspace/model), highlighted pending change, latest output preview, sources, and quick-open actions; the right sidebar provides a new-tab opener, unified **Files & Changes** (switching seamlessly between the pending Diff/Proposal review and the combined files/attachments list), **Terminal** (powered by MyGo's Ghostty `libghostty-vt` plugin), and output view. Pending file changes automatically open **Files & Changes** directly on the diff view for approval or rejection.

The sidebar contains New chat, a compact project-grouped conversation tree (running spinners and small status dots for waiting or failed runs instead of inline status labels), and a bottom Settings row. Conversations use a clean layout without per-turn centered model/timestamp headers: day dividers when a day changes, borderless right-aligned user bubbles with timestamp and edit-in-composer/copy actions, a collapsible tool trace with real file/command/query details, inline edit +/- line counts, and expandable tool outputs (traces auto-expand for a pending change under review), plus author-less Markdown replies. Pending file changes automatically open Changes; approval buttons appear in the Changes footer while that pane is open, or in a single inline strip above the composer otherwise (never duplicated). The shared composer is a flat, shadow-free surface with faint border, borderless project, permission-mode, model, and effort controls, and the default UI font is the bundled `Inter Variable` font (OFL, system fonts such as PingFang SC or Microsoft YaHei still fall back for CJK). Timestamps and durations come directly from database run records (`run.created` / `run.finished`). New and existing sessions share the exact same composer layout. Click the model selector to browse models grouped by provider, search by name/provider/route, navigate with `↑` / `↓`, press `Enter` to select, and `Esc` to close. Drag the reasoning effort slider or press `Tab` / `Shift+Tab` to cycle between Default, Low, Medium, and High. Models marked unsupported hide the slider. Changes on an existing session apply to the next submitted message. Click the `+` button in the composer to attach multiple local UTF-8 text files (up to 128 KiB total with the prompt). Do not attach secrets or credentials.

- **Settings → General**: Switch interface language (**System**, **English**, or **简体中文**; saved locally and applied immediately), pick the default model and reasoning effort for new chats.
- **Settings → Appearance**: Configure theme, font, message size, and **Verbose** mode (expand tool traces by default).
- **Settings → Shortcuts**: Search and customize navigation shortcuts (`Ctrl/Cmd` + letter or digit, optional `Shift`). `Esc` cancels recording. Send and New line keys are fixed.
- **Settings → Plugins**: Browse global and project skills (`SKILL.md`) and manage Skills directories / MCP endpoint and discovered `mcp_*` tools.

Use the CLI to continue sessions, approve or deny tasks, or cancel runs:

```sh
go run ./cmd/brus send SESSION_ID read go.mod
go run ./cmd/brus ship --verify "go test ./..." "Implement feature X" # defaults to --autonomy autopilot via local gh CLI
go run ./cmd/brus ship --autonomy local --verify "go test ./..." "Implement feature X"
go run ./cmd/brus land SESSION_ID
go run ./cmd/brus discard SESSION_ID
go run ./cmd/brus show SESSION_ID
go run ./cmd/brus events SESSION_ID
go run ./cmd/brus approve TASK_ID
go run ./cmd/brus deny TASK_ID
go run ./cmd/brus cancel RUN_ID
go run ./cmd/brus fork SESSION_ID
go run ./cmd/brus steer SESSION_ID read README.md
go run ./cmd/brus schedule SESSION_ID 15m read go.mod
```

`events` replays and then streams new events. `send` queues when the session is busy, `steer` injects instructions before the next model turn, and `schedule` accepts any Go duration. `fork` copies completed turns. `BRUS_KEY` sets an idempotency key for `send`. In embedded mode, tasks pause when the process exits and resume on next open. Only one runtime may open a database file at a time; use server mode to connect multiple clients.

## Real Models

Set `OPENAI_API_KEY` and `BRUS_MODEL` (for example `export BRUS_MODEL=gpt-4.1-mini`) on the host running the agent. OpenAI Chat Completions is the default protocol. Set `BRUS_ENDPOINT` to override the full endpoint URL (must support streaming tool calls and `stream_options.include_usage`; HTTPS is required except for loopback addresses).

For local Magpie (`http://127.0.0.1:3425/v1`):
- Setting `MAGPIE_API_KEY` without `BRUS_MODEL` queries `/v1/models` and registers only routes ending in `-free`, `:free`, or `/free` to avoid accidentally consuming paid quota.
- Setting `BRUS_MODEL` (optionally with `BRUS_API=magpie`) registers only that exact model.
- Launching the desktop app without `MAGPIE_API_KEY` or `BRUS_MODEL` opens straight into the main UI where history remains readable and the send button stays disabled until a provider is configured.

### Built-in Providers & Local Credentials

Provider configuration is managed directly by Brus (no Magpie CLI required) under **Settings → Providers**:

- **Subscriptions**: ChatGPT, Claude, GitHub Copilot (OAuth / device code login, token refresh, or local login import), plus Grok, Kimi Code, Vercel Token Pass, and MiMo Token Plan (token or local import).
- **API keys**: OpenAI, Anthropic, DeepSeek, OpenRouter, Gemini, xAI, Kimi, Zhipu GLM, SiliconFlow, Ollama, local Magpie (`http://127.0.0.1:3425/v1`), and custom OpenAI / Responses / Anthropic compatible endpoints.

API keys and subscription tokens are encrypted at rest by the runtime. In remote mode, credentials live on the server and only owner tokens can manage `/v1/providers*` (observer and scoped tokens receive `403`). Non-sensitive metadata defaults to `providers.json` next to the SQLite database (`BRUS_PROVIDERS_FILE` overrides it), ciphertexts live in `<ProvidersPath>.secrets`, and the master key lives at `<UserConfigDir>/brus/keys/master.key`.

Keep provider metadata, ciphertexts, and master key outside registered workspaces, and back up the master key separately from the ciphertexts.

| `BRUS_API` | Protocol | Key Env Var |
| --- | --- | --- |
| `chat` (default) | OpenAI Chat Completions | `OPENAI_API_KEY` |
| `responses` | OpenAI Responses | `OPENAI_API_KEY` |
| `anthropic` | Anthropic Messages | `ANTHROPIC_API_KEY` |
| `gemini` | Gemini compatible | `GEMINI_API_KEY` |
| `deepseek` | DeepSeek compatible | `DEEPSEEK_API_KEY` |
| `openrouter` | OpenRouter compatible | `OPENROUTER_API_KEY` |
| `ollama` | Local `11434` compatible | `OLLAMA_API_KEY` (optional) |
| `magpie` | Local Magpie (`http://127.0.0.1:3425/v1`) | `MAGPIE_API_KEY` |

`BRUS_ENDPOINT` overrides the full endpoint URL. `BRUS_RATE` accepts per-million-token USD pricing such as `{"Input":1,"Output":4}` (excluding cache/tier/extra fees). `BRUS_EFFORT` accepts `low`, `medium`, or `high`.

## Workspaces & Permissions

By default, no workspaces are pre-registered (add a project in `brus-desktop` or set `BRUS_ROOTS`) and the database is stored at `~/.brus/brus.db`. Keep workspace mappings consistent across restarts, or point `BRUS_DB` at a separate database for a different project set.

```sh
export BRUS_DB="$HOME/.brus/team.db"
export BRUS_ROOTS='{"api":"/projects/api","web":"/projects/web"}'
export BRUS_WORKSPACE=api
```

Only register trusted directories free of secrets. Models can read files inside registered workspaces (including hidden files), and conversation/tool outputs are persisted in SQLite. Keep databases outside workspaces.

Built-in `read`, `list`, `glob`, and `grep` execute directly (`safe`). `write` and `edit` require approval (`verify`). Tasks entering `unknown` after a crash may already have taken effect: verify the result before approving or rejecting; they are never auto-replayed. No HTTP route executes arbitrary commands directly.

New sessions in the runtime/CLI default to `ask` (or `read` / `write` / `trust`, configurable via `BRUS_MODE`); new chats in `brus-desktop` default directly to `trust`. `write` pre-authorizes workspace file edits while Shell, MCP, and computer actions still require approval each time. `trust` runs non-blocked tools directly without per-call prompts while policy blocks and read-only sessions still apply. `fork` resets `write` and `trust` back to `ask`. `BRUS_WORKERS` sets background worker concurrency (default `3`, max `64`).

## Instructions & System Prompt

Before each model call, Brus builds a system prompt containing the preamble, available tools, derived and custom rules, an optional addendum, project context files, the model, and the working directory. Instruction files are read through `os.Root` with a 64 KiB per-file cap; blank, oversized, and non-regular files are skipped.

- Workspace files: `.brus/SYSTEM.md` replaces the preamble, `.brus/APPEND_SYSTEM.md` replaces the addendum, and the first root context file among `AGENTS.override.md`, `AGENTS.md`, `AGENTS.MD`, `CLAUDE.md`, and `CLAUDE.MD` is added as project context.
- Host files next to the database: `SYSTEM.md`, `APPEND_SYSTEM.md`, and a context file. `BRUS_SYSTEM_PROMPT` and `BRUS_APPEND_SYSTEM_PROMPT` override the host preamble and addendum.

Workspace preamble/addendum files take precedence over host values, while context files combine. The prompt is prepended for each request and is not stored in session entries. Treat workspace instruction files as trusted input that is sent to model providers; do not put secrets in them.

Within one model turn, consecutive `Safe` tool tasks can run concurrently on the worker pool (non-safe tools and model turns remain barriers), and history is reordered to the assistant's call order. If a model response stops at the output token limit (`length`), its tool calls are not executed; each receives an error tool result so the model can re-issue it.

## Extensions & Runtime Config (`config.json`)

Brus stores non-secret runtime settings in `~/.brus/config.json` (override path with `BRUS_CONFIG`), editable from **Settings → Security & Config** in `brus-desktop` or inspected via `brus config`. API keys, tokens, and model credentials are never written to `config.json`. Existing `BRUS_*` environment variables remain supported as overrides on top of `config.json`.

- **Beagle guard (enabled by default)**: `beagle.enabled` and `beagle.blockDangerous` both default to `true`. Even without a local `beagle.brusm` weights file, built-in rules run in `rules` mode and hard-block dangerous commands (`sudo`, `curl`, `git push`, `rm -rf .`, `rm -rf /`, etc.)—including in `trust` mode—while read-only calls bypass checks completely. Optional `beagle.modelPath` (env override `BRUS_BEAGLE_MODEL`) loads a custom `.brusm` BERT model instead of `<configDir>/models/beagle.brusm`.
- `skillsDirs` (`BRUS_SKILLS`): Trusted skills root directories. Skills are progressively disclosed via `<available_skills>` metadata and loaded on demand with `read("@skills/<dir>/SKILL.md")`.
- `maxTurns` (`BRUS_MAX_TURNS`): Main-session turn budget (default `40`; final turn disables tools for graceful wrap-up).
- `compactTokens` (`BRUS_COMPACT_TOKENS`): Estimated active-branch token threshold for SQLite-backed epoch compaction (default `120000`).
- `mcpEndpoint` (`BRUS_MCP`): Trusted MCP Streamable HTTP endpoint. Discovered tools are prefixed with `mcp_` and require approval each time (`never`).
- `BRUS_SHELL=1`: Enables the Linux Bubblewrap tool (`bwrap` required, network isolated, read-only system dirs, workspace bound at `/work`, allowlisted environment). Refuses to fall back to the host shell.
- `delegate` (`BRUS_DELEGATE=1`): Optional `delegate` sub-agent tool (defaults to `false` to match Pi's 4-tool core surface; toggle in **Settings → Security & Config** or `config.json`).
- `defaultEffort` (`BRUS_EFFORT`): Defaults to `medium` (matching Pi's default thinking level; automatically omitted on providers without effort support such as Anthropic Messages).
- `computerUse` (`BRUS_COMPUTER_USE=1`): Enables opt-in desktop inspection and control tools (`computer_windows` and `computer_screenshot` as `safe`, `computer_action` as `never`). Backed by MyGo's `plugins/screencapture` and Brus's upstream-ready, zero-CGO [`plugins/osinput`](docs/plugins/osinput.md). On macOS, grant Screen Recording and Accessibility permissions in System Settings.
- Custom Go providers and tools can be registered directly with `Engine.Before`, `After`, and `Transform`. See [Execution Engine](docs/architecture/agent.md).

## Persistent Server Mode

Set `BRUS_TOKEN` to a random token of at least 16 characters on the server host. Optionally set a distinct `BRUS_OBSERVER` read-only token, or `BRUS_GRANTS` for workspace/session-scoped tokens (see [Service Boundary](docs/architecture/remote.md)).

```sh
go run ./cmd/brus-server
```

The server listens only on `127.0.0.1:7331`. Forward over SSH for remote hosts: `ssh -N -L 7331:127.0.0.1:7331 user@host`. Clients need only `BRUS_URL` and `BRUS_TOKEN` (no model API keys required):

```sh
export BRUS_URL=http://127.0.0.1:7331
go run ./cmd/brus info
go run ./cmd/brus-desktop
```

The desktop app can also list additional servers alongside the local instance by leaving `BRUS_URL` unset and setting `BRUS_SERVERS='{"Team":{"URL":"http://127.0.0.1:7332","TokenEnv":"TEAM_BRUS_TOKEN"}}'`.

## Development

- `make test race build`: Runs offline tests, `go vet`, race detector, and zero-CGO builds (race detection itself requires a C toolchain).
- `make bench`: Benchmarks stream parsing and 10k-entry history pagination.
- `make cross`: Cross-builds `windows/amd64` and `darwin/arm64` binaries (`CGO_ENABLED=0`).
- Public UI kit: [`components/`](components/README.md) (`github.com/QinYangWang/brus/components/...`) is a modular, standalone MyGo component library with an interactive showcase app (`make catalog`).
- See [Architecture & SDK](docs/architecture/overview.md), [HTTP v1](docs/protocol/http.md), and [osinput Plugin](docs/plugins/osinput.md).
