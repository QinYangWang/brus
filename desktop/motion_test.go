package desktop

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestTraceFoldGrowsProgressively(t *testing.T) {
	now := time.Now().Unix()
	a := &app{host: "Local", chosen: true, lang: 2, Verbose: false}
	a.snap.Session = durable.Session{ID: "s1", Status: "completed", Run: "r1", Model: "m"}
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "completed", Created: now - 20, Finished: now, Message: ai.Message{Role: "user", Content: "读取多个文件"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: now - 18, Finished: now - 12, Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "c1", Function: ai.Function{Name: "read", Arguments: `{"path":"alpha.txt"}`}},
			{ID: "c2", Function: ai.Function{Name: "read", Arguments: `{"path":"beta.txt"}`}},
			{ID: "c3", Function: ai.Function{Name: "read", Arguments: `{"path":"gamma.txt"}`}},
		}}},
		{ID: 3, RunID: "r1", Status: "completed", Created: now - 11, Finished: now - 10, Message: ai.Message{Role: "tool", CallID: "c1", Content: "a"}},
		{ID: 4, RunID: "r1", Status: "completed", Created: now - 10, Finished: now - 9, Message: ai.Message{Role: "tool", CallID: "c2", Content: "b"}},
		{ID: 5, RunID: "r1", Status: "completed", Created: now - 9, Finished: now - 8, Message: ai.Message{Role: "tool", CallID: "c3", Content: "c"}},
		{ID: 6, RunID: "r1", Status: "completed", Created: now - 5, Finished: now - 2, Message: ai.Message{Role: "assistant", Content: "三个文件都已读完"}},
	}
	v := conversationTester(a, 1000, 800)
	v.Frame()
	v.Frame()
	if v.HasText("gamma.txt") {
		t.Fatal("non-verbose completed trace should start collapsed")
	}
	turn := groupTurns(a.snap.Entries, "r1", "")[0]
	traceLabel := turnDurationLabelLocale(a.locale(), turn, false, time.Now())
	if err := v.Click(traceLabel); err != nil {
		t.Fatalf("click trace trigger %q: %v texts=%v", traceLabel, err, v.Texts())
	}
	v.Frame()
	v.Advance(32 * time.Millisecond)
	r1, ok1 := v.Find("gamma.txt")
	if !ok1 {
		t.Fatal("expanded trace content should mount in the frame it opens")
	}
	v.Advance(900 * time.Millisecond)
	r2, ok2 := v.Find("gamma.txt")
	if !ok2 {
		t.Fatal("trace content missing after settle")
	}
	if r1.Y == r2.Y {
		t.Fatalf("fold should grow progressively like OpenCode disclosures (row Y unchanged %v -> %v, instant pop)", r1.Y, r2.Y)
	}

	// Close folds back out cleanly without leftover accessibility text after exit.
	if err := v.Click(traceLabel); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Advance(600 * time.Millisecond)
	if v.HasText("gamma.txt") {
		t.Fatal("closed trace should remove content from accessibility tree after exit")
	}
}

func TestActiveTurnShimmerAndScrollToBottomPill(t *testing.T) {
	now := time.Now().Unix()
	a := &app{host: "Local", chosen: true, lang: 2, Verbose: false}
	a.snap.Session = durable.Session{ID: "s1", Status: "running", Run: "r1", Model: "m"}
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "running", Created: now - 3, Message: ai.Message{Role: "user", Content: "查一下代码"}},
		{ID: 2, RunID: "r1", Status: "running", Created: now - 2, Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "c1", Function: ai.Function{Name: "bash", Arguments: `{"command":"rg foo"}`}},
		}}},
	}
	v := conversationTester(a, 1000, 800)
	v.Frame()
	if !v.HasText("rg foo") {
		t.Fatalf("expected active running tool row visible, got %v", v.Texts())
	}
	if !v.HasText("Loading") {
		t.Fatalf("expected live working spinner in active turn, got %v", v.Texts())
	}

	// Scroll-to-bottom pill appears when scrolled up and jumps back without moving composer.
	b := &app{chosen: true, host: "Local", lang: 2, info: durable.Info{Workspaces: []string{"demo"}, Models: []string{"test"}}}
	b.snap.Session = durable.Session{ID: "s2", Model: "test", Status: "completed"}
	for i := range 40 {
		b.snap.Entries = append(b.snap.Entries, durable.Entry{ID: int64(i + 1), RunID: fmt.Sprint(i), Message: ai.Message{Role: "assistant", Content: "reply " + fmt.Sprint(i)}})
	}
	v2 := ui.NewTester(b.view, 1200, 670)
	for range 4 {
		v2.Frame()
	}
	promptBefore, _ := v2.Find("消息")
	if v2.HasText("回到底部") {
		t.Fatal("scroll-to-bottom pill should be hidden at the end")
	}
	v2.Drag(ui.Point{X: 1193, Y: 664}, ui.Point{X: 1193, Y: 40})
	for range 4 {
		v2.Frame()
	}
	if !v2.HasText("回到底部") {
		t.Fatalf("expected scroll-to-bottom pill when scrolled up, got %v", v2.Texts())
	}
	promptAfter, _ := v2.Find("消息")
	if promptAfter != promptBefore {
		t.Fatalf("scroll-to-bottom pill moved composer: %v -> %v", promptBefore, promptAfter)
	}
	if err := v2.Click("回到底部"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		v2.Frame()
	}
	if b.listScroll.MaxY()-b.listScroll.Y() > 1 {
		t.Fatalf("scroll-to-bottom did not jump to end: %v of %v", b.listScroll.Y(), b.listScroll.MaxY())
	}
}

