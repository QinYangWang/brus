package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

func TestTreeBranchesSwitchAndRestart(t *testing.T) {
	ws := t.TempDir()
	os.WriteFile(filepath.Join(ws, "demo"), []byte("hello"), 0600)
	capProv := &treeCaptureProvider{}
	cfg := config(t)
	cfg.Roots["w"] = ws
	cfg.Models = map[string]ModelEndpoint{"echo": streamEndpoint(capProv.Stream)}
	cfg.Tools = testFileTools()
	r := start(t, cfg)
	ctx := t.Context()

	sid, err := r.Create(ctx, Session{Workspace: "w", Model: "echo", Mode: "trust", Title: "Branches"})
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, sid, "k1", "first"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	baseSnap := wait(t, r, sid, "completed")
	if len(baseSnap.Entries) != 2 {
		r.Close()
		t.Fatalf("expected 2 seed entries, got %+v", baseSnap.Entries)
	}
	forkID := baseSnap.LeafID

	if _, err := r.Submit(ctx, sid, "ka", "branchA"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	snapA := wait(t, r, sid, "completed")
	if len(snapA.Entries) != 4 {
		r.Close()
		t.Fatalf("expected 4 entries on branch A, got %d", len(snapA.Entries))
	}

	if err := r.SwitchBranch(ctx, sid, forkID); err != nil {
		r.Close()
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, sid, "kb", "branchB"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	snapB := wait(t, r, sid, "completed")
	if len(snapB.Entries) != 4 || ai.MessageText(snapB.Entries[2].Message) != "branchB" {
		r.Close()
		t.Fatalf("expected branch B from fork entry, got %+v", snapB.Entries)
	}
	branches, err := r.Branches(ctx, sid)
	if err != nil || len(branches) < 2 {
		r.Close()
		t.Fatalf("expected multiple branches, got %+v err=%v", branches, err)
	}

	r.Close()
	r2 := start(t, cfg)
	defer r2.Close()
	after, err := r2.Snapshot(ctx, sid, 0)
	if err != nil || after.LeafID != snapB.LeafID || len(after.Entries) != 4 {
		t.Fatalf("branch did not persist across restart: %+v err=%v", after, err)
	}
	if err := r2.DeleteSession(ctx, sid); err != nil {
		t.Fatalf("delete session with v7 FKs failed: %v", err)
	}
}

type treeCaptureProvider struct {
	mu   sync.Mutex
	reqs []ai.TranscriptContext
}

func (p *treeCaptureProvider) Stream(ctx context.Context, model ai.Model, q ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	streamOut := ai.NewAssistantEventStream()
	go func() {
		__msg, __err := func() (ai.AssistantMessage, error) {
			p.mu.Lock()
			p.reqs = append(p.reqs, q)
			p.mu.Unlock()
			if len(ai.GetCurrentTools(q.Messages)) == 0 {
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("summary done")}, StopReason: ai.StopStop}, nil
			}
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("ok")}, StopReason: ai.StopStop}, nil
		}()
		finishAssistantStream(streamOut, __msg, __err)
	}()
	return streamOut
}

