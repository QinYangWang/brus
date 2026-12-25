# HTTP v1

All routes require an `Authorization: Bearer <token>` header and exchange JSON (returning HTTP `200` on success). `401` indicates missing/invalid authentication, `403` indicates insufficient privilege (for example a read-only observer attempting a write), and `409` indicates a rejected state transition.

| Method | Route | Input / Output |
| --- | --- | --- |
| `GET` | `/v1/health` | `"ok"` |
| `GET` | `/v1/info` | `Workspaces`, `Models`, optional `ModelsWithoutEffort`, `ModelProviders` |
| `GET` | `/v1/workspaces` | Array of workspace IDs |
| `POST` | `/v1/workspaces` | Owner token only. `{"name":"api","root":"/path/to/dir"}`; returns updated `Info` (`403` for observer/scoped) |
| `POST` | `/v1/workspaces/remove` | Owner token only. `{"name":"api"}`; removes workspace registration and its idle sessions without deleting local files; returns updated `Info` (`403` for observer/scoped, `409` if unknown or has a running session) |
| `GET` | `/v1/sessions` | Session list |
| `GET` | `/v1/sessions/{id}` | Single session |
| `POST` | `/v1/sessions/{id}/title` | `{"title":"New title"}`; renames session and emits `session.renamed` |
| `POST` | `/v1/sessions/{id}/delete` | Owner token only. Deletes an idle session and its records (`409` if running, `403` for observer/scoped) |
| `POST` | `/v1/sessions/{id}/fork` | JSON string title; returns new session ID |
| `POST` | `/v1/sessions/{id}/mode` | `{"mode":"trust"}`; updates permission mode (`ask`, `read`, `write`, `trust`) and emits `session.profile`. Scoped tokens cannot switch to `write` or `trust`. |
| `GET` | `/v1/sessions/{id}/branches` | Lists leaf and fork nodes in the session's entry tree (`BranchInfo[]`). |
| `POST` | `/v1/sessions/{id}/branch` | `{"entryId":42}`; moves `session.leaf_id` to an existing entry in the same idle session and emits `session.branched` (`403` for observer/out-of-scope). |
| `GET` | `/v1/sessions/{id}/state` | Returns the SQLite-backed `BranchState` (`goal`, `done`, `active`, `todo`, `deadEnds`) along the active branch. |
| `GET` | `/v1/sessions/{id}/delivery` | Returns the latest `DeliveryView` (autonomy, status, branch, workdir, commit/PR, verification verdict). |
| `POST` | `/v1/sessions/{id}/delivery/land` | Owner token only. Merges the isolated worktree branch back into its base branch and cleans up the worktree (`403` for observer/scoped). |
| `POST` | `/v1/sessions/{id}/delivery/discard` | Owner token only. Removes the isolated worktree and deletes its non-protected branch (`403` for observer/scoped). |
| `POST` | `/v1/sessions` | `{"Workspace":"local","Model":"gpt-4.1-mini","Title":"Code review"}`; returns session ID |
| `GET` | `/v1/sessions/{id}/snapshot` | Optional `before` Entry ID (exclusive, previous 100 entries). Each entry includes `RunID`, `Status`, `Created`, `Finished` (Unix seconds) for turn grouping and duration display. |
| `GET` | `/v1/sessions/{id}/events` | SSE stream; `Last-Event-ID` specifies the last processed cursor |
| `POST` | `/v1/sessions/{id}/submissions` | `{"Key":"unique","Prompt":"Inspect go.mod","Profile":{"Model":"gpt-4.1-mini","Effort":"medium","Mode":"ask"}}`; returns run ID |
| `POST` | `/v1/runs/{id}/cancel` | Cancel run |
| `POST` | `/v1/approvals/{id}/decision` | JSON boolean `true` or `false` |
| `POST` | `/v1/questions/{id}/answer` | `{"answer":"..."}`; answers a pending `ask_user` task and resumes the run (`403` for observer or out-of-scope grants) |

Fetch a snapshot before subscribing to [events](events.md). Keep the same `Key` and `Prompt` when retrying submissions.

