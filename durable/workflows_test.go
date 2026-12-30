package durable

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"

	"github.com/QinYangWang/brus/tools"
)

type seqProvider struct {
	mu      sync.Mutex
	calls   int
	handler func(turn int, req ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage
}

func (p *seqProvider) Stream(ctx context.Context, model ai.Model, req ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	streamOut := ai.NewAssistantEventStream()
	go func() {
		__msg, __err := func() (ai.AssistantMessage, error) {
			p.mu.Lock()
			turn := p.calls
			p.calls++
			p.mu.Unlock()
			return p.handler(turn, req, opts), nil
		}()
		finishAssistantStream(streamOut, __msg, __err)
	}()
	return streamOut
}

func waitRunDone(t *testing.T, r *Runtime, sid string) Snapshot {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := r.Snapshot(context.Background(), sid, 0)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Session.Status == "completed" || snap.Session.Status == "failed" || snap.Session.Status == "cancelled" {
			return snap
		}
		time.Sleep(25 * time.Millisecond)
	}
	snap, _ := r.Snapshot(context.Background(), sid, 0)
	t.Fatalf("timed out waiting for run completion; status=%s error=%s", snap.Session.Status, snap.Error)
	return snap
}

func workflowConfig(t *testing.T, handler func(turn int, tc ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage) Config {
	c := config(t)
	c.Models["test-model"] = streamEndpoint((&seqProvider{handler: handler}).Stream)
	for k, v := range tools.RuntimeTools(true) {
		c.Tools[k] = v
	}
	c.Tools["bash"] = testBashTool()
	c.Tools["delegate"] = tools.Delegate()
	c.Tools["code"] = tools.Code()
	c.BeforeToolCall = tools.ProtectedPathsGate("restricted/*")
	return c
}

func workflowCall(name, raw string) ai.AssistantMessage {
	return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("call-"+name, name, raw)}, StopReason: ai.StopToolUse}
}

func workflowDone(text string) ai.AssistantMessage {
	return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock(text)}, StopReason: ai.StopStop}
}

func submitWorkflow(t *testing.T, r *Runtime, mode string) (string, string) {
	t.Helper()
	id, e := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: mode})
	if e != nil {
		t.Fatal(e)
	}
	run, e := r.Submit(t.Context(), id, "key", "workflow unique marker")
	if e != nil {
		t.Fatal(e)
	}
	return id, run
}

const batchArgs = `{"patch":"--- a/demo\n+++ b/demo\n@@ -1 +1 @@\n-hello\n\\ No newline at end of file\n+updated\n--- /dev/null\n+++ b/new\n@@ -0,0 +1 @@\n+added\n"}`

