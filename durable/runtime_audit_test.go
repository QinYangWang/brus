package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/ai"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
)

func TestSafeToolCrashReplayClearsStaleProgress(t *testing.T) {
	c := config(t)
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondStarted := make(chan struct{})
	releaseSecond := make(chan struct{})
	var toolCalls atomic.Int32
	c.Tools["safe_probe"] = agent.Tool{
		Name: "safe_probe", Parameters: map[string]any{"type": "object"},
		Replay: agent.Safe, Execute: func(_ context.Context, _ string, _ string, __nativeEmit3 func(string)) (agent.ToolResult, error) {
			send := func(s string) error {
				__nativeEmit3(s)
				return nil
			}

			if toolCalls.Add(1) == 1 {
				if err := send("stale-tool-chunk"); err != nil {
					return toolResultFromText("", err)
				}
				close(firstStarted)
				<-releaseFirst
				return toolResultFromText("discarded result", nil)
			}
			if err := send("fresh-tool-chunk"); err != nil {
				return toolResultFromText("", err)
			}
			close(secondStarted)
			<-releaseSecond
			return toolResultFromText("safe result 2", nil)
		},
	}
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		if req.Messages[len(req.Messages)-1].GetRole() == "toolResult" {
			return workflowDone("model saw safe replay"), nil
		}
		return workflowCall("safe_probe", `{}`), nil
	})
	r := start(t, c)
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "safe-replay", "run safe probe"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("safe tool did not start")
	}
	r.stop()
	close(releaseFirst)
	r.wg.Wait()
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	r = start(t, c)
	select {
	case <-secondStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("safe tool did not replay")
	}
	foundLive := false
	waitRecovery(t, 3*time.Second, func() bool {
		snap, err := r.Snapshot(t.Context(), id, 0)
		if err != nil {
			return false
		}
		for _, tk := range snap.Tasks {
			if tk.Kind == "tool" && tk.State == "running" && tk.Output != "" {
				foundLive = true
				return tk.Output == "fresh-tool-chunk"
			}
		}
		return false
	})
	close(releaseSecond)
	done := wait(t, r, id, "completed")
	if !foundLive || toolCalls.Load() != 2 {
		t.Fatalf("live progress=%v tool calls=%d", foundLive, toolCalls.Load())
	}
	toolResults, assistantTurns := 0, 0
	for _, entry := range done.Entries {
		switch entry.Message.GetRole() {
		case "toolResult":
			toolResults++
			if ai.MessageText(entry.Message) != "safe result 2" || strings.Contains(ai.MessageText(entry.Message), "stale-tool-chunk") {
				t.Fatalf("bad replayed tool result: %+v", entry.Message)
			}
		case "assistant":
			assistantTurns++
		}
	}
	if toolResults != 1 || assistantTurns != 2 || ai.MessageText(done.Entries[len(done.Entries)-1].Message) != "model saw safe replay" {
		t.Fatalf("duplicate state after replay: toolResults=%d assistantTurns=%d entries=%+v", toolResults, assistantTurns, done.Entries)
	}
	seq := done.Sequence
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	again, err := r.Snapshot(t.Context(), id, 0)
	if err != nil || again.Sequence != seq || len(again.Entries) != len(done.Entries) {
		t.Fatalf("replay not stable after reopen: seq=%d/%d err=%v", again.Sequence, seq, err)
	}
}