On session creation, `Mode` accepts `ask`, `read`, `write`, or `trust`, and `Effort` accepts `low`, `medium`, or `high`. In `trust` mode (Pi-style trust), non-blocked tool calls run immediately without per-call approval prompts; `GateBlock` policy blocks and server read-only mode still apply, and forking resets `trust` to `ask`. Submissions accept optional `Wake` (Unix seconds), `Steer` (boolean), and `Delivery` (`autonomy`: `autopilot` (default)\|`pr`\|`local`, `verifyCmd`, `requireVerifier`, `worktree`, `baseBranch`, `branch`, `maxGateRetries`) to activate autonomous shipping mode with completion gate, local `gh` CLI PR/CI/merge tools, and optional isolated git worktree. An optional `Profile` (`Model`, `Effort`, `Mode`) updates the session profile in the same transaction and emits `session.profile` when the turn starts immediately (idle session and non-full queue); queued or steer submissions do not alter session settings. An empty `Effort` restores default reasoning. Queued submissions return a pre-allocated run ID; mid-run steering returns the active run ID. Snapshots include `Tasks` (with derived `CallID` and live tail `Output` for running tool tasks), `Change`, `Usage`, optional `PartialThinking` (live tail of `thinking.delta` while running), optional `ApprovalReason` (from `tool.judged` events), optional `Question` (`taskId`, `question`, `options`, `multiSelect`) when paused on `ask_user`, and optional `Plan` / `Delivery` when present. Approvals apply strictly to the specified task ID.

## Provider Configuration (Owner Token Only)

Only the server owner token may call `/v1/providers*`. Unauthenticated requests return `401`; observer and `WithGrants` scoped tokens return `403` even for `GET`. No response ever contains plaintext keys or tokens.

| Method | Route | Input / Output |
| --- | --- | --- |
| `GET` | `/v1/providers` | Array of non-sensitive `ProviderSpec` objects (ID, name, protocol, BaseURL, models, key prefix/suffix hints, quota) |
| `POST` | `/v1/providers` | `ProviderInput` (`Name`, `Kind`, `API`, `BaseURL`, `Models`, `Key`); returns updated list |
| `POST` | `/v1/providers/remove` | `{"id":"..."}`; deletes provider and its stored secret; returns remaining list |
| `GET` | `/v1/providers/catalog` | Subscription presets (ChatGPT, Claude, GitHub Copilot, Grok, Kimi Code, Vercel Token Pass, MiMo Token Plan) |
| `POST` | `/v1/providers/subscription/token` | `{"catalog":"...","token":"..."}`; adds subscription by token |
| `POST` | `/v1/providers/subscription/import` | `{"catalog":"..."}`; imports locally logged-in credentials on the server host |
| `POST` | `/v1/providers/login/start` | `{"catalog":"..."}`; starts OAuth PKCE or device-code login; returns `ProviderLogin` |
| `POST` | `/v1/providers/login/status` | `{"id":"..."}`; polls login status |
| `POST` | `/v1/providers/login/complete` | `{"id":"...","code":"..."}`; finishes login with pasted callback URL or auth code |
| `POST` | `/v1/providers/models` | `{"baseUrl":"...","key":"..."}`; fetches candidate model IDs from `/models` |
| `POST` | `/v1/providers/models/set` | `{"id":"...","models":["..."]}`; updates enabled model subset and rebuilds runtime provider map |

## Runtime Settings & Beagle Guard (Owner Token Only)

Only the server owner token may call `/v1/settings`. Unauthenticated requests return `401`; observer and `WithGrants` scoped tokens return `403` even for `GET`. No secrets, API keys, or tokens are ever stored in `config.json` or returned by `/v1/settings`.

| Method | Route | Input / Output |
| --- | --- | --- |
| `GET` | `/v1/settings` | Returns `SettingsView` (`settings`, `configPath`, `beagleStatus`: `"model"` \| `"rules"` \| `"disabled"` \| `"error"`, `beagleDetail`, `restartRequired`) |
| `POST` | `/v1/settings` | Validates, hot-applies gate settings outside transactions, writes `config.json`, and returns updated `SettingsView` |

### Model Grouping & Reasoning Effort

`GET /v1/info`'s optional `ModelProviders` maps full model IDs to provider display names for owner tokens only (omitted for observer and scoped tokens). Selection and submission always use raw model IDs.

`ModelsWithoutEffort` lists full model IDs known not to accept reasoning effort parameters (currently Anthropic Messages routes, including Claude subscriptions). Omitted when empty. Clients hide the effort control for listed routes and send an empty `Effort` on create/submit.
