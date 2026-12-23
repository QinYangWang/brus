package overlay

import (
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tooltip attaches an inverse tooltip with optional embedded shortcut keycaps.
func Tooltip(anchor ui.Element, text string, shortcuts ...string) {
	ui.TooltipBase(anchor, text, func(tip ui.Element) {
		tip.Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Gap(6),
			s.Padding(5, 8),
			s.Radius(theme.RadiusMD),
			s.Background(s.Palette.Inverse),
			theme.ShadowLarge,
		)
		ui.Text(text).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.InverseText))
		if len(shortcuts) > 0 {
			ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
				for _, k := range shortcuts {
					display.Kbd(k, display.KbdProps{
						Size:     display.KbdSM,
						Inverted: true,
						Fit:      len([]rune(k)) > 1,
					})
				}
			})
		}
	})
}
