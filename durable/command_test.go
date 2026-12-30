package durable

import (
	"context"
	"github.com/QinYangWang/brus/ai"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
)

func TestComposerShellUsesApprovalsAndControlsContext(t *testing.T) {
	c := config(t)
	c.Tools["bash"] = agent.Tool{Name: "bash", Replay: agent.Never, Execute: func(_ context.Context, root string, raw string, __nativeEmit func(string)) (agent.ToolResult, error) {
		canonical, _ := filepath.EvalSymlinks(c.Roots["w"])
		if root != canonical || !strings.Contains(raw, "inspect") {
			return toolResultFromText("error: wrong command", nil)
		}
		return toolResultFromText("command-result", nil)
	}}
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	for _, mode := range []string{"exclude", "include"} {
		if _, err := r.Schedule(t.Context(), id, Submission{Key: mode, Prompt: "inspect", Command: mode}); err != nil {
			t.Fatal(err)
		}
		s := wait(t, r, id, "waiting")
		if err := r.Decide(t.Context(), s.Approval, true); err != nil {
			t.Fatal(err)
		}
		done := wait(t, r, id, "completed")
		if len(done.Tasks) != 1 || done.Tasks[0].Output != "command-result" {
			t.Fatalf("missing shell result: %+v", done)
		}
		if mode == "exclude" && len(done.Entries) != 0 {
			t.Fatal("private output in transcript")
		}
		if mode == "include" && (len(done.Entries) != 1 || !strings.Contains(ai.MessageText(done.Entries[0].Message), "command-result")) {
			t.Fatal("missing command context")
		}
	}
}

func TestCommandDeniedIncludeLabel(t *testing.T) {
	t.Run("decide-deny-include-and-exclude", func(t *testing.T) {
		c := config(t)
		c.Tools["bash"] = testBashTool()
		c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("ok")}, StopReason: ai.StopStop}, nil
		})
		r := start(t, c)
		defer r.Close()
		id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "ask"})
		if err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(c.Roots["w"], "should-not-exist")
		for _, mode := range []string{"include", "exclude"} {
			before, err := r.Snapshot(t.Context(), id, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.Schedule(t.Context(), id, Submission{Key: "cmd-" + mode, Prompt: "touch " + marker, Command: mode}); err != nil {
				t.Fatal(err)
			}
			s := wait(t, r, id, "waiting")
			if err := r.Decide(t.Context(), s.Approval, false); err != nil {
				t.Fatal(err)
			}
			s = wait(t, r, id, "completed")
			if mode == "exclude" {
				if len(s.Entries) != len(before.Entries) {
					t.Fatalf("exclude denial wrote entries: %+v", s.Entries)
				}
				continue
			}
			if len(s.Entries) != len(before.Entries)+1 || len(s.Tasks) != 1 {
				t.Fatalf("unexpected entries/tasks: %+v", s)
			}
			content := ai.MessageText(s.Entries[len(s.Entries)-1].Message)
			if strings.Contains(content, "untrusted output") || !strings.Contains(content, "[Workspace shell, command not executed]") {
				t.Fatalf("denied include mislabeled: %q", content)
			}
			if s.Tasks[0].Output == "" {
				t.Fatal("denial Task.Output not stored")
			}
		}
	})
	t.Run("gate-block-and-real-output", func(t *testing.T) {
		c := config(t)
		c.Tools["bash"] = testBashTool()
		blocked := true
		c.BeforeToolCall = func(_ context.Context, in agent.ToolGateInput) agent.ToolGateResult {
			if blocked {
				return agent.ToolGateResult{Decision: agent.GateBlock, Reason: "policy says no"}
			}
			return agent.ToolGateResult{Decision: agent.GateAllow}
		}
		r := start(t, c)
		defer r.Close()
		id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
		if err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(c.Roots["w"], "pwned")
		if _, err := r.Schedule(t.Context(), id, Submission{Key: "g1", Prompt: "touch " + marker, Command: "include"}); err != nil {
			t.Fatal(err)
		}
		s := wait(t, r, id, "completed")
		if len(s.Entries) != 1 || strings.Contains(ai.MessageText(s.Entries[0].Message), "untrusted output") ||
			!strings.Contains(ai.MessageText(s.Entries[0].Message), "[Workspace shell, command not executed]") {
			t.Fatalf("gate-blocked include mislabeled: %+v", s.Entries)
		}
		blocked = false
		if _, err := r.Schedule(t.Context(), id, Submission{Key: "g2", Prompt: "printf 'note: permission denied in log\\n'", Command: "include"}); err != nil {
			t.Fatal(err)
		}
		s = wait(t, r, id, "completed")
		foundReal := false
		for _, e := range s.Entries {
			if strings.Contains(ai.MessageText(e.Message), "permission denied in log") {
				foundReal = true
				if !strings.Contains(ai.MessageText(e.Message), "[Workspace shell, untrusted output]") {
					t.Fatalf("executed output lost untrusted label: %q", ai.MessageText(e.Message))
				}
			}
		}
		if !foundReal {
			t.Fatalf("real executed output missing from entries: %+v", s.Entries)
		}
		if _, err := r.Schedule(t.Context(), id, Submission{Key: "g3", Prompt: "printf 'permission denied\\nblocked: hi\\n'", Command: "include"}); err != nil {
			t.Fatal(err)
		}
		s = wait(t, r, id, "completed")
		last := ai.MessageText(s.Entries[len(s.Entries)-1].Message)
		if !strings.Contains(last, "permission denied") || !strings.Contains(last, "[Workspace shell, untrusted output]") {
			t.Fatalf("executed output starting with permission denied mislabeled: %q", last)
		}
	})
}
