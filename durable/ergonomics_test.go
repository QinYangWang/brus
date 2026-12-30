package durable

import (
	"context"
	"fmt"
	"github.com/QinYangWang/brus/ai"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/QinYangWang/brus/agent"
)

func TestSelectToolGroupsMatchingAndRoles(t *testing.T) {
	mk := func(name, desc string) agent.Tool {
		return agent.Tool{Name: name, Description: desc}
	}
	tools := map[string]agent.Tool{
		"git_diff":   mk("git_diff", "Git diff with stat. Filter by path/staged."),
		"git_status": mk("git_status", "Read concise Git status including untracked files"),
		"workspace":  mk("workspace", "List checkpoints in this session or rollback by id."),
		"code":       mk("code", "Go navigation. symbols searches declarations."),
		"git_merge":  mk("git_merge", "Merge a git branch into the current branch"),
	}

	cases := []struct {
		q      string
		group  string
		isTool string
	}{
		{q: "git diff", group: "git", isTool: "git_diff"},
		{q: "git-diff", group: "git", isTool: "git_diff"},
		{q: "rollback", group: "workspace", isTool: "workspace"},
		{q: "checkpoints rollback", group: "workspace"},
		{q: "code", group: "code"},
	}
	for _, tc := range cases {
		names, groups, _ := selectToolGroups(tools, false, "", tc.q)
		found := false
		for _, g := range groups {
			if g == tc.group {
				found = true
			}
		}
		if !found {
			t.Errorf("query %q: expected group %q, got groups=%v names=%v", tc.q, tc.group, groups, names)
		}
		if tc.isTool != "" {
			hasTool := false
			for _, n := range names {
				if n == tc.isTool {
					hasTool = true
				}
			}
			if !hasTool {
				t.Errorf("query %q: expected tool %q in %v", tc.q, tc.isTool, names)
			}
		}
	}

	// Read-only child role must not load mutating groups via keyword fallback.
	_, groups, avail := selectToolGroups(tools, true, "researcher", "rollback")
	for _, g := range groups {
		if g == "workspace" {
			t.Fatalf("researcher must not load workspace group: %v", groups)
		}
	}
	for _, g := range avail {
		if g == "workspace" {
			t.Fatalf("researcher available groups must exclude workspace: %v", avail)
		}
	}
	// Researcher can still load read-only git tools.
	_, groups, _ = selectToolGroups(tools, true, "researcher", "git diff")
	if len(groups) != 1 || groups[0] != "git" {
		t.Fatalf("researcher should load git group for git diff, got %v", groups)
	}

	// "merge branch" matches git_merge description, which is disallowed for researcher.
	_, groups, _ = selectToolGroups(tools, true, "researcher", "merge branch")
	if len(groups) != 0 {
		t.Fatalf("researcher must not match mutating git tools, got %v", groups)
	}
}

func TestRecallMultiTermAndBestWindow(t *testing.T) {
	terms, err := parseRecallTerms("beta  alpha")
	if err != nil {
		t.Fatal(err)
	}
	if len(terms) != 2 {
		t.Fatalf("expected 2 terms, got %v", terms)
	}

	filler := strings.Repeat("中间填充一些中文内容和无关单词 xyz。", 60)
	text := "alphaToken " + filler + " betaToken somewhere else. 重点结论：alphaToken 与 betaToken 必须一起处理，且窗口里要保留上下文。"
	snip := recallSnippet(text, terms)
	if !strings.Contains(snip, "重点结论") || !strings.Contains(snip, "alphaToken") || !strings.Contains(snip, "betaToken") {
		t.Fatalf("snippet did not pick densest window: %q", snip)
	}
	if len(snip) > 1100 {
		t.Fatalf("snippet too large: %d", len(snip))
	}
	if strings.ToValidUTF8(snip, "REPLACED") != snip {
		t.Fatalf("snippet split UTF-8 rune: %q", snip)
	}
}