func TestModelStreamCrashRetriesWithoutLosingInputs(t *testing.T) {
	c := config(t)
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var calls atomic.Int32
	var sawSteerOnRetry, sawInboxTooEarly, sawQueuedLater atomic.Bool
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
				n := calls.Add(1)
				hasContent := func(text string) bool {
					for _, m := range req.Messages {
						if strings.Contains(ai.MessageText(m), text) {
							return true
						}
					}
					return false
				}
				switch n {
				case 1:
					if err := emit(strings.Repeat("x", 5000)); err != nil {
						return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, err
					}
					close(firstStarted)
					<-releaseFirst
					return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("uncommitted assistant answer")}, StopReason: ai.StopStop}, nil
				case 2:
					sawSteerOnRetry.Store(hasContent("steer during run"))
					sawInboxTooEarly.Store(hasContent("queued after recovery"))
					return workflowDone("recovered first answer"), nil
				case 3:
					sawQueuedLater.Store(hasContent("queued after recovery"))
					return workflowDone("recovered second answer"), nil
				default:
					return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, errors.New("unexpected extra model call")
				}
			}()
			finishAssistantStream(streamOut, __msg, __err)
		}()
		return streamOut
	})
	r := start(t, c)
	id := session(t, r)
	runID, err := r.Submit(t.Context(), id, "initial", "initial prompt")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("model stream did not start")
	}
	if _, err := r.Schedule(t.Context(), id, Submission{Key: "steer-during", Prompt: "steer during run", Steer: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Schedule(t.Context(), id, Submission{Key: "queued-after", Prompt: "queued after recovery"}); err != nil {
		t.Fatal(err)
	}
	r.stop()
	close(releaseFirst)
	r.wg.Wait()
	var deltaEvents int
	if err := r.db.QueryRow("SELECT count(*) FROM event WHERE run=? AND kind='message.delta'", runID).Scan(&deltaEvents); err != nil || deltaEvents == 0 {
		t.Fatalf("expected committed partial delta before crash: count=%d err=%v", deltaEvents, err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	r = start(t, c)
	defer r.Close()
	waitRecovery(t, 8*time.Second, func() bool {
		snap, err := r.Snapshot(t.Context(), id, 0)
		if err != nil || snap.Session.Status != "completed" {
			return false
		}
		first, second := 0, 0
		for _, entry := range snap.Entries {
			if ai.MessageText(entry.Message) == "recovered first answer" {
				first++
			}
			if ai.MessageText(entry.Message) == "recovered second answer" {
				second++
			}
		}
		return first == 1 && second == 1
	})
	snap, err := r.Snapshot(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	userPrompts := map[string]int{}
	assistantCount := 0
	for _, entry := range snap.Entries {
		if entry.Message.GetRole() == "user" {
			userPrompts[ai.MessageText(entry.Message)]++
		}
		if entry.Message.GetRole() == "assistant" {
			assistantCount++
			if strings.Contains(ai.MessageText(entry.Message), "uncommitted assistant answer") || strings.Contains(ai.MessageText(entry.Message), strings.Repeat("x", 100)) {
				t.Fatalf("interrupted model output entered transcript: %+v", entry.Message)
			}
		}
	}
	if calls.Load() != 3 || !sawSteerOnRetry.Load() || sawInboxTooEarly.Load() || !sawQueuedLater.Load() {
		t.Fatalf("calls=%d steer=%v earlyInbox=%v queuedLater=%v", calls.Load(), sawSteerOnRetry.Load(), sawInboxTooEarly.Load(), sawQueuedLater.Load())
	}
	if assistantCount != 2 || userPrompts["initial prompt"] != 1 || userPrompts["steer during run"] != 1 || userPrompts["queued after recovery"] != 1 {
		t.Fatalf("transcript lost or duplicated entries: users=%v assistants=%d", userPrompts, assistantCount)
	}
	if snap.Partial != "" || snap.PartialThinking != "" {
		t.Fatalf("stale partial survived completion: %q %q", snap.Partial, snap.PartialThinking)
	}
	var inbox, unconsumedSteering int
	_ = r.db.QueryRow("SELECT count(*) FROM inbox WHERE session=?", id).Scan(&inbox)
	_ = r.db.QueryRow("SELECT count(*) FROM steering WHERE session=? AND consumed=0", id).Scan(&unconsumedSteering)
	if inbox != 0 || unconsumedSteering != 0 {
		t.Fatalf("leftover queued inputs: inbox=%d steering=%d", inbox, unconsumedSteering)
	}
}

func TestPersistedToolPolicyChangePreventsReplay(t *testing.T) {
	c := config(t)
	var calls atomic.Int32
	c.Tools["policy_shift"] = agent.Tool{
		Name: "policy_shift", Parameters: map[string]any{"type": "object"},
		Replay: agent.Never, Execute: func(_ context.Context, _ string, _ string, __nativeEmit func(string)) (agent.ToolResult, error) {
			calls.Add(1)
			return toolResultFromText("should not run", nil)
		},
	}
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		if req.Messages[len(req.Messages)-1].GetRole() == "toolResult" {
			return workflowDone("policy change handled"), nil
		}
		return workflowCall("policy_shift", `{}`), nil
	})
	r := start(t, c)
	id := session(t, r)
	r.stop()
	r.wg.Wait()
	runID, err := r.Submit(context.Background(), id, "policy-shift", "run")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.tx(context.Background(), func(tx *sql.Tx) error {
		call, _ := json.Marshal(callBlock("shift-call", "policy_shift", "{}"))
		j := job{Run: runID, Session: id}
		if _, err := tx.Exec("UPDATE task SET state='cancelled' WHERE run=? AND kind='model' AND state='pending'", runID); err != nil {
			return err
		}
		if err := j.entry(tx, ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("shift-call", "policy_shift", "{}")}, StopReason: ai.StopToolUse}, 0, "tool_calls"); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO task(id,run,kind,input,policy,state,attempt) VALUES('shift-tool',?,'tool',?,'safe','running',1)", runID, string(call)); err != nil {
			return err
		}
		return j.queue(tx, "model", "", agent.Safe)
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	snap := wait(t, r, id, "completed")
	if calls.Load() != 0 || ai.MessageText(snap.Entries[len(snap.Entries)-1].Message) != "policy change handled" {
		t.Fatalf("unsafe current policy replayed: calls=%d entries=%+v", calls.Load(), snap.Entries)
	}
}

func TestCommittedToolResultNotReexecutedOnModelCrash(t *testing.T) {
	c := config(t)
	secondModelStarted := make(chan struct{})
	releaseModel := make(chan struct{})
	var toolCalls atomic.Int32
	c.Tools["once_effect"] = agent.Tool{
		Name: "once_effect", Parameters: map[string]any{"type": "object"},
		Replay: agent.Never, Execute: func(_ context.Context, _ string, _ string, __nativeEmit func(string)) (agent.ToolResult, error) {
			toolCalls.Add(1)
			return toolResultFromText("committed effect result", nil)
		},
	}
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		if req.Messages[len(req.Messages)-1].GetRole() == "toolResult" {
			select {
			case <-secondModelStarted:
			default:
				close(secondModelStarted)
			}
			<-releaseModel
		}
		if toolCalls.Load() > 0 {
			return workflowDone("final after committed result"), nil
		}
		return workflowCall("once_effect", `{}`), nil
	})
	r := start(t, c)
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "committed-result", "run once"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondModelStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("second model turn did not start")
	}
	r.stop()
	close(releaseModel)
	r.wg.Wait()
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	done := wait(t, r, id, "completed")
	if toolCalls.Load() != 1 || ai.MessageText(done.Entries[len(done.Entries)-1].Message) != "final after committed result" {
		t.Fatalf("tool calls=%d entries=%+v", toolCalls.Load(), done.Entries)
	}
	toolResults := 0
	for _, entry := range done.Entries {
		if entry.Message.GetRole() == "toolResult" {
			toolResults++
			if ai.MessageText(entry.Message) != "committed effect result" {
				t.Fatalf("unexpected recorded tool result: %+v", entry.Message)
			}
		}
	}
	if toolResults != 1 {
		t.Fatalf("tool results=%d want 1", toolResults)
	}
}

