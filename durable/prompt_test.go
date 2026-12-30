package durable

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

type promptCapture struct {
	mu   sync.Mutex
	reqs [][]ai.Message
}

func (p *promptCapture) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	p.reqs = append(p.reqs, append([]ai.Message(nil), q.Messages...))
	p.mu.Unlock()
	return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "done"}}, nil
}

func (p *promptCapture) system(t *testing.T) string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.reqs) == 0 || len(p.reqs[0]) == 0 || p.reqs[0][0].Role != "system" {
		t.Fatalf("no leading system prompt: %+v", p.reqs)
	}
	var parts []string
	for _, m := range p.reqs[0] {
		if m.Role != "system" {
			break
		}
		parts = append(parts, m.Content)
	}
	return strings.Join(parts, "\n\n")
}

func TestSystemPromptInjection(t *testing.T) {
	p := &promptCapture{}
	c := config(t)
	c.Engine.Providers = map[string]ai.Provider{"test-model": p}
	root := c.Roots["w"]
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("follow project rules"), 0600); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "k", "hello"); err != nil {
		t.Fatal(err)
	}
	s := wait(t, r, id, "completed")
	if len(s.Entries) != 2 {
		t.Fatalf("system prompt must not be persisted as an entry: %+v", s.Entries)
	}
	prompt := p.system(t)
	for _, want := range []string{
		"You are Brus",
		"minimal steps",
		"<tools>",
		"- read:",
		"<rules>",
		"Inspect only what is needed",
		"<project_context>",
		"<project_instructions path=\"" + filepath.Join(resolved, "AGENTS.md") + "\">",
		"follow project rules",
		"<model>\nYou are powered by the model test-model.\n</model>",
		"<cwd>",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(strings.ToLower(prompt), "local-first") {
		t.Fatalf("prompt must not emphasize local-first:\n%s", prompt)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.reqs[0]) != 3 || p.reqs[0][0].Role != "system" || p.reqs[0][1].Role != "system" || p.reqs[0][2].Role != "user" || p.reqs[0][2].Content != "hello" {
		t.Fatalf("expected 2 system blocks followed by user message: %+v", p.reqs[0])
	}
}

func TestWorkspacePromptOverridesHost(t *testing.T) {
	p := &promptCapture{}
	c := config(t)
	c.Engine.Providers = map[string]ai.Provider{"test-model": p}
	c.Prompt = agent.PromptConfig{
		Preamble:     "host preamble",
		Append:       "host append",
		Guidelines:   []string{"Host guideline."},
		ContextFiles: []agent.ContextFile{{Path: "/host/AGENTS.md", Content: "host context"}},
	}
	root := c.Roots["w"]
	if err := os.MkdirAll(filepath.Join(root, ".brus"), 0700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, ".brus", "SYSTEM.md"), []byte("project preamble"), 0600)
	os.WriteFile(filepath.Join(root, ".brus", "APPEND_SYSTEM.md"), []byte("project append"), 0600)
	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("project context"), 0600)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "k", "hello"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	prompt := p.system(t)
	for _, want := range []string{"project preamble", "project append", "Host guideline.", "host context", "project context"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, prompt)
		}
	}
	for _, unwanted := range []string{"host preamble\n", "<addendum>\nhost append\n"} {
		if strings.Contains(prompt, unwanted) {
			t.Fatalf("host overrides must be replaced by workspace files: %q in\n%s", unwanted, prompt)
		}
	}
}

type batchProvider struct {
	mu        sync.Mutex
	calls     int
	toolOrder []string
}

func (p *batchProvider) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	p.calls++
	n := p.calls
	if n == 2 {
		for _, m := range q.Messages {
			if m.Role == "tool" {
				p.toolOrder = append(p.toolOrder, m.CallID)
			}
		}
	}
	p.mu.Unlock()
	if n == 1 {
		return ai.Result{Stop: "tool_calls", Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "c1", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"a"}`}},
			{ID: "c2", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"b"}`}},
		}}}, nil
	}
	return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "done"}}, nil
}

