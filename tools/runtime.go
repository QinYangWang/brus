package tools

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/QinYangWang/brus/agent"
)

// RuntimeHooks binds per-invocation services without coupling tools to storage.
type RuntimeHooks struct {
	Patch   func(context.Context) (string, error)
	Start   func(context.Context, string, string) (string, error)
	Capture func([]byte)
	Exit    func(code int, durationMS int64, timedOut bool)
	Query   func(context.Context, string, string) (string, error)
}

type runtimeKey struct{}

func WithRuntime(ctx context.Context, h RuntimeHooks) context.Context {
	return context.WithValue(ctx, runtimeKey{}, h)
}

func runtimeHooks(ctx context.Context) RuntimeHooks {
	h, _ := ctx.Value(runtimeKey{}).(RuntimeHooks)
	return h
}

func actionParameters(actions []string, fields map[string]string) map[string]any {
	props := map[string]any{"action": map[string]any{"type": "string", "enum": actions}}
	for k, v := range fields {
		props[k] = map[string]string{"type": v}
	}
	return map[string]any{"type": "object", "properties": props, "required": []string{"action"}, "additionalProperties": false}
}

func runtimeTool(name, desc string, actions []string, fields map[string]string) agent.Tool {
	return agent.Tool{
		Name:        name,
		Description: desc,
		Parameters:  actionParameters(actions, fields),
		Replay:      agent.Safe,
		Execute: func(ctx context.Context, _, raw string, _ func(string)) (agent.ToolResult, error) {
			h := runtimeHooks(ctx)
			if h.Query == nil {
				return agent.ToolResult{}, errors.New("requires runtime")
			}
			out, err := h.Query(ctx, name, raw)
			return agent.ToolResult{Content: out}, err
		},
	}
}

// RuntimeTools returns the extensions used by the durable scheduler.
func RuntimeTools(shell bool) map[string]agent.Tool {
	m := map[string]agent.Tool{}
	add := func(t agent.Tool) { m[t.Name] = t }
	ts := runtimeTool("tools_search", "Load optional tool schemas for this run. Query a group or tool name: git, code, workspace, computer, mcp. Use * to list groups.", nil, nil)
	ts.Parameters = map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"query": map[string]string{"type": "string"}},
		"required":             []string{"query"},
		"additionalProperties": false,
	}
	ts.Guidelines = []string{"Use tools_search only for missing capabilities such as apply_patch, code references or git_diff."}
	add(ts)
	add(runtimeTool("output", "Read saved output by id. offset and limit are bytes. search uses literal pattern.", []string{"info", "read", "tail", "search", "summary"}, map[string]string{"id": "string", "offset": "integer", "limit": "integer", "pattern": "string"}))
	ct := runtimeTool("context", "Inspect budget, search active history (recall matches space-separated query terms up to 8 in any order, or #entry_id), compact, pin a session note (query), or summarize handoff.", []string{"status", "recall", "compact", "pin", "handoff"}, map[string]string{"query": "string"})
	ct.Guidelines = []string{"Reuse visible evidence. Use context recall only for missing historical details. Recheck changed files directly."}
	add(ct)
	add(PatchTool())
	workspace := runtimeTool("workspace", "List checkpoints in this session or rollback by id. Optional path restricts rollback.", []string{"list", "rollback"}, map[string]string{"id": "string", "path": "string"})
	workspace.Replay = agent.Verify
	workspace.Classify = func(raw string) agent.Policy {
		var a struct{ Action string }
		if json.Unmarshal([]byte(raw), &a) == nil && a.Action == "list" {
			return agent.Safe
		}
		return agent.Verify
	}
	add(workspace)
	if shell {
		t := runtimeTool("process", "Manage background bash jobs by id. logs returns bytes from cursor; wait up to timeout seconds. Stop servers before finishing.", []string{"list", "status", "wait", "logs", "stop"}, map[string]string{"id": "string", "cursor": "integer", "limit": "integer", "timeout": "integer"})
		t.Replay = agent.Never
		t.Classify = func(raw string) agent.Policy {
			var a struct{ Action string }
			if json.Unmarshal([]byte(raw), &a) == nil {
				switch a.Action {
				case "list", "status", "wait", "logs":
					return agent.Safe
				}
			}
			return agent.Never
		}
		add(t)
	}
	return m
}
