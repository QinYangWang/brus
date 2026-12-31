package tools

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
)

func Delegate() agent.Tool {
	return agent.Tool{
		Name:        "Agent",
		Description: "Run a single-level child agent for isolated exploration, review, verification, or parallel implementation",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"background": map[string]any{"type": "boolean", "description": "Run asynchronously (non-readonly requires worktree=true)"},
				"prompt":     map[string]any{"type": "string", "description": "Self-contained brief for the child"},
				"role":       map[string]any{"type": "string", "description": "Preset or custom agent name (researcher, explore, reviewer, verifier, implementer)"},
				"readonly":   map[string]any{"type": "boolean", "description": "Override write access (true strips Write/Edit)"},
				"max_turns":  map[string]any{"type": "integer", "minimum": 1, "maximum": 24, "description": "Optional child turn cap"},
				"model":      map[string]any{"type": "string", "description": "Optional model ID override"},
				"effort":     map[string]any{"type": "string", "enum": []string{"", "low", "medium", "high"}, "description": "Optional effort override"},
				"worktree":   map[string]any{"type": "boolean", "description": "Isolate edits in a git worktree"},
				"criteria":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional exit criteria"},
			},
			"required":             []string{"prompt"},
			"additionalProperties": false,
		},
		Replay: agent.Safe,
		Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
			return agent.ToolResult{}, errors.New("requires durable scheduler")
		},
	}
}

func AskUser() agent.Tool {
	return agent.Tool{
		Name:        "AskUserQuestion",
		Description: "Ask the user a structured clarifying question and wait for their answer",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"question":     map[string]any{"type": "string", "description": "Clear, concise question for the user"},
				"options":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional selectable choices"},
				"multi_select": map[string]any{"type": "boolean", "description": "Allow selecting multiple options when true"},
			},
			"required":             []string{"question"},
			"additionalProperties": false,
		},
		Replay: agent.Safe,
		Execute: func(context.Context, string, string, func(string)) (agent.ToolResult, error) {
			return agent.ToolResult{}, errors.New("requires durable scheduler")
		},
	}
}

func MCP(ctx context.Context, url string) (map[string]agent.Tool, error) {
	connect := func(ctx context.Context) (*mcp.ClientSession, error) {
		c := mcp.NewClient(&mcp.Implementation{Name: "brus", Version: "1"}, nil)
		return c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, MaxRetries: -1, DisableStandaloneSSE: true, HTTPClient: &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil)
	}
	s, e := connect(ctx)
	if e != nil {
		return nil, e
	}
	defer s.Close()
	out := map[string]agent.Tool{}
	valid := regexp.MustCompile("^[a-zA-Z0-9_-]{1,60}$")
	for t, e := range s.Tools(ctx, nil) {
		if e != nil {
			return nil, e
		}
		if !valid.MatchString(t.Name) || len(out) >= 64 {
			continue
		}
		name := t.Name
		var params map[string]any
		b, e := json.Marshal(t.InputSchema)
		if e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &params); e != nil {
			return nil, e
		}
		fullName := "mcp_" + name
		out[fullName] = agent.Tool{
			Name:        fullName,
			Description: t.Description,
			Parameters:  params,
			Replay:      agent.Never,
			Execute: func(ctx context.Context, _ string, raw string, _ func(string)) (agent.ToolResult, error) {
				var args map[string]any
				if e := json.Unmarshal([]byte(raw), &args); e != nil {
					return agent.ToolResult{}, e
				}
				session, e := connect(ctx)
				if e != nil {
					return agent.ToolResult{}, errors.New("MCP connection failed")
				}
				defer session.Close()
				res, e := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
				if e != nil {
					return agent.ToolResult{}, errors.New("MCP call failed")
				}
				var buf strings.Builder
				for _, v := range res.Content {
					if text, ok := v.(*mcp.TextContent); ok {
						buf.WriteString(text.Text)
					}
				}
				return agent.ToolResult{Content: buf.String(), IsError: res.IsError}, nil
			},
		}
	}
	return out, nil
}