func TestLiveThinkingStreamsInFoldAndPersistsAfterCompletion(t *testing.T) {
	now := time.Now().Unix()
	a := &app{host: "Local", chosen: true, lang: 2, Verbose: false}
	a.snap.Session = durable.Session{ID: "s-think", Status: "running", Run: "r1", Model: "m"}
	a.snap.PartialThinking = "正在分析目录结构"
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "running", Created: now - 3, Message: ai.Message{Role: "user", Content: "看看仓库"}},
	}
	v := conversationTester(a, 1000, 800)
	v.Frame()
	v.Advance(500 * time.Millisecond)
	v.Frame()
	if v.HasText("实时输出") {
		t.Fatalf("live thinking should render inside the turn fold, not a separate footer box: %v", v.Texts())
	}
	if !v.HasText("正在思考…") || !v.HasText("正在分析目录结构") {
		t.Fatalf("expected live thinking inside active fold, got %v", v.Texts())
	}

	// Complete the turn with persisted Reasoning + tool call + final answer.
	a.snap.Session.Status = "completed"
	a.snap.PartialThinking = ""
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "completed", Created: now - 10, Finished: now, Message: ai.Message{Role: "user", Content: "看看仓库"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: now - 8, Finished: now - 5, Message: ai.Message{Role: "assistant", Reasoning: "先检查 main.go 入口", Calls: []ai.Call{
			{ID: "c1", Function: ai.Function{Name: "read", Arguments: `{"path":"main.go"}`}},
		}}},
		{ID: 3, RunID: "r1", Status: "completed", Created: now - 4, Finished: now - 3, Message: ai.Message{Role: "tool", CallID: "c1", Content: "package main"}},
		{ID: 4, RunID: "r1", Status: "completed", Created: now - 2, Finished: now, Message: ai.Message{Role: "assistant", Reasoning: "整理最终结论", Content: "仓库结构很清晰"}},
	}
	a.syncState()
	v.Frame()
	v.Advance(500 * time.Millisecond)
	if v.HasText("先检查 main.go 入口") {
		t.Fatalf("completed non-verbose fold should auto-collapse, got %v", v.Texts())
	}
	turn := groupTurns(a.snap.Entries, "r1", "")[0]
	traceLabel := turnDurationLabelLocale(a.locale(), turn, false, time.Now())
	if err := v.Click(traceLabel); err != nil {
		t.Fatalf("click completed trace trigger %q: %v texts=%v", traceLabel, err, v.Texts())
	}
	v.Frame()
	v.Advance(500 * time.Millisecond)
	if !v.HasText("先检查 main.go 入口") || !v.HasText("main.go") || !v.HasText("整理最终结论") {
		t.Fatalf("expected persisted reasoning and tool call inside completed fold, got %v", v.Texts())
	}
}

