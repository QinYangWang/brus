# Service Boundary

Once a submission transaction commits, execution is owned by the server process; client disconnection only ends event streaming. Bearer tokens distinguish owners from read-only observers. Authorization covers the entire instance, and workspaces are pre-registered by the server. The loopback HTTP port can be forwarded over SSH. `Remote.Watch` reconnects periodically with the last processed sequence cursor and drops duplicates. See [HTTP v1](../protocol/http.md).

`BRUS_GRANTS` is a JSON array of scoped tokens, each specifying `Token`, `Workspaces`, optional `Sessions`, and `Observer`. Tokens must be at least 16 characters long and unique. Inject real tokens through protected server configuration:

```json
[{"Token":"<replace-with-random-token>","Workspaces":["api"],"Sessions":["<session-id>"],"Observer":true}]
```

`Workspaces` must be non-empty. When `Sessions` is omitted, the token may access all sessions in those workspaces. When `Sessions` is set, access is restricted to that intersection and creating or forking sessions is disallowed. Scoped tokens cannot create sessions defaulting to `write` mode, and `Observer` tokens are strictly read-only. Session scoping restricts session record access; files within a workspace remain visible to agents running in that workspace. Use separate roots and instances for hard filesystem isolation. Owner tokens additionally control `/v1/providers*` and `/v1/settings` (non-secret runtime configuration and Beagle guard settings persisted in `config.json`); observer and scoped grant tokens receive `403`.
