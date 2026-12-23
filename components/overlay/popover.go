package overlay

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Popover attaches a styled floating panel to anchor.
func Popover(anchor ui.Element, open *ui.Signal[bool], content func(panel ui.Element), place ...ui.Placement) {
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(
			s.Padding(4),
			s.Background(theme.Colors.Modal),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			s.Radius(theme.RadiusLG),
			theme.ShadowLarge,
		)
		if content != nil {
			content(panel)
		}
	}, place...)
}

// MenuItem returns a styled interactive menu row button for custom popovers.
func MenuItem(label, key string) ui.Element {
	return action.ButtonSlot(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Key(key).Role(ui.RoleMenuItem).Style(
		s.Width(s.Fill),
		s.Height(34),
		s.Justify(s.Start),
		s.Padding(0, 10),
		s.Gap(10),
		s.Radius(theme.RadiusMD),
	)
}