func TestRecallReversedTermOrderWorkflow(t *testing.T) {
	c := workflowConfig(t, func(n int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		switch n {
		case 0:
			return workflowCall("context", `{"action":"recall","query":"marker workflow"}`)
		default:
			last := q.Messages[len(q.Messages)-1]
			if strings.Contains(ai.MessageText(last), "no matches") || !strings.Contains(ai.MessageText(last), "workflow unique marker") {
				t.Errorf("unexpected reversed-term recall result: %q", ai.MessageText(last))
			}
			return workflowDone("ok")
		}
	})
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "read")
	wait(t, r, id, "completed")
}

func TestCompactionTailRetentionFactsAndRunBoundary(t *testing.T) {
	c := workflowConfig(t, nil)
	c.CompactTokens = 4000 // keepRecentTokens = 1000; NO premature 55% run-boundary compaction
	ws := c.Roots["w"]
	bigA := "package ui\n" + strings.Repeat("// layout padding width measurement filler for token budget\n", 185) + "const RightPadExact = 62\n"
	smallB := "package ui\nfunc SidebarRowWidth() int { return 126 }\n"
	if err := os.WriteFile(filepath.Join(ws, "a.go"), []byte(bigA), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "b.go"), []byte(smallB), 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	stepN := 0
	var postCompactMsgs []ai.ChatMessage
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		if len(ai.GetCurrentTools(q.Messages)) == 0 {
			return workflowDone(`{"goal":"optimize sidebar","facts":["RightPadExact = 62 in a.go","ScrollState has Y()/MaxY() only"],"done":["Inspected layout"],"deadEnds":["ScrollState.Offset() does not exist"]}`), nil
		}
		mu.Lock()
		stepN++
		n := stepN
		if n == 5 {
			postCompactMsgs = append([]ai.ChatMessage(nil), q.Messages...)
		}
		mu.Unlock()
		switch n {
		case 1:
			return workflowCall("read", `{"path":"a.go"}`), nil
		case 2:
			return workflowCall("read", `{"path":"b.go"}`), nil
		case 3:
			// Finish Run 1 at ~2700 tokens (> 55% of 4000, < 4000 threshold).
			return workflowDone("run 1 complete"), nil
		case 4:
			// Run 2 starts below 4000 tokens -> must NOT bust KV cache with premature 55% compaction!
			return workflowDone(strings.Repeat("detailed design analysis before crossing threshold ", 130)), nil
		default:
			return workflowDone("run 3 complete"), nil
		}
	})

	r := start(t, c)
	defer r.Close()
	ctx := t.Context()
	id, err := r.Create(ctx, Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, id, "run1", "inspect a.go and b.go"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	// Run 2 starts at ~2700 tokens (< 4000): Pi-style threshold rule must keep warm cache intact (0 compactions).
	if _, err := r.Submit(ctx, id, "run2", "plan sidebar fix"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	var compactionsAfterRun2 int
	_ = r.db.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", id).Scan(&compactionsAfterRun2)
	if compactionsAfterRun2 != 0 {
		t.Fatalf("expected no premature 55%% run-boundary compaction below CompactTokens, got %d", compactionsAfterRun2)
	}

	// Run 3 now exceeds CompactTokens=4000 -> triggers Pi cut-point compaction!
	if _, err := r.Submit(ctx, id, "run3", "implement sidebar fix"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	var compactionsAfterRun3 int
	_ = r.db.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", id).Scan(&compactionsAfterRun3)
	if compactionsAfterRun3 != 1 {
		t.Fatalf("expected 1 cut-point compaction once exceeding threshold, got %d", compactionsAfterRun3)
	}

	mu.Lock()
	msgs := append([]ai.ChatMessage(nil), postCompactMsgs...)
	mu.Unlock()
	joined := ""
	firstNonSystemRole := ""
	summaryIdx := -1
	run3Idx := -1
	for i, m := range msgs {
		if m.GetRole() != "system" && firstNonSystemRole == "" {
			firstNonSystemRole = m.GetRole()
		}
		if isCompactionSummaryContent(ai.MessageText(m)) {
			summaryIdx = i
		}
		if m.GetRole() == "user" && ai.MessageText(m) == "implement sidebar fix" {
			run3Idx = i
		}
		joined += "\n[" + m.GetRole() + "] " + ai.MessageText(m)
	}
	if firstNonSystemRole != "user" || summaryIdx < 0 || run3Idx <= summaryIdx {
		t.Fatalf("expected [<summary> (user), kept recent entries..., run3 prompt], firstRole=%q summaryIdx=%d run3Idx=%d", firstNonSystemRole, summaryIdx, run3Idx)
	}
	for _, want := range []string{
		"<summary>",
		"RightPadExact = 62 in a.go",
		"ScrollState.Offset() does not exist",
		"<read-files>",
		"a.go",
		"detailed design analysis before crossing threshold",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("post-compaction context missing %q:\n%s", want, joined)
		}
	}
}

func TestBranchStateFactsMigrationAndRestart(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "facts.db")
	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Path:          dbPath,
		Roots:         map[string]string{"w": ws},
		CompactTokens: 20, Models: map[string]ModelEndpoint{
			"m": modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
				if len(ai.GetCurrentTools(q.Messages)) == 0 {
					return workflowDone(`{"goal":"migrate","facts":["Open(cfg Config) takes 1 arg"],"done":["migrated"]}`), nil
				}
				return workflowDone("ok"), nil
			}),
		}, Tools: testFileTools(),
	}
	r := start(t, cfg)
	ctx := t.Context()
	sid, err := r.Create(ctx, Session{Workspace: "w", Model: "m", Mode: "trust"})
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, sid, "k1", strings.Repeat("seed tokens for compaction ", 12)); err != nil {
		r.Close()
		t.Fatal(err)
	}
	wait(t, r, sid, "completed")
	if _, err := r.Submit(ctx, sid, "k2", "trigger compaction"); err != nil {
		r.Close()
		t.Fatal(err)
	}
	wait(t, r, sid, "completed")
	r.Close()

	// Reopen after restart and confirm Facts survived in branch_state.
	r2 := start(t, cfg)
	defer r2.Close()
	st, err := r2.BranchState(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(st.Facts, " | "), "Open(cfg Config) takes 1 arg") {
		t.Fatalf("expected persisted Facts across restart, got %+v", st.Facts)
	}
}