func TestConcurrentSafeWorkersExecuteEachCallOnce(t *testing.T) {
	var mu sync.Mutex
	runs := map[string]int{}
	c := config(t)
	c.Workers = 8
	const count = 8
	c.Tools["safe_once"] = agent.Tool{
		Name: "safe_once", Parameters: map[string]any{"type": "object"},
		Replay: agent.Safe, Execute: func(_ context.Context, _ string, raw string, __nativeEmit func(string)) (agent.ToolResult, error) {
			mu.Lock()
			runs[raw]++
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			return toolResultFromText(raw, nil)
		},
	}
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		if req.Messages[len(req.Messages)-1].GetRole() == "toolResult" {
			return workflowDone("parallel tools done"), nil
		}
		var calls []ai.ToolCall
		for i := 0; i < count; i++ {
			calls = append(calls, callBlock(fmt.Sprintf("call-%d", i), "safe_once", fmt.Sprintf(`{"i":%d}`, i)))
		}
		return ai.AssistantMessage{Role: "assistant", Content: toolCallBlocks(calls), StopReason: ai.StopToolUse}, nil
	})
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "parallel", "run parallel"); err != nil {
		t.Fatal(err)
	}
	done := wait(t, r, id, "completed")
	mu.Lock()
	defer mu.Unlock()
	if len(runs) != count || ai.MessageText(done.Entries[len(done.Entries)-1].Message) != "parallel tools done" {
		t.Fatalf("runs=%v", runs)
	}
	for k, n := range runs {
		if n != 1 {
			t.Fatalf("call %s executed %d times", k, n)
		}
	}
}

