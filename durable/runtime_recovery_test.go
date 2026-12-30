package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/ai"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
)

func waitRecovery(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !cond() {
		t.Fatal("recovery condition timed out")
	}
}

func TestModelRetryAttemptLimit(t *testing.T) {
	c := config(t)
	var calls atomic.Int32
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		calls.Add(1)
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, errors.New("model connection failed")
	})
	c.Workers = 1
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	run, err := r.Submit(t.Context(), id, "retry-budget", "try")
	if err != nil {
		t.Fatal(err)
	}
	waitRecovery(t, 8*time.Second, func() bool {
		var status string
		if r.db.QueryRow("SELECT status FROM run WHERE id=?", run).Scan(&status) != nil {
			return false
		}
		if status == "failed" {
			return true
		}
		_, _ = r.db.Exec("UPDATE retry SET wake=0 WHERE task IN (SELECT id FROM task WHERE run=? AND state='pending')", run)
		return false
	})
	if got := calls.Load(); got != 3 {
		t.Fatalf("model attempts = %d, want 3", got)
	}
	var attempt, assistants, failedEvents int
	if err := r.db.QueryRow("SELECT attempt FROM task WHERE run=? AND kind='model'", run).Scan(&attempt); err != nil {
		t.Fatal(err)
	}
	if err := r.db.QueryRow("SELECT count(*) FROM entry WHERE run=? AND json_extract(body,'$.role')='assistant'", run).Scan(&assistants); err != nil {
		t.Fatal(err)
	}
	if err := r.db.QueryRow("SELECT count(*) FROM event WHERE run=? AND kind='run.failed'", run).Scan(&failedEvents); err != nil {
		t.Fatal(err)
	}
	if attempt != 3 || assistants != 0 || failedEvents != 1 {
		t.Fatalf("attempt=%d assistants=%d failed_events=%d", attempt, assistants, failedEvents)
	}
}

func TestModelRetryScheduleAndPartialSurviveReopen(t *testing.T) {
	c := config(t)
	var calls atomic.Int32
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		calls.Add(1)
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("retried")}, StopReason: ai.StopStop}, nil
	})
	r := start(t, c)
	id := session(t, r)
	r.stop()
	r.wg.Wait()
	run, err := r.Submit(context.Background(), id, "persisted-retry", "try later")
	if err != nil {
		t.Fatal(err)
	}
	var taskID string
	if err := r.db.QueryRow("SELECT id FROM task WHERE run=? AND kind='model'", run).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	j := job{ID: taskID, Run: run, Session: id}
	if err := r.tx(context.Background(), func(tx *sql.Tx) error {
		if err := j.event(tx, "message.started", ""); err != nil {
			return err
		}
		if err := j.event(tx, "message.delta", "stale partial"); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE task SET attempt=1 WHERE id=?", taskID); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO retry(task,wake) VALUES(?,?)", taskID, time.Now().Unix()+3600)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	time.Sleep(400 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("future retry executed before its persisted wake time")
	}
	snap, err := r.Snapshot(t.Context(), id, 0)
	if err != nil || snap.Partial != "" || snap.PartialThinking != "" || snap.Tasks[len(snap.Tasks)-1].Wake == 0 {
		t.Fatalf("unexpected retry snapshot: status=%s partial=%q tasks=%+v err=%v", snap.Session.Status, snap.Partial, snap.Tasks, err)
	}
	if _, err := r.db.Exec("UPDATE retry SET wake=0 WHERE task=?", taskID); err != nil {
		t.Fatal(err)
	}
	r.notify()
	final := wait(t, r, id, "completed")
	if calls.Load() != 1 || ai.MessageText(final.Entries[len(final.Entries)-1].Message) != "retried" {
		t.Fatalf("calls=%d final=%+v", calls.Load(), final.Entries)
	}
	var attempt, retries int
	_ = r.db.QueryRow("SELECT attempt FROM task WHERE id=?", taskID).Scan(&attempt)
	_ = r.db.QueryRow("SELECT count(*) FROM retry WHERE task=?", taskID).Scan(&retries)
	if attempt != 2 || retries != 0 {
		t.Fatalf("attempt=%d retry rows=%d", attempt, retries)
	}
}

