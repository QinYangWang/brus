# Execution Engine

`Engine.Step` generates one model turn. `Invoke` / `InvokeStream` checks approvals and passes a 30-second timeout context. `Run` processes up to 16 turns. When every tool call in a turn is a known `Safe` tool, `Run` preflights calls in source order and executes them concurrently, returning results in source order; any other batch keeps serial execution. A response with stop reason `length` never executes its tool calls: each call gets an `agent.TruncatedToolContent` error result instead. `Transform` can reshape the message history before provider calls. `Tool.Guidelines` supplies tool-specific rule bullets for the system prompt. Custom tools execute in the host process and must be trusted, respect cancellation, and constrain paths and output sizes.

`agent.BuildSystemPrompt` builds a structured prompt from a preamble, sorted tool list with descriptions, derived and custom rules (including `Tool.Guidelines`), an optional append addendum, project context files wrapped as `<project_instructions path="...">`, the model name, and the working directory. `LoadWorkspacePrompt` reads `.brus/SYSTEM.md`, `.brus/APPEND_SYSTEM.md`, and the first root context file (`AGENTS.override.md`, `AGENTS.md`, `AGENTS.MD`, `CLAUDE.md`, or `CLAUDE.MD`) through `os.Root`, skipping non-regular, blank, and files over 64 KiB. `LoadAgentPrompt` reads host-level `SYSTEM.md`, `APPEND_SYSTEM.md`, and a context file from the agent directory.

File tools restrict paths with `os.Root`. `read` and `edit` cap input size at 64 KiB, and `edit` requires the target snippet to match exactly once. Writes use a same-directory temp file followed by `Rename`. Approvals bind to a task ID and full argument JSON (which cannot prevent external modification of the target file while approval is pending).

`Before` runs after context transformation and tool schema sorting; `After` runs only on successful model responses. Custom tools may implement `Execute`, `Stream` (receiving incremental output callbacks), or `ExecuteRich` (returning `ToolResult{Text, Images}` for multimodal tool responses). `InvokeStream` truncates `Text` at 65,536 bytes and caps `Images` at 4 images, each with at most 4 MiB of base64 payload (invalid empty entries are dropped; exceeding limits produces a tool error string).

Recovery policies (`Tool.Replay`):
- `Safe`: Read-only, unapproved execution allowed, eligible for automatic retry after interruption.
- `Verify`: Requires approval before execution; produces a durable change preview before applying writes. If interrupted, enters `unknown` unless the on-disk file already matches the persisted proposal.
- `Never`: Requires explicit approval every time; never auto-replayed after a crash.

`BRUS_SHELL=1` enables only Linux Bubblewrap isolation. The runtime never forwards API keys or server tokens to shell commands. `BRUS_COMPUTER_USE=1` registers `tools.Computer(nil)`:
- `computer_windows` (`Safe`): lists capturable windows and main display logical size.
- `computer_screenshot` (`Safe`, `ExecuteRich`): captures the main display or a window, downscales proportionally (default `max_width=1280`, clamped `[320, 2560]`), encodes JPEG (`quality=80`), and returns scaling metadata plus the image.
- `computer_action` (`Never`): runs one synthetic input action (`move`, `click`, `drag`, `scroll`, `key`, `type`). Sensitive typed text is not echoed back in tool outputs or logs.

Skill files loaded via `BRUS_SKILLS` are returned directly into model context as read-only tools.