func TestAbortRecursiveIdempotentAndCancelsProcesses(t *testing.T) {
	c := config(t)
	c.Workers = 6
	c.Tools["bash"] = testBashTool()
	c.Tools["output"] = agent.Tool{Name: "output"}
	c.Tools["delegate"] = agent.Tool{Name: "delegate"}
	childModelStarted := make(chan struct{})
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		for _, m := range req.Messages {
			if m.GetRole() == "user" && ai.MessageText(m) == "child block" {
				select {
				case <-childModelStarted:
				default:
					close(childModelStarted)
				}
				<-ctx.Done()
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, ctx.Err()
			}
		}
		last := req.Messages[len(req.Messages)-1]
		if last.GetRole() == "toolResult" {
			if strings.HasPrefix(ai.MessageText(last), "started job id=") {
				return workflowCall("delegate", `{"prompt":"child block","background":true,"role":"researcher"}`), nil
			}
			return workflowDone("parent waiting for background work"), nil
		}
		return workflowCall("bash", `{"command":"sleep 30","background":true}`), nil
	})
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	runID, err := r.Submit(t.Context(), id, "root-bg", "start background work")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-childModelStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("background child model did not start")
	}
	waitRecovery(t, 5*time.Second, func() bool {
		var n int
		return r.db.QueryRow("SELECT count(*) FROM process WHERE status='running'").Scan(&n) == nil && n == 1
	})
	grandchildSession, grandchildRun := rand.Text(), rand.Text()
	var childRunID string
	if err := r.tx(t.Context(), func(tx *sql.Tx) error {
		if err := createSession(tx, grandchildSession, Session{Workspace: "w", Title: "nested", Model: "test-model", Mode: "read"}); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT r.id FROM child c JOIN run r ON r.session=c.session WHERE r.key=r.id AND r.finished IS NULL LIMIT 1").Scan(&childRunID); err != nil {
			return err
		}
		taskID := rand.Text()
		if _, err := tx.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?,'running')", grandchildRun, grandchildSession, grandchildRun, "nested child"); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO task(id,run,kind,input,policy,state) VALUES(?,?,'tool','{}','safe','children')", taskID, childRunID); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO child(task,session,role) VALUES(?,?,'researcher')", taskID, grandchildSession)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Abort(t.Context(), runID); err != nil {
		t.Fatal(err)
	}
	waitRecovery(t, 5*time.Second, func() bool {
		var stopped, unfinished, cancelledRuns int
		_ = r.db.QueryRow("SELECT count(*) FROM process WHERE status='stopped'").Scan(&stopped)
		_ = r.db.QueryRow("SELECT count(*) FROM task WHERE run IN (?,?,?) AND state NOT IN ('done','failed','cancelled')", runID, childRunID, grandchildRun).Scan(&unfinished)
		_ = r.db.QueryRow("SELECT count(*) FROM run WHERE id IN (?,?,?) AND status='cancelled'", runID, childRunID, grandchildRun).Scan(&cancelledRuns)
		return stopped == 1 && unfinished == 0 && cancelledRuns == 3
	})
	var cancelledEvents int
	_ = r.db.QueryRow("SELECT count(*) FROM event WHERE run=? AND kind='run.cancelled'", runID).Scan(&cancelledEvents)
	if err := r.Abort(t.Context(), runID); err != nil {
		t.Fatal(err)
	}
	var afterEvents int
	_ = r.db.QueryRow("SELECT count(*) FROM event WHERE run=? AND kind='run.cancelled'", runID).Scan(&afterEvents)
	if cancelledEvents != 1 || afterEvents != 1 {
		t.Fatalf("cancel events=%d/%d", cancelledEvents, afterEvents)
	}
}