func TestNeverToolSideEffectInterruptedAfterProcessCrash(t *testing.T) {
	const callRaw = `{"path":"unused"}`
	if dir := os.Getenv("BRUS_NEVER_CRASH_DIR"); dir != "" {
		work := filepath.Join(dir, "work")
		c := Config{
			Path:  filepath.Join(dir, "data.db"),
			Roots: map[string]string{"w": work}, Models: map[string]ModelEndpoint{"test-model": modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
				if req.Messages[len(req.Messages)-1].GetRole() == "toolResult" {
					return workflowDone("should not reach second turn"), nil
				}
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("effect-call", "side_effect", callRaw)}, StopReason: ai.StopToolUse}, nil
			})}, Tools: map[string]agent.Tool{
				"side_effect": {
					Name: "side_effect", Parameters: map[string]any{"type": "object"},
					Replay: agent.Never, Execute: func(_ context.Context, _ string, _ string, __nativeEmit func(string)) (agent.ToolResult, error) {
						f, err := os.OpenFile(filepath.Join(dir, "side-effect.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
						if err != nil {
							return toolResultFromText("", err)
						}
						_, _ = f.WriteString("effect\n")
						_ = f.Sync()
						_ = f.Close()
						os.Exit(42)
						return toolResultFromText("", nil)
					},
				},
			},
		}
		r, err := Open(c)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Submit(context.Background(), id, "effect", "make effect"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		t.Fatal("child process did not exit during side effect")
		return
	}

	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestNeverToolSideEffectInterruptedAfterProcessCrash$")
	cmd.Env = append(os.Environ(), "BRUS_NEVER_CRASH_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 42 {
		t.Fatalf("crash child exit=%v err=%v output=%s", cmd.ProcessState, err, out)
	}

	c := config(t)
	c.Path = filepath.Join(dir, "data.db")
	c.Roots["w"] = work
	var replayCalls atomic.Int32
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		last := req.Messages[len(req.Messages)-1]
		if last.GetRole() == "toolResult" {
			return workflowDone("continued with verified effect"), nil
		}
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("effect-call", "side_effect", callRaw)}, StopReason: ai.StopToolUse}, nil
	})
	c.Tools = map[string]agent.Tool{
		"side_effect": {
			Name: "side_effect", Parameters: map[string]any{"type": "object"},
			Replay: agent.Never, Execute: func(_ context.Context, _ string, _ string, __nativeEmit func(string)) (agent.ToolResult, error) {
				replayCalls.Add(1)
				return toolResultFromText("unexpected replay", nil)
			},
		},
	}
	var sawInterrupted atomic.Bool
	baseProvider := c.Models["test-model"]
	c.Models["test-model"] = streamEndpoint(func(ctx context.Context, model ai.Model, req ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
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
				last := req.Messages[len(req.Messages)-1]
				if last.GetRole() == "toolResult" {
					if strings.Contains(ai.MessageText(last), "interrupted") && strings.Contains(ai.MessageText(last), "may have partially run") {
						sawInterrupted.Store(true)
						return workflowDone("continued after interrupted side effect"), nil
					}
					return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, errors.New("expected interrupted tool error result")
				}
				baseMsg, baseErr := runEndpointToStream(ctx, baseProvider, model, req, opts, emit)
				return baseMsg, baseErr
			}()
			finishAssistantStream(streamOut, __msg, __err)
		}()
		return streamOut
	})
	r := start(t, c)
	list, err := r.List(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("sessions=%+v err=%v", list, err)
	}
	id := list[0].ID
	done := wait(t, r, id, "completed")
	if replayCalls.Load() != 0 || !sawInterrupted.Load() {
		t.Fatalf("verified effect re-executed %d times", replayCalls.Load())
	}
	foundInterrupted := false
	for _, entry := range done.Entries {
		if entry.Message.GetRole() == "toolResult" && strings.Contains(ai.MessageText(entry.Message), "interrupted") {
			foundInterrupted = true
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "side-effect.log"))
	if err != nil || string(b) != "effect\n" || !foundInterrupted || ai.MessageText(done.Entries[len(done.Entries)-1].Message) != "continued after interrupted side effect" {
		t.Fatalf("marker=%q err=%v interrupted=%v entries=%+v", b, err, foundInterrupted, done.Entries)
	}
	seq := done.Sequence
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	after, err := r.Snapshot(t.Context(), id, 0)
	if err != nil || after.Session.Status != "completed" || after.Sequence != seq {
		t.Fatalf("reopen after verified recovery: seq=%d want %d status=%s err=%v", after.Sequence, seq, after.Session.Status, err)
	}
}