func TestParallelSafeToolTasksKeepHistoryOrder(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	var once sync.Once
	closeRelease := func() { once.Do(func() { close(release) }) }
	defer closeRelease()
	registry := tools.Files()
	read := registry["read"]
	original := read.Execute
	read.Execute = func(ctx context.Context, dir, raw string) (string, error) {
		var a struct{ Path string }
		_ = json.Unmarshal([]byte(raw), &a)
		started <- a.Path
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if a.Path == "a" {
			time.Sleep(80 * time.Millisecond)
		}
		return original(ctx, dir, raw)
	}
	registry["read"] = read
	provider := &batchProvider{}
	c := config(t)
	c.Engine.Tools = registry
	c.Engine.Providers = map[string]ai.Provider{"test-model": provider}
	root := c.Roots["w"]
	os.WriteFile(filepath.Join(root, "a"), []byte("A"), 0600)
	os.WriteFile(filepath.Join(root, "b"), []byte("B"), 0600)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "k", "read both"); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for range 2 {
		select {
		case p := <-started:
			seen[p] = true
		case <-time.After(2 * time.Second):
			closeRelease()
			t.Fatal("safe tool tasks did not run concurrently")
		}
	}
	if !seen["a"] || !seen["b"] {
		t.Fatal(seen)
	}
	closeRelease()
	wait(t, r, id, "completed")
	provider.mu.Lock()
	order := append([]string(nil), provider.toolOrder...)
	provider.mu.Unlock()
	if len(order) != 2 || order[0] != "c1" || order[1] != "c2" {
		t.Fatalf("tool results not ordered by assistant calls: %v", order)
	}
}

type lengthProvider struct {
	mu    sync.Mutex
	calls int
}

func (p *lengthProvider) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	p.calls++
	n := p.calls
	p.mu.Unlock()
	if n == 1 {
		return ai.Result{Stop: "length", Message: ai.Message{Role: "assistant", Content: "partial", Calls: []ai.Call{
			{ID: "c1", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"a"}`}},
			{ID: "c2", Type: "function", Function: ai.Function{Name: "read", Arguments: `{"path":"a","`}},
		}}}, nil
	}
	return ai.Result{Stop: "stop", Message: ai.Message{Role: "assistant", Content: "done"}}, nil
}

func TestLengthStopSkipsTools(t *testing.T) {
	var executed atomic.Int32
	registry := tools.Files()
	read := registry["read"]
	original := read.Execute
	read.Execute = func(ctx context.Context, dir, raw string) (string, error) {
		executed.Add(1)
		return original(ctx, dir, raw)
	}
	registry["read"] = read
	provider := &lengthProvider{}
	c := config(t)
	c.Engine.Tools = registry
	c.Engine.Providers = map[string]ai.Provider{"test-model": provider}
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "k", "read a"); err != nil {
		t.Fatal(err)
	}
	s := wait(t, r, id, "completed")
	if executed.Load() != 0 {
		t.Fatalf("truncated tool calls must not execute: %d", executed.Load())
	}
	if len(s.Entries) != 5 || s.Entries[2].Message.Role != "tool" || s.Entries[3].Message.Role != "tool" ||
		!strings.Contains(s.Entries[2].Message.Content, "output token limit") || !strings.Contains(s.Entries[3].Message.Content, "output token limit") {
		t.Fatalf("unexpected entries: %+v", s.Entries)
	}
	events, err := r.Events(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, e := range events {
		if e.Kind() == ToolFailed {
			failed++
		}
	}
	if failed != 2 {
		t.Fatalf("expected two tool.failed events, got %d", failed)
	}
}

func TestSubscriptionSystemFallbacks(t *testing.T) {
	msgs := []ai.Message{{Role: "system", Content: "Brus prompt"}, {Role: "user", Content: "hi"}}
	if got := ensureLeadingSystem(msgs, "fallback"); len(got) != 2 || got[0].Content != "Brus prompt" {
		t.Fatalf("existing system prompt replaced: %+v", got)
	}
	got := ensureClaudeSystem(msgs)
	if len(got) != 3 || got[0].Role != "system" || !strings.Contains(got[0].Content, "Claude Code") || got[1].Content != "Brus prompt" {
		t.Fatalf("Claude system marker missing: %+v", got)
	}
	plain := []ai.Message{{Role: "user", Content: "hi"}}
	if got := ensureLeadingSystem(plain, "fallback"); len(got) != 2 || got[0].Content != "fallback" {
		t.Fatalf("missing fallback: %+v", got)
	}
	if got := ensureClaudeSystem(plain); len(got) != 2 || !strings.Contains(got[0].Content, "Claude Code") {
		t.Fatalf("missing Claude marker: %+v", got)
	}
}

func TestNormalChatDiscoversExternalSkillsOnly(t *testing.T) {
	c := config(t)
	r := start(t, c)
	defer r.Close()

	normalStep := step{job: job{Session: "s1"}, workspace: "w", model: "test-model"}
	for _, tl := range r.toolListForStep(normalStep) {
		if strings.HasPrefix(tl.Schema.Name, "ship_") || tl.Schema.Name == "update_plan" {
			t.Fatalf("normal chat must not expose removed tool %q", tl.Schema.Name)
		}
	}
	normalPrompt := strings.Join(r.systemPromptBlocks(normalStep), "\n\n")
	if strings.Contains(normalPrompt, "brus-ship") {
		t.Fatalf("normal chat must not inject built-in shipping skills:\n%s", normalPrompt)
	}
}