func TestQueuedInputConcurrentTakeAndInternalIsolation(t *testing.T) {
	c := config(t)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	activeRun := rand.Text()
	if _, err := r.db.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,'busy','running')", activeRun, id, activeRun); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		sub := Submission{Key: fmt.Sprintf("in-%02d", i), Prompt: "queued"}
		if i == 3 {
			sub.Wake = time.Now().Unix() - 5
		}
		if _, err := r.Schedule(t.Context(), id, sub); err != nil {
			t.Fatal(err)
		}
	}
	firstKey := "in-05"
	if _, err := r.QueuedInput(t.Context(), id, QueueRequest{Action: "first", Key: firstKey}); err != nil {
		t.Fatal(err)
	}
	listed, err := r.QueuedInput(t.Context(), id, QueueRequest{Action: "list"})
	if err != nil || len(listed) != 20 || listed[0].Key != firstKey {
		t.Fatalf("first reorder failed: len=%d err=%v", len(listed), err)
	}
	for _, sub := range []Submission{{Key: "s-1", Prompt: "steer", Steer: true}, {Key: "future", Prompt: "later", Wake: time.Now().Unix() + 3600}} {
		if _, err := r.Schedule(t.Context(), id, sub); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.tx(t.Context(), func(tx *sql.Tx) error {
		j := job{Run: activeRun, Session: id}
		if err := notifyParent(tx, j, "child:notice", "child notification"); err != nil {
			return err
		}
		return notifyParent(tx, j, "process:notice", "process notification")
	}); err != nil {
		t.Fatal(err)
	}
	if taken, err := r.QueuedInput(t.Context(), id, QueueRequest{Action: "take", Key: "s-1"}); err != nil || len(taken) != 1 {
		t.Fatalf("take steering: %v %+v", err, taken)
	}

	seen := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				items, err := r.QueuedInput(context.Background(), id, QueueRequest{Action: "take"})
				if err != nil || len(items) == 0 {
					return
				}
				mu.Lock()
				for _, item := range items {
					seen[item.Key]++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	mu.Lock()
	for key, n := range seen {
		if n != 1 {
			t.Fatalf("item %s taken %d times", key, n)
		}
	}
	mu.Unlock()
	if len(seen) != 20 {
		t.Fatalf("took %d interactive inbox items, want 20", len(seen))
	}
	remaining, err := r.QueuedInput(t.Context(), id, QueueRequest{Action: "list"})
	if err != nil || len(remaining) != 0 {
		t.Fatalf("internal notifications leaked into queue: %+v err=%v", remaining, err)
	}
	var internal, future int
	_ = r.db.QueryRow("SELECT count(*) FROM steering WHERE session=? AND consumed=0 AND (key LIKE 'child:%' OR key LIKE 'process:%')", id).Scan(&internal)
	_ = r.db.QueryRow("SELECT count(*) FROM inbox WHERE session=? AND key='future'", id).Scan(&future)
	if internal != 2 || future != 1 {
		t.Fatalf("non-interactive items modified: internal=%d future=%d", internal, future)
	}
}

func TestCommandNonzeroExitCompletesWithOutputAndContext(t *testing.T) {
	c := config(t)
	c.Tools["bash"] = testBashTool()
	var modelCalls atomic.Int32
	var sawIncludeContext atomic.Bool
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		modelCalls.Add(1)
		for _, m := range req.Messages {
			if strings.Contains(ai.MessageText(m), "included-out") {
				sawIncludeContext.Store(true)
			}
		}
		return workflowDone("normal turn done"), nil
	})
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Schedule(t.Context(), id, Submission{Key: "cmd-exclude", Prompt: "printf 'boom-out'; exit 7", Command: "exclude"}); err != nil {
		t.Fatal(err)
	}
	excluded := wait(t, r, id, "completed")
	if len(excluded.Entries) != 0 || len(excluded.Tasks) != 1 || !strings.Contains(excluded.Tasks[0].Output, "boom-out") || !strings.Contains(excluded.Tasks[0].Output, "code 7") {
		t.Fatalf("nonzero exclude result: %+v", excluded)
	}
	if _, err := r.Schedule(t.Context(), id, Submission{Key: "cmd-include", Prompt: "printf 'included-out'; exit 3", Command: "include"}); err != nil {
		t.Fatal(err)
	}
	included := wait(t, r, id, "completed")
	if len(included.Entries) != 1 || included.Entries[0].Message.GetRole() != "user" || included.Entries[0].Kind != "command" {
		t.Fatalf("include context entry missing: %+v", included.Entries)
	}
	if len(included.Tasks) != 1 || !strings.Contains(included.Tasks[0].Output, "included-out") || !strings.Contains(included.Tasks[0].Output, "code 3") {
		t.Fatalf("nonzero include output missing: %+v", included.Tasks)
	}
	if modelCalls.Load() != 0 {
		t.Fatal("shell command auto-triggered model turn")
	}
	if _, err := r.Submit(t.Context(), id, "after-include", "continue"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	if modelCalls.Load() != 1 || !sawIncludeContext.Load() {
		t.Fatalf("command context not available to next model turn: calls=%d saw=%v", modelCalls.Load(), sawIncludeContext.Load())
	}

	other := session(t, r)
	if _, err := r.db.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES('busy-run',?,'busy-run','busy','running')", other); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Schedule(t.Context(), other, Submission{Key: "cmd-busy", Prompt: "pwd", Command: "exclude"}); err == nil {
		t.Fatal("shell command accepted in busy session")
	}
}

