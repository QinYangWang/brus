// Package agent exposes individual steps as well as an in-memory loop.
package agent

import (
	"context"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/ai"
	"sort"
	"sync"
	"time"
)

type Policy string

const (
	Safe   Policy = "safe"
	Verify Policy = "verify"
	Never  Policy = "never"
)

// ToolResult carries text output and optional images returned by a tool.
type ToolResult struct {
	Text              string
	Content           string
	Images            []ai.Image
	Details           any
	StructuredContent any
	Usage             *ai.Usage
	IsError           bool
	Terminate         bool
}

type Tool struct {
	Stream           func(context.Context, string, string, ai.Emit) (string, error)
	Schema           ai.Schema
	Replay           Policy
	Execute          func(context.Context, string, string) (string, error)
	ExecuteRich      func(context.Context, string, string, ai.Emit) (ToolResult, error)
	Label            string
	ExecutionMode    ToolExecutionMode
	PrepareArguments any
	ExecuteAgent     any
	Validate         func(map[string]any) error
	// Timeout overrides the default 30-second execution timeout when positive.
	Timeout time.Duration
	// Classify computes the effective recovery/approval policy for a call's JSON
	// arguments. When nil or returning empty, Replay is used (default Never).
	Classify func(raw string) Policy
	// SandboxWrite reports whether a call classified as Never is a sandboxed
	// workspace-scoped command eligible for auto-approval in write mode.
	SandboxWrite func(raw string) bool
	// Guidelines are extra rule bullets added to the system prompt while this
	// tool is registered. Each bullet should name the tool it refers to.
	Guidelines []string
}

// PolicyFor returns the effective recovery/approval policy for a tool call.
func (t Tool) PolicyFor(raw string) Policy {
	if t.Classify != nil {
		if p := t.Classify(raw); p != "" {
			return p
		}
	}
	if t.Replay != "" {
		return t.Replay
	}
	return Never
}

// TruncatedToolContent is the tool result used when a model response hit its
// output token limit and the call may carry truncated arguments.
func TruncatedToolContent(name string) string {
	return fmt.Sprintf("error: tool call %q was not executed: the response hit the output token limit, so its arguments may be truncated. Re-issue the tool call with complete arguments.", name)
}

const (
	// DefaultMaxTurns bounds Engine.Run iterations. The final turn disables tools
	// so loops wrap up gracefully without injecting synthetic user messages.
	DefaultMaxTurns    = 200
	maxToolImages      = 4
	maxToolImageBase64 = 4 << 20
)

type Engine struct {
	// FormatOutput runs before the final size limit.
	FormatOutput   func(name, text string) string
	Providers      map[string]ai.Provider
	Tools          map[string]Tool
	Before         func(context.Context, *ai.Request) error
	After          func(context.Context, *ai.Result) error
	Transform      func([]ai.Message) []ai.Message
	BeforeToolCall ToolGate
	// MaxTurns bounds Engine.Run iterations (default 40). The final turn
	// disables tools so the model wraps up instead of failing abruptly.
	MaxTurns int
}

