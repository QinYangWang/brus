package durable

import (
	"context"
	"database/sql"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"

	"github.com/QinYangWang/brus/internal/testutil"

	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func config(t *testing.T) Config {
	d := t.TempDir()
	if e := os.WriteFile(filepath.Join(d, "demo"), []byte("hello"), 0600); e != nil {
		t.Fatal(e)
	}
	return Config{Path: filepath.Join(t.TempDir(), "test.db"), Roots: map[string]string{"w": d}, Models: map[string]ModelEndpoint{"test-model": streamEndpoint((testutil.Offline{}).Stream)}, Tools: testFileTools()}
}
func start(t *testing.T, c Config) *Runtime {
	r, e := Open(c)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func session(t *testing.T, r *Runtime) string {
	id, e := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model"})
	if e != nil {
		t.Fatal(e)
	}
	return id
}
func wait(t *testing.T, r *Runtime, id, state string) Snapshot {
	t.Helper()
	for range 300 {
		s, e := r.Snapshot(t.Context(), id, 0)
		if e != nil {
			t.Fatal(e)
		}
		if s.Session.Status == state {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	v, _ := r.Events(t.Context(), id, 0)
	t.Fatal(v)
	return Snapshot{}
}
func TestConformance(t *testing.T) {
	for _, memory := range []bool{true, false} {
		c := config(t)
		if memory {
			c.Path = ":memory:"
		}
		r := start(t, c)
		ctx := t.Context()
		if !memory {
			if other, e := Open(c); e == nil {
				other.Close()
				t.Fatal("double owner")
			}
		}
		id := session(t, r)
		id2 := session(t, r)
		run, e := r.Submit(ctx, id, "k", "read demo")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = r.Submit(ctx, id2, "k", "read demo"); e != nil {
			t.Fatal(e)
		}
		if dup, e := r.Submit(ctx, id, "k", "read demo"); e != nil || dup != run {
			t.Fatal(dup, e)
		}
		if _, e = r.Submit(ctx, id, "k", "other"); e == nil {
			t.Fatal("conflicting key")
		}
		s := wait(t, r, id, "completed")
		wait(t, r, id2, "completed")
		if len(s.Entries) != 4 || ai.MessageText(s.Entries[2].Message) != "hello" {
			t.Fatal(s)
		}
		events, e := r.Events(ctx, id, s.Sequence-1)
		if e != nil || len(events) != 1 || events[0].Type != "run.completed" {
			t.Fatal(e, events)
		}
		err := r.tx(ctx, func(tx *sql.Tx) error {
			if e := (job{Session: id}).event(tx, "rollback", ""); e != nil {
				t.Fatal(e)
			}
			return errors.New("fault")
		})
		if err == nil {
			t.Fatal("missing rollback")
		}
		v, _ := r.Events(ctx, id, s.Sequence)
		if len(v) != 0 {
			t.Fatal(v)
		}
		r.Close()
		if !memory {
			r = start(t, c)
			if wait(t, r, id, "completed").Sequence != s.Sequence {
				t.Fatal("cursor")
			}
			r.Close()
		}
	}
}
func TestApproval(t *testing.T) {
	c := config(t)
	r := start(t, c)
	id := session(t, r)
	ctx := t.Context()
	if _, e := r.Submit(ctx, id, "w", "write demo updated"); e != nil {
		t.Fatal(e)
	}
	a := wait(t, r, id, "waiting")
	r.Close()
	r = start(t, c)
	defer r.Close()
	if wait(t, r, id, "waiting").Approval != a.Approval {
		t.Fatal("approval changed")
	}
	if e := r.Decide(ctx, a.Approval, true); e != nil {
		t.Fatal(e)
	}
	if e := r.Decide(ctx, a.Approval, true); e == nil {
		t.Fatal("approval reused")
	}
	wait(t, r, id, "completed")
	b, _ := os.ReadFile(filepath.Join(c.Roots["w"], "demo"))
	if string(b) != "updated" {
		t.Fatal(string(b))
	}
}
func TestInterruptedRunningToolRecovery(t *testing.T) {
	for _, tc := range []struct {
		policy agent.Policy
		want   string
	}{{agent.Safe, "completed"}, {agent.Never, "completed"}, {agent.Verify, "unknown"}} {
		c := config(t)
		started := make(chan struct{})
		release := make(chan struct{})
		var calls atomic.Int32
		c.Tools["guarded_probe"] = agent.Tool{
			Name: "guarded_probe", Parameters: map[string]any{"type": "object"},
			Replay: tc.policy, Execute: func(_ context.Context, _ string, _ string, __nativeEmit func(string)) (agent.ToolResult, error) {
				if calls.Add(1) == 1 {
					close(started)
				}
				<-release
				return toolResultFromText("probe output", nil)
			},
		}
		c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
			if req.Messages[len(req.Messages)-1].GetRole() == "toolResult" {
				return workflowDone("model handled tool"), nil
			}
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("probe-call", "guarded_probe", "{}")}, StopReason: ai.StopToolUse}, nil
		})
		r := start(t, c)
		id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Submit(t.Context(), id, "k", "run probe"); err != nil {
			t.Fatal(err)
		}
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("tool did not start")
		}
		r.stop()
		close(release)
		r.wg.Wait()
		r.Close()
		r = start(t, c)
		s := wait(t, r, id, tc.want)
		switch tc.policy {
		case agent.Safe:
			if calls.Load() != 2 || ai.MessageText(s.Entries[len(s.Entries)-1].Message) != "model handled tool" {
				t.Fatalf("safe replay calls=%d entries=%+v", calls.Load(), s.Entries)
			}
		case agent.Never:
			if calls.Load() != 1 || ai.MessageText(s.Entries[len(s.Entries)-1].Message) != "model handled tool" {
				t.Fatalf("never replay calls=%d entries=%+v", calls.Load(), s.Entries)
			}
		case agent.Verify:
			if calls.Load() != 1 || s.Approval == "" {
				t.Fatalf("verify recovery calls=%d approval=%q", calls.Load(), s.Approval)
			}
			if err := r.Decide(t.Context(), s.Approval, true); err != nil {
				t.Fatal(err)
			}
			wait(t, r, id, "completed")
			if calls.Load() != 1 {
				t.Fatalf("verified tool re-executed: %d", calls.Load())
			}
		}
		r.Close()
	}
}