func TestSessionActionsDuringActiveRunHaveNoLeases(t *testing.T) {
	c := config(t)
	h := hold{started: make(chan struct{})}
	c.Models["hold-model"] = streamEndpoint(h.Stream)
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "hold-model", Title: "<script>title</script>", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	ids := seedActionEntries(t, r, id, []ai.ChatMessage{ai.NewUserMessage("<script>alert(1)</script>"), ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("</div><img src=x onerror=1>")}, StopReason: ai.StopStop}})
	runID, err := r.Submit(t.Context(), id, "active", "active prompt")
	if err != nil {
		t.Fatal(err)
	}
	<-h.started
	for _, action := range []SessionActionRequest{{Action: "fork", EntryID: ids[0], Title: "Fork <title>"}, {Action: "clone", Title: "Clone"}} {
		res, err := r.SessionAction(t.Context(), id, action)
		if err != nil {
			t.Fatal(err)
		}
		snap, err := r.Snapshot(t.Context(), res.ID, 0)
		if err != nil || snap.Session.Parent != id || snap.Session.Status != "completed" {
			t.Fatalf("bad derived session: snap=%+v err=%v", snap.Session, err)
		}
		if len(snap.Tasks) != 0 {
			t.Fatalf("derived session has tasks: %+v", snap.Tasks)
		}
		var unfinished int
		_ = r.db.QueryRow("SELECT count(*) FROM run WHERE session=? AND finished IS NULL", res.ID).Scan(&unfinished)
		if unfinished != 0 {
			t.Fatalf("derived session inherited active run lease")
		}
		if action.Action == "clone" {
			page, err := r.SessionAction(t.Context(), res.ID, SessionActionRequest{Action: "html"})
			if err != nil || !strings.Contains(page.Text, "Content-Security-Policy") || strings.Contains(page.Text, "<script>") || strings.Contains(page.Text, "<img") || !strings.Contains(page.Text, "&lt;script&gt;") {
				t.Fatalf("html escaping/CSP missing: %s", page.Text)
			}
		}
	}
	if err := r.Abort(t.Context(), runID); err != nil {
		t.Fatal(err)
	}
}