func TestSQLiteBackedEpochCompaction(t *testing.T) {
	c := config(t)
	c.CompactTokens = 20 // Force compaction on second turn.
	capProv := &treeCaptureProvider{}
	c.Models["test-model"] = streamEndpoint(capProv.Stream)
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()

	id, _ := r.Create(ctx, Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if _, err := r.Submit(ctx, id, "k1", strings.Repeat("inspect workspace details ", 10)); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	// Inject a tool.failed event on this branch to verify DeadEnds projection.
	_ = r.tx(ctx, func(tx *sql.Tx) error {
		var runID string
		_ = tx.QueryRow("SELECT id FROM run WHERE session=? ORDER BY rowid DESC LIMIT 1", id).Scan(&runID)
		return (job{Session: id, Run: runID}).event(tx, "tool.failed", "error: old text not found")
	})

	if _, err := r.Submit(ctx, id, "k2", "continue work"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	var compactions int
	_ = r.db.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", id).Scan(&compactions)
	if compactions == 0 {
		t.Fatal("expected epoch compaction entry to be committed")
	}
	st, err := r.BranchState(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.DeadEnds) == 0 || !strings.Contains(strings.Join(st.DeadEnds, " "), "old text not found") {
		t.Fatalf("expected DeadEnds to record tool.failed: %+v", st)
	}

	// Verify compaction refiner prompt preserves tool output findings from the branch.
	_ = r.tx(ctx, func(tx *sql.Tx) error {
		var runID string
		_ = tx.QueryRow("SELECT id FROM run WHERE session=? ORDER BY rowid DESC LIMIT 1", id).Scan(&runID)
		return (job{Session: id, Run: runID}).entry(tx, ai.ToolResultMessage{Role: "toolResult", ToolCallID: "c1", ToolName: "", Content: textBlocks("finding: port 7331 hardcoded in server"), IsError: false}, 0, "")
	})
	if _, err := r.Submit(ctx, id, "k3", "summarize findings"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	capProv.mu.Lock()
	foundToolFinding := false
	for _, req := range capProv.reqs {
		if len(ai.GetCurrentTools(req.Messages)) == 0 && len(req.Messages) > 0 && strings.Contains(ai.MessageText(req.Messages[0]), "finding: port 7331 hardcoded in server") {
			foundToolFinding = true
			break
		}
	}
	capProv.mu.Unlock()
	if !foundToolFinding {
		t.Fatal("expected compaction refiner prompt to include tool output findings")
	}
}

func TestEditPreviewErrorReturnsToolErrorAndSelfHeals(t *testing.T) {
	c := config(t)
	p := filepath.Join(c.Roots["w"], "f.txt")
	os.WriteFile(p, []byte("hello world\n"), 0o600)

	prov := &sequenceProvider{results: []ai.AssistantMessage{ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("bad", "edit", `{"path":"f.txt","edits":[{"oldText":"missing","newText":"new"}]}`)}, StopReason: ai.StopToolUse}, ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("good", "edit", `{"path":"f.txt","edits":[{"oldText":"hello","newText":"HELLO"}]}`)}, StopReason: ai.StopToolUse}, ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("fixed")}, StopReason: ai.StopStop}}}
	c.Models["seq"] = streamEndpoint(prov.Stream)
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "seq", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "update f.txt")
	s := wait(t, r, id, "completed")
	if s.Error != "" {
		t.Fatalf("unexpected failure: %s", s.Error)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "HELLO world\n" {
		t.Fatalf("expected self-healed edit, got %q", got)
	}
}

func TestChildSessionCropsDelegateAndHandlesNestedCall(t *testing.T) {
	c := config(t)
	c.Tools["delegate"] = tools.Delegate()
	var mu sync.Mutex
	var childSawDelegate bool
	childTurns := 0
	parentTurns := 0
	prov := modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		isChildReq := false
		for _, m := range q.Messages {
			if m.GetRole() == "user" && strings.Contains(ai.MessageText(m), "subtask") {
				isChildReq = true
				break
			}
		}
		if isChildReq {
			mu.Lock()
			for _, tl := range ai.GetCurrentTools(q.Messages) {
				if tl.Name == "delegate" {
					childSawDelegate = true
				}
			}
			childTurns++
			n := childTurns
			mu.Unlock()
			if n == 1 {
				// Even if a model forces a nested delegate call, child must get a tool error, not fail.
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("nd", "delegate", `{"prompt":"nested"}`)}, StopReason: ai.StopToolUse}, nil
			}
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("child ok")}, StopReason: ai.StopStop}, nil
		}
		mu.Lock()
		parentTurns++
		n := parentTurns
		mu.Unlock()
		if n == 1 {
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("d1", "delegate", `{"prompt":"subtask"}`)}, StopReason: ai.StopToolUse}, nil
		}
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("parent done")}, StopReason: ai.StopStop}, nil
	})
	c.Models["p"] = prov
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "p", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "go")
	s := wait(t, r, id, "completed")
	if childSawDelegate {
		t.Fatal("child session must not see delegate in tools list")
	}
	if !strings.Contains(ai.MessageText(s.Entries[len(s.Entries)-1].Message), "parent done") {
		t.Fatalf("parent did not complete cleanly: %+v", s.Entries)
	}
}