type hold struct{ started chan struct{} }

func (h hold) Stream(ctx context.Context, model ai.Model, q ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	streamOut := ai.NewAssistantEventStream()
	go func() {
		__msg, __err := func() (ai.AssistantMessage, error) {
			close(h.started)
			<-ctx.Done()
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, ctx.Err()
		}()
		finishAssistantStream(streamOut, __msg, __err)
	}()
	return streamOut
}

type thinkingProvider struct {
	progressed chan struct{}
	release    chan struct{}
}

func (p thinkingProvider) Stream(ctx context.Context, model ai.Model, q ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	streamOut := ai.NewAssistantEventStream()
	go func() {
		__msg, __err := func() (ai.AssistantMessage, error) {
			emit := func(d string) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				streamOut.Push(ai.StreamEvent{Type: ai.EventTextDelta, Delta: d})
				return ctx.Err()
			}
			progressEmit := func(d string) error {
				streamOut.Push(ai.StreamEvent{Type: ai.EventThinkingDelta, Delta: d})
				return ctx.Err()
			}
			if err := progressEmit("short thought"); err != nil {
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, err
			}
			close(p.progressed)
			select {
			case <-p.release:
			case <-ctx.Done():
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, ctx.Err()
			}
			if err := emit("ok"); err != nil {
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, err
			}
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("ok")}, StopReason: ai.StopStop}, nil
		}()
		finishAssistantStream(streamOut, __msg, __err)
	}()
	return streamOut
}