func TestSessionWidePinsAndAnnotatedIDRecall(t *testing.T) {
	var mu sync.Mutex
	turn := 0
	var run2SawPin bool
	var recallAnnotated, recallByID, handoffOut string
	c := workflowConfig(t, func(_ int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		mu.Lock()
		turn++
		n := turn
		mu.Unlock()
		var lastTool string
		for i := len(q.Messages) - 1; i >= 0; i-- {
			if q.Messages[i].GetRole() == "toolResult" {
				lastTool = ai.MessageText(q.Messages[i])
				break
			}
		}
		switch n {
		case 1:
			return workflowCall("read", `{"path":"demo"}`)
		case 2:
			return workflowCall("context", `{"action":"pin","query":"s.Padding order is top,right,bottom,left"}`)
		case 3:
			return workflowDone("run1 done")
		case 4:
			for _, m := range q.Messages {
				if strings.Contains(ai.MessageText(m), "s.Padding order is top,right,bottom,left") {
					mu.Lock()
					run2SawPin = true
					mu.Unlock()
				}
			}
			return workflowCall("context", `{"action":"recall","query":"hello"}`)
		case 5:
			mu.Lock()
			recallAnnotated = lastTool
			mu.Unlock()
			// Parse #<id> from recall hit and fetch by exact entry ID.
			fields := strings.Fields(lastTool)
			idToken := "#1"
			if len(fields) > 0 && strings.HasPrefix(fields[0], "#") {
				idToken = fields[0]
			}
			return workflowCall("context", fmt.Sprintf(`{"action":"recall","query":%q}`, idToken))
		case 6:
			mu.Lock()
			recallByID = lastTool
			mu.Unlock()
			return workflowCall("context", `{"action":"handoff"}`)
		default:
			mu.Lock()
			handoffOut = lastTool
			mu.Unlock()
			return workflowDone("run2 done")
		}
	})
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "read")
	wait(t, r, id, "completed")
	if _, err := r.Submit(t.Context(), id, "key2", "follow up in run 2"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")

	mu.Lock()
	defer mu.Unlock()
	if !run2SawPin {
		t.Fatal("expected session-wide pin from run 1 to persist into run 2")
	}
	if !strings.Contains(recallAnnotated, "[tool:read demo]") || !strings.Contains(recallAnnotated, "hello") {
		t.Fatalf("expected annotated tool origin in recall output, got %q", recallAnnotated)
	}
	if !strings.Contains(recallByID, "hello") {
		t.Fatalf("expected direct #id recall to return entry body, got %q", recallByID)
	}
	if !strings.Contains(handoffOut, "s.Padding order is top,right,bottom,left") || !strings.Contains(handoffOut, "demo") {
		t.Fatalf("expected handoff to include pinned fact and inspected file, got %q", handoffOut)
	}
}

