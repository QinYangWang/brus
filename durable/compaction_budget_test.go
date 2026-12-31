package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/QinYangWang/brus/ai"
)

func verboseState() BranchState {
	var st BranchState
	st.Goal = strings.Repeat("任务目标", 500)
	for i, dst := range []*[]string{&st.Active, &st.Todo, &st.Facts, &st.Done, &st.DeadEnds} {
		for j := range 40 {
			*dst = append(*dst, fmt.Sprintf("%d-%d %s", i, j, strings.Repeat("中🙂", 100)))
		}
	}
	return st
}

func TestCompactionBoundedAcrossEpochs(t *testing.T) {
	raw, _ := json.Marshal(verboseState())
	prompt := strings.Repeat("保留全部输入", 2000) + " FINAL-MARKER"
	c := workflowConfig(t, func(n int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		if len(ai.GetCurrentTools(q.Messages)) == 0 {
			if opts.MaxTokens != refinerMaxOutputTokens || string(opts.ThinkingLevel) != "low" || len(q.Messages) != 1 || len(ai.MessageText(q.Messages[0])) > 64<<10 || strings.Contains(ai.MessageText(q.Messages[0]), "old-reasoning") || !strings.Contains(ai.MessageText(q.Messages[0]), "<conversation>") {
				t.Errorf("refiner invalid: maxOut=%d effort=%q msgs=%d len=%d", opts.MaxTokens, string(opts.ThinkingLevel), len(q.Messages), len(ai.MessageText(q.Messages[0])))
			}
			res := workflowDone(string(raw))
			res.Usage = ai.Usage{Input: 100, Output: 50, CachedInput: 10}
			return res
		}
		var prompts, summaries int
		for _, m := range q.Messages {
			if ai.MessageText(m) == prompt {
				prompts++
				if len(messageImages(m)) != 1 {
					t.Error("lost image")
				}
			}
			if isCompactionSummaryContent(ai.MessageText(m)) {
				summaries++
				if len(ai.MessageText(m)) > maxCompactionBytes || !utf8.ValidString(ai.MessageText(m)) || !strings.HasSuffix(ai.MessageText(m), "</summary>") || !strings.Contains(ai.MessageText(m), "4-39") {
					t.Errorf("invalid summary len=%d content=%q", len(ai.MessageText(m)), ai.MessageText(m))
				}
			}
		}
		if prompts != 1 || (n > 0 && summaries != 1) {
			t.Errorf("turn %d prompts=%d summaries=%d", n, prompts, summaries)
		}
		switch n {
		case 0, 2:
			res := workflowCall("context", `{"action":"compact"}`)
			res = withThinking(res, strings.Repeat("old-reasoning", 1000))
			return res
		case 4:
			return workflowCall("Read", `{"path":"demo"}`)
		case 5:
			res := workflowDone("ok")
			res.Usage = ai.Usage{Input: 25, Output: 9}
			return res
		default:
			t.Errorf("unexpected generation %d", n)
			return workflowDone("unexpected")
		}
	})
	c.CompactTokens = 1000
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "read"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Schedule(t.Context(), id, Submission{Key: "1", Prompt: prompt, Images: []ai.ImageContent{ai.ImageContent{Type: "image", Data: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=", MimeType: "image/png"}}}); err != nil {
		t.Fatal(err)
	}
	snap := wait(t, r, id, "completed")
	if u := snap.Usage; u.Input != 225 || u.Output != 109 || u.CachedInput != 20 {
		t.Fatalf("incomplete usage %+v", u)
	}
	if err := r.tx(t.Context(), func(tx *sql.Tx) error {
		epochs := 0
		for _, e := range snap.Entries {
			if e.Kind != "compaction" {
				continue
			}
			epochs++
			st, err := persistedState(tx, e.ID)
			if err != nil {
				return err
			}
			if len(st.Facts) > 16 || len(st.Todo) > 12 || len(st.Active) > 4 || len(st.Goal) > 400 || len(st.Done) > 16 || len(st.DeadEnds) > 8 {
				return fmt.Errorf("unbounded branch state: %+v", st)
			}
		}
		if epochs != 2 {
			return fmt.Errorf("expected two explicit compactions, got %d", epochs)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryCountsReasoningAndPreservesLargeToolResult(t *testing.T) {
	if estimateTokens([]Entry{{Message: ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.ThinkingContent{Type: "thinking", Thinking: strings.Repeat("x", 4000), ThinkingSignature: strings.Repeat("y", 800)}}, StopReason: ai.StopStop}}}) < 1200 {
		t.Fatal("missing replay fields")
	}
	big := "first" + strings.Repeat("细节", 2700) + "last"
	c := workflowConfig(t, func(n int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		switch n {
		case 0:
			return workflowCall("Read", `{"path":"demo"}`)
		case 1:
			if !(len(ai.GetCurrentTools(q.Messages)) == 0) {
				t.Error("expected compaction")
			}
			return workflowDone("malformed JSON")
		default:
			for i, m := range q.Messages {
				if m.GetRole() == "toolResult" && strings.HasPrefix(ai.MessageText(m), "first") && strings.HasSuffix(ai.MessageText(m), "last") && strings.Contains(ai.MessageText(m), "context recall #") && len(ai.MessageText(m)) < 1100 && utf8.ValidString(ai.MessageText(m)) && i > 0 && len(assistantToolCalls(q.Messages[i-1])) == 1 && assistantToolCalls(q.Messages[i-1])[0].ID == toolCallID(m) {
					return workflowDone("ok")
				}
			}
			t.Error("lost bounded tool exchange")
			return workflowDone("missing")
		}
	})
	c.CompactTokens = 4000
	if err := os.WriteFile(filepath.Join(c.Roots["w"], "demo"), []byte(big), 0600); err != nil {
		t.Fatal(err)
	}
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "read")
	snap := wait(t, r, id, "completed")
	if ai.MessageText(snap.Entries[2].Message) != big {
		t.Fatal("stored result changed")
	}
}

// Replay the same 16 file inspections with different budgets. Include every
// system block and refinement prompt, without relying on a provider tokenizer.
func TestHistoryBudgetReplay(t *testing.T) {
	replay := func(threshold int) int {
		t.Helper()
		var bytesSent, turns int
		c := workflowConfig(t, func(_ int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
			for _, m := range q.Messages {
				bytesSent += len(ai.MessageText(m)) + len(thinkingText(m))
				for _, call := range assistantToolCalls(m) {
					bytesSent += len(call.RawArguments())
				}
			}
			if len(ai.GetCurrentTools(q.Messages)) == 0 {
				return workflowDone(`{"facts":["found config"]}`)
			}
			turns++
			if turns > 40 {
				return workflowDone("done")
			}
			return workflowCall("Read", fmt.Sprintf(`{"path":"file%d"}`, turns))
		})
		c.CompactTokens = threshold
		for i := 1; i <= 40; i++ {
			if err := os.WriteFile(filepath.Join(c.Roots["w"], fmt.Sprintf("file%d", i)), []byte(strings.Repeat("x", 16<<10)), 0600); err != nil {
				t.Fatal(err)
			}
		}
		r := start(t, c)
		id, _ := submitWorkflow(t, r, "read")
		wait(t, r, id, "completed")
		r.Close()
		if turns != 41 {
			t.Fatalf("expected identical workload, got %d turns", turns)
		}
		return bytesSent
	}
	previous, current := replay(250000), replay(0)
	t.Logf("replayed message and argument bytes: old budget %d, default %d", previous, current)
	if current*4 >= previous*3 {
		t.Fatal("expected at least 25% less history for this trace")
	}
}

func TestLegacyCompactionReplayDoesNotRewriteHistory(t *testing.T) {
	c := workflowConfig(t, func(_ int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		for _, m := range q.Messages {
			if isCompactionSummaryContent(ai.MessageText(m)) {
				if len(ai.MessageText(m)) > maxCompactionBytes || !strings.Contains(ai.MessageText(m), "recent fact") {
					t.Error("legacy state not bounded or lost recent facts")
				}
				return workflowDone("ok")
			}
		}
		t.Error("missing legacy state")
		return workflowDone("failed")
	})
	r := start(t, c)
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Repeat("旧摘要", 10000)
	err = r.tx(t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO run(id,session,key,status,finished) VALUES('legacy',?,'initial','completed',unixepoch())", id); err != nil {
			return err
		}
		anchor, err := (job{Session: id, Run: "legacy"}).entryKind(tx, "compaction", ai.NewUserMessage(legacy), 0, "compaction")
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO branch_state(entry_id,session,facts_json) VALUES(?,?,?)", anchor, id, `["recent fact"]`)
		return err
	})
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	r = start(t, c)
	defer r.Close()
	if _, err = r.Submit(t.Context(), id, "resume", "continue"); err != nil {
		t.Fatal(err)
	}
	snap := wait(t, r, id, "completed")
	if ai.MessageText(snap.Entries[0].Message) != legacy {
		t.Error("legacy history overwritten")
	}
}

func TestPriorRunUnsignedReasoningStripped(t *testing.T) {
	turn := 0
	var run1Turn2SawReasoning bool
	var run2SawOldReasoning bool
	c := workflowConfig(t, func(_ int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		turn++
		switch turn {
		case 1:
			res := workflowCall("Read", `{"path":"demo"}`)
			res = withThinking(res, "RUN1-EPHEMERAL-THINKING")

			return res
		case 2:
			for _, m := range q.Messages {
				if strings.Contains(thinkingText(m), "RUN1-EPHEMERAL-THINKING") {
					run1Turn2SawReasoning = true
				}
			}
			return workflowDone("run1 complete")
		default:
			for _, m := range q.Messages {
				if strings.Contains(thinkingText(m), "RUN1-EPHEMERAL-THINKING") {
					run2SawOldReasoning = true
				}
			}
			return workflowDone("run2 complete")
		}
	})
	r := start(t, c)
	defer r.Close()
	id, _ := submitWorkflow(t, r, "trust")
	wait(t, r, id, "completed")
	if _, err := r.Submit(t.Context(), id, "run2", "follow up"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	if !run1Turn2SawReasoning {
		t.Fatal("expected active-run reasoning replayed within run 1")
	}
	if run2SawOldReasoning {
		t.Fatal("expected unsigned reasoning from completed run 1 stripped on run 2")
	}
}

func TestCompactionDedupAndTailStripsReasoningAndClipsProse(t *testing.T) {
	turn := 0
	var postMsgs []ai.ChatMessage
	verboseAssistant := strings.Repeat("Verbose explanation sentence. ", 60) // ~1800 bytes
	c := workflowConfig(t, func(_ int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		if len(ai.GetCurrentTools(q.Messages)) == 0 {
			return workflowDone(`{"goal":"tight summary","facts":["Key symbol Foo=1"],"done":["Fixed bug"]}`)
		}
		turn++
		switch turn {
		case 1:
			return workflowCall("context", `{"action":"pin","query":"PINNED-INVARIANT"}`)
		case 2:
			return workflowCall("Read", `{"path":"demo"}`)
		case 3:
			res := workflowDone(verboseAssistant)
			res = withThinking(res, strings.Repeat("tail-thought ", 100))
			return res
		case 4:
			postMsgs = append([]ai.ChatMessage(nil), q.Messages...)
			return workflowDone("after")
		default:
			return workflowDone("done")
		}
	})
	c.CompactTokens = 4000
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "r1", strings.Repeat("seed prompt ", 1400)); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	// Run 1 crossed CompactTokens=4000, so Run 2 compacts older history and keeps the recent tail verbatim after <summary>.
	if _, err := r.Submit(t.Context(), id, "r2", "next step"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	var summary string
	summaryIdx := -1
	assistantIdx := -1
	for i, m := range postMsgs {
		if isCompactionSummaryContent(ai.MessageText(m)) {
			summary = ai.MessageText(m)
			summaryIdx = i
		}
		if strings.Contains(thinkingText(m), "tail-thought") {
			t.Fatal("kept tail from prior run leaked unsigned reasoning")
		}
		if m.GetRole() == "assistant" && strings.Contains(ai.MessageText(m), "Verbose explanation sentence.") {
			assistantIdx = i
		}
	}
	if summary == "" || len(summary) > maxCompactionBytes {
		t.Fatalf("invalid or oversized summary len=%d: %q", len(summary), summary)
	}
	if summaryIdx < 0 || assistantIdx <= summaryIdx {
		t.Fatalf("expected Pi projection order [<summary>, kept assistant turn, new prompt], got summaryIdx=%d assistantIdx=%d", summaryIdx, assistantIdx)
	}
	if !strings.Contains(summary, "PINNED-INVARIANT") || !strings.Contains(summary, "Key symbol Foo=1") {
		t.Fatalf("summary missing pin or refined fact: %q", summary)
	}
	if strings.Contains(summary, "Read: demo") {
		t.Fatalf("LLM refinement duplicated raw SQLite Read: line: %q", summary)
	}
}

func TestCompactionPreservesGoalOnContinuationPrompt(t *testing.T) {
	const origGoal = "Remove brus-ship and translate comments"
	turn := 0
	var summary string
	c := workflowConfig(t, func(_ int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		if len(ai.GetCurrentTools(q.Messages)) == 0 {
			return workflowDone(`{"goal":"继续","facts":["checked durable/flow.go"],"done":["started audit"]}`)
		}
		turn++
		for _, m := range q.Messages {
			if isCompactionSummaryContent(ai.MessageText(m)) {
				summary = ai.MessageText(m)
			}
		}
		if turn == 2 {
			// Run 2 starts with "继续" while estTokens is between 55% and 100% of 4000;
			// proactive run-boundary compaction must be skipped.
			return workflowCall("context", `{"action":"compact"}`)
		}
		return workflowDone("ok")
	})
	c.CompactTokens = 4000
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	// ~2400 tokens: > 55% of 4000 (2200), < 4000.
	if _, err := r.Submit(t.Context(), id, "r1", origGoal+" "+strings.Repeat("word ", 1900)); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	if _, err := r.Submit(t.Context(), id, "r2", "继续"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	if !strings.Contains(summary, origGoal) {
		t.Fatalf("expected continuation compaction to preserve original goal %q, got:\n%s", origGoal, summary)
	}
	if strings.Contains(summary, "## Goal\n继续\n") {
		t.Fatalf("continuation prompt overwrote goal:\n%s", summary)
	}
}

func TestPreCompactionTailKeepsAtomicMultiCallTurn(t *testing.T) {
	c := workflowConfig(t, nil)
	c.CompactTokens = 4000 // tailBudget = 1000
	ws := c.Roots["w"]
	for _, name := range []string{"f1.go", "f2.go", "f3.go"} {
		body := fmt.Sprintf("package p\n// %s header\n%s// %s tail\n", name, strings.Repeat("// pad line for multi-call tail test\n", 160), name)
		if err := os.WriteFile(filepath.Join(ws, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	turn := 0
	var postMsgs []ai.ChatMessage
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, q ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		if len(ai.GetCurrentTools(q.Messages)) == 0 {
			return workflowDone(`{"facts":["inspected f1, f2, f3"]}`), nil
		}
		turn++
		if turn == 1 {
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{callBlock("c1", "Read", `{"path":"f1.go"}`), callBlock("c2", "Read", `{"path":"f2.go"}`), callBlock("c3", "Read", `{"path":"f3.go"}`)}, StopReason: ai.StopToolUse}, nil
		}
		postMsgs = append([]ai.ChatMessage(nil), q.Messages...)
		return workflowDone("done"), nil
	})
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "r1", "read three files"); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	toolCount := 0
	sawAssistant := false
	for _, m := range postMsgs {
		if m.GetRole() == "assistant" && len(assistantToolCalls(m)) == 3 {
			sawAssistant = true
		}
		if m.GetRole() == "toolResult" {
			toolCount++
		}
	}
	if !sawAssistant || toolCount != 3 {
		t.Fatalf("expected atomic 3-call turn kept intact after compaction, sawAssistant=%v toolCount=%d msgs=%+v", sawAssistant, toolCount, postMsgs)
	}
}

func TestCompactionWholeSegmentAndMarkdownFallback(t *testing.T) {
	var msgs []ai.ChatMessage
	msgs = append(msgs, ai.NewUserMessage("EARLY-GOAL-MARKER refactor delivery module"))
	for i := range 80 {
		msgs = append(msgs, ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock(fmt.Sprintf("Middle step %d %s", i, strings.Repeat("detail ", 120)))}, StopReason: ai.StopStop})
	}
	msgs = append(msgs, ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("LATE-PROGRESS-MARKER finished durable/flow.go")}, StopReason: ai.StopStop})
	tr := buildCompactionTranscript(msgs, maxCompactionExcerpt)
	if !strings.Contains(tr, "EARLY-GOAL-MARKER") || !strings.Contains(tr, "LATE-PROGRESS-MARKER") || !strings.Contains(tr, "[middle turns condensed]") {
		t.Fatalf("whole-segment transcript lost start/end/marker: len=%d", len(tr))
	}

	md := `## Goal
Remove brus-ship and translate comments
## Done
- Removed tools/ship.go
- Updated durable/flow.go
## Key Decisions
- Keep desktop/i18n.go untouched
## Next Steps
- Run make test race build
`
	var refinerPrompt, postSummary string
	turn := 0
	c := workflowConfig(t, func(_ int, q ai.TranscriptContext, opts ai.StreamOptions) ai.AssistantMessage {
		if len(ai.GetCurrentTools(q.Messages)) == 0 {
			refinerPrompt = ai.MessageText(q.Messages[0])
			return workflowDone(md)
		}
		turn++
		for _, m := range q.Messages {
			if isCompactionSummaryContent(ai.MessageText(m)) {
				postSummary = ai.MessageText(m)
			}
		}
		if turn == 1 {
			return workflowCall("context", `{"action":"compact"}`)
		}
		return workflowDone("ok")
	})
	c.CompactTokens = 4000
	r := start(t, c)
	defer r.Close()
	id, err := r.Create(t.Context(), Session{Workspace: "w", Model: "test-model", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(t.Context(), id, "r1", "EARLY-PROMPT-MARKER "+strings.Repeat("word ", 50)); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "completed")
	if !strings.Contains(refinerPrompt, "EARLY-PROMPT-MARKER") {
		t.Fatalf("refiner prompt dropped early turn: %q", refinerPrompt)
	}
	for _, want := range []string{"Removed tools/ship.go", "Keep desktop/i18n.go untouched", "Run make test race build"} {
		if !strings.Contains(postSummary, want) {
			t.Fatalf("markdown fallback lost %q in summary:\n%s", want, postSummary)
		}
	}
}
