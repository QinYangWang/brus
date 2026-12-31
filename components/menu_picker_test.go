package components_test

import (
	"testing"

	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/lucide"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func menuButtonByName(infos []ui.AccessInfo, name string) (ui.AccessInfo, bool) {
	for _, info := range infos {
		if info.Role == ui.RoleMenuButton && info.Name == name {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

func TestMenuPickerSearchPickAndActions(t *testing.T) {
	st := &components.MenuPickerState{}
	picked := ""
	ran := 0
	items := []components.MenuPickerItem{
		{Value: "alpha", Label: "alpha", Checked: true},
		{Value: "beta", Label: "beta"},
		{Value: "gamma", Label: "gamma"},
	}
	view := func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(40)).Children(func() {
			components.MenuPicker(components.MenuPickerProps{
				LabelFunc: func() string { return "alpha" },
				Icon:      lucide.Folder,
				ItemIcon:  lucide.Folder,
				State:     st,
				ItemsFunc: func() []components.MenuPickerItem { return items },
				OnPick:    func(v string) { picked = v },
				ActionsFunc: func() []components.MenuPickerAction {
					return []components.MenuPickerAction{{Label: "New item", Icon: lucide.Plus, Run: func() { ran++ }}}
				},
				Text: components.MenuPickerText{SearchPlaceholder: "Search groups", SearchLabel: "Search groups", Empty: "No matching groups"},
			})
			ui.Box().Style(s.Grow(1)).Children(func() {})
		})
	}
	v := ui.NewTester(view, 640, 520)
	v.Frame()

	trig, ok := menuButtonByName(v.AccessAll(), "alpha")
	if !ok {
		t.Fatal("menu trigger missing")
	}
	v.ClickAt(ui.Point{X: trig.Bounds.X + 10, Y: trig.Bounds.Y + trig.Bounds.H/2})
	v.Frame()
	if !st.Open.Peek() {
		t.Fatal("menu did not open")
	}
	if !v.HasText("New item") {
		t.Fatalf("action row missing: %v", v.Texts())
	}

	v.Type("bet")
	v.Frame()
	hasGamma, hasBeta := false, false
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleListItem {
			if info.Name == "gamma" {
				hasGamma = true
			}
			if info.Name == "beta" {
				hasBeta = true
			}
		}
	}
	if hasGamma || !hasBeta {
		t.Fatalf("filtering failed (beta=%v gamma=%v): %v", hasBeta, hasGamma, v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if picked != "beta" || st.Open.Peek() {
		t.Fatalf("pick = %q open=%v", picked, st.Open.Peek())
	}

	trig, _ = menuButtonByName(v.AccessAll(), "alpha")
	v.ClickAt(ui.Point{X: trig.Bounds.X + 10, Y: trig.Bounds.Y + trig.Bounds.H/2})
	v.Frame()
	if err := v.Click("New item"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if ran != 1 || st.Open.Peek() {
		t.Fatalf("action ran=%d open=%v", ran, st.Open.Peek())
	}
}
