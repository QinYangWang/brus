// Package nav provides breadcrumbs, tabs, title tabs, and closable workspace tabs.
package nav

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/lucide"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// BreadcrumbItem represents a single crumb inside Breadcrumb.
type BreadcrumbItem struct {
	Label    string
	OnClick  func()
	Current  bool
	Ellipsis bool
}

// Breadcrumb renders a navigation trail with optional ellipsis items.
func Breadcrumb(items []BreadcrumbItem, separator ...*ui.SVG) ui.Element {
	sep := lucide.ChevronRight
	if len(separator) > 0 && separator[0] != nil {
		sep = separator[0]
	}
	return ui.Row().Role(ui.RoleGroup).Style(s.Align(s.Center), s.Gap(4)).Children(func() {
		for i, item := range items {
			if i > 0 {
				ui.Icon(sep).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
			}
			item := item
			if item.Ellipsis {
				ui.Text("…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.Padding(0, 2))
				continue
			}
			if item.Current || item.OnClick == nil {
				col := s.Palette.TextMuted
				fw := s.Regular
				if item.Current {
					col = s.Palette.Text
					fw = s.Medium
				}
				ui.Text(item.Label).Style(s.FontSize(12.5), s.FontWeight(fw), s.TextColor(col))
				continue
			}
			action.Button(item.Label, action.ButtonProps{Variant: action.Link, Size: action.SizeSM}).OnClick(item.OnClick)
		}
	})
}
