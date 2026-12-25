package desktop

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/ai"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestSummaryAndRightSidebar(t *testing.T) {
	closedTerms := 0
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}},
		newTerminal: func(dir string) (*dcomp.TerminalSession, error) {
			return dcomp.NewMockTerminalSession("zsh", dir, "mock terminal", func() {
				closedTerms++
			}), nil
		},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Title: "Notion API 式样展示", Workspace: "demo", Model: "test-model", Status: "completed"},
			Change:  &durable.Change{Path: "README.md", Original: "a\nb\n", Proposed: "a\nc\nd\n"},
			Usage:   ai.Usage{Input: 12400, Output: 1850},
			Entries: []durable.Entry{
				{Message: ai.Message{Role: "user", Content: "--- 附件 \"notes.txt\" ---\n正文内容\n--- 附件结束 ---\n\n看看 https://example.com/spec"}},
				{Message: ai.Message{Role: "assistant", Content: "**可以**，最接近的方式是嵌入。"}},
			},
			Tasks: []durable.Task{
				{ID: "t1", Kind: "tool", State: "done", Path: "desktop/summary.go"},
			},
		},
	}
	v := ui.NewTester(a.view, 1400, 900)
	v.Frame()
	for _, gone := range []string{"返回", "前进", "刷新", "运行详情"} {
		if _, ok := v.Find(gone); ok {
			t.Fatalf("top bar button %q should be removed: %v", gone, v.Texts())
		}
	}
	if err := v.Click("摘要"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	for _, want := range []string{"摘要", "概览", "审查", "文件", "终端", "输出内容", "来源", "notes.txt", "https://example.com/spec", "任务", "desktop/summary.go", "14.2k"} {
		if !v.HasText(want) {
			t.Fatalf("summary missing %q: %v", want, v.Texts())
		}
	}
	if v.HasText("子代理") || v.HasText("暂无子代理") {
		t.Fatalf("empty subagent section should stay hidden: %v", v.Texts())
	}
	// Child-linked delegate tasks live in Subagents, never duplicated in Tasks.
	a.sessions = []durable.Session{{ID: "sub1", Parent: "s1", Title: "Child · 排查重试", Status: "completed"}}
	a.snap.Tasks = append(a.snap.Tasks, durable.Task{ID: "t-sub", Kind: "tool", State: "done", Child: "sub1", Path: "delegate-hidden.txt"})
	a.toggleSummary() // close summary to also check mutual exclusion below
	a.summaryOpen = true
	a.bump()
	v.Frame()
	if !v.HasText("子代理") || !v.HasText("排查重试") {
		t.Fatalf("expected subagent section after children appear: %v", v.Texts())
	}
	if v.HasText("delegate-hidden.txt") {
		t.Fatalf("delegate child task must not be duplicated in Tasks: %v", v.Texts())
	}
	// Switch back to plain Tasks state for the right-sidebar toggle step below.
	a.sessions = nil
	a.snap.Tasks = []durable.Task{{ID: "t1", Kind: "tool", State: "done", Path: "desktop/summary.go"}}
	a.bump()
	v.Frame()
	if err := v.Click("右侧边栏"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.summaryOpen || !a.sideOpen {
		t.Fatal("right sidebar should close summary")
	}
	for _, want := range []string{"新标签页", "搜索文件或输入 URL", "打开", "文件与变更", "终端"} {
		if !v.HasText(want) {
			t.Fatalf("right sidebar home missing %q: %v", want, v.Texts())
		}
	}
	for _, gone := range []string{"侧边聊天", "运行详情"} {
		if v.HasText(gone) {
			t.Fatalf("right sidebar home should no longer show %q: %v", gone, v.Texts())
		}
	}
	if err := v.Click("终端"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if canonicalSideTab(a.sideTab) != "terminal" || !v.HasText("zsh") {
		t.Fatalf("terminal tab did not open: tab=%q texts=%v", a.sideTab, v.Texts())
	}
	a.openSideTab("new")
	a.bump()
	v.Frame()
	if err := v.Click("文件与变更"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if canonicalSideTab(a.sideTab) != "files" || !v.HasText("README.md") {
		t.Fatal("unified files & changes tab did not open", a.sideTab, v.Texts())
	}
	// Switching to file list shows both the pending change and task/attachment files.
	if err := v.Click("文件列表"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	for _, want := range []string{"README.md", "desktop/summary.go", "notes.txt"} {
		if !v.HasText(want) {
			t.Fatalf("unified file list missing %q: %v", want, v.Texts())
		}
	}
	// Closing the terminal tab releases the terminal session.
	a.closeSideTabAt(0) // "new"
	for i, tab := range a.sideTabs {
		if canonicalSideTab(tab) == "terminal" {
			a.closeSideTabAt(i)
			break
		}
	}
	if closedTerms != 1 {
		t.Fatalf("expected closing terminal tab to close session once, got %d", closedTerms)
	}
	src := promptSources(a.snap.Entries)
	if len(src) != 2 || !strings.Contains(src[0].name, "http") {
		t.Fatalf("unexpected prompt sources: %+v", src)
	}
}

func TestSummaryToggleMutualExclusion(t *testing.T) {
	a := &app{host: "Local", sideOpen: true}
	a.toggleSummary()
	if !a.summaryOpen || a.sideOpen {
		t.Fatal(a.summaryOpen, a.sideOpen)
	}
	a.toggleSide()
	if a.summaryOpen || !a.sideOpen {
		t.Fatal(a.summaryOpen, a.sideOpen)
	}
}

func TestSummarySubagentsOverflowAndToggle(t *testing.T) {
	a := &app{summaryOpen: true}
	a.init()
	a.snap.Session = durable.Session{ID: "s1", Status: "completed"}
	for i := 0; i < 8; i++ {
		a.sessions = append(a.sessions, durable.Session{
			ID: fmt.Sprintf("sub%d", i), Parent: "s1",
			Title: fmt.Sprintf("独立子任务编号%d", i), Status: "completed",
		})
	}
	v := ui.NewTester(a.summaryPanel, 336, 900)
	v.Frame()
	if !v.HasText("子代理") || !v.HasText("独立子任务编号5") {
		t.Fatalf("subagent section should show first six rows: %v", v.Texts())
	}
	if v.HasText("独立子任务编号6") || v.HasText("独立子任务编号7") {
		t.Fatalf("rows beyond six should start collapsed: %v", v.Texts())
	}
	if err := v.Click("查看全部 8 个子代理"); err != nil {
		t.Fatalf("show-all button missing: %v texts=%v", err, v.Texts())
	}
	v.Frame()
	if !v.HasText("独立子任务编号7") || !v.HasText("收起子代理列表") {
		t.Fatalf("show-all should reveal remaining subagents: %v", v.Texts())
	}
	if err := v.Click("收起子代理列表"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if v.HasText("独立子任务编号7") {
		t.Fatal("collapse should hide rows beyond six again")
	}
}

func TestRightSidebarTabBar(t *testing.T) {
	a := &app{host: "Local", sideOpen: true}
	a.init()
	v := ui.NewTester(func() { a.sidePanel(func() float32 { return 560 }) }, 560, 820)
	v.Frame()
	if _, ok := v.Find("刷新右侧栏"); ok {
		t.Fatal("refresh button must be removed from side tab bar")
	}
	if _, ok := v.Find("关闭标签"); ok {
		t.Fatal("close button should be attached to its tab label, not standalone")
	}
	tabRect, ok := v.Find("新标签页")
	if !ok || tabRect.X < 20 {
		t.Fatalf("tab text missing: %+v", tabRect)
	}

	if err := v.Click("新建标签"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if len(a.sideTabs) != 2 || canonicalSideTab(a.sideTab) != "new:2" {
		t.Fatalf("new tab failed: tabs=%v active=%q", a.sideTabs, a.sideTab)
	}
	v.Frame()
	if err := v.Click("关闭标签:1"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if len(a.sideTabs) != 1 || canonicalSideTab(a.sideTab) != "new" || !a.sideOpen {
		t.Fatalf("close second tab failed: tabs=%v active=%q open=%v", a.sideTabs, a.sideTab, a.sideOpen)
	}
	if err := v.Click("关闭标签:0"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideOpen || len(a.sideTabs) != 0 {
		t.Fatalf("closing last tab should close sidebar: tabs=%v open=%v", a.sideTabs, a.sideOpen)
	}
}
