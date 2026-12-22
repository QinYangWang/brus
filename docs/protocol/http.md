# HTTP v1

所有路由要求 Authorization 请求头，值为 Bearer 加空格及令牌。使用 JSON，成功返回 200。401 表示未认证，403 表示只读令牌试图写入，409 表示操作未被接受。

| 方法 | 路由 | 输入或结果 |
| --- | --- | --- |
| GET | /v1/health | "ok" |
| GET | /v1/info | Workspaces、Models、ReadOnly |
| GET | /v1/workspaces | 工作区 ID 数组 |
| GET | /v1/sessions | 会话列表 |
| GET | /v1/sessions/{id} | 单个会话 |
| POST | /v1/sessions/{id}/fork | JSON 字符串标题，返回新会话 ID |
| POST | /v1/sessions | {"Workspace":"local","Model":"fake","Title":"demo"}，返回会话 ID |
| GET | /v1/sessions/{id}/snapshot | before 可选，排除该 Entry ID，向前取 100 条 |
| GET | /v1/sessions/{id}/events | SSE，Last-Event-ID 指定已处理游标 |
| POST | /v1/sessions/{id}/submissions | {"Key":"unique","Prompt":"read go.mod"}，返回运行 ID |
| POST | /v1/runs/{id}/cancel | 取消运行 |
| POST | /v1/approvals/{id}/decision | JSON 布尔值 true 或 false |

先取快照再订阅[事件](events.md)。提交重试应保持相同的 Key 和 Prompt。

创建时 Mode 可为 ask、read 或 write，Effort 可为 low、medium 或 high。提交可附 Wake（Unix 秒）和 Steer（布尔）。排队返回预分配的运行 ID，运行中即时指示返回当前运行 ID。快照包含 Tasks、Change 和 Usage。审批只适用于指定的 Task ID。
