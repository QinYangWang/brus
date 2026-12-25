package components_test

import (
	"testing"

	dcomp "github.com/QinYangWang/brus/desktop/components"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSubagentRow(t *testing.T) {
	open := ui.NewSignal(false)
	opened := 0
	fn := func() {
		ui.Column().Style(s.Padding(20)).Children(func() {
			dcomp.SubagentRow(dcomp.SubagentRowProps{
				Title:         "排查 SSE 断连",
				FullTitle:     "排查 SSE 断连的完整提示",
				StatusLabel:   "运行中",
				Meta:          "12s",
				StatusColor:   s.Palette.Accent,
				Output:        "子代理最终报告：重试间隔正常",
				Open:          open,
				ExpandLabel:   "展开子代理结果",
				CollapseLabel: "收起子代理结果",
				CanOpen:       true,
				OnOpen:        func() { opened++ },
			})
		})
	}
	v := ui.NewTester(fn, 700, 400)
	v.Frame()
	for _, want := range []string{"运行中", "排查 SSE 断连", "12s"} {
		if !v.HasText(want) {
			t.Fatalf("row missing %q: %v", want, v.Texts())
		}
	}
	if v.HasText("重试间隔正常") {
		t.Fatal("output should be collapsed initially")
	}
	if err := v.Click("排查 SSE 断连"); err != nil {
		t.Fatal(err)
	}
	if opened != 1 {
		t.Fatalf("OnOpen count = %d, want 1", opened)
	}
	if err := v.Click("展开子代理结果"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !open.Peek() || !v.HasText("重试间隔正常") {
		t.Fatalf("expected expanded output: open=%v texts=%v", open.Peek(), v.Texts())
	}
	if err := v.Click("收起子代理结果"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if open.Peek() || v.HasText("重试间隔正常") {
		t.Fatal("expected output collapsed after second click")
	}

	// Without an Open signal, no expand toggle renders.
	v2 := ui.NewTester(func() {
		ui.Column().Style(s.Padding(20)).Children(func() {
			dcomp.SubagentRow(dcomp.SubagentRowProps{Title: "子任务", Meta: "3s", StatusColor: s.Palette.TextMuted})
		})
	}, 500, 200)
	v2.Frame()
	for _, b := range v2.Texts() {
		if b == "展开子代理结果" {
			t.Fatal("unexpected expand label without Open signal")
		}
	}
}

func TestSubagentRunningBar(t *testing.T) {
	open := ui.NewSignal(false)
	selected := ""
	revSig := ui.NewSignal(0)
	label := "1 个子代理运行中"
	items := []dcomp.SubagentRunningBarItem{{ChildID: "ch1", Title: "排查缓存", Meta: "12s"}}
	fn := func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(func() {
			dcomp.SubagentRunningBar(dcomp.SubagentRunningBarProps{
				Label: func() string { _ = revSig.Get(); return label },
				Hint:  "运行中的子代理",
				Open:  open,
				Items: func() []dcomp.SubagentRunningBarItem { _ = revSig.Get(); return items },
				OnSelect: func(id string) {
					selected = id
					open.Set(false)
				},
			})
		})
	}
	v := ui.NewTester(fn, 800, 600)
	v.Frame()
	if v.HasText("排查缓存") {
		t.Fatal("running list should start closed")
	}
	barRect, ok := v.Find("1 个子代理运行中")
	if !ok || barRect.W < 750 || barRect.X != 20 {
		t.Fatalf("running bar must span full composer width aligned left, got %+v ok=%v", barRect, ok)
	}
	if err := v.Click("1 个子代理运行中"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !open.Peek() || !v.HasText("排查缓存") {
		t.Fatalf("running popover did not open: open=%v texts=%v", open.Peek(), v.Texts())
	}

	// Updating items/label while open keeps the same popover open and refreshes rows.
	label = "2 个子代理运行中"
	items = append(items, dcomp.SubagentRunningBarItem{ChildID: "ch2", Title: "新增测试", Meta: "3s"})
	revSig.Set(1)
	v.Frame()
	if !open.Peek() || !v.HasText("2 个子代理运行中") || !v.HasText("新增测试") {
		t.Fatalf("popover must stay open and refresh rows on data change: open=%v texts=%v", open.Peek(), v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if open.Peek() || v.HasText("排查缓存") {
		t.Fatal("Escape should close running popover")
	}

	if err := v.Click("2 个子代理运行中"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("排查缓存"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if selected != "ch1" || open.Peek() {
		t.Fatalf("selecting bar item: selected=%q open=%v", selected, open.Peek())
	}
}

func TestSubagentStatusBar(t *testing.T) {
	back := 0
	fn := func() {
		ui.Column().Style(s.Padding(10)).Children(func() {
			dcomp.SubagentStatusBar(dcomp.SubagentStatusBarProps{
				StatusLabel: "已完成", Elapsed: "12s", Model: "gpt-4.1",
				BackLabel: "返回主会话", EscLabel: "Esc", ShowEsc: true,
				OnBack: func() { back++ },
			})
		})
	}
	v := ui.NewTester(fn, 700, 200)
	v.Frame()
	for _, want := range []string{"已完成", "12s", "gpt-4.1", "返回主会话", "Esc"} {
		if !v.HasText(want) {
			t.Fatalf("status bar missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click("返回主会话"); err != nil {
		t.Fatal(err)
	}
	if back != 1 {
		t.Fatalf("OnBack calls = %d", back)
	}

	v2 := ui.NewTester(func() {
		ui.Column().Style(s.Padding(10)).Children(func() {
			dcomp.SubagentStatusBar(dcomp.SubagentStatusBarProps{
				StatusLabel: "运行中", BackLabel: "返回主会话", EscLabel: "Esc", ShowEsc: false,
			})
		})
	}, 700, 200)
	v2.Frame()
	if v2.HasExactText("Esc") {
		t.Fatal("Esc keycap should be hidden when ShowEsc is false")
	}
}
