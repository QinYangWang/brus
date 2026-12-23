# Components and SDK

[ai](ai.md) unifies streaming model providers, [agent](agent.md) orchestrates reasoning steps and tool invocation, and [durable](durable.md) handles scheduling and [storage](storage.md). [Recovery](recovery.md) operates at durable task boundaries. Both `*durable.Runtime` and `client.Remote` implement `client.Client`, allowing the [desktop app](desktop.md) and CLI to run embedded or over [remote HTTP/SSE](remote.md). The standalone zero-CGO [`plugins/osinput`](../plugins/osinput.md) package provides synthetic OS input and main display dimensions for `tools.Computer` and MyGo apps.

After creating an `agent.Engine` in Go, you can call `Engine.Run` directly in memory or hand it to `durable.Open` for persistence and scheduling:

```go
engine := agent.Engine{
    Providers: map[string]ai.Provider{"gpt-4.1-mini": ai.Chat{URL: "https://api.openai.com/v1/chat/completions", Key: os.Getenv("OPENAI_API_KEY")}},
    Tools: tools.Files(),
}
r, err := durable.Open(durable.Config{
    Path: ":memory:", Roots: map[string]string{"demo": "."}, Engine: engine,
})
if err != nil { panic(err) }
defer r.Close()
ctx := context.Background()
id, err := r.Create(ctx, durable.Session{Workspace: "demo", Title: "Demo", Model: "gpt-4.1-mini"})
if err != nil { panic(err) }
_, err = r.Submit(ctx, id, rand.Text(), "read README.md")
if err != nil { panic(err) }
err = r.Watch(ctx, id, 0, func(e durable.Event) error {
    if e.Type == "run.completed" || e.Type == "run.failed" { return context.Canceled }
    return nil
})
```

Register tools and providers before starting; do not mutate the registries while running. `Watch` callbacks should exit promptly when cancelled. Production callers should set context deadlines and handle cancellation, approval, and failure events.