func TestBatchPreviewRestartConflictAndRecovery(t *testing.T) {
	for _, kind := range []string{"approve", "conflict", "partial", "complete", "read"} {
		t.Run(kind, func(t *testing.T) {
			c := workflowConfig(t, func(n int, req ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
				if n == 0 {
					return workflowCall("apply_patch", batchArgs)
				}
				return workflowDone("done")
			})
			r := start(t, c)
			mode := "ask"
			if kind == "read" {
				mode = "read"
			}
			id, run := submitWorkflow(t, r, mode)
			dir := c.Roots["w"]
			check := func(path, want string) {
				t.Helper()
				b, _ := os.ReadFile(filepath.Join(dir, path))
				if string(b) != want {
					t.Fatalf("%s got %q want %q", path, b, want)
				}
			}
			if kind == "read" {
				defer r.Close()
				wait(t, r, id, "completed")
				check("demo", "hello")
				check("new", "")
				return
			}
			snap := wait(t, r, id, "waiting")
			if snap.Change == nil || !strings.Contains(snap.Change.Proposed, "added") || !strings.Contains(snap.Change.Proposed, "updated") {
				t.Fatal(snap.Change)
			}
			task := snap.Approval
			if kind == "partial" || kind == "complete" {
				if _, e := r.db.Exec("UPDATE task SET state='running',approved=1 WHERE id=?", task); e != nil {
					t.Fatal(e)
				}
				os.WriteFile(filepath.Join(dir, "demo"), []byte("updated\n"), 0600)
				if kind == "complete" {
					os.WriteFile(filepath.Join(dir, "new"), []byte("added\n"), 0600)
				}
			}
			r.Close()
			r = start(t, c)
			defer r.Close()
			switch kind {
			case "partial":
				wait(t, r, id, "unknown")
				check("new", "")
				return
			case "complete":
				wait(t, r, id, "completed")
				check("new", "added\n")
				return
			case "conflict":
				os.WriteFile(filepath.Join(dir, "new"), []byte("external"), 0600)
			}
			if err := r.Decide(t.Context(), task, true); err != nil {
				t.Fatal(err)
			}
			wait(t, r, id, "completed")
			if kind == "conflict" {
				check("demo", "hello")
				check("new", "external")
				return
			}
			check("demo", "updated\n")
			check("new", "added\n")
			s := step{job: job{Session: id, Run: run}, workspace: "w"}
			rollback := ai.ToolCall{Type: "toolCall", Name: "workspace", Arguments: map[string]any{"action": "rollback", "id": task}}
			if changes, err := r.prepareChanges(t.Context(), s, rollback); err != nil || len(changes) != 2 {
				t.Fatal(changes, err)
			}
			os.WriteFile(filepath.Join(dir, "demo"), []byte("user changed"), 0600)
			if _, err := r.prepareChanges(t.Context(), s, rollback); err == nil {
				t.Fatal("lost user changes")
			}
		})
	}
}

func TestBatchGateAndReadOnlyRoles(t *testing.T) {
	c := workflowConfig(t, func(n int, req ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		if n == 0 {
			return workflowCall("apply_patch", strings.Replace(batchArgs, "b/new", "b/restricted/new", 1))
		}
		return workflowDone("done")
	})
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "write")
	snap := wait(t, r, id, "waiting")
	if !strings.Contains(snap.ApprovalReason, "restricted") {
		t.Fatal(snap.ApprovalReason)
	}
	for _, name := range []string{"apply_patch", "workspace"} {
		if roleAllowsTool("researcher", name) || roleAllowsTool("reviewer", name) {
			t.Fatal(name)
		}
	}
}

func TestLazyDiscoveryAndContext(t *testing.T) {
	c := workflowConfig(t, func(n int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		hasCode := false
		for _, tool := range ai.GetCurrentTools(q.Messages) {
			if tool.Name == "code" {
				hasCode = true
			}
		}
		if (n > 0) != hasCode {
			t.Errorf("turn %d code visible %t", n, hasCode)
		}
		last := q.Messages[len(q.Messages)-1]
		switch n {
		case 0:
			return workflowCall("tools_search", `{"query":"code"}`)
		case 1:
			return workflowCall("context", `{"action":"recall","query":"unique marker"}`)
		case 2:
			if !strings.Contains(ai.MessageText(last), "workflow unique marker") {
				t.Error(ai.MessageText(last))
			}
			return workflowCall("context", `{"action":"status"}`)
		case 3:
			if !strings.Contains(ai.MessageText(last), "remaining_turns=") {
				t.Error(ai.MessageText(last))
			}
			return workflowCall("context", `{"action":"pin","query":"save note"}`)
		default:
			if !strings.Contains(ai.MessageText(last), "save note") {
				t.Error(ai.MessageText(last))
			}
			return workflowDone("done")
		}
	})
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "read")
	wait(t, r, id, "completed")
}

func TestConcurrentChildrenAbort(t *testing.T) {
	c := workflowConfig(t, nil)
	c.Workers = 4
	started := make(chan bool, 2)
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		last := q.Messages[len(q.Messages)-1]
		if ai.MessageText(last) == "child" {
			started <- true
			<-ctx.Done()
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, ctx.Err()
		}
		if last.GetRole() == "toolResult" {
			return workflowDone("waiting"), nil
		}
		v := workflowCall("delegate", `{"prompt":"child","background":true}`)
		other := assistantToolCalls(v)[0]
		other.ID = "other"
		v.Content = append(v.Content, other)
		return v, nil
	})
	r := start(t, c)
	defer r.Close()
	id, run := submitWorkflow(t, r, "read")
	for range 2 {
		select {
		case <-started:
		case <-time.After(4 * time.Second):
			t.Fatal("child missing")
		}
	}
	if err := r.Abort(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "cancelled")
	var count int
	if e := r.db.QueryRow("SELECT count(*) FROM run WHERE status='cancelled'").Scan(&count); e != nil || count != 3 {
		t.Fatal(count, e)
	}
}

