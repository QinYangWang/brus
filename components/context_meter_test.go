package components_test

import (
	"strings"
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
				Trigger: "Context usage", Title: "上下文", UsageFormat: "已用 %d%% · 共 %s",
				System: "系统提示词", Tools: "工具定义", User: "用户消息", Notes: "系统提醒",
				Assistant: "模型回复", ToolResults: "工具结果", Available: "可用空间",
				Buffer: "自动压缩缓冲", Compact: "压缩上下文",
			},
			OnCompact: func() { compactCalls++ },
		})
	}, 600, 520)
	v.Frame()
	if err := v.Click("Context usage"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !openSig.Peek() {
		t.Fatal("context popover did not open")
	}
	used := d.Used()
	if used != 147678 {
		t.Fatalf("unexpected used sum %d", used)
	}
	for _, want := range []string{"上下文", "系统提示词", "工具定义", "用户消息", "系统提醒", "模型回复", "工具结果", "可用空间", "自动压缩缓冲", "压缩上下文", "<0.1%", "~78", "~14.1k"} {
		if !v.HasText(want) {
			t.Fatalf("missing %q in context popover: %v", want, v.Texts())
		}
	}
	summaryFound := false
	for _, txt := range v.Texts() {
		if strings.HasPrefix(txt, "已用 15% · 共 1M") {
			summaryFound = true
		}
	}
	if !summaryFound {
		t.Fatalf("summary line mismatch: %v", v.Texts())
	}
	if err := v.Click("压缩上下文"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if compactCalls != 1 || openSig.Peek() {
		t.Fatalf("compact click: calls=%d open=%v", compactCalls, openSig.Peek())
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
