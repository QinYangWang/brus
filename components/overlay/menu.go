package overlay

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// StyleMenu applies menu surface, shadow, border, and item tokens to m.
func StyleMenu(m *ui.Menu) *ui.Menu {
	return m.Style(
		s.Background(theme.Colors.Modal),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(theme.RadiusLG),
		s.Padding(4),
		theme.ShadowLarge,
	).ItemStyle(
		s.Radius(theme.RadiusMD),
		s.MinHeight(28),
		s.Padding(0, 8),
		s.FontSize(13),
	).SeparatorStyle(
		s.Background(s.Palette.Border),
	)
}

// MenuButton renders a button that opens a styled dropdown menu.
func MenuButton(label string, build func(m *ui.Menu), props ...action.ButtonProps) ui.Element {
	p := action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD, EndIcon: lucide.ChevronDown}
	if len(props) > 0 {
		p = props[0]
	}
	return action.Button(label, p).Menu(func(m *ui.Menu) {
		StyleMenu(m)
		if build != nil {
			build(m)
		}
	})
}

// ContextMenu attaches a styled right-click context menu to target.
func ContextMenu(target ui.Element, build func(m *ui.Menu)) ui.Element {
	return target.ContextMenu(func(m *ui.Menu) {
		StyleMenu(m)
		if build != nil {
			build(m)
		}
	})
}