func TestBackgroundProcessCloseAndReopenRecovery(t *testing.T) {
	c := workflowConfig(t, func(_ int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		for _, m := range q.Messages {
			if m.GetRole() == "user" && strings.Contains(ai.MessageText(m), "interrupted; inspect effects") {
				return workflowDone("interruption handled")
			}
		}
		if len(q.Messages) > 0 && q.Messages[len(q.Messages)-1].GetRole() == "toolResult" {
			return workflowDone("waiting on job")
		}
		return workflowCall("bash", `{"command":"sleep 30","background":true}`)
	})
	r := start(t, c)
	id, _ := submitWorkflow(t, r, "trust")
	waitRecovery(t, 5*time.Second, func() bool {
		var runningProcesses, awaitingTasks int
		_ = r.db.QueryRow("SELECT count(*) FROM process WHERE status='running'").Scan(&runningProcesses)
		_ = r.db.QueryRow("SELECT count(*) FROM task WHERE run=(SELECT id FROM run WHERE session=? ORDER BY rowid DESC LIMIT 1) AND state='awaiting'", id).Scan(&awaitingTasks)
		return runningProcesses == 1 && awaitingTasks == 1
	})
	closed := make(chan error, 1)
	go func() { closed <- r.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close blocked on background process")
	}
	r = start(t, c)
	final := wait(t, r, id, "completed")
	if ai.MessageText(final.Entries[len(final.Entries)-1].Message) != "interruption handled" {
		t.Fatalf("final entry=%+v", final.Entries[len(final.Entries)-1])
	}
	var procStatus, procResult string
	if err := r.db.QueryRow("SELECT status,result FROM process").Scan(&procStatus, &procResult); err != nil || procStatus != "interrupted" {
		t.Fatalf("process=%s %q err=%v", procStatus, procResult, err)
	}
	seq := final.Sequence
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	var interruptedEvents, notices int
	_ = r.db.QueryRow("SELECT count(*) FROM event WHERE kind='process.interrupted'").Scan(&interruptedEvents)
	_ = r.db.QueryRow("SELECT count(*) FROM steering WHERE prompt LIKE '%interrupted%'").Scan(&notices)
	again, err := r.Snapshot(t.Context(), id, 0)
	if err != nil || interruptedEvents != 1 || notices != 1 || again.Sequence != seq {
		t.Fatalf("events=%d notices=%d seq=%d/%d err=%v", interruptedEvents, notices, again.Sequence, seq, err)
	}
}