func TestTurnBudgetSoftWindDown(t *testing.T) {
	var seen []map[string]any
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		mu.Lock()
		seen = append(seen, body)
		n := len(seen)
		mu.Unlock()
		if _, hasTools := body["tools"]; !hasTools {
			raw, _ := json.Marshal(body)
			if strings.Contains(string(raw), `"tool_calls"`) || strings.Contains(string(raw), `"role":"tool"`) {
				fmt.Fprint(w, "data: {\"error\":{\"message\":\"tool history rejected without tools\"}}\n\n")
				return
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"graceful summary\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		id := fmt.Sprintf("r%d", n)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":%q,\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"demo\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", id)
	}))
	defer srv.Close()

	c := config(t)
	c.MaxTurns = 3
	c.Models["loop"] = nativeChatEndpoint(srv.URL)
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "loop", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "loop forever")
	s := wait(t, r, id, "completed")
	if got := ai.MessageText(s.Entries[len(s.Entries)-1].Message); got != "graceful summary" {
		t.Fatalf("expected graceful summary on final turn, got %q", got)
	}
	if len(seen) != 3 {
		t.Fatalf("expected 3 turns, got %d", len(seen))
	}
	if _, hasTools := seen[2]["tools"]; hasTools {
		t.Fatalf("expected tools omitted on final turn, got %v", seen[2]["tools"])
	}
	finalJSON, _ := json.Marshal(seen[2])
	if !strings.Contains(string(finalJSON), "[Final turn: tool calls are disabled.") {
		t.Fatalf("expected final-turn wrap-up cue, got %s", finalJSON)
	}
}

func TestTransientStreamErrorRetried(t *testing.T) {
	c := config(t)
	var mu sync.Mutex
	attempts := 0
	c.Models["flaky"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		mu.Lock()
		attempts++
		n := attempts
		mu.Unlock()
		if n == 1 {
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, errors.New("model stream error (transient)")
		}
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("recovered")}, StopReason: ai.StopStop}, nil
	})
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "flaky", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "hello")
	s := wait(t, r, id, "completed")
	if got := ai.MessageText(s.Entries[len(s.Entries)-1].Message); got != "recovered" {
		t.Fatalf("expected recovered completion, got %q", got)
	}
	if attempts != 2 {
		t.Fatalf("expected 2 attempts after transient stream error, got %d", attempts)
	}
}

