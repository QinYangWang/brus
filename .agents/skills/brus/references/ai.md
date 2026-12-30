# `ai` Package

Part of the [brus skill](../SKILL.md). Related: [agent](agent.md), [tools](tools.md), [durable](durable.md), [server-client](server-client.md).

## Messages and Content Blocks (`pi_types.go`, `transcript.go`)

`ChatMessage` is an interface with `GetRole() string` (roles: `"system"`, `"user"`, `"assistant"`, `"toolResult"`). Always pass and store these concrete types directly:

- `SystemMessage{Role:"system", Content string, ToolsAdded, ToolsRemoved, Sections, ...}`; `.Text()` returns `Content`. Tool state is carried by `ToolsAdded` / `ToolsRemoved` on system messages.
- `UserMessage{Role:"user", Content []ContentBlock, ...}`; construct with `ai.NewUserMessage(text string, images ...ai.ImageContent)`. `.Text()` joins text blocks.
- `AssistantMessage{Role:"assistant", Content []ContentBlock, API, Provider, Model, StopReason, Usage, ErrorMessage, ...}`; `.Text()` joins text, `.ToolCalls()` extracts `ToolCall`s. Reasoning lives in `ai.ThinkingContent` blocks (with per-block `Thinking` and `ThinkingSignature`), never a `Reasoning` string field.
- `ToolResultMessage{Role:"toolResult", ToolCallID, ToolName, Content []ContentBlock, Details any, IsError bool, Usage *Usage, ...}`.

Content blocks implement `ContentBlock` (`BlockType() string`): `TextContent` (`ai.TextBlock(s)`), `ThinkingContent` (`ai.ThinkingBlock(s)`), `ImageContent{Type:"image", Data:<base64>, MimeType:...}`, and `ToolCall`.

`ToolCall` is both a value and a `ContentBlock`: `{Type:"toolCall", ID, Name string, Arguments map[string]any, ArgumentsError string, ...}` with `RawArguments() string` (JSON string of `Arguments`) and `ai.NewToolCall(id, name, args)` / `ai.ParseToolCallArguments(raw)`. `ArgumentsError` non-empty marks malformed model arguments that must not be executed.

Persistence and JSON transport use `ai.MarshalMessage`, `ai.UnmarshalMessage`, `ai.MarshalMessages`, `ai.UnmarshalMessages`. Content blocks decoded from JSON normalize to pointer forms (`*ai.TextContent`, `*ai.ThinkingContent`, `*ai.ImageContent`, `*ai.ToolCall`) and `ai.AsAssistant`/`AsUser`/`AsSystem`/`AsToolResult` accept both value and pointer message forms. Any type switch on `ContentBlock` must handle both value and pointer cases (or use `ai.MessageText(m)` / `am.Text()` / `am.ToolCalls()`). `ai.ChatMessage` slices (`ai.Context.Messages`, `ai.TranscriptContext.Messages`) are NOT directly unmarshalable from raw JSON arrays — serialize messages with `ai.MarshalMessage` (as `durable.Entry` does).

Context building:
- `ai.NormalizeContext(ai.Context{SystemPrompt, Tools, Messages}) ai.TranscriptContext` prepends an initial `SystemMessage` carrying `ToolsAdded` (check `ai.CollapseSystemMessages(tc)` when combining system prompt with an existing system history so only one leading system message is sent).
- `ai.GetCurrentTools(messages)` resolves the active tool set from system `ToolsAdded`/`ToolsRemoved` deltas.

## Streaming and Completion (`registry.go`, `event_stream.go`)

One `StreamFunc` type everywhere (package funcs, `*ModelRegistry` methods, `agent.Agent`, `durable.ModelEndpoint`, `testutil.Offline`):

```go
type StreamFunc func(ctx context.Context, model Model, context TranscriptContext, options StreamOptions) *AssistantEventStream
```

