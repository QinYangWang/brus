package durable

import (
	"context"
	"github.com/QinYangWang/brus/ai"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/QinYangWang/brus/tools"
)

func TestSubagentPresetWorkspaceOverrideAndRoleModels(t *testing.T) {
	ws := t.TempDir()
	agentDir := filepath.Join(ws, ".brus", "agents")
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	custom := "---\nname: security-audit\nreadonly: true\nmax_turns: 6\nmodel: cheap-model\n---\nAudit auth boundaries concisely.\n"
	if err := os.WriteFile(filepath.Join(agentDir, "security-audit.md"), []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, ok := resolveSubagentSpec(ws, "security-audit")
	if !ok || !spec.ReadOnly || spec.MaxTurns != 6 || spec.Model != "cheap-model" || !strings.Contains(spec.Addendum, "Audit auth boundaries") {
		t.Fatalf("unexpected custom subagent spec: ok=%v spec=%+v", ok, spec)
	}

	// Alias explore -> researcher.
	exp, ok := resolveSubagentSpec(ws, "explore")
	if !ok || !exp.ReadOnly || exp.Name != "researcher" || exp.MaxTurns != 10 {
		t.Fatalf("unexpected explore alias spec: ok=%v spec=%+v", ok, exp)
	}

	// ValidateRoleModels accepts researcher/explore and legacy planner.
	s := DefaultRuntimeSettings()
	s.RoleModels = map[string]RoleModelConfig{
		"researcher": {Model: "fast-model", Effort: "low"},
		"explore":    {Model: "tiny-model"},
		"planner":    {Model: "legacy-model"},
	}
	if err := ValidateRuntimeSettings(&s); err != nil {
		t.Fatalf("ValidateRuntimeSettings rejected valid roleModels: %v", err)
	}
}

func TestSubagentReportTruncatedAndRoleModelsRouting(t *testing.T) {
	c := config(t)
	c.Tools["delegate"] = tools.Delegate()
	longReport := strings.Repeat("verbose child line ", 400) // ~7600 bytes > 4 KiB
	var mu sync.Mutex
	var childModel string
	var parentSawReport string
	c.Models["main-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		for _, m := range q.Messages {
			if m.GetRole() == "toolResult" {
				mu.Lock()
				parentSawReport = ai.MessageText(m)
				mu.Unlock()
				return workflowDone("parent finished"), nil
			}
		}
		return workflowCall("delegate", `{"prompt":"scan repo","role":"researcher"}`), nil
	})
	c.Models["cheap-model"] = namedStreamEndpoint("cheap-model", func(ctx context.Context, model ai.Model, q ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
		streamOut := ai.NewAssistantEventStream()
		go func() {
			__msg, __err := func() (ai.AssistantMessage, error) {
				mu.Lock()
				childModel = model.ID
				mu.Unlock()
				return workflowDone(longReport), nil
			}()
			finishAssistantStream(streamOut, __msg, __err)
		}()
		return streamOut
	})
	settings := DefaultRuntimeSettings()
	settings.RoleModels = map[string]RoleModelConfig{
		"researcher": {Model: "cheap-model"},
	}
	c.Settings = &settings

	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "main-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "k1", "investigate"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	mu.Lock()
	defer mu.Unlock()
	if childModel != "cheap-model" {
		t.Fatalf("expected researcher routed to cheap-model, got %q", childModel)
	}
	if len(parentSawReport) > maxChildReportBytes+200 || !strings.Contains(parentSawReport, "truncated") || !strings.Contains(parentSawReport, "full transcript in child session") {
		t.Fatalf("expected bounded <=4 KiB child report with session pointer, got len=%d content=%q", len(parentSawReport), parentSawReport[max(0, len(parentSawReport)-120):])
	}
}

func TestExplicitSlashSkillAndContextFork(t *testing.T) {
	c := config(t)
	c.Tools["delegate"] = tools.Delegate()
	ws := c.Roots["w"]
	mkSkill := func(name, content string) {
		t.Helper()
		dir := filepath.Join(ws, ".brus", "skills", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mkSkill("inline-check", "---\nname: inline-check\ndescription: Inline skill\ndisable-model-invocation: true\n---\nINLINE-BODY-MARKER\n")
	mkSkill("fork-audit", "---\nname: fork-audit\ndescription: Forked audit\ndisable-model-invocation: true\ncontext: fork\nreadonly: true\n---\nFORK-BODY-MARKER\n")

	var mu sync.Mutex
	var sawInlineInMain, sawForkInChild bool
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		var isChild bool
		for _, m := range q.Messages {
			if m.GetRole() == "system" && strings.Contains(ai.MessageText(m), "Role: focused read-only researcher") {
				isChild = true
			}
			if strings.Contains(ai.MessageText(m), "INLINE-BODY-MARKER") {
				mu.Lock()
				sawInlineInMain = true
				mu.Unlock()
			}
			if strings.Contains(ai.MessageText(m), "FORK-BODY-MARKER") && isChild {
				mu.Lock()
				sawForkInChild = true
				mu.Unlock()
			}
		}
		if isChild {
			return workflowDone("forked summary ok"), nil
		}
		return workflowDone("done"), nil
	})

	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	// 1. Explicit inline /skill expands into entry while preserving idempotency key check on raw prompt.
	run1, err := r.Submit(t.Context(), id, "k-inline", "/inline-check target.go")
	if err != nil {
		t.Fatal(err)
	}
	run1Dup, err := r.Submit(t.Context(), id, "k-inline", "/inline-check target.go")
	if err != nil || run1Dup != run1 {
		t.Fatalf("idempotency failed for /skill submission: %q vs %q err=%v", run1Dup, run1, err)
	}
	wait(t, r, id, "completed")

	// 2. context: fork skill runs inside an isolated read-only child session.
	if _, err := r.Submit(t.Context(), id, "k-fork", "/fork-audit auth"); err != nil {
		t.Fatal(err)
	}
	snap := wait(t, r, id, "completed")
	mu.Lock()
	defer mu.Unlock()
	if !sawInlineInMain {
		t.Fatal("inline /skill body did not reach main model call")
	}
	if !sawForkInChild {
		t.Fatal("context: fork /skill did not execute inside isolated child session")
	}
	foundForkReport := false
	for _, e := range snap.Entries {
		if e.Message.GetRole() == "toolResult" && strings.Contains(ai.MessageText(e.Message), "forked summary ok") {
			foundForkReport = true
			break
		}
	}
	if !foundForkReport {
		t.Fatal("parent session did not receive forked child summary")
	}
}
