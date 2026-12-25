# Models

`Provider.Stream` receives a context, request, and text delta callback, returning a `Result` with the final message, token counts, and stop reason. `Chat` consumes SSE `data:` frames, merges streamed tool call arguments by `index`, and errors on unexpected truncation. A terminal `finish_reason: "length"` is returned as stop reason `length` without validating partial tool call arguments; Anthropic `stop_reason: "max_tokens"` also maps to `length`, so the runtime rejects the affected calls instead of executing them. HTTP `429` and `5xx` responses retry up to twice before stream acceptance; accepted streams are never retried at the connection layer.

In-stream `error` frames never expose raw upstream metadata. Rate-limit or quota errors normalize to `model HTTP 429: rate limit or quota reached`, which the desktop UI translates into a prompt to retry or switch models.

`internal/config`'s Magpie integration connects only to loopback (`http://127.0.0.1:3425/v1` unless `BRUS_ENDPOINT` overrides it with another loopback URL when `BRUS_API=magpie`). When `BRUS_MODEL` is unset, it fetches `/v1/models` and registers only routes ending in `-free`, `:free`, or `/free` to avoid consuming subscription quota. When `BRUS_MODEL` is set, only that exact model is registered. Offline tests use `internal/testutil.Offline`.

The Responses and Anthropic adapters apply protocol-specific input encoding and terminal event validation. `Message.Images` carries `{MediaType, Base64}` payloads. Multimodal `role: "tool"` messages are encoded per protocol:
- **Anthropic Messages**: `tool_result.content` becomes a block array containing `text` (when non-empty) and `image` base64 source blocks.
- **OpenAI Responses**: `function_call_output.output` becomes an array containing `input_text` (when non-empty) and `input_image` data URL blocks.
- **OpenAI Chat Completions**: `role: "tool"` keeps string `content`; images collected across consecutive `role: "tool"` messages are flushed immediately afterward in a single follow-up `role: "user"` multimodal message (`image_url` data URLs).

`Progress` receives publicly returned reasoning deltas (`reasoning_content`/`reasoning` for Chat Completions, reasoning summary deltas for Responses, and `thinking_delta` for Anthropic Messages). The durable worker persists these immediately as `thinking.delta` events and closes with `thinking.completed`, so thinking progress is visible while the model call is still running. `Usage` tracks input/output counts, `CachedInput` (parsed from Anthropic `cache_read_input_tokens`, Responses `input_tokens_details.cached_tokens`, and Chat Completions `prompt_tokens_details.cached_tokens`), and optional estimated cost (`Rate`). `Request` exposes `CacheKey` (forwarded as `prompt_cache_key` on OpenAI Responses), `CacheAnchors` (up to 2 ephemeral message cache breakpoints on Anthropic alongside the system block breakpoint), and `DisableTools` (omits tool schemas for graceful turn-budget wind-down). All three adapters share HTTP retry and cancellation behavior.

## Provider Runtime & Credential Storage

The `durable` runtime holds a `providerStore`: metadata is stored at `Config.ProvidersPath` (set by `internal/config.Local()` to `providers.json` next to the database; kept in memory when empty), and sensitive credentials (API keys or subscription OAuth token JSON) live in `durable.SecretStore` (encrypted file store when `ProvidersPath` is set, in-memory otherwise). See [Storage](storage.md) for the file format.

Loading metadata and rebuilding the model table do not read secrets. Credentials are loaded lazily on `Stream` outside locks and SQLite transactions, cached in memory on success, and retried on subsequent calls after failure. SDK callers may inject a custom `Config.Secrets` implementation.

`AddProvider` validates HTTPS or loopback URLs, optionally probes `/models`, writes secrets to `SecretStore`, atomically updates metadata, and calls `rebuildProviders` to hot-swap `Engine.Providers`. Removing a provider deletes its stored secret and registered routes. Conflicting model IDs across providers are exposed as `<providerID>/<model>` aliases via `aliasedProvider`. Subscription adapters refresh expiring OAuth tokens and persist updated tokens through the same store. Workers snapshot providers under `modelMu.RLock()` via `engineSnapshot()`.
