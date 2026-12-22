// Package agent exposes individual steps as well as an in-memory loop.
package agent

import (
	"context"
	"errors"
	"github.com/QinYangWang/brus/ai"
	"sort"
	"time"
)

type Policy string

const (
	Safe   Policy = "safe"
	Verify Policy = "verify"
	Never  Policy = "never"
)

type Tool struct {
	Stream  func(context.Context, string, string, ai.Emit) (string, error)
	Schema  ai.Schema
	Replay  Policy
	Execute func(context.Context, string, string) (string, error)
}
type Engine struct {
	Providers map[string]ai.Provider
	Tools     map[string]Tool
	Before    func(context.Context, *ai.Request) error
	After     func(context.Context, *ai.Result) error
	Transform func([]ai.Message) []ai.Message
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

	for _, t := range e.Tools {
		q.Tools = append(q.Tools, ai.Tool{Type: "function", Function: t.Schema})
	}
	sort.Slice(q.Tools, func(i, j int) bool { return q.Tools[i].Function.Name < q.Tools[j].Function.Name })
	if e.Before != nil {
		if err := e.Before(ctx, &q); err != nil {
			return ai.Result{}, err
		}
	}
	r, err := p.Stream(ctx, q, emit)
	if err == nil && e.After != nil {
		err = e.After(ctx, &r)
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
	if t.Replay != Safe && !approved {
		m.Content = "error: permission denied"
		return m
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out string
	var err error
	if t.Stream != nil {
		out, err = t.Stream(ctx, root, c.Function.Arguments, send)
	} else if t.Execute != nil {
		out, err = t.Execute(ctx, root, c.Function.Arguments)
	} else {
		err = errors.New("tool not executable")
	}
	if err != nil {
		out = "error: " + err.Error()
	}
	if len(out) > 65536 {
		out = out[:65536] + "…"
	}
	m.Content = out
	return m
}
func (e Engine) Run(ctx context.Context, root, model string, m []ai.Message, emit ai.Emit, allow func(ai.Call) bool) ([]ai.Message, error) {
	for range 16 {
		r, err := e.Step(ctx, model, m, emit)
		if err != nil {
			return m, err
		}
		m = append(m, r.Message)
		if len(r.Message.Calls) == 0 {
			return m, nil
		}
		for _, c := range r.Message.Calls {
			if ctx.Err() != nil {
				return m, ctx.Err()
			}
			m = append(m, e.Invoke(ctx, root, c, allow != nil && allow(c)))
		}
	}
	return m, errors.New("turn limit")
}