func (e Engine) Step(ctx context.Context, model string, m []ai.Message, emit ai.Emit) (ai.Result, error) {
	return e.Generate(ctx, ai.Request{Model: model, Messages: m}, emit)
}
func (e Engine) Generate(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	p := e.Providers[q.Model]
	if p == nil {
		return ai.Result{}, errors.New("unknown model")
	}
	if e.Transform != nil {
		q.Messages = e.Transform(q.Messages)
	}

	if q.DisableTools {
		q.Tools = nil
	} else if len(q.Tools) == 0 {
		for _, t := range e.Tools {
			q.Tools = append(q.Tools, ai.Tool{Type: "function", Function: t.Schema})
		}
		sort.Slice(q.Tools, func(i, j int) bool { return q.Tools[i].Function.Name < q.Tools[j].Function.Name })
	}
	if e.Before != nil {
		if err := e.Before(ctx, &q); err != nil {
			return ai.Result{}, err
		}
	}
	r, err := p.Stream(ctx, q, emit)
	if err == nil && e.After != nil {
		err = e.After(ctx, &r)
	}
	if err == nil && q.DisableTools && len(r.Message.Calls) > 0 {
		return ai.Result{}, errors.New("model requested tools while disabled")
	}
	return r, err
}
func (e Engine) Invoke(ctx context.Context, root string, c ai.Call, approved bool) ai.Message {
	return e.InvokeStream(ctx, root, c, approved, nil)
}
func (e Engine) InvokeStream(ctx context.Context, root string, c ai.Call, approved bool, send ai.Emit) ai.Message {
	m := ai.Message{Role: "tool", CallID: c.ID}
	t, ok := e.Tools[c.Function.Name]
	if !ok {
		m.Content = "error: unknown tool"
		return m
	}
	policy := t.PolicyFor(c.Function.Arguments)
	judgeAllowed := false
	if e.BeforeToolCall != nil {
		res := e.BeforeToolCall(ctx, ToolGateInput{
			ToolName:  c.Function.Name,
			Arguments: c.Function.Arguments,
			Workspace: root,
			Policy:    policy,
		})
		switch res.Decision {
		case GateBlock:
			reason := res.Reason
			if reason == "" {
				reason = "blocked by policy"
			}
			m.Content = "error: blocked: " + reason
			return m
		case GateAsk:
			if !approved {
				if res.Reason != "" {
					m.Content = "error: permission denied: " + res.Reason
				} else {
					m.Content = "error: permission denied"
				}
				return m
			}
		case GateAllow:
			if (res.Source == "judge" || res.Source == "beagle") && t.SandboxWrite != nil && t.SandboxWrite(c.Function.Arguments) {
				judgeAllowed = true
			}
		}
	}
	if policy != Safe && !approved && !judgeAllowed {
		m.Content = "error: permission denied"
		return m
	}
	timeout := 30 * time.Second
	if t.Timeout > 0 {
		timeout = t.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var res ToolResult
	var err error
	if t.ExecuteRich != nil {
		res, err = t.ExecuteRich(ctx, root, c.Function.Arguments, send)
	} else if t.Stream != nil {
		res.Text, err = t.Stream(ctx, root, c.Function.Arguments, send)
	} else if t.Execute != nil {
		res.Text, err = t.Execute(ctx, root, c.Function.Arguments)
	} else {
		err = errors.New("tool not executable")
	}
	if err == nil {
		if len(res.Images) > maxToolImages {
			err = errors.New("too many tool images")
		} else {
			valid := make([]ai.Image, 0, len(res.Images))
			for _, im := range res.Images {
				if im.MediaType == "" || im.Base64 == "" {
					continue
				}
				if len(im.Base64) > maxToolImageBase64 {
					err = errors.New("tool image too large")
					break
				}
				valid = append(valid, im)
			}
			if err == nil {
				res.Images = valid
			}
		}
	}
	if err != nil {
		res = ToolResult{Text: "error: " + err.Error()}
	}
	if e.FormatOutput != nil {
		res.Text = e.FormatOutput(c.Function.Name, res.Text)
	}
	if len(res.Text) > 65536 {
		res.Text = res.Text[:65536] + "…"
	}
	m.Content = res.Text
	m.Images = res.Images
	return m
}
func (e Engine) Run(ctx context.Context, root, model string, m []ai.Message, emit ai.Emit, allow func(ai.Call) bool) ([]ai.Message, error) {
	maxTurns := e.MaxTurns
	if maxTurns <= 0 {
		maxTurns = DefaultMaxTurns
	}
	for turn := range maxTurns {
		req := ai.Request{Model: model, Messages: m}
		if turn+1 >= maxTurns {
			req.DisableTools = true
		}
		r, err := e.Generate(ctx, req, emit)
		if err != nil {
			return m, err
		}
		m = append(m, r.Message)
		if len(r.Message.Calls) == 0 || req.DisableTools {
			return m, nil
		}
		if r.Stop == "length" {
			for _, c := range r.Message.Calls {
				m = append(m, ai.Message{Role: "tool", CallID: c.ID, Content: TruncatedToolContent(c.Function.Name)})
			}
			continue
		}
		results, err := e.invokeCalls(ctx, root, r.Message.Calls, allow)
		m = append(m, results...)
		if err != nil {
			return m, err
		}
	}
	return m, errors.New("turn limit")
}

// invokeCalls preflights calls in source order. When every call is a known safe
// tool, the batch runs concurrently and results stay in source order. Any other
// batch keeps the original serial execution and permission behavior.
func (e Engine) invokeCalls(ctx context.Context, root string, calls []ai.Call, allow func(ai.Call) bool) ([]ai.Message, error) {
	allSafe := len(calls) > 0
	for _, c := range calls {
		t, ok := e.Tools[c.Function.Name]
		if !ok || t.PolicyFor(c.Function.Arguments) != Safe {
			allSafe = false
			break
		}
	}
	if !allSafe {
		out := make([]ai.Message, 0, len(calls))
		for _, c := range calls {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			out = append(out, e.Invoke(ctx, root, c, allow != nil && allow(c)))
		}
		return out, nil
	}
	approved := make([]bool, len(calls))
	for i, c := range calls {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		approved[i] = allow != nil && allow(c)
	}
	results := make([]ai.Message, len(calls))
	var wg sync.WaitGroup
	for i, c := range calls {
		wg.Add(1)
		go func(i int, c ai.Call) {
			defer wg.Done()
			results[i] = e.Invoke(ctx, root, c, approved[i])
		}(i, c)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return results, err
	}
	return results, nil
}