func TestProcessWakeupAndIsolation(t *testing.T) {
	c := workflowConfig(t, func(n int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		if n == 0 {
			return workflowCall("bash", `{"command":"sleep 0.3; printf hello","background":true}`)
		}
		return workflowDone("done")
	})
	r := start(t, c)
	defer r.Close()
	sid, run := submitWorkflow(t, r, "write")
	wait(t, r, sid, "completed")
	var task, status string
	if e := r.db.QueryRow("SELECT task,status FROM process").Scan(&task, &status); e != nil || status != "completed" {
		t.Fatal(status, e)
	}
	args := fmt.Sprintf(`{"action":"logs","id":%q,"cursor":1,"limit":2}`, task)
	s := step{job: job{Session: sid, Run: run}}
	if text, e := r.queryRuntime(t.Context(), s, "process", args); e != nil || !strings.Contains(text, "next=3") || !strings.HasSuffix(text, "el") {
		t.Fatal(text, e)
	}
	s.Session = "unrelated"
	if _, e := r.queryRuntime(t.Context(), s, "process", args); e == nil {
		t.Fatal("cross-session logs")
	}
	var count int
	if e := r.db.QueryRow("SELECT count(*) FROM steering WHERE run=? AND consumed=1", run).Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
}

func TestProcessRestartRecovery(t *testing.T) {
	c := workflowConfig(t, func(_ int, req ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		return workflowDone("ok")
	})
	r := start(t, c)
	id, run := submitWorkflow(t, r, "read")
	wait(t, r, id, "completed")
	r.Close()
	r = start(t, c)
	if _, e := r.db.Exec("INSERT INTO process(task,status) SELECT id,'running' FROM task WHERE run=? LIMIT 1", run); e != nil {
		r.Close()
		t.Fatal(e)
	}
	r.Close()
	r = start(t, c)
	defer r.Close()
	var status string
	if err := r.db.QueryRow("SELECT status FROM process").Scan(&status); err != nil || status != "interrupted" {
		t.Fatal(status, err)
	}
	var count int
	if err := r.db.QueryRow("SELECT count(*) FROM event WHERE run=? AND kind='process.interrupted'", run).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestOutputQuotaAndUTF8Cursor(t *testing.T) {
	r := new(Runtime)
	s := step{job: job{Session: "own", ID: "log"}}
	l := &outputLog{job: s.job}
	l.append([]byte("你好\n--- FAIL: TestDemo\n"))
	l.append([]byte(strings.Repeat("x", outputCap)))
	if err := r.outputs.save(l); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ raw, want string }{
		{`{"action":"read","limit":1,"id":"log"}`, "next=3"},
		{`{"action":"search","pattern":"FAIL","id":"log"}`, "FAIL: TestDemo"},
		{`{"action":"summary","id":"log"}`, "TestDemo"},
		{`{"action":"info","id":"log"}`, fmt.Sprintf("dropped=%d", len("你好\n--- FAIL: TestDemo\n"))},
	} {
		text, err := r.queryRuntime(t.Context(), s, "output", tc.raw)
		if err != nil || !strings.Contains(text, tc.want) {
			t.Fatal(text, err)
		}
	}
}

