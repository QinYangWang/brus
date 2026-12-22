# 事件

每个事件包含 Sequence、Session、Run、Task、Type、Data。序号在库内递增，会话内可以跳号。Snapshot 返回一致的 Sequence，之后读取大于该值的事件。单页 64 条，慢客户端可从游标继续。

- session.created、submission.accepted、run.started、run.completed、run.failed、run.cancelled 记录生命周期。
- message.started 开始或重置草稿，message.delta 追加文本，message.completed 后以快照为准。usage.updated 为 token 总数。增量在收到数据时按 60 ms 或 4096 字节合并，结束时刷新。
- task.created、task.completed、task.recovered 记录任务边界。tool.requested、tool.started、tool.completed、tool.failed、tool.unknown、tool.verified 记录工具状态。
- approval.requested 包含调用 JSON。approval.resolved 包含布尔文本。审批 ID 取 Task。

session.updated 在运行终止事件之前提交。session.forked 携带来源会话 ID。submission.queued 和 submission.steered 区分排队与中途指示。task.updated、task.retrying、child.started、child.completed 记录尝试与依赖。tool.output 传输增量输出。thinking.started、thinking.delta、thinking.completed 用于公开推理摘要。Go 可用 Event.Kind() 比较类型常量，Event.Decode 仅用于 JSON 载荷。
