# Brus

Go 编写的本地优先 Coding Agent。一个运行时支持原生 MyGo 桌面、命令行、独立服务和嵌入式 SDK。

## 快速开始

安装 Go 1.27.5，在项目根目录运行。首次构建需要下载模块，之后 fake 模型完全离线。

```sh
go run ./cmd/brus chat read README.md
go run ./cmd/brus list
go run ./cmd/brus-desktop
```

桌面使用 MyGo Native UI，需要桌面图形环境。选择工作区和模型后发送第一条消息创建会话。用 Ctrl/Cmd + Enter 发送。左侧切换会话，Details 查看运行信息，Earlier 按页读取旧消息。

fake 用于验证工具链。输入 `read go.mod` 读取指定文件，`write demo.txt hello` 发起写入审批，`delegate read go.mod` 交给只读子会话，启用隔离执行后可用 `shell pwd` 请求审批。其他输入读取 README.md。它不会推理。命令行中用以下方式继续会话。

```sh
go run ./cmd/brus send SESSION_ID read go.mod
go run ./cmd/brus show SESSION_ID
go run ./cmd/brus events SESSION_ID
go run ./cmd/brus approve TASK_ID
go run ./cmd/brus deny TASK_ID
go run ./cmd/brus cancel RUN_ID
go run ./cmd/brus fork SESSION_ID
go run ./cmd/brus steer SESSION_ID read README.md
go run ./cmd/brus schedule SESSION_ID 15m read go.mod
```

events 回放后持续监听。send 在会话忙时排队，steer 在下一次模型生成前插入指示，schedule 的延迟接受 Go duration。fork 复制已完成回合。BRUS_KEY 可指定 send 的幂等键。嵌入式进程退出时任务暂停，下次打开恢复。一个数据库同一时刻只允许一个运行时。如需同时打开多个客户端，请使用服务模式。

## 真实模型

在运行 Agent 的主机设置 OPENAI_API_KEY 和 BRUS_MODEL，例 `export BRUS_MODEL=gpt-4.1-mini`。默认使用 OpenAI Chat Completions。可通过 BRUS_ENDPOINT 配置完整兼容端点，需支持流式工具调用和 stream_options.include_usage。除回环地址外要求 HTTPS。桌面创建会话时可选 fake 或配置的模型。

| BRUS_API | 接口 | 密钥环境变量 |
| --- | --- | --- |
| chat（默认） | OpenAI Chat Completions | OPENAI_API_KEY |
| responses | OpenAI Responses | OPENAI_API_KEY |
| anthropic | Anthropic Messages | ANTHROPIC_API_KEY |
| gemini | Gemini 兼容接口 | GEMINI_API_KEY |
| deepseek | DeepSeek 兼容接口 | DEEPSEEK_API_KEY |
| openrouter | OpenRouter 兼容接口 | OPENROUTER_API_KEY |
| ollama | 本机 11434 兼容接口 | OLLAMA_API_KEY（可选） |

BRUS_ENDPOINT 覆盖所选接口的完整地址。BRUS_RATE 接受每百万输入和输出 token 的美元价格，如 `{"Input":1,"Output":4}`。估算不计缓存、阶梯价格和额外服务费。BRUS_EFFORT 可设 low、medium 或 high，需模型支持。各兼容服务的工具和流式选项取决于具体模型。

## 工作区与权限

默认把首次启动目录注册为 local，数据库为 ~/.brus/brus.db。重启时保持工作区配置一致。切换项目集合时指定另一份数据库。

```sh
export BRUS_DB="$HOME/.brus/team.db"
export BRUS_ROOTS='{"api":"/projects/api","web":"/projects/web"}'
export BRUS_WORKSPACE=api
```

仅注册信任且不含密钥的项目目录。模型可读取其中的文件，包括隐藏文件。真实模型会收到对话和工具结果，SQLite 会保留这些数据。工作区内的硬链接和挂载点也可能包含敏感数据。数据库应保存在工作区外的私有目录。

内置 read、list、glob、grep 可直接执行，write 和 edit 逐次审批。BRUS_READ_ONLY=1 禁止工具写入。审批前核对完整路径和参数。unknown 表示之前的写入可能已生效，先核对磁盘，再用 approve 确认已生效或 deny 取消，不会自动重放。服务不提供直接执行命令的 HTTP 路由。

新会话可选 ask（默认）、read 或 write。CLI 用 BRUS_MODE 选择。write 预先授权工作区文件写入，Shell 和 MCP 仍逐条审批。fork 会把 write 恢复为 ask。BRUS_WORKERS 控制后台并发数，默认 3，上限 64。

## 扩展

- BRUS_SKILLS 指向受信任的技能根目录。每个子目录中的 SKILL.md 注册为 skill_目录名 工具。
- BRUS_MCP 指向可信的 MCP Streamable HTTP 服务。发现的工具以 mcp_ 开头。批准前检查传出参数。外部服务独立管理权限。
- BRUS_SHELL=1 启用 Linux Bubblewrap 工具。要求系统安装 bwrap 并允许创建隔离命名空间。命令可以修改挂载到 /work 的工作区，系统命令目录只读，网络隔离，环境变量使用固定白名单。隔离失败时停止执行。只在可信项目启用。
- 可在 Go 中注册自定义模型和工具，通过 Engine.Before、After、Transform 接入模型调用。详见 [扩展说明](docs/architecture/agent.md)。

## 持久服务

在服务端设置 BRUS_TOKEN 为至少 16 字符的随机令牌。可另设 BRUS_OBSERVER 只读令牌。两者必须不同，均覆盖整个实例。BRUS_GRANTS 可配置额外的工作区或会话令牌，详见 [授权与连接](docs/architecture/remote.md)。不同信任域请使用独立实例。

```sh
go run ./cmd/brus-server
```

服务仅监听 127.0.0.1:7331。跨主机先执行 `ssh -N -L 7331:127.0.0.1:7331 user@host`。客户端设置相应 BRUS_TOKEN 后运行以下命令。客户端无需模型密钥。

```sh
export BRUS_URL=http://127.0.0.1:7331
go run ./cmd/brus info
go run ./cmd/brus-desktop
```

桌面也支持在本地实例旁添加多台服务器。保持 BRUS_URL 为空，设置 BRUS_SERVERS 为 `{"团队":{"URL":"http://127.0.0.1:7332","TokenEnv":"TEAM_BRUS_TOKEN"}}`，从左栏切换。令牌值单独存入 TEAM_BRUS_TOKEN。

## 开发

`make test race build` 运行离线测试、vet、竞态检测及三个无 CGO 构建。竞态检测自身需要 C 工具链。运行 `make bench` 测量流解析和万条历史分页。运行 `make cross` 生成 Windows amd64、macOS arm64 二进制。详见 [架构与 SDK](docs/architecture/overview.md)、[HTTP](docs/protocol/http.md)。