func TestLiveToolOutputStreamsInMatchingTraceRow(t *testing.T) {
	now := time.Now().Unix()
	a := &app{host: "Local", chosen: true, lang: 2, Verbose: false}
	a.snap.Session = durable.Session{ID: "s-tool", Status: "running", Run: "r1", Model: "m"}
	a.snap.Tasks = []durable.Task{
		{ID: "t1", Kind: "tool", State: "running", CallID: "c1", Output: "running step alpha\nline 2"},
	}
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "running", Created: now - 4, Message: ai.Message{Role: "user", Content: "跑测试"}},
		{ID: 2, RunID: "r1", Status: "running", Created: now - 3, Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "c1", Function: ai.Function{Name: "bash", Arguments: `{"command":"go test ./..."}`}},
		}}},
	}
	v := conversationTester(a, 1000, 800)
	v.Frame()
	v.Advance(500 * time.Millisecond)
	v.Frame()
	if v.HasText("实时输出") {
		t.Fatalf("live tool output should stream inside its matching trace row, not footer: %v", v.Texts())
	}
	if !v.HasText("go test ./...") || !v.HasText("running step alpha") {
		t.Fatalf("expected matching tool row with live output drawer open, got %v", v.Texts())
	}

	// Finish tool call and verify persisted output replaces live buffer in the same row.
	a.snap.Session.Status = "completed"
	a.snap.Tasks = nil
	a.snap.Entries = append(a.snap.Entries,
		durable.Entry{ID: 3, RunID: "r1", Status: "completed", Created: now - 2, Finished: now - 1, Message: ai.Message{Role: "tool", CallID: "c1", Content: "PASS ok 0.4s"}},
		durable.Entry{ID: 4, RunID: "r1", Status: "completed", Created: now - 1, Finished: now, Message: ai.Message{Role: "assistant", Content: "测试全部通过"}},
	)
	a.syncState()
	v.Frame()
	v.Advance(500 * time.Millisecond)
	turn := groupTurns(a.snap.Entries, "r1", "")[0]
	traceLabel := turnDurationLabelLocale(a.locale(), turn, false, time.Now())
	if err := v.Click(traceLabel); err != nil {
		t.Fatalf("click trace %q: %v", traceLabel, err)
	}
	v.Frame()
	v.Advance(500 * time.Millisecond)
	if err := v.Click("go test ./..."); err != nil {
		t.Fatalf("click tool row: %v texts=%v", err, v.Texts())
	}
	v.Frame()
	v.Advance(500 * time.Millisecond)
	if !v.HasText("PASS ok 0.4s") {
		t.Fatalf("expected persisted tool output in same drawer, got %v", v.Texts())
	}
}

