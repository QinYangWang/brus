package uicatalog

import (
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/code"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func categoryIcon(cat string) *ui.SVG {
	switch cat {
	case "General":
		return lucide.Layers
	case "Data Entry":
		return lucide.Keys
	case "Data Display":
		return lucide.FileText
	case "Feedback":
		return lucide.Bell
	case "Navigation":
		return lucide.Globe
	case "Layout":
		return lucide.Side
	case "Composer":
		return lucide.SquareSlash
	case "Conversation":
		return lucide.MessageSquare
	case "Agent":
		return lucide.Users
	default:
		return lucide.Heart
	}
}

func NativeIndex() {
	all := All()
	chosen := ui.NewSignal(all[0].Slug)
	search := ui.NewSignal("")
	mode := ui.NewSignal(theme.System)
	showSidebar := ui.NewSignal(true)
	ui.Watch(mode.Get, func(m, _ int) { theme.Apply(m) })

	sidebarW := func() float32 { return min(float32(260), max(float32(210), ui.Current().Size().Get().Width*0.24)) }
	layout.SidebarShell(
		sidebarW,
		showSidebar.Get,
		func() {
			display.Icon(lucide.Sparkles, 16)
			ui.Text("Brus UI").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.Grow(1))
			action.IconButton(lucide.Side, "Collapse sidebar").OnClick(func() { showSidebar.Set(false) })
		},
		func() {
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(8), s.Gap(8)).Children(func() {
				field.SearchInput(search, "Search components", field.InputProps{Size: field.InputMD, Placeholder: "Filter components…"})
				layout.ScrollArea().Children(func() {
					ui.Dynamic(func() {
						curSlug := chosen.Get()
						q := strings.ToLower(strings.TrimSpace(search.Get()))
						for _, cat := range Categories() {
							cat := cat
							var items []Demo
							for _, d := range all {
								if d.Category == cat && (q == "" || strings.Contains(strings.ToLower(d.Name+" "+d.Summary), q)) {
									items = append(items, d)
								}
							}
							if len(items) == 0 {
								continue
							}
							layout.SectionHeader(cat, nil)
							for _, d := range items {
								d := d
								layout.NavItem(layout.Item{
									Icon:     categoryIcon(cat),
									Label:    d.Name,
									Selected: curSlug == d.Slug,
								}, func() { chosen.Set(d.Slug) }).Key(d.Slug)
							}
						}
					})
				})
				layout.Divider()
				action.SegmentedControl(mode, []string{"System", "Light", "Dark"}, []*ui.SVG{lucide.Monitor, lucide.Sun, lucide.Moon})
			})
		},
		func() {
			ui.Show(func() bool { return !showSidebar.Get() }, func() {
				action.IconButton(lucide.Side, "Expand sidebar").OnClick(func() { showSidebar.Set(true) })
			})
			display.Heading(func() string {
				if d, ok := BySlug(chosen.Get()); ok {
					return d.Name
				}
				return "Components"
			}(), display.HeadingProps{Size: display.Heading6})
			ui.Spacer()
		},
		func() {
			layout.ContentPanel().Children(func() {
				layout.ScrollArea().Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820), s.AlignSelf(s.Center), s.Padding(24), s.Gap(20)).Children(func() {
						ui.Dynamic(func() {
							if d, ok := BySlug(chosen.Get()); ok {
								d.Render()
								code.CodeBlock(d.Code, code.CodeBlockProps{Filename: d.Slug + ".go", Language: "go"})
							}
						})
					})
				})
			})
		},
		nil,
	)
}
