package components_test

import (
	"testing"

	"github.com/QinYangWang/brus/components"
	"github.com/egoist/mygo/ui"
)

func TestContextMeterPopoverContentAndCompactAction(t *testing.T) {
	openSig := ui.NewSignal(false)
	compactCalls := 0
	d := components.ContextBreakdown{
		Window: 1_000_000, System: 3300, Tools: 14100, User: 78,
		Notes: 1500, Assistant: 35300, ToolResults: 93400, Buffer: 150000,
	}
	v := ui.NewTester(func() {
		components.ContextMeter(components.ContextMeterProps{
			Open: openSig, Data: d,
			Labels: components.ContextMeterLabels{
				Trigger: "Context usage", Title: "上下文", WindowTitle: "上下文窗口",
				System: "系统提示词", Tools: "工具定义", User: "用户消息", Notes: "系统提醒",
				Assistant: "模型回复", ToolResults: "工具结果", Available: "可用空间",
				Buffer: "自动压缩缓冲", Compact: "压缩上下文",
			},
			OnCompact: func() { compactCalls++ },
		})
	}, 600, 620)
	v.Frame()
	if err := v.Click("Context usage"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !openSig.Peek() {
		t.Fatal("context popover did not open")
	}
	if used := d.Used(); used != 147678 {
		t.Fatalf("unexpected used sum %d", used)
	}
	// AgentLimitsCard: header readout + segmented bar + compact footer first;
	// per-bucket breakdown is revealed by toggling the header.
	for _, want := range []string{"上下文窗口", "147.7k / 1M", "(15%)", "压缩上下文"} {
		if !v.HasText(want) {
			t.Fatalf("missing %q in collapsed context card: %v", want, v.Texts())
		}
	}
	if v.HasText("系统提示词") {
		t.Fatalf("breakdown should start collapsed: %v", v.Texts())
	}

	if err := v.Click("上下文窗口"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	for _, want := range []string{"系统提示词", "工具定义", "用户消息", "系统提醒", "模型回复", "工具结果", "可用空间", "自动压缩缓冲", "<0.1%", "78", "14.1k", "0.3%"} {
		if !v.HasText(want) {
			t.Fatalf("missing %q in expanded context card: %v", want, v.Texts())
		}
	}

	if err := v.Click("上下文窗口"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if v.HasText("系统提示词") {
		t.Fatalf("breakdown did not collapse on second header click: %v", v.Texts())
	}

	if err := v.Click("压缩上下文"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if compactCalls != 1 || openSig.Peek() {
		t.Fatalf("compact click: calls=%d open=%v", compactCalls, openSig.Peek())
	}
}

func TestContextMeterPlanLimitsSection(t *testing.T) {
	open := ui.NewSignal(true)
	v := ui.NewTester(func() {
		components.ContextMeter(components.ContextMeterProps{
			Open: open, DefaultExpanded: true,
			Data: components.ContextBreakdown{Window: 1_000_000, User: 820_000},
			Plan: "Max (5x)",
			Labels: components.ContextMeterLabels{
				WindowTitle: "Context window", PlanTitle: "Plan usage limits",
			},
			Limits: []components.ContextUsageLimit{
				{Label: "5-hour limit", Used: 0.38, Resets: "Resets in 2 hr 46 min"},
				{Label: "Weekly · all models", Used: 0.03, Resets: "Resets Tue 3:00 PM"},
			},
			OnCompact: func() {},
		})
	}, 640, 900)
	for range 4 {
		v.Frame()
	}
	for _, want := range []string{"Context window", "Plan usage limits · Max (5x)", "5-hour limit", "Resets in 2 hr 46 min", "38%", "Weekly · all models", "3%", "User messages"} {
		if !v.HasText(want) {
			t.Fatalf("missing %q in plan limits card: %v", want, v.Texts())
		}
	}
}

func TestModelPickerRecentProviderFlyoutAndBottomSearch(t *testing.T) {
	model := ui.NewSignal("a1")
	effort := ui.NewSignal("high")
	st := &components.PromptState{}
	v := ui.NewTester(func() {
		components.PromptInput(ui.NewSignal(""), components.PromptOptions{
			Label: "Message", State: st,
			Models: []components.PromptModel{
				{Value: "a1", Label: "Alpha 1", Provider: "Alpha", Subtitle: "Alpha 订阅"},
				{Value: "a2", Label: "Alpha 2", Provider: "Alpha", Subtitle: "Alpha 订阅"},
				{Value: "b1", Label: "Beta 1", Provider: "Beta", Subtitle: "Beta 订阅"},
			},
			RecentModels: []string{"b1"},
			ModelFunc:    model.Get, OnModel: model.Set,
			EffortFunc: effort.Get, OnEffort: effort.Set,
			PickerText: &components.ModelPickerText{
				RecentGroup: "最近使用", SwitchProviderLabel: "切换供应商",
				EffortMenuDescription: "更深入思考，适合复杂任务，Token 消耗更高",
				SearchPlaceholder:     "搜索模型", SearchLabel: "搜索模型",
			},
		})
	}, 720, 560)
	v.Frame()
	v.Click("Select model and reasoning effort")
	v.Frame()
	if !v.HasText("最近使用") || !v.HasText("Alpha 订阅") || !v.HasText("切换供应商") || !v.HasText("搜索模型") {
		t.Fatalf("model menu sections missing: %v", v.Texts())
	}
	if err := v.Click("切换供应商"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !st.ProviderMenu.Peek() {
		t.Fatal("provider flyout did not open")
	}
	// Two Beta 1 rows exist? No — click Beta row in flyout by label "Beta".
	if err := v.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if model.Peek() != "b1" || st.Open.Peek() {
		t.Fatalf("provider pick: model=%q open=%v", model.Peek(), st.Open.Peek())
	}
}