func TestChronologicalTurnPartsOrder(t *testing.T) {
	now := time.Now().Unix()
	entries := []durable.Entry{
		{ID: 1, RunID: "r1", Status: "completed", Created: now - 10, Message: ai.Message{Role: "user", Content: "do work"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: now - 9, Message: ai.Message{Role: "assistant", Reasoning: "r1", Content: "note1", Calls: []ai.Call{
			{ID: "c1", Function: ai.Function{Name: "read", Arguments: `{"path":"a.go"}`}},
		}}},
		{ID: 3, RunID: "r1", Status: "completed", Created: now - 8, Message: ai.Message{Role: "tool", CallID: "c1", Content: "ok1"}},
		{ID: 4, RunID: "r1", Status: "completed", Created: now - 7, Message: ai.Message{Role: "assistant", Reasoning: "r2", Calls: []ai.Call{
			{ID: "c2", Function: ai.Function{Name: "read", Arguments: `{"path":"b.go"}`}},
		}}},
		{ID: 5, RunID: "r1", Status: "completed", Created: now - 6, Message: ai.Message{Role: "tool", CallID: "c2", Content: "ok2"}},
		{ID: 6, RunID: "r1", Status: "completed", Created: now - 5, Finished: now, Message: ai.Message{Role: "assistant", Reasoning: "r3", Content: "final answer"}},
	}
	turns := groupTurns(entries, "", "")
	if len(turns) != 1 {
		t.Fatalf("expected 1 turn, got %d", len(turns))
	}
	got := turns[0].Parts
	wantKinds := []turnPartKind{partReasoning, partNote, partTool, partReasoning, partTool, partReasoning}
	if len(got) != len(wantKinds) {
		t.Fatalf("expected %d parts, got %d: %+v", len(wantKinds), len(got), got)
	}
	for i, wk := range wantKinds {
		if got[i].Kind != wk {
			t.Fatalf("part[%d]: got kind %v, want %v", i, got[i].Kind, wk)
		}
	}
	if turns[0].Answer == nil || turns[0].Answer.Message.Content != "final answer" {
		t.Fatalf("unexpected final answer: %+v", turns[0].Answer)
	}
}

func TestReasoningRendersMarkdownAndStreamingDoesNotJitter(t *testing.T) {
	now := time.Now().Unix()
	a := &app{host: "Local", chosen: true, lang: 2, Verbose: false}
	a.snap.Session = durable.Session{ID: "s-md", Status: "running", Run: "r1", Model: "m"}
	a.snap.PartialThinking = "**定位根因**\n\n- 检查列表"
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "running", Created: now - 3, Message: ai.Message{Role: "user", Content: "为什么会抽搐"}},
	}
	v := conversationTester(a, 1000, 800)
	v.Frame()
	v.Advance(500 * time.Millisecond)
	v.Frame()
	if !v.HasText("定位根因") || !v.HasText("检查列表") {
		t.Fatalf("expected live reasoning Markdown content, got %v", v.Texts())
	}
	if v.HasText("**定位根因**") {
		t.Fatalf("live reasoning rendered raw Markdown markers instead of formatted Markdown: %v", v.Texts())
	}
	userBefore, okUser := v.Find("为什么会抽搐")
	if !okUser {
		t.Fatalf("missing user prompt: %v", v.Texts())
	}
	turn := groupTurns(a.snap.Entries, "r1", "")[0]
	traceLabel := turnDurationLabelLocale(a.locale(), turn, true, time.Now())
	traceBefore, okTrace := v.Find(traceLabel)
	if !okTrace {
		t.Fatalf("missing trace trigger %q: %v", traceLabel, v.Texts())
	}

	// Stream multiple thinking + answer chunks directly via fine-grained signals
	// without bumping a.rev: rows must never remount or shift vertically.
	revBefore := a.rev.Peek()
	for _, chunk := range []string{
		"**定位根因**\n\n- 检查列表\n- 检查 Signal",
		"**定位根因**\n\n- 检查列表\n- 检查 Signal\n- 确认稳定",
	} {
		a.thinkingSig.Set(chunk)
		v.Frame()
		v.Advance(16 * time.Millisecond)
		if userNow, _ := v.Find("为什么会抽搐"); math.Abs(float64(userNow.Y-userBefore.Y)) > 0.5 {
			t.Fatalf("user bubble jumped during thinking stream: %v -> %v", userBefore.Y, userNow.Y)
		}
		if traceNow, _ := v.Find(traceLabel); math.Abs(float64(traceNow.Y-traceBefore.Y)) > 0.5 {
			t.Fatalf("trace trigger jumped during thinking stream: %v -> %v", traceBefore.Y, traceNow.Y)
		}
	}
	for _, partial := range []string{"已修复：", "已修复：列表按 RunID 稳定挂载，", "已修复：列表按 RunID 稳定挂载，不再重挂。"} {
		a.partialSig.Set(partial)
		v.Frame()
		v.Advance(16 * time.Millisecond)
		if userNow, _ := v.Find("为什么会抽搐"); math.Abs(float64(userNow.Y-userBefore.Y)) > 0.5 {
			t.Fatalf("user bubble jumped during output stream: %v -> %v", userBefore.Y, userNow.Y)
		}
		if traceNow, _ := v.Find(traceLabel); math.Abs(float64(traceNow.Y-traceBefore.Y)) > 0.5 {
			t.Fatalf("trace trigger jumped during output stream: %v -> %v", traceBefore.Y, traceNow.Y)
		}
	}
	v.Advance(500 * time.Millisecond)
	v.Frame()
	if a.rev.Peek() != revBefore {
		t.Fatalf("streaming updated a.rev unexpectedly: %d -> %d", revBefore, a.rev.Peek())
	}
	if !v.HasText("不再重挂") {
		t.Fatalf("expected streamed final text in place, got %v", v.Texts())
	}

	// Verify persisted reasoning also renders as Markdown when completed and expanded.
	a.snap.Session.Status = "completed"
	a.snap.PartialThinking = ""
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "completed", Created: now - 5, Finished: now, Message: ai.Message{Role: "user", Content: "为什么会抽搐"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: now - 4, Finished: now, Message: ai.Message{Role: "assistant", Reasoning: "**最终思考**\n\n`RunID` 稳定了", Content: "完成"}},
	}
	a.syncState()
	v.Frame()
	v.Advance(500 * time.Millisecond)
	doneTurn := groupTurns(a.snap.Entries, "r1", "")[0]
	doneLabel := turnDurationLabelLocale(a.locale(), doneTurn, false, time.Now())
	if err := v.Click(doneLabel); err != nil {
		t.Fatalf("click done trace %q: %v texts=%v", doneLabel, err, v.Texts())
	}
	v.Frame()
	v.Advance(500 * time.Millisecond)
	if !v.HasText("最终思考") || v.HasText("**最终思考**") {
		t.Fatalf("expected persisted reasoning rendered as Markdown, got %v", v.Texts())
	}
}