func TestInterruptedChildRecoveryLimitResumesParentOnce(t *testing.T) {
	started := make(chan struct{})
	var parentCalls atomic.Int32
	c := workflowConfig(t, nil)
	c.Workers = 2
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		last := q.Messages[len(q.Messages)-1]
		if ai.MessageText(last) == "child job" {
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, ctx.Err()
		}
		if last.GetRole() == "toolResult" {
			parentCalls.Add(1)
			return workflowDone("parent resumed after child failure"), nil
		}
		return workflowCall("delegate", `{"prompt":"child job","role":"researcher"}`), nil
	})
	r := start(t, c)
	id, _ := submitWorkflow(t, r, "read")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("child model did not start")
	}
	r.stop()
	r.wg.Wait()
	if _, err := r.db.Exec("UPDATE task SET attempt=3 WHERE kind='model' AND run IN (SELECT r.id FROM run r JOIN child c ON c.session=r.session WHERE r.session<>?)", id); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	done := wait(t, r, id, "completed")
	if ai.MessageText(done.Entries[len(done.Entries)-1].Message) != "parent resumed after child failure" || parentCalls.Load() != 1 {
		t.Fatalf("parent calls=%d entries=%+v", parentCalls.Load(), done.Entries)
	}
	var failedChildren int
	if err := r.db.QueryRow("SELECT count(*) FROM run r JOIN child ch ON ch.session=r.session WHERE r.status='failed'").Scan(&failedChildren); err != nil || failedChildren != 1 {
		t.Fatalf("failed children=%d err=%v", failedChildren, err)
	}
	seq := done.Sequence
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	again, err := r.Snapshot(t.Context(), id, 0)
	if err != nil || again.Sequence != seq || parentCalls.Load() != 1 {
		t.Fatalf("parent resumed more than once: seq=%d/%d calls=%d err=%v", again.Sequence, seq, parentCalls.Load(), err)
	}
}