func TestFormatOutputPreservesBatchReadAndBashHeadTail(t *testing.T) {
	c := workflowConfig(t, func(_ int, req ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		return workflowDone("done")
	})
	r := start(t, c)
	defer r.Close()

	sRead := step{job: job{ID: "read-task", Session: "sess"}}
	ctxRead, logRead := r.bindRuntime(t.Context(), sRead)
	bigBatch := "--- \"a.go\" ---\n" + strings.Repeat("a", 18000) + "\n--- \"b.go\" ---\n" + strings.Repeat("b", 18000) + "\nTAIL_MARKER"
	readTool := agent.Tool{Name: "read", Replay: agent.Safe, Execute: func(_ context.Context, _ string, _ string, _ func(string)) (agent.ToolResult, error) {
		return toolResultFromText(bigBatch, nil)
	}}
	readRes := readTool.ExecuteCall(ctxRead, ".", `{}`, nil)
	readText := r.formatToolOutput(logRead, "read", readRes.Content)
	if readText != bigBatch {
		t.Fatalf("batch read output was unexpectedly truncated (%d vs %d bytes)", len(readText), len(bigBatch))
	}

	sBash := step{job: job{ID: "bash-task", Session: "sess"}}
	ctxBash, logBash := r.bindRuntime(t.Context(), sBash)
	ws := c.Roots["w"]
	var logBuf strings.Builder
	logBuf.WriteString("HEAD_START\n")
	for i := 1; i <= 400; i++ {
		fmt.Fprintf(&logBuf, "ok step %d\n", i)
	}
	logBuf.WriteString("--- FAIL: TestHiddenInMiddle (0.01s)\n")
	for i := 1; i <= 400; i++ {
		fmt.Fprintf(&logBuf, "tail step %d\n", i)
	}
	logBuf.WriteString("TAIL_END\n")
	if err := os.WriteFile(filepath.Join(ws, "big.log"), []byte(logBuf.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	bashTool := testBashTool()
	bashRes := bashTool.ExecuteCall(ctxBash, ws, `{"command":"cat big.log"}`, nil)
	msgBash := r.formatToolOutput(logBash, "bash", bashRes.Content)
	for _, want := range []string{"HEAD_START", "TAIL_END", "FAIL: TestHiddenInMiddle", "output id=bash-task"} {
		if !strings.Contains(msgBash, want) {
			t.Fatalf("bash FormatOutput missing %q:\n%s", want, msgBash)
		}
	}
	searchOut, err := r.queryRuntime(t.Context(), sBash, "output", `{"action":"search","pattern":"TestHiddenInMiddle","id":"bash-task"}`)
	if err != nil || !strings.Contains(searchOut, "TestHiddenInMiddle") {
		t.Fatalf("expected searchable captured bash output, got %q (err=%v)", searchOut, err)
	}
}
