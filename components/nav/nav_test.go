package nav_test

import (
	"testing"

	"github.com/QinYangWang/brus/components/nav"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNavPrimitives(t *testing.T) {
	crumb := false
	active := ui.NewSignal(0)
	selected, closed := false, false
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		ui.Column().Style(s.Padding(12), s.Gap(10)).Children(func() {
			nav.Breadcrumb([]nav.BreadcrumbItem{
				{Label: "Home", OnClick: func() { crumb = true }},
				{Ellipsis: true},
				{Label: "Current", Current: true},
			})
			nav.Tabs(active, []string{"Tab A", "Tab B"}, nav.TabsProps{Variant: nav.TabsUnderline, Size: nav.TabsMD})
			nav.Tabs(active, []string{"Pill 1", "Pill 2"}, nav.TabsProps{Variant: nav.TabsDefault, Size: nav.TabsSM})
			nav.WorkspaceTab("Files", "Close files", "Close Files", true, func() { selected = true }, func() { closed = true })
		})
	}, 420, 260)
	v.Frame()
	for _, lbl := range []string{"Home", "Tab B", "Files", "Close files"} {
		if err := v.Click(lbl); err != nil {
			t.Fatal(lbl, err)
		}
		v.Frame()
	}
	if !crumb || active.Peek() != 1 || !selected || !closed {
		t.Fatalf("crumb=%v active=%d sel=%v closed=%v", crumb, active.Peek(), selected, closed)
	}
}