- Package funcs: `ai.Stream(model, tc, opts) *AssistantEventStream`, `ai.StreamSimple(model, tc, simpleOpts)`, `ai.Complete(model, tc, opts) (AssistantMessage, error)`, `ai.CompleteSimple(...)`. `*ModelRegistry` has the same four methods (`DefaultModelRegistry()`, `NewModelRegistry()` / `CreateModels()`). `Stream` dispatches native wire implementations by `model.API` (never a `Provider` backend object).
- `StreamOptions`: `Context` (set to run context so `Abort` cancels HTTP), `APIKey`, `BaseURL`, `Headers`, `Env`, `HTTPClient`, `MaxTokens`, `ThinkingLevel` (`ai.ThinkingOff`, `ThinkingMinimal`, `ThinkingLow`, `ThinkingMedium`, `ThinkingHigh`, `ThinkingXHigh`, `ThinkingMax`), `Temperature`, `CacheRetention`, `SessionID`, `CacheKey`, `CacheAnchors`, `OnPayload`, `OnResponse`. `SimpleStreamOptions` also uses `ThinkingLevel` and converts via `.ToStreamOptions()`.
- Native `api.API` values: `ai.APIOpenAICompletions` (`"openai-completions"`), `ai.APIOpenAIResponses` (`"openai-responses"`), `ai.APIAzureOpenAIResponses`, `ai.APIOpenAICodexResponses`, `ai.APIAnthropicMessages`, Gemini native (`ai.API("google-generative-ai")`), `ai.APIGoogleVertex`. Declared constants without implementations (Bedrock Converse Stream, Mistral Conversations, Google Interactions, Pi Messages, image-generation APIs) return `ErrCodeProvider`.
- `AssistantEventStream`: `Events(ctx) <-chan StreamEvent` and terminal `Result(ctx ...context.Context) (AssistantMessage, error)` (consumers must drain events or call `Result` as documented in tests; producers pushing manual events on `NewAssistantEventStream()` must finish via `End(msg)` or `EventDone`/`EventError` per `event_stream.go` semantics — prefer `ai.NewImmediateAssistantStream(msg, err)` for synchronous results).
- `StreamEvent` fields: `Type` (`EventTextDelta` -> `Delta`, `EventThinkingDelta` -> `Delta`, `EventToolCallStart`/`EventToolCallDelta`/`EventToolCallEnd` (`toolcall_start`/`delta`/`end`), `EventDone` -> `Message`/`Reason`, `EventError` -> `Error`/`Err`), `ContentIndex`, `Partial`.

## Protocol Invariants (regression-tested)

- OpenAI Responses tool calls use composite IDs `call_id|item_id` internally; replay splits them back into `call_id` and `id` (`fc_...` guard) on `function_call` and sends bare `call_id` on `function_call_output`. Cross-model replay omits foreign item IDs.
- Anthropic replay emits `ThinkingContent` blocks in original order with per-block `signature` (`redacted` blocks carry `data` in `ThinkingSignature`); consecutive `toolResult` messages merge into one `user` turn with `is_error` preserved. API key auth uses `x-api-key`; OAuth (`sk-ant-oat` / Bearer) uses `Authorization: Bearer` plus `anthropic-beta` (`oauth-2025-04-20`) without `x-api-key`. Env key priority: stored credential -> `ANTHROPIC_AUTH_TOKEN` -> `ANTHROPIC_OAUTH_TOKEN` -> `ANTHROPIC_API_KEY`.
- OpenAI chat replay of assistant `ToolCall`s followed by `tool` results must satisfy strict tool-history pairing; when tools are disabled for a final/wind-down model turn, callers flatten tool history into plain text (see [durable.md](durable.md)).
- `max_output_tokens` on Responses/Azure is clamped to at least 16 when positive (`0` omits). `StopLength` maps `length` / `incomplete_details.reason=max_output_tokens` / Gemini `MAX_TOKENS`.
- Gemini native endpoint: `/models/<id>:streamGenerateContent?alt=sse` (or Vertex publisher path) with `x-goog-api-key` header for API keys and Bearer for Vertex OAuth; `STOP` with function calls maps to `StopToolUse`. Endpoint helpers accept base URLs or full endpoint URLs (`/chat/completions`, `/responses`, `/messages`). Azure uses `APIAzureOpenAIResponses` and an explicit endpoint.
- Tool argument validation `ai.ValidateToolArguments(tool ai.Tool, input map[string]any) (map[string]any, error)` and `ai.ValidateToolCall(tools, call)`: pure map input, integer coercion via truncation (string/float/`json.Number` truncated before `minimum`/`enum` checks), `"1"`/`"0"` boolean coercion, NO `default` injection, remote `$ref` rejected without network fetch, depth cap and cycle protection.
- Auth/OAuth: `ResolveProviderAuth`, `ProviderAuth` (`APIKeyAuth`, `OAuthAuth`), `CredentialStore` / `InMemoryCredentialStore`, `RefreshStoredOAuthCredential`, `AnthropicOAuthClientConfig()`, `OpenAICodexOAuthClientConfig()`, PKCE + device-code helpers in `oauth.go`. Browser redirect completion is manual code/URL paste (`CompleteProviderLogin`), no automatic loopback listener.

## Scope Boundaries (Intentional)

- `ai` native protocols do not implement Bedrock Converse Stream, Mistral Conversations, Google Interactions, Pi Messages, or image-generation wire APIs; built-in catalog is curated (~21 models), custom models register via `ModelRegistry` or `ProviderInput`. OAuth browser redirect uses manual code paste. `ai.Context`/`TranscriptContext` are in-memory/request types, not HTTP JSON bodies.