func TestReactiveContextOverflowCompactsAndRetries(t *testing.T) {
	var mu sync.Mutex
	mainCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if _, hasTools := body["tools"]; !hasTools {
			// Compaction refiner request.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"facts\\\":[\\\"compacted after overflow\\\"]}\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		mu.Lock()
		mainCalls++
		n := mainCalls
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"maximum context length exceeded"}}`)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered after compact\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	c := config(t)
	c.Models["overflow"] = nativeChatEndpoint(srv.URL)
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "overflow", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "k1", "huge task"); err != nil {
		t.Fatal(err)
	}
	s := wait(t, r, id, "completed")
	if got := ai.MessageText(s.Entries[len(s.Entries)-1].Message); got != "recovered after compact" {
		t.Fatalf("expected recovery after emergency compaction, got %q", got)
	}
	var compactions int
	if err := r.db.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", id).Scan(&compactions); err != nil || compactions != 1 {
		t.Fatalf("expected 1 emergency compaction entry, got %d err=%v", compactions, err)
	}
}

func TestDoomLoopDetectionNudgesAndStops(t *testing.T) {
	var mu sync.Mutex
	var sawWarning, sawStop bool
	calls := 0
	c := config(t)
	c.MaxTurns = 20
	c.Models["looper"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		for _, m := range q.Messages {
			if strings.Contains(ai.MessageText(m), "[Loop warning:") {
				mu.Lock()
				sawWarning = true
				mu.Unlock()
			}
			if strings.Contains(ai.MessageText(m), "[Stopped loop:") {
				mu.Lock()
				sawStop = true
				mu.Unlock()
			}
		}
		if len(ai.GetCurrentTools(q.Messages)) == 0 {
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("stopped repeated loop")}, StopReason: ai.StopStop}, nil
		}
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock(fmt.Sprintf("c%d", calls), "read", `{"path":"demo"}`)}, StopReason: ai.StopToolUse}, nil
	})
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "looper", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "k1", "repeat"); err != nil {
		t.Fatal(err)
	}
	s := wait(t, r, id, "completed")
	if got := ai.MessageText(s.Entries[len(s.Entries)-1].Message); got != "stopped repeated loop" {
		t.Fatalf("expected doom-loop stop summary, got %q", got)
	}
	if !sawWarning || !sawStop || calls != 6 {
		t.Fatalf("unexpected doom-loop behavior: sawWarning=%v sawStop=%v calls=%d", sawWarning, sawStop, calls)
	}
}

func TestSnapshotPersistsFailureReasonAfterRestart(t *testing.T) {
	c := config(t)
	c.Models["boom"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, os.ErrPermission
	})
	r := start(t, c)
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "boom", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "fail")
	wait(t, r, id, "failed")
	r.Close()

	r2 := start(t, c)
	defer r2.Close()
	snap, err := r2.Snapshot(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snap.Error, "permission denied") {
		t.Fatalf("expected persisted failure reason in Snapshot.Error, got %q", snap.Error)
	}
}

type sequenceProvider struct {
	mu      sync.Mutex
	results []ai.AssistantMessage
	idx     int
}

func (p *sequenceProvider) Stream(ctx context.Context, model ai.Model, req ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	streamOut := ai.NewAssistantEventStream()
	go func() {
		__msg, __err := func() (ai.AssistantMessage, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.idx >= len(p.results) {
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("done")}, StopReason: ai.StopStop}, nil
			}
			r := p.results[p.idx]
			p.idx++
			return r, nil
		}()
		finishAssistantStream(streamOut, __msg, __err)
	}()
	return streamOut
}

func TestReasoningReplayAndCachedInputAccounting(t *testing.T) {
	c := config(t)
	var mu sync.Mutex
	var turn2Reasoning, turn2CacheKey string
	turns := 0
	c.Models["think"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		mu.Lock()
		turns++
		n := turns
		if n == 2 {
			turn2CacheKey = opts.CacheKey
			for _, m := range q.Messages {
				if m.GetRole() == "assistant" {
					turn2Reasoning = thinkingText(m)
				}
			}
		}
		mu.Unlock()
		if n == 1 {
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.ThinkingBlock("first check demo"), callBlock("r1", "read", `{"path":"demo"}`)}, StopReason: ai.StopToolUse, Usage: ai.Usage{Input: 100, Output: 20, CachedInput: 60}}, nil
		}
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("done")}, StopReason: ai.StopStop, Usage: ai.Usage{Input: 140, Output: 10, CachedInput: 100}}, nil
	})
	r := start(t, c)
	defer r.Close()
	id, _ := r.Create(t.Context(), Session{Workspace: "w", Model: "think", Mode: "trust"})
	r.Submit(t.Context(), id, "k", "inspect")
	snap := wait(t, r, id, "completed")
	if turn2Reasoning != "first check demo" || turn2CacheKey != id {
		t.Fatalf("reasoning/cacheKey not replayed: reasoning=%q cacheKey=%q", turn2Reasoning, turn2CacheKey)
	}
	if snap.Usage.Input != 240 || snap.Usage.CachedInput != 160 || snap.Usage.Output != 30 {
		t.Fatalf("cached_input accounting mismatch: %+v", snap.Usage)
	}
}

func TestNativeWireReasoningContentReplay(t *testing.T) {
	var bodies []map[string]any
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		mu.Lock()
		bodies = append(bodies, body)
		n := len(bodies)
		mu.Unlock()
		if n == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"first check demo\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"r1\",\"type\":\"function\",\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"demo\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	c := config(t)
	c.Models["wire-think"] = nativeChatEndpoint(srv.URL)
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "wire-think", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	r.Submit(t.Context(), id, "k", "inspect")
	wait(t, r, id, "completed")
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) < 2 {
		t.Fatalf("expected at least 2 wire requests, got %d", len(bodies))
	}
	raw, _ := json.Marshal(bodies[1])
	if !strings.Contains(string(raw), `"reasoning_content":"first check demo"`) {
		t.Fatalf("expected reasoning_content in turn 2 wire request, got %s", raw)
	}
}

func TestSessionGlobalUsageAccounting(t *testing.T) {
	c := config(t)
	c.Tools["delegate"] = tools.Delegate()
	c.Models["main-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		last := ""
		if len(q.Messages) > 0 {
			last = ai.MessageText(q.Messages[len(q.Messages)-1])
		}
		if strings.HasPrefix(last, "User:\n") {
			return workflowDone("Session title"), nil
		}
		switch last {
		case "first":
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("first done")}, StopReason: ai.StopStop, Usage: ai.Usage{Input: 100, CachedInput: 40, Output: 20, CostUSD: 0.01}}, nil
		case "second":
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("second done")}, StopReason: ai.StopStop, Usage: ai.Usage{Input: 220, CachedInput: 150, Output: 35, CostUSD: 0.02}}, nil
		case "run-fork":
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("fork done")}, StopReason: ai.StopStop, Usage: ai.Usage{Input: 500, CachedInput: 100, Output: 50, CostUSD: 0.05}}, nil
		case "delegate":
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("d1", "delegate", `{"prompt":"sub work","role":"researcher"}`)}, StopReason: ai.StopToolUse, Usage: ai.Usage{Input: 10, CachedInput: 0, Output: 5, CostUSD: 0.001}}, nil
		default:
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("third done")}, StopReason: ai.StopStop, Usage: ai.Usage{Input: 20, CachedInput: 10, Output: 10, CostUSD: 0.002}}, nil
		}
	})
	c.Models["child-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("child done")}, StopReason: ai.StopStop, Usage: ai.Usage{Input: 1000, CachedInput: 200, Output: 80, CostUSD: 0.04}}, nil
	})
	settings := DefaultRuntimeSettings()
	settings.RoleModels = map[string]RoleModelConfig{
		"researcher": {Model: "child-model"},
	}
	c.Settings = &settings

	r := start(t, c)
	defer r.Close()
	assertUsage := func(label string, got ai.Usage, wantIn, wantCached, wantOut int, wantCost float64) {
		t.Helper()
		if got.Input != wantIn || got.CachedInput != wantCached || got.Output != wantOut || math.Abs(got.CostUSD-wantCost) > 1e-9 {
			t.Fatalf("%s usage mismatch: got=%+v want=(in:%d cached:%d out:%d cost:%.4f)", label, got, wantIn, wantCached, wantOut, wantCost)
		}
	}

	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "main-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "r1", "first"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	if _, err := r.Submit(t.Context(), id, "r2", "second"); err != nil {
		t.Fatal(err)
	}
	snap := wait(t, r, id, "completed")
	assertUsage("after two runs", snap.Usage, 320, 190, 55, 0.03)

	// Forked sessions are independent branches and must not roll up into the parent.
	forkID, err := r.Fork(t.Context(), id, "forked")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), forkID, "rf", "run-fork"); err != nil {
		t.Fatal(err)
	}
	forkSnap := wait(t, r, forkID, "completed")
	assertUsage("fork", forkSnap.Usage, 500, 100, 50, 0.05)
	parentSnap, err := r.Snapshot(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertUsage("parent after fork", parentSnap.Usage, 320, 190, 55, 0.03)

	// Delegated child sessions roll up into the parent session total.
	if _, err := r.Submit(t.Context(), id, "r3", "delegate"); err != nil {
		t.Fatal(err)
	}
	parentSnap = wait(t, r, id, "completed")
	assertUsage("parent with child", parentSnap.Usage, 1350, 400, 150, 0.073)

	var childID string
	sessions, err := r.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sessions {
		if s.Parent == id && s.ID != forkID {
			childID = s.ID
			break
		}
	}
	if childID == "" {
		t.Fatalf("delegated child session not found in %+v", sessions)
	}
	childSnap, err := r.Snapshot(t.Context(), childID, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertUsage("child", childSnap.Usage, 1000, 200, 80, 0.04)
}

func TestCompactionFirstKeptAndRestartV7(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "target.go"), []byte("package p\nconst Version = 6\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "v7.db")
	var mu sync.Mutex
	turn := 0
	var lastMsgs []ai.ChatMessage
	cfg := Config{
		Path:          dbPath,
		Roots:         map[string]string{"w": ws},
		CompactTokens: 800, Models: map[string]ModelEndpoint{
			"m": modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
				if len(ai.GetCurrentTools(q.Messages)) == 0 {
					return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("## Goal\ninitial goal\n\n## Progress\n### Done\n- [x] step 0\n- [x] inspected target.go\n\n## Key Decisions\n- **Keep Version=6**: verified in target.go\n")}, StopReason: ai.StopStop}, nil
				}
				mu.Lock()
				turn++
				n := turn
				lastMsgs = append([]ai.ChatMessage(nil), q.Messages...)
				mu.Unlock()
				if n == 1 {
					return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("c1", "read", `{"path":"target.go"}`)}, StopReason: ai.StopToolUse}, nil
				}
				if n == 2 {
					return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock(strings.Repeat("analysis padding ", 220))}, StopReason: ai.StopStop}, nil
				}
				return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("post-v6-compact ok")}, StopReason: ai.StopStop}, nil
			}),
		}, Tools: testFileTools(),
	}

	r := start(t, cfg)
	ctx := t.Context()
	sid, err := r.Create(ctx, Session{Workspace: "w", Model: "m", Mode: "trust", Title: "Compact V7"})
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	var compactEntryID int64
	if err := r.tx(ctx, func(tx *sql.Tx) error {
		runID := "seed-compact-run"
		if _, e := tx.Exec("INSERT INTO run(id,session,key,prompt,status,created,finished) VALUES(?,?,?,?,?,1000,1001)", runID, sid, "k0", "initial goal", "completed"); e != nil {
			return e
		}
		j := job{Session: sid, Run: runID}
		if _, e := j.entryKind(tx, "message", userTextMessage("initial goal"), 10, "stop"); e != nil {
			return e
		}
		if _, e := j.entryKind(tx, "message", assistantTextMessage("done step 0"), 10, "stop"); e != nil {
			return e
		}
		cid, e := j.entryKind(tx, "compaction", userTextMessage("<session_state>Goal: initial goal</session_state>"), 10, "compaction")
		if e != nil {
			return e
		}
		compactEntryID = cid
		_, e = tx.Exec(`INSERT INTO branch_state(entry_id,session,goal,facts_json,done_json,active_json,todo_json,dead_ends_json)
			VALUES(?,?,'initial goal','["legacy v5 fact"]','["step 0"]','[]','[]','[]')`, cid, sid)
		return e
	}); err != nil {
		r.Close()
		t.Fatal(err)
	}
	var ver int
	if err := r.db.QueryRow("PRAGMA user_version").Scan(&ver); err != nil || ver != 7 {
		r.Close()
		t.Fatalf("expected user_version=7, got %d err=%v", ver, err)
	}
	if _, err := r.Submit(ctx, sid, "k1", "inspect target.go"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	wait(t, r, sid, "completed")
	if _, err := r.Submit(ctx, sid, "k2", "finish after compaction"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	wait(t, r, sid, "completed")

	var firstKept int64
	var summaryMD, readJSON string
	if err := r.db.QueryRow(`SELECT first_kept_entry_id, summary_md, read_files_json
		FROM branch_state WHERE session=? ORDER BY entry_id DESC LIMIT 1`, sid).Scan(&firstKept, &summaryMD, &readJSON); err != nil {
		r.Close()
		t.Fatal(err)
	}
	if firstKept <= compactEntryID || !strings.Contains(summaryMD, "Keep Version=6") || !strings.Contains(readJSON, "target.go") {
		r.Close()
		t.Fatalf("unexpected v6 branch_state: firstKept=%d summaryMD=%q readJSON=%q", firstKept, summaryMD, readJSON)
	}
	r.Close()

	// Restart runtime and verify v6 state + cut-point projection survive cleanly.
	r2 := start(t, cfg)
	defer r2.Close()
	st, err := r2.BranchState(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if st.Goal != "initial goal" || !strings.Contains(strings.Join(st.Facts, " "), "Keep Version=6") {
		t.Fatalf("BranchState lost v6 summary facts across restart: %+v", st)
	}
	if _, err := r2.Submit(ctx, sid, "k3", "after restart"); err != nil {
		t.Fatal(err)
	}
	wait(t, r2, sid, "completed")
	mu.Lock()
	msgs := append([]ai.ChatMessage(nil), lastMsgs...)
	mu.Unlock()
	foundSummary := false
	for _, m := range msgs {
		if isCompactionSummaryContent(ai.MessageText(m)) && strings.Contains(ai.MessageText(m), "<read-files>\ntarget.go\n</read-files>") {
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Fatalf("expected v6 compaction summary with <read-files> replayed after restart, got %+v", msgs)
	}
}

func TestFailedAndCancelledRunEntriesSurviveContinuation(t *testing.T) {
	var mu sync.Mutex
	var run2Bodies []map[string]any
	stepN := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		mu.Lock()
		stepN++
		n := stepN
		if n >= 4 {
			run2Bodies = append(run2Bodies, body)
		}
		mu.Unlock()
		switch n {
		case 1:
			// Run 1 Turn 1: inspect demo file.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_read1\",\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"demo\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
		case 2:
			// Run 1 Turn 2: edit demo file.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_edit1\",\"function\":{\"name\":\"write\",\"arguments\":\"{\\\"path\\\":\\\"demo\\\",\\\"content\\\":\\\"edited-in-run1\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
		case 3:
			// Run 1 Turn 3: unrecoverable 400 error -> run.status becomes 'failed'!
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"bad request"}}`)
		default:
			// Run 2 ("继续"): verify all committed turns from failed Run 1 are present + interrupted tool call if any is repaired.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"resumed cleanly\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		}
	}))
	defer srv.Close()

	c := config(t)
	c.Models["http-m"] = nativeChatEndpoint(srv.URL)
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()

	id, err := r.Create(ctx, Session{Workspace: "w", Model: "http-m", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	const bigGoal = "Remove brus-ship, remove builtin skills, and translate comments except i18n"
	if _, err := r.Submit(ctx, id, "run1", bigGoal); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "failed")

	// Also simulate an interrupted assistant tool_call entry at the tip (as if cancelled/crashed before tool result committed).
	if err := r.tx(ctx, func(tx *sql.Tx) error {
		var runID string
		if err := tx.QueryRow("SELECT id FROM run WHERE session=? ORDER BY rowid DESC LIMIT 1", id).Scan(&runID); err != nil {
			return err
		}
		return (job{Session: id, Run: runID}).entry(tx, ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("call_interrupted", "read", `{"path":"demo"}`)}, StopReason: ai.StopToolUse}, 5, "tool_calls")
	}); err != nil {
		t.Fatal(err)
	}

	// User sends "继续": model MUST still see bigGoal, read result, write result, AND synthetic "No result provided" for call_interrupted!
	if _, err := r.Submit(ctx, id, "run2", "继续"); err != nil {
		t.Fatal(err)
	}
	snap := wait(t, r, id, "completed")
	if got := ai.MessageText(snap.Entries[len(snap.Entries)-1].Message); got != "resumed cleanly" {
		t.Fatalf("expected clean continuation reply, got %q", got)
	}

	mu.Lock()
	if len(run2Bodies) == 0 {
		mu.Unlock()
		t.Fatal("missing run 2 request body")
	}
	rawBody, _ := json.Marshal(run2Bodies[0])
	mu.Unlock()
	wireStr := string(rawBody)
	for _, want := range []string{
		bigGoal,
		"call_read1",
		"call_edit1",
		"call_interrupted",
		"No result provided",
		"继续",
	} {
		if !strings.Contains(wireStr, want) {
			t.Fatalf("run 2 continuation lost %q from failed run history:\n%s", want, wireStr)
		}
	}
}

