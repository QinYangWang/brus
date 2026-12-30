package durable

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
)

func TestStopProcessIsolatedAndConcurrent(t *testing.T) {
	c := workflowConfig(t, func(n int, _ ai.TranscriptContext, _ ai.StreamOptions) ai.AssistantMessage {
		switch n {
		case 0:
			return workflowCall("bash", `{"command":"sleep 60","background":true}`)
		case 1:
			return workflowCall("bash", `{"command":"sleep 61","background":true}`)
		default:
			return workflowDone("done")
		}
	})
	r := start(t, c)
	defer r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	other := session(t, r)
	id, run := submitWorkflow(t, r, "trust")
	var started []string
	ready := errors.New("both jobs started")
	err := r.Watch(ctx, id, 0, func(e Event) error {
		if e.Kind() == ProcessStarted {
			started = append(started, e.Task)
			if len(started) == 2 {
				return ready
			}
		}
		return nil
	})
	if err != ready {
		t.Fatal(err)
	}
	first, second := started[0], started[1]
	if snap, err := r.Snapshot(ctx, other, 0); err != nil || len(snap.Processes) != 0 {
		t.Fatal(snap.Processes, err)
	}
	if err := r.StopProcess(ctx, other, first); err == nil {
		t.Fatal("accepted a job from another session")
	}
	if err := r.StopProcess(ctx, id, run); err == nil {
		t.Fatal("accepted a run ID as a job")
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if err := r.StopProcess(cancelled, id, first); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request returned %v", err)
	}

	results := make(chan error, 4)
	for range cap(results) {
		go func() { results <- r.StopProcess(ctx, id, second) }()
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	want := []Process{
		{ID: second, Command: "sleep 61", Status: "stopped"},
		{ID: first, Command: "sleep 60", Status: "running"},
	}
	snap, err := r.Snapshot(ctx, id, 0)
	if err != nil || !slices.Equal(snap.Processes, want) || snap.Session.Run != run || snap.Session.Status != "running" {
		t.Fatalf("after stop: %+v %+v %v", snap.Session, snap.Processes, err)
	}
	if err := r.StopProcess(ctx, id, first); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	var count int
	if err := r.db.QueryRow("SELECT count(*) FROM event WHERE task=? AND kind='process.stopped'", second).Scan(&count); err != nil || count != 1 {
		t.Fatalf("stop events=%d err=%v", count, err)
	}
}

func TestProcessHistoryAcrossRunsAndRestart(t *testing.T) {
	c := workflowConfig(t, func(_ int, q ai.TranscriptContext, _ ai.StreamOptions) ai.AssistantMessage {
		switch ai.MessageText(q.Messages[len(q.Messages)-1]) {
		case "workflow unique marker":
			return workflowCall("bash", `{"command":"printf 'hello'","background":true}`)
		case "second":
			return workflowCall("bash", `{"command":"exit 7","background":true}`)
		case "foreground":
			return workflowCall("bash", `{"command":"printf local"}`)
		}
		return workflowDone("done")
	})
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "trust")
	first := wait(t, r, id, "completed").Processes
	if len(first) != 1 || first[0].Command != "printf 'hello'" || first[0].Status != "completed" {
		t.Fatal(first)
	}
	for _, prompt := range []string{"second", "foreground"} {
		if _, err := r.Submit(t.Context(), id, prompt, prompt); err != nil {
			t.Fatal(err)
		}
		wait(t, r, id, "completed")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	if err := r.StopProcess(t.Context(), id, first[0].ID); err != nil {
		t.Fatal(err)
	}
	snap, err := r.Snapshot(t.Context(), id, 1)
	jobs := snap.Processes
	if err != nil || len(jobs) != 2 || jobs[0].Command != "exit 7" || jobs[0].Status != "failed" || jobs[1] != first[0] {
		t.Fatal(jobs, err)
	}
}