func TestWatchNeverPublishesRolledBackEvents(t *testing.T) {
	r := start(t, config(t))
	id := session(t, r)
	ctx, cancel := context.WithCancel(t.Context())
	rolledBack := make(chan Event, 4)
	renamed := make(chan Event, 4)
	watchDone := make(chan error, 1)
	go func() {
		watchDone <- r.Watch(ctx, id, 0, func(ev Event) error {
			switch ev.Type {
			case "test.rolledback":
				rolledBack <- ev
			case "session.renamed":
				renamed <- ev
			}
			return nil
		})
	}()
	time.Sleep(50 * time.Millisecond)
	if err := r.tx(t.Context(), func(tx *sql.Tx) error {
		if err := (job{Session: id}).event(tx, "test.rolledback", "uncommitted"); err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
		return errors.New("rollback")
	}); err == nil {
		t.Fatal("expected rollback")
	}
	if err := r.RenameSession(t.Context(), id, "committed title"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-renamed:
	case <-time.After(3 * time.Second):
		t.Fatal("watch did not deliver committed event")
	}
	if len(rolledBack) != 0 {
		t.Fatal("watch observed rolled-back event")
	}
	cancel()
	select {
	case <-watchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("watch did not stop")
	}
	_ = r.Close()
}

func TestOrderToolResultsFillsInterruptedCalls(t *testing.T) {
	msgs := []ai.ChatMessage{ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("b", "read", "{}"), callBlock("a", "read", "{}"), callBlock("missing", "write", "{}")}, StopReason: ai.StopToolUse}, ai.ToolResultMessage{Role: "toolResult", ToolCallID: "a", ToolName: "", Content: textBlocks("A"), IsError: false}, ai.ToolResultMessage{Role: "toolResult", ToolCallID: "b", ToolName: "", Content: textBlocks("B"), IsError: false}, ai.NewUserMessage("continue")}

	got := orderToolResults(msgs)
	if len(got) != 5 || toolCallID(got[1]) != "b" || toolCallID(got[2]) != "a" || toolCallID(got[3]) != "missing" || ai.MessageText(got[3]) != "No result provided" || got[4].GetRole() != "user" {
		t.Fatalf("ordered=%+v", got)
	}
	if toolCallID(msgs[1]) != "a" {
		t.Fatal("input mutated")
	}
}

func TestMultiplePendingDecisionsStatusTransitions(t *testing.T) {
	c := config(t)
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		return workflowDone("all decisions processed"), nil
	})
	var invoked atomic.Int32
	c.Tools["guarded"] = agent.Tool{
		Name: "guarded", Parameters: map[string]any{"type": "object"},
		Replay: agent.Never, Execute: func(_ context.Context, _ string, _ string, __nativeEmit func(string)) (agent.ToolResult, error) {
			invoked.Add(1)
			return toolResultFromText("ran", nil)
		},
	}
	r := start(t, c)
	id := session(t, r)
	runID := rand.Text()
	taskUnknown, taskWaiting := rand.Text(), rand.Text()
	call1, _ := json.Marshal(callBlock("unknown-1", "guarded", "{}"))
	call2, _ := json.Marshal(callBlock("waiting-2", "guarded", "{}"))
	if err := r.tx(t.Context(), func(tx *sql.Tx) error {
		j := job{Run: runID, Session: id}
		if _, err := tx.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?, 'unknown')", runID, id, runID, "manual"); err != nil {
			return err
		}
		if err := j.entry(tx, ai.NewUserMessage("manual"), 0, ""); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO task(id,run,kind,input,policy,state,attempt) VALUES(?,?, 'tool', ?, 'never', 'unknown', 1)", taskUnknown, runID, string(call1)); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO task(id,run,kind,input,policy,state) VALUES(?,?, 'tool', ?, 'never', 'waiting')", taskWaiting, runID, string(call2)); err != nil {
			return err
		}
		return j.queue(tx, "model", "", agent.Safe)
	}); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	snap := wait(t, r, id, "unknown")
	if snap.Approval != taskUnknown {
		t.Fatalf("unknown approval=%q want %q", snap.Approval, taskUnknown)
	}
	if err := r.Decide(t.Context(), taskUnknown, true); err != nil {
		t.Fatal(err)
	}
	snap = wait(t, r, id, "waiting")
	if snap.Approval != taskWaiting {
		t.Fatalf("remaining approval=%q want %q", snap.Approval, taskWaiting)
	}
	if err := r.Decide(t.Context(), taskWaiting, false); err != nil {
		t.Fatal(err)
	}
	final := wait(t, r, id, "completed")
	if invoked.Load() != 0 || ai.MessageText(final.Entries[len(final.Entries)-1].Message) != "all decisions processed" {
		t.Fatalf("invoked=%d entries=%+v", invoked.Load(), final.Entries)
	}
}
