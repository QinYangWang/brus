# `internal/config`, `server`, `client`

Part of the [brus skill](../SKILL.md). Related: [ai](ai.md), [tools](tools.md), [durable](durable.md), [desktop](desktop.md).

- `internal/config` builds host runtime: `tools.Builtins(tools.Options{SkillsDirs: allSkillDirs})` plus optional `Agent`, `AskUserQuestion`, `computer`, MCP tools, and `durable.ModelEndpoint` map (`BRUS_API` `magpie`/`chat`/`gemini`/`deepseek`/`openrouter`/`ollama` -> `ai.APIOpenAICompletions`, `responses` -> `ai.APIOpenAIResponses`, `anthropic` -> `ai.APIAnthropicMessages`, `gemini-native` -> `ai.API("google-generative-ai")`, `azure` -> `ai.APIAzureOpenAIResponses` with required `BRUS_ENDPOINT`), passed via `durable.Config{Tools, Models, BeforeToolCall, ...}`. Magpie discovery (`magpie.go`) lists `/models` and keeps free model IDs unless a specific model is pinned. `BRUS_RATE` is not part of config.
- `server/http.go` routes under `/v1`: health/info, workspaces/git (`status` metadata-only, on-demand `diff` and `file` bounded at 1 MiB via `os.OpenRoot`, `commit`), sessions CRUD/fork/mode/title, submissions/action/queue, branches/branch, state, run cancel, approvals, questions, providers (models, catalog, login, subscription), settings, event watch/SSE. Scoped tokens in `access.go` restrict routes/scopes; test owner vs observer vs scoped grants when adding endpoints.
- `client.Client` interface is implemented by local `*durable.Runtime` (matching methods) and `client.Remote` (HTTP + bearer token). Update `desktop` fake clients when adding methods to `client` extension interfaces.

## Environment Variables

- Key env vars: `BRUS_DB`, `BRUS_ROOTS`, `BRUS_MODEL`, `BRUS_API` (`magpie`, `chat`, `responses`, `anthropic`, `gemini`, `gemini-native`, `azure`, `ollama`, `deepseek`, `openrouter`), `BRUS_ENDPOINT` (full endpoint URL, required for `azure`), `BRUS_URL`/`BRUS_TOKEN`, `BRUS_SKILLS`, `BRUS_CONFIG`, `BRUS_PROVIDERS_FILE`. Auth envs: `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`/`ANTHROPIC_AUTH_TOKEN`/`ANTHROPIC_OAUTH_TOKEN`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`, `AZURE_API_KEY`, `DEEPSEEK_API_KEY`, `OPENROUTER_API_KEY`, `MAGPIE_API_KEY`.
