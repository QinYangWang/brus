# ADR 001 · 嵌入式任务状态机

## Context

本地桌面要能直接调用 Go 代码。远程客户端断线后，执行状态需要继续保存在另一台主机上。

## Decision

统一 Client 接口，使用 SQLite 事务存储显式任务和事件。读操作按游标重放，写入不确定时由用户核实。选择 modernc.org/sqlite 以便无 CGO 编译。MyGo 稳定模块 v0.11.1 直接渲染原生视图。

## Alternatives

独立工作流服务增加运维成本。全量确定性重放要求对工具和代码升级施加更多约束。纯内存实现无法满足重启恢复。

## Consequences

单库单运行时，跨进程使用服务。长历史要分页，事件需要未来的保留策略。无法保证外部副作用恰好一次。

## 参考基线

- [Pi](https://github.com/earendil-works/pi/tree/44c44ee2188c2ff9de33e815408415327e336918/packages) 的模型类型、循环与 durable 规范指导了分步执行和游标。
- [MyGo](https://github.com/egoist/mygo/tree/v0.11.1/examples/markdown-chat) 的原生聊天示例用于核对列表、流式 Markdown 和 UI 调度。
- [Herdr](https://herdr.dev/) 产品页于 2026-12-22 查阅，借鉴后台会话和重新连接。
- 可靠执行设计对照 [go-workflows](https://github.com/cschleiden/go-workflows/tree/48e811947bece0a2a9993d85edcf9a0f3a7e486b)、[turbine](https://github.com/YakirOren/turbine/tree/f3f2c0210ab0721fd89e68363db7e79c4ea40d1c)、[LangGraph](https://github.com/langchain-ai/langgraph/tree/88bcebd3ffcc98d1ddc0ec80ce65283b8f43e99e)、[Temporal Go](https://github.com/temporalio/sdk-go/tree/61bb4f1ed53e8b4398d87f458ceee3858a9912c3) 的项目说明，分别关注活动结果持久化、步骤记录、检查点和回放限制。
