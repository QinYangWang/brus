package desktop

import (
	"strings"
	"testing"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestSummaryAndRightSidebar(t *testing.T) {
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Title: "Notion API 式样展示", Workspace: "demo", Model: "test-model", Status: "completed"},
			Change:  &durable.Change{Path: "README.md", Original: "a\nb\n", Proposed: "a\nc\nd\n"},
			Entries: []durable.Entry{
				{Message: ai.Message{Role: "user", Content: "--- 附件 \"notes.txt\" ---\n正文内容\n--- 附件结束 ---\n\n看看 https://example.com/spec"}},
				{Message: ai.Message{Role: "assistant", Content: "**可以**，最接近的方式是嵌入。"}},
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
	for _, want := range []string{"摘要", "更改", "notes.txt", "https://example.com/spec", "会话信息"} {
		if !v.HasText(want) {
			t.Fatalf("summary missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click("右侧边栏"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.summaryOpen || !a.sideOpen {
		t.Fatal("right sidebar should close summary")
	}
	for _, want := range []string{"新标签页", "搜索文件或输入 URL", "打开", "侧边聊天", "变更", "文件"} {
		if !v.HasText(want) {
			t.Fatalf("right sidebar home missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click("侧边聊天"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideOpen {
		t.Fatal("side chat card should close right sidebar and return to chat")
	}
	if err := v.Click("右侧边栏"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("变更"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if canonicalSideTab(a.sideTab) != "changes" || !v.HasText("README.md") {
		t.Fatal("change tab did not open", a.sideTab, v.Texts())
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
	// Tab starts with text, no leading plus icon label inside it.
	// Close icon has tooltip and icon-only content; check its rect is right of tab text.
	tabRect, ok := v.Find("新标签页")
	if !ok || tabRect.X < 20 {
		t.Fatalf("tab text missing: %+v", tabRect)
	}

	if err := v.Click("新建标签"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if len(a.sideTabs) != 2 || a.sideTab != "新标签页 2" {
		t.Fatalf("new tab failed: tabs=%v active=%q", a.sideTabs, a.sideTab)
	}
	v.Frame()
	// Close the active second tab via its inside-tab close button.
	if err := v.Click("关闭标签:1"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if len(a.sideTabs) != 1 || a.sideTab != "新标签页" || !a.sideOpen {
		t.Fatalf("close second tab failed: tabs=%v active=%q open=%v", a.sideTabs, a.sideTab, a.sideOpen)
	}
	// Closing the last tab closes the right sidebar pane.
	if err := v.Click("关闭标签:0"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideOpen || len(a.sideTabs) != 0 {
		t.Fatalf("closing last tab should close sidebar: tabs=%v open=%v", a.sideTabs, a.sideOpen)
	}
}
