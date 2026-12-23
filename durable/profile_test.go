package durable

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

type captureProvider struct {
	mu   sync.Mutex
	seen []string
}

func (p *captureProvider) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	p.mu.Lock()
	p.seen = append(p.seen, q.Model+"|"+q.Effort)
	p.mu.Unlock()
	return ai.Result{Message: ai.Message{Role: "assistant", Content: "done"}, Stop: "stop"}, nil
}

func TestScheduleAppliesProfileToExistingSession(t *testing.T) {
	p := &captureProvider{}
	cfg := Config{
		Path:   ":memory:",
		Roots:  map[string]string{"w": t.TempDir()},
		Engine: agent.Engine{Providers: map[string]ai.Provider{"m1": p, "m2": p}, Tools: tools.Files()},
	}
	r, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "m1", Title: "t", Effort: "low"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Schedule(t.Context(), id, Submission{
		Key: "k1", Prompt: "hello",
		Profile: &SubmissionProfile{Model: "m2", Effort: "high", Mode: "read"},
	}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		snap, err := r.Snapshot(t.Context(), id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Session.Status == "completed" {
			if snap.Session.Model != "m2" || snap.Session.Effort != "high" || snap.Session.Mode != "read" {
				t.Fatalf("profile not persisted: %+v", snap.Session)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not complete: %+v", snap.Session)
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.mu.Lock()
	got := append([]string(nil), p.seen...)
	p.mu.Unlock()
	if len(got) == 0 || got[0] != "m2|high" {
		t.Fatalf("provider called with %v, want m2|high", got)
	}

	// Invalid model must not start a run or change profile.
	if _, err = r.Schedule(t.Context(), id, Submission{
		Key: "k-bad", Prompt: "bad",
		Profile: &SubmissionProfile{Model: "missing"},
	}); err == nil {
		t.Fatal("expected unknown model error")
	}
	// Idempotent retry must not apply profile a second time.
	prof := &SubmissionProfile{Model: "m1", Effort: "medium", Mode: "ask"}
	if _, err = r.Schedule(t.Context(), id, Submission{Key: "k2", Prompt: "again", Profile: prof}); err != nil {
		t.Fatal(err)
	}
	prof.Model = "m2"
	if _, err = r.Schedule(t.Context(), id, Submission{Key: "k2", Prompt: "again", Profile: prof}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		snap, _ := r.Snapshot(t.Context(), id, 0)
		if snap.Session.Status == "completed" {
			if snap.Session.Model != "m1" || snap.Session.Effort != "medium" {
				t.Fatalf("idempotent retry overwrote profile: %+v", snap.Session)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second run did not complete")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
