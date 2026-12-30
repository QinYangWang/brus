package components_test

import (
	"testing"

	"github.com/QinYangWang/brus/components"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestLedgerHeaderAndRows(t *testing.T) {
	open := ui.NewSignal(true)
	clicks := 0
	v := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12)).Children(func() {
			components.LedgerHeader(components.LedgerHeaderProps{Title: "Subagents", Hint: "8", Open: open})
			components.LedgerCard(func() {
				components.LedgerRow(components.LedgerRowProps{
					Label: "Input", Hint: "in", Value: "18.4k", Meta: "87%",
					ShowBar: true, BarRatio: 0.87, BarColor: s.Palette.Warning,
					OnClick: func() { clicks++ },
				})
				components.LedgerRow(components.LedgerRowProps{
					Label: "Output", Value: "2.1k", Meta: "13%", Divider: true, Chevron: true,
					OnClick: func() { clicks += 10 },
				})
			})
		})
	}, 400, 400)
	v.Frame()
	for _, want := range []string{"Subagents", "8", "Input", "18.4k", "87%", "Output", "2.1k", "13%"} {
		if !v.HasText(want) {
			t.Fatalf("ledger missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click("Input"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatalf("row click count = %d, want 1", clicks)
	}
	if err := v.Click("Subagents"); err != nil {
		t.Fatal(err)
	}
	if open.Peek() {
		t.Fatal("header click should toggle Open signal")
	}
}

func TestContextUsageHeader(t *testing.T) {
	exports := 0
	v := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12)).Children(func() {
			components.ContextUsageHeader(components.ContextUsageHeaderProps{
				TotalText: "20.6k", UnitText: "Tokens", CostText: "$0.0010", StatusText: "Completed",
				InputLegend: "Input 18.4k", OutputLegend: "Output 2.1k", InputRatio: 0.89,
				ExportLabel: "Export Markdown", OnExport: func() { exports++ },
			})
		})
	}, 360, 300)
	v.Frame()
	for _, want := range []string{"20.6k", "Tokens", "$0.0010", "Completed", "Input 18.4k", "Output 2.1k"} {
		if !v.HasText(want) {
			t.Fatalf("usage header missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click("Export Markdown"); err != nil {
		t.Fatal(err)
	}
	if exports != 1 {
		t.Fatalf("export count = %d", exports)
	}
}
