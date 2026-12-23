package overlay_test

import (
	"testing"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestOverlayPrimitives(t *testing.T) {
	cmdOpen := ui.NewSignal(false)
	cmdQuery := ui.NewSignal("")
	inlineQuery := ui.NewSignal("")
	popOpen := ui.NewSignal(false)
	inlineRan, modalRan := false, false

	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		ui.Column().Style(s.Padding(16), s.Gap(10)).Children(func() {
			overlay.Command(inlineQuery, overlay.CommandProps{
				Placeholder: "Filter commands…",
				Group:       "Quick",
				Rows:        []overlay.CommandOption{{Title: "Inline action", Icon: lucide.Terminal, Run: func() { inlineRan = true }}},
			})
			action.Button("Open Palette", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { cmdOpen.Set(true) })
			anchor := action.Button("Open Popover", action.ButtonProps{Variant: action.Secondary})
			anchor.OnClick(func() { popOpen.Set(!popOpen.Peek()) })
			overlay.Popover(anchor, popOpen, func(panel ui.Element) {
				overlay.MenuItem("Pop item", "p1")
			})
			overlay.MenuButton("Menu", func(m *ui.Menu) { m.Item("Item 1") })
			overlay.Tooltip(action.IconButton(lucide.Plus, "Add"), "Add item", "⌘", "N")
			overlay.ContextMenu(ui.Text("Right click"), func(m *ui.Menu) { m.Item("Inspect") })
		})
		overlay.CommandDialog(cmdOpen, cmdQuery, overlay.CommandProps{
			Title: "Commands", Group: "Actions", Placeholder: "Search…", Confirm: "Run", Dismiss: "Close",
			Rows: []overlay.CommandOption{{Title: "Modal action", Icon: lucide.Terminal, Run: func() { modalRan = true }}},
		})
	}, 640, 560)
	v.Frame()

	if err := v.Click("Inline action"); err != nil {
		t.Fatal(err)
	}
	if !inlineRan {
		t.Fatal("inline command did not run")
	}
	if err := v.Click("Open Palette"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Modal action"); err != nil {
		t.Fatal(err)
	}
	if cmdOpen.Peek() || !modalRan {
		t.Fatal("modal command did not run and close")
	}
	if err := v.Click("Open Popover"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("Pop item") {
		t.Fatal("popover did not open")
	}
}