func TestAbortCancelsWorktreeSetupWithoutResurrection(t *testing.T) {
	c := config(t)
	root := c.Roots["w"]
	if out, err := exec.Command("git", "-C", root, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if out, err := exec.Command("git", "-C", root, "add", "demo").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	if out, err := exec.Command("git", "-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "init").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	binDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "started")
	script := fmt.Sprintf("#!/bin/sh\necho started > %s\nexec sleep 30\n", strconv.Quote(marker))
	if err := os.WriteFile(filepath.Join(binDir, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	r := start(t, c)
	defer r.Close()
	parentSession := session(t, r)
	parentRun, childRun, parentTask, childSession := rand.Text(), rand.Text(), rand.Text(), rand.Text()
	if err := r.tx(t.Context(), func(tx *sql.Tx) error {
		if err := createSession(tx, childSession, Session{Workspace: "w", Title: "child", Model: "test-model", Parent: parentSession, Mode: "write"}); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?, 'children')", parentRun, parentSession, parentRun, "parent"); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO task(id,run,kind,input,policy,state) VALUES(?,?, 'tool', '{}', 'safe', 'children')", parentTask, parentRun); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO child(task,session,role) VALUES(?,?, 'implementer')", parentTask, childSession); err != nil {
			return err
		}
		return (job{Run: childRun, Session: childSession}).beginWorktreeRun(tx, childRun, "child work", "")
	}); err != nil {
		t.Fatal(err)
	}
	waitRecovery(t, 5*time.Second, func() bool {
		_, err := os.Stat(marker)
		return err == nil
	})
	if err := r.Abort(t.Context(), parentRun); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	var childStatus, setupState, workdir string
	var queuedChildTasks int
	if err := r.db.QueryRow("SELECT status,workdir FROM run WHERE id=?", childRun).Scan(&childStatus, &workdir); err != nil {
		t.Fatal(err)
	}
	if err := r.db.QueryRow("SELECT state FROM task WHERE run=? AND kind='setup'", childRun).Scan(&setupState); err != nil {
		t.Fatal(err)
	}
	_ = r.db.QueryRow("SELECT count(*) FROM task WHERE run=? AND state IN ('pending','running','preparing')", childRun).Scan(&queuedChildTasks)
	if childStatus != "cancelled" || setupState != "cancelled" || workdir != "" || queuedChildTasks != 0 {
		t.Fatalf("child=%s setup=%s workdir=%q queued=%d", childStatus, setupState, workdir, queuedChildTasks)
	}
}

func TestWatchPaginationCursorAcrossReopenAndClose(t *testing.T) {
	c := config(t)
	r := start(t, c)
	id := session(t, r)
	if err := r.tx(t.Context(), func(tx *sql.Tx) error {
		for i := 0; i < 150; i++ {
			if _, err := tx.Exec("INSERT INTO event(session,run,task,kind,data) VALUES(?,?,?,?,?)", id, "", "", "test.batch", strconv.Itoa(i)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	var seqs []int64
	err := r.Watch(ctx, id, 0, func(ev Event) error {
		if ev.Type != "test.batch" {
			return nil
		}
		seqs = append(seqs, ev.Sequence)
		if len(seqs) == 150 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Watch err=%v", err)
	}
	for i := 1; i < len(seqs); i++ {
		if seqs[i] <= seqs[i-1] {
			t.Fatalf("non-monotonic sequences at %d: %d then %d", i, seqs[i-1], seqs[i])
		}
	}
	if len(seqs) != 150 {
		t.Fatalf("got %d events", len(seqs))
	}
	cursor := seqs[len(seqs)-1]
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	for i := 0; i < 3; i++ {
		if err := r.RenameSession(t.Context(), id, fmt.Sprintf("title-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	stop := errors.New("stop")
	var resumed []Event
	err = r.Watch(t.Context(), id, cursor, func(ev Event) error {
		resumed = append(resumed, ev)
		if len(resumed) == 3 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || len(resumed) != 3 || resumed[0].Sequence <= cursor {
		t.Fatalf("resumed=%+v err=%v", resumed, err)
	}

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- r.Watch(context.Background(), id, resumed[2].Sequence, func(Event) error { return nil })
	}()
	time.Sleep(50 * time.Millisecond)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-doneCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Watch after runtime close err=%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not stop on runtime Close")
	}
}

func TestPanickingNeverToolSettlesInterruptedResult(t *testing.T) {
	c := config(t)
	var panicCalls atomic.Int32
	c.Tools["unstable_effect"] = agent.Tool{
		Name: "unstable_effect", Parameters: map[string]any{"type": "object"},
		Replay: agent.Never, Execute: func(_ context.Context, _ string, _ string, __nativeEmit func(string)) (agent.ToolResult, error) {
			panicCalls.Add(1)
			panic("effect outcome unknown")
		},
	}
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		last := q.Messages[len(q.Messages)-1]
		if ai.MessageText(last) == "healthy" {
			return workflowDone("healthy session completed"), nil
		}
		if last.GetRole() == "toolResult" {
			return workflowDone("effect confirmed"), nil
		}
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("panic-call", "unstable_effect", "{}")}, StopReason: ai.StopToolUse}, nil
	})
	r := start(t, c)
	defer r.Close()
	panickedID, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), panickedID, "panic", "run panic tool"); err != nil {
		t.Fatal(err)
	}
	done := wait(t, r, panickedID, "completed")
	if panicCalls.Load() != 1 || done.Approval != "" || ai.MessageText(done.Entries[len(done.Entries)-1].Message) != "effect confirmed" {
		t.Fatalf("calls=%d snapshot=%+v", panicCalls.Load(), done)
	}
	foundError := false
	for _, entry := range done.Entries {
		if entry.Message.GetRole() == "toolResult" && strings.Contains(ai.MessageText(entry.Message), "interrupted") {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("missing interrupted tool error: %+v", done.Entries)
	}
	healthyID := session(t, r)
	if _, err := r.Submit(t.Context(), healthyID, "healthy", "healthy"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, r, healthyID, "completed").Entries; ai.MessageText(got[len(got)-1].Message) != "healthy session completed" {
		t.Fatalf("healthy session did not complete: %+v", got)
	}
	if panicCalls.Load() != 1 {
		t.Fatalf("panicking tool re-executed: calls=%d", panicCalls.Load())
	}
}
