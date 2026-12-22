# 组件和 SDK

[ai](ai.md) 统一模型流，[agent](agent.md) 组织推理步骤，[durable](durable.md) 负责调度和[存储](storage.md)。[恢复](recovery.md) 以持久任务为边界。*durable.Runtime 和 client.Remote 均满足 client.Client。[桌面](desktop.md) 与 CLI 可以在进程内调用或[远程连接](remote.md)。

在 Go 程序内创建引擎后，既可直接调用 Engine.Run，也可交由 durable.Open 管理。以下示例使用模块内同名包和标准库 context、crypto/rand。

```go
engine := agent.Engine{
    Providers: map[string]ai.Provider{"fake": ai.Fake{}},
    Tools: tools.Files(),
}
r, err := durable.Open(durable.Config{
    Path: ":memory:", Roots: map[string]string{"demo": "."}, Engine: engine,
})
if err != nil { panic(err) }
defer r.Close()
ctx := context.Background()
id, err := r.Create(ctx, durable.Session{Workspace:"demo", Title:"Demo", Model:"fake"})
if err != nil { panic(err) }
_, err = r.Submit(ctx, id, rand.Text(), "read README.md")
if err != nil { panic(err) }
err = r.Watch(ctx, id, 0, func(e durable.Event) error {
    if e.Type == "run.completed" || e.Type == "run.failed" { return context.Canceled }
    return nil
})
```

启动前注册工具和模型，运行过程中不要改动注册表。Watch 回调应支持及时退出。生产调用请设置上下文期限并处理取消、审批和失败事件。
