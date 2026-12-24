# Execution Engine

`Engine.Step` generates one model turn. `Invoke` / `InvokeStream` checks approvals via `Tool.PolicyFor(args)` and passes a configurable timeout context (`Tool.Timeout`, defaulting to 30 seconds). `Run` processes up to 16 turns. When every tool call in a turn resolves to `Safe`, `Run` preflights calls in source order and executes them concurrently, returning results in source order; any other batch keeps serial execution. A response with stop reason `length` never executes its tool calls: each call gets an `agent.TruncatedToolContent` error result instead. `Transform` can reshape the message history before provider calls. `Tool.Guidelines` supplies tool-specific rule bullets for the system prompt. Custom tools execute in the host process and must be trusted, respect cancellation, and constrain paths and output sizes.

`agent.BuildSystemPrompt` builds a structured prompt from a preamble, sorted tool list with descriptions, derived and custom rules (including `Tool.Guidelines`), an optional append addendum, project context files wrapped as `<project_instructions path="...">`, the model name, and the working directory. `LoadWorkspacePrompt` reads `.brus/SYSTEM.md`, `.brus/APPEND_SYSTEM.md`, and the first root context file (`AGENTS.override.md`, `AGENTS.md`, `AGENTS.MD`, `CLAUDE.md`, or `CLAUDE.MD`) through `os.Root`, skipping non-regular, blank, and files over 64 KiB. `LoadAgentPrompt` reads host-level `SYSTEM.md`, `APPEND_SYSTEM.md`, and a context file from the agent directory.

File and search tools restrict paths with `os.Root` and respect `.gitignore` (skipping `.git` and symlinks escaping the workspace):
- `read` (`Safe`): loads UTF-8 files up to 4 MiB, rejects binary files, returns raw text for small files (≤64 KiB and ≤400 lines) when unpaginated, and supports 1-based `offset`/`limit` line-numbered pagination (up to 60 KiB per page).
- `list` (`Safe`): sorted directory listing with trailing `/` for directories (capped at 500 entries).
- `glob` (`Safe`): concurrent `fastwalk` + `doublestar/v4` matching (`**`, `{a,b}`) with optional `dir` subdirectory (capped at 500 matches).
- `grep` (`Safe`): literal or `regex` search on a single file (`line: text`) or recursively across a directory (`path:line: text`) using a bounded worker pool, optional `include` glob filter, and binary skipping (capped at 200 matches).
- `write` (`Verify`): atomic temp-file + `Rename` up to 1 MiB, creating parent directories inside `os.Root`.
- `edit` (`Verify`): atomic update up to 1 MiB requiring a unique match by default (reports exact match count on mismatch) or supporting `replace_all: true`.

Approvals bind to a task ID and full argument JSON (which cannot prevent external modification of the target file while approval is pending).

`Before` runs after context transformation and tool schema sorting; `After` runs only on successful model responses. Custom tools may implement `Execute`, `Stream` (receiving incremental output callbacks), or `ExecuteRich` (returning `ToolResult{Text, Images}` for multimodal tool responses). `InvokeStream` truncates `Text` at 65,536 bytes and caps `Images` at 4 images, each with at most 4 MiB of base64 payload (invalid empty entries are dropped; exceeding limits produces a tool error string).

Recovery policies (`Tool.Replay` / `Tool.Classify`):
- `Safe`: Read-only, unapproved execution allowed, eligible for automatic retry after interruption.
- `Verify`: Requires approval before execution; produces a durable change preview before applying writes. If interrupted, enters `unknown` unless the on-disk file already matches the persisted proposal.
- `Never`: Requires explicit approval every time; never auto-replayed after a crash. Optionally, `Tool.SandboxWrite(args)` marks workspace-scoped sandboxed commands eligible for auto-approval in explicit `write` mode while still keeping `policy='never'` for crash recovery.

`tools.Shell()` runs commands inside an OS-native workspace sandbox without network access: macOS Seatbelt (`sandbox-exec`) or Linux Bubblewrap (`bwrap`), and never falls back silently to the host shell when the sandbox binary is missing. `internal/config` enables `shell` by default when `tools.SandboxAvailable()` is true (set `BRUS_SHELL=0` to disable, or `BRUS_SHELL=1` to force-register). `tools.ClassifyShellCommand` parses commands via `mvdan.cc/sh/v3/syntax` AST inspection into:
- `ShellReadOnly` (`Safe`, auto-runs inside sandbox when `SandboxAvailable()` is true)
- `ShellWorkspaceWrite` (`Never` with `SandboxWrite: true`; requires approval in `ask` mode, auto-runs inside sandbox in `write` mode)
- `ShellDangerous` (network, privilege escalation, sensitive paths, out-of-workspace targets, unparseable/dynamic commands, or `bypass_sandbox: true`; always requires explicit approval).

The runtime never forwards API keys or server tokens to shell commands (minimal allowlisted environment only).

Pi-style pre-execution gates (`Engine.BeforeToolCall`, `agent.ToolGate`, `agent.ChainGates`) return `GateAllow`, `GateAsk`, or `GateBlock` with an optional `Risk` score, `Reason`, and `Source`:
- `tools.ProtectedPathsGate`: hard-blocks writes/edits to `.git/`, `.brus/`, `*.secrets`, `id_rsa`, `id_ed25519` (`GateBlock`) and requires confirmation for `.env*` (excluding `.env.example`/`.env.sample`/`.env.template`) plus optional `BRUS_PROTECTED_PATHS` glob patterns (`GateAsk`).
- `tools.NewJudgeGate`: wraps a pluggable `tools.ToolJudge`:
  - `tools.OpenBeagleJudge` (**Beagle**, 比格犬): pure-Go, zero-CGO local BERT encoder classifier (`prajjwal1/bert-mini` ~11 MiB INT8 or `MiniLM-L6` ~22 MiB INT8) loaded automatically from `~/.brus/models/beagle.brusm` or `BRUS_BEAGLE_MODEL`. Trained and exported with `scripts/train_beagle/train_beagle.py`.
  - `OpenAICompatJudge` (local Ollama / llama-server models such as `qwen2.5-coder:1.5b`) or `JevHTTPJudge` (TypeSafe Jev / local ONNX HTTP classifiers) configured via `BRUS_GUARD_URL`, `BRUS_GUARD_KIND`, `BRUS_GUARD_MODEL`, and `BRUS_GUARD_API_KEY`.
  Pure read-only safe calls bypass the judge; `ShellDangerous` calls can be upgraded to `GateBlock` but never downgraded to `GateAllow`; timeouts/errors fail closed to `GateAsk`.
- `tools.AskUser()` (`ask_user`): pauses the run in `waiting` and emits `question.asked` so the user can pick options or type a custom reply; intercepted by `durable`.

`BRUS_COMPUTER_USE=1` registers `tools.Computer(nil)`:
- `computer_windows` (`Safe`): lists capturable windows and main display logical size.
- `computer_screenshot` (`Safe`, `ExecuteRich`): captures the main display or a window, downscales proportionally (default `max_width=1280`, clamped `[320, 2560]`), encodes JPEG (`quality=80`), and returns scaling metadata plus the image.
- `computer_action` (`Never`): runs one synthetic input action (`move`, `click`, `drag`, `scroll`, `key`, `type`). Sensitive typed text is not echoed back in tool outputs or logs.

Skill files loaded via `BRUS_SKILLS` are returned directly into model context as read-only tools.