func TestThinkingFlushesBeforeModelCompletes(t *testing.T) {
	p := thinkingProvider{progressed: make(chan struct{}), release: make(chan struct{})}
	c := config(t)
	c.Models["test-model"] = streamEndpoint(p.Stream)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, e := r.Submit(t.Context(), id, "think", "go"); e != nil {
		t.Fatal(e)
	}
	<-p.progressed
	deadline := time.Now().Add(2 * time.Second)
	seen := false
	for !seen && time.Now().Before(deadline) {
		evs, err := r.Events(t.Context(), id, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range evs {
			if ev.Type == "thinking.delta" && ev.Data == "short thought" {
				seen = true
			}
		}
		if !seen {
			time.Sleep(10 * time.Millisecond)
		}
	}
	close(p.release)
	if !seen {
		t.Fatal("thinking.delta not persisted while model still running")
	}
	wait(t, r, id, "completed")
	snap, err := r.Snapshot(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if snap.PartialThinking != "" {
		t.Fatalf("expected PartialThinking cleared after completion, got %q", snap.PartialThinking)
	}
}

type callOnceProvider struct{ called bool }

func (p *callOnceProvider) Stream(ctx context.Context, model ai.Model, req ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	streamOut := ai.NewAssistantEventStream()
	go func() {
		__msg, __err := func() (ai.AssistantMessage, error) {
			if !p.called {
				p.called = true
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("call-stream-1", "stream_echo", "{}")}, StopReason: ai.StopToolUse}, nil
			}
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("all done")}, StopReason: ai.StopStop}, nil
		}()
		finishAssistantStream(streamOut, __msg, __err)
	}()
	return streamOut
}

func TestSnapshotReconstructsLiveThinkingAndToolOutput(t *testing.T) {
	// 1. Live thinking reconstructed in Snapshot.PartialThinking while running.
	p := thinkingProvider{progressed: make(chan struct{}), release: make(chan struct{})}
	c := config(t)
	c.Models["test-model"] = streamEndpoint(p.Stream)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, e := r.Submit(t.Context(), id, "think-snap", "go"); e != nil {
		t.Fatal(e)
	}
	<-p.progressed
	deadline := time.Now().Add(2 * time.Second)
	var gotThinking string
	for time.Now().Before(deadline) {
		snap, err := r.Snapshot(t.Context(), id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if snap.PartialThinking != "" {
			gotThinking = snap.PartialThinking
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(p.release)
	if gotThinking != "short thought" {
		t.Fatalf("expected Snapshot.PartialThinking=%q while running, got %q", "short thought", gotThinking)
	}
	wait(t, r, id, "completed")
	if snap, err := r.Snapshot(t.Context(), id, 0); err != nil || snap.PartialThinking != "" {
		t.Fatalf("expected empty PartialThinking after completion, got %q err=%v", snap.PartialThinking, err)
	}

	// 2. Live tool output reconstructed on Snapshot.Tasks[i].Output while running.
	started := make(chan struct{})
	release := make(chan struct{})
	c2 := config(t)
	c2.Models["test-model"] = streamEndpoint((&callOnceProvider{}).Stream)
	c2.Tools["stream_echo"] = agent.Tool{
		Name: "stream_echo", Description: "echo", Parameters: map[string]any{"type": "object"},
		Replay: agent.Safe, Execute: func(_ context.Context, _ string, _ string, __nativeEmit3 func(string)) (agent.ToolResult, error) {
			emit := func(s string) error {
				__nativeEmit3(s)
				return nil
			}

			if err := emit("live chunk 1\n"); err != nil {
				return toolResultFromText("", err)
			}
			close(started)
			<-release
			return toolResultFromText("final output", nil)
		},
	}
	r2 := start(t, c2)
	defer r2.Close()
	id2 := session(t, r2)
	if _, e := r2.Submit(t.Context(), id2, "tool-snap", "run"); e != nil {
		t.Fatal(e)
	}
	<-started
	snap2, err := r2.Snapshot(t.Context(), id2, 0)
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	var gotToolOut string
	for _, tk := range snap2.Tasks {
		if tk.Kind == "tool" && tk.CallID == "call-stream-1" {
			gotToolOut = tk.Output
		}
	}
	close(release)
	if gotToolOut != "live chunk 1\n" {
		t.Fatalf("expected running Task.Output=%q, got %q (tasks=%+v)", "live chunk 1\n", gotToolOut, snap2.Tasks)
	}
	wait(t, r2, id2, "completed")
}

func TestCancel(t *testing.T) {
	c := config(t)
	h := hold{make(chan struct{})}
	c.Models["test-model"] = streamEndpoint(h.Stream)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	run, e := r.Submit(t.Context(), id, "k", "pause")
	if e != nil {
		t.Fatal(e)
	}
	select {
	case <-h.started:
	case <-time.After(time.Second):
		t.Fatal("no model call")
	}
	if e = r.Abort(t.Context(), run); e != nil {
		t.Fatal(e)
	}
	wait(t, r, id, "cancelled")
}
