package layout_test

import (
	"testing"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/egoist/mygo/ui"
)

func TestLayoutPrimitives(t *testing.T) {
	clicked := false
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		layout.SettingsPage("Preferences", func() {
			layout.SettingsIntro("Configure workspace")
			layout.SettingsSection("General", func() {
				layout.SettingsItem(true, lucide.Folder, "Project A", "Open", "Current", false, false, func() {
					clicked = true
				})
				layout.SettingsRow(false, "Mode", "Active mode", func() {
					layout.Divider(layout.DividerProps{Orientation: layout.DividerVertical})
				})
			})
			layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Children(func() {
				layout.CardSection(true, func() { ui.Text("Section 1") })
				layout.CardSection(false, func() { ui.Text("Section 2") })
			})
			layout.EmptyState(lucide.Folder, 40, "No items", "Create one to start", layout.Item{Label: "Create"}, nil)
		})
	}, 720, 640)
	v.Frame()
	if err := v.Click("Project A"); err != nil {
		t.Fatal(err)
	}
	if !clicked {
		t.Fatal("settings item click did not run")
	}
}

func TestSidebarSectionHeaderAndSessionRow(t *testing.T) {
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		layout.SectionHeader("Projects", func() {
			action.IconButton(lucide.Plus, "Create project", action.ButtonProps{Size: action.SizeIconSM})
		})
		layout.SessionRow(layout.SessionRowProps{
			Label:   "Running chat",
			Running: true,
			HoverTrailing: func() {
				action.IconButton(lucide.Archive, "Archive", action.ButtonProps{Size: action.SizeIconSM})
				action.IconButton(lucide.MoreVertical, "More", action.ButtonProps{Size: action.SizeIconSM})
			},
		})
	}, 260, 120)
	v.Frame()
	if _, ok := v.Find("Create project"); ok {
		t.Fatal("Create project should be hidden before hover")
	}
	if _, ok := v.Find("Loading"); !ok {
		t.Fatal("running row should show loading spinner before hover")
	}
	if _, ok := v.Find("Archive"); ok {
		t.Fatal("Archive should be hidden before hover")
	}
	if err := v.Hover("Projects"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if _, ok := v.Find("Create project"); !ok {
		t.Fatal("Create project should appear on header hover")
	}
	if err := v.Hover("Running chat"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if _, ok := v.Find("Loading"); ok {
		t.Fatal("loading spinner should hide while row is hovered")
	}
	if _, ok := v.Find("Archive"); !ok {
		t.Fatal("Archive should appear on row hover")
	}
	if _, ok := v.Find("More"); !ok {
		t.Fatal("More should appear on row hover")
	}
}