func TestProcessStopAndFailure(t *testing.T) {
	for _, stop := range []bool{true, false} {
		c := workflowConfig(t, func(n int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
			if n == 0 {
				if stop {
					return workflowCall("bash", `{"command":"sleep 60","background":true}`)
				}
				return workflowCall("bash", `{"command":"exit 7","background":true}`)
			}
			if n == 1 && stop {
				last := ai.MessageText(q.Messages[len(q.Messages)-1])
				id, _, _ := strings.Cut(strings.TrimPrefix(last, "started job id="), ";")
				return workflowCall("process", fmt.Sprintf(`{"action":"stop","id":%q}`, id))
			}
			return workflowDone("done")
		})
		r := start(t, c)
		id, _ := submitWorkflow(t, r, "trust")
		wait(t, r, id, "completed")
		var result string
		if e := r.db.QueryRow("SELECT result FROM process").Scan(&result); e != nil {
			t.Fatal(e)
		}
		r.Close()
		if stop && !strings.HasPrefix(result, "stopped") || !stop && !strings.Contains(result, "exit_code=7") {
			t.Fatal(result)
		}
	}
}

func TestAsyncChildResumesOnlyOnce(t *testing.T) {
	c := workflowConfig(t, nil)
	c.Workers = 3
	release := make(chan struct{})
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		last := q.Messages[len(q.Messages)-1]
		switch {
		case ai.MessageText(last) == "research":
			select {
			case <-release:
			case <-ctx.Done():
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, ctx.Err()
			}
			return workflowDone("child answer"), nil
		case last.GetRole() == "toolResult":
			close(release)
			return workflowDone("working"), nil
		case strings.Contains(ai.MessageText(last), "child answer"):
			return workflowDone("final"), nil
		default:
			return workflowCall("delegate", `{"prompt":"research","background":true}`), nil
		}
	})
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "read")
	snap := wait(t, r, id, "completed")
	calls, notices := 0, 0
	for _, entry := range snap.Entries {
		if entry.Message.GetRole() == "toolResult" {
			calls++
		}
		if strings.Contains(ai.MessageText(entry.Message), "child answer") {
			notices++
		}
	}
	if calls != 1 || notices != 1 || ai.MessageText(snap.Entries[len(snap.Entries)-1].Message) != "final" {
		t.Fatal(snap.Entries)
	}
}

func TestContextCompactThenRecall(t *testing.T) {
	c := workflowConfig(t, func(n int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		switch n {
		case 0:
			return workflowCall("context", `{"action":"compact"}`)
		case 1:
			if !(len(ai.GetCurrentTools(q.Messages)) == 0) {
				t.Error("expected semantic compaction request")
			}
			return workflowDone(`{"goal":"retained summary"}`)
		case 2:
			if !strings.Contains(ai.MessageText(q.Messages[len(q.Messages)-1]), "retained summary") {
				t.Error("missing summary")
			}
			return workflowCall("context", `{"action":"recall","query":"workflow unique marker"}`)
		default:
			if !strings.Contains(ai.MessageText(q.Messages[len(q.Messages)-1]), "workflow unique marker") {
				t.Error("recall after compaction failed")
			}
			return workflowDone("done")
		}
	})
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "read")
	wait(t, r, id, "completed")
}

func TestLargeOutputSearchAfterShellLimit(t *testing.T) {
	c := workflowConfig(t, func(_ int, req ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		return workflowDone("done")
	})
	r := start(t, c)
	defer r.Close()
	s := step{job: job{ID: "task", Session: "session"}}
	ctx, l := r.bindRuntime(t.Context(), s)
	tool := agent.Tool{Replay: agent.Safe, Execute: func(_ context.Context, _ string, _ string, _ func(string)) (agent.ToolResult, error) {
		return toolResultFromText(strings.Repeat("x", 600<<10)+"\nFAIL marker\n", nil)
	}}
	res := tool.ExecuteCall(ctx, ".", `{}`, nil)
	msgContent := r.formatToolOutput(l, "long", res.Content)
	if !strings.Contains(msgContent, "FAIL marker") || !strings.Contains(msgContent, "output id=task") || len(msgContent) > 8192 {
		t.Fatal(len(msgContent))
	}
	out, e := r.queryRuntime(t.Context(), s, "output", `{"action":"search","pattern":"marker","id":"task"}`)
	if e != nil || !strings.Contains(out, "marker") {
		t.Fatal(out, e)
	}
}
