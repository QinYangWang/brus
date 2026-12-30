package components_test

import (
	"testing"

	"github.com/QinYangWang/brus/components"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSubagentRow(t *testing.T) {
	open := ui.NewSignal(false)
	opened := 0
	fn := func() {
		ui.Column().Style(s.Padding(20)).Children(func() {
			components.SubagentRow(components.SubagentRowProps{
				Title:         "Debug SSE disconnects",
				FullTitle:     "Full prompt for debugging SSE disconnects",
				StatusLabel:   "Running",
				Meta:          "12s",
				StatusColor:   s.Palette.Accent,
				Output:        "Subagent final report: retry interval normal",
				Open:          open,
				ExpandLabel:   "Expand subagent result",
				CollapseLabel: "Collapse subagent result",
				CanOpen:       true,
				OnOpen:        func() { opened++ },
			})
		})
	}
	v := ui.NewTester(fn, 700, 400)
	v.Frame()
	for _, want := range []string{"Running", "Debug SSE disconnects", "12s"} {
		if !v.HasText(want) {
			t.Fatalf("row missing %q: %v", want, v.Texts())
		}
	}
	if v.HasText("retry interval normal") {
		t.Fatal("output should be collapsed initially")
	}
	if err := v.Click("Debug SSE disconnects"); err != nil {
		t.Fatal(err)
	}
	if opened != 1 {
		t.Fatalf("OnOpen count = %d, want 1", opened)
	}
	if err := v.Click("Expand subagent result"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !open.Peek() || !v.HasText("retry interval normal") {
		t.Fatalf("expected expanded output: open=%v texts=%v", open.Peek(), v.Texts())
	}
	if err := v.Click("Collapse subagent result"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if open.Peek() || v.HasText("retry interval normal") {
		t.Fatal("expected output collapsed after second click")
	}

	// Without an Open signal, no expand toggle renders.
	v2 := ui.NewTester(func() {
		ui.Column().Style(s.Padding(20)).Children(func() {
			components.SubagentRow(components.SubagentRowProps{Title: "Subtask", Meta: "3s", StatusColor: s.Palette.TextMuted})
		})
	}, 500, 200)
	v2.Frame()
	for _, b := range v2.Texts() {
		if b == "Expand subagent result" {
			t.Fatal("unexpected expand label without Open signal")
		}
	}
}

func TestSubagentRunningBar(t *testing.T) {
	open := ui.NewSignal(false)
	selected := ""
	revSig := ui.NewSignal(0)
	label := "1 subagent running"
	items := []components.SubagentRunningBarItem{{ChildID: "ch1", Title: "Check cache", Meta: "12s"}}
	fn := func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(func() {
			components.SubagentRunningBar(components.SubagentRunningBarProps{
				Label: func() string { _ = revSig.Get(); return label },
				Hint:  "Running subagents",
				Open:  open,
				Items: func() []components.SubagentRunningBarItem { _ = revSig.Get(); return items },
				OnSelect: func(id string) {
					selected = id
					open.Set(false)
				},
			})
		})
	}
	v := ui.NewTester(fn, 800, 600)
	v.Frame()
	if v.HasText("Check cache") {
		t.Fatal("running list should start closed")
	}
	barRect, ok := v.Find("1 subagent running")
	if !ok || barRect.W < 750 || barRect.X != 20 {
		t.Fatalf("running bar must span full composer width aligned left, got %+v ok=%v", barRect, ok)
	}
	if err := v.Click("1 subagent running"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !open.Peek() || !v.HasText("Check cache") {
		t.Fatalf("running popover did not open: open=%v texts=%v", open.Peek(), v.Texts())
	}

	// Updating items/label while open keeps the same popover open and refreshes rows.
	label = "2 subagents running"
	items = append(items, components.SubagentRunningBarItem{ChildID: "ch2", Title: "Added test", Meta: "3s"})
	revSig.Set(1)
	v.Frame()
	if !open.Peek() || !v.HasText("2 subagents running") || !v.HasText("Added test") {
		t.Fatalf("popover must stay open and refresh rows on data change: open=%v texts=%v", open.Peek(), v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if open.Peek() || v.HasText("Check cache") {
		t.Fatal("Escape should close running popover")
	}

	if err := v.Click("2 subagents running"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Check cache"); err != nil {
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
			components.SubagentStatusBar(components.SubagentStatusBarProps{
				StatusLabel: "Completed", Elapsed: "12s", Model: "gpt-4.1",
				BackLabel: "Back to main session", EscLabel: "Esc", ShowEsc: true,
				OnBack: func() { back++ },
			})
		})
	}
	v := ui.NewTester(fn, 700, 200)
	v.Frame()
	for _, want := range []string{"Completed", "12s", "gpt-4.1", "Back to main session", "Esc"} {
		if !v.HasText(want) {
			t.Fatalf("status bar missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click("Back to main session"); err != nil {
		t.Fatal(err)
	}
	if back != 1 {
		t.Fatalf("OnBack calls = %d", back)
	}

	v2 := ui.NewTester(func() {
		ui.Column().Style(s.Padding(10)).Children(func() {
			components.SubagentStatusBar(components.SubagentStatusBarProps{
				StatusLabel: "Running", BackLabel: "Back to main session", EscLabel: "Esc", ShowEsc: false,
			})
		})
	}, 700, 200)
	v2.Frame()
	if v2.HasExactText("Esc") {
		t.Fatal("Esc keycap should be hidden when ShowEsc is false")
	}
}