func TestPiStyleSplitTurnAndMultiEpochCompaction(t *testing.T) {
	c := config(t)
	c.CompactTokens = 1600 // keepRecentTokens = 400 tokens (~1600 chars)
	ws := c.Roots["w"]
	for i := 1; i <= 6; i++ {
		content := fmt.Sprintf("package mod%d\n// FILE_MARKER_%d\n%s", i, i, strings.Repeat("// body line for compaction cut point\n", 95))
		if err := os.WriteFile(filepath.Join(ws, fmt.Sprintf("f%d.go", i)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	compactionCalls := 0
	var sawPreviousSummaryTag bool
	var finalTurnMsgs []ai.ChatMessage
	readStep := 0

	c.Models["pi-m"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		if len(ai.GetCurrentTools(q.Messages)) == 0 {
			mu.Lock()
			compactionCalls++
			n := compactionCalls
			if strings.Contains(ai.MessageText(q.Messages[0]), "<previous-summary>") {
				sawPreviousSummaryTag = true
			}
			mu.Unlock()
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock(fmt.Sprintf("## Goal\nRefactor 6 modules\n\n## Progress\n### Done\n- [x] Epoch %d checkpoint\n\n## Next Steps\n1. Continue remaining modules\n", n))}, StopReason: ai.StopStop}, nil
		}
		mu.Lock()
		readStep++
		step := readStep
		finalTurnMsgs = append([]ai.ChatMessage(nil), q.Messages...)
		mu.Unlock()
		if step <= 6 {
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock(fmt.Sprintf("call_%d", step),

				"read", fmt.Sprintf(`{"path":"f%d.go"}`, step))}, StopReason: ai.StopToolUse}, nil
		}
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("all 6 modules refactored")}, StopReason: ai.StopStop}, nil
	})

	r := start(t, c)
	defer r.Close()
	ctx := t.Context()
	id, err := r.Create(ctx, Session{Workspace: "w", Model: "pi-m", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, id, "single-long-run", "Refactor all 6 modules in one multi-step run"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	mu.Lock()
	cc := compactionCalls
	sawPrev := sawPreviousSummaryTag
	msgs := append([]ai.ChatMessage(nil), finalTurnMsgs...)
	mu.Unlock()

	if cc < 2 || !sawPrev {
		t.Fatalf("expected >=2 iterative compactions with <previous-summary> chaining in single split-turn run, got calls=%d sawPrev=%v", cc, sawPrev)
	}

	// Verify final turn wire sequence: [system..., user(<summary>), assistant(call_k), tool(result_k), ...]
	nonSys := 0
	var summaryMsg ai.ChatMessage
	var firstAfterSummary ai.ChatMessage
	for _, m := range msgs {
		if m.GetRole() == "system" {
			continue
		}
		if nonSys == 0 {
			summaryMsg = m
		} else if nonSys == 1 {
			firstAfterSummary = m
		}
		nonSys++
	}
	if !isCompactionSummaryContent(ai.MessageText(summaryMsg)) {
		t.Fatalf("expected first non-system message to be Pi <summary>, got role=%s content=%q", summaryMsg.GetRole(), ai.MessageText(summaryMsg))
	}
	if firstAfterSummary.GetRole() != "assistant" || len(assistantToolCalls(firstAfterSummary)) == 0 {
		t.Fatalf("expected split-turn cut point to land cleanly on an assistant tool_call entry right after <summary>, got %+v", firstAfterSummary)
	}
	// Cumulative <read-files> must track earlier summarized files f1.go, f2.go, ...
	if !strings.Contains(ai.MessageText(summaryMsg), "<read-files>") || !strings.Contains(ai.MessageText(summaryMsg), "f1.go") {
		t.Fatalf("expected cumulative <read-files> containing f1.go in summary:\n%s", ai.MessageText(summaryMsg))
	}
}
