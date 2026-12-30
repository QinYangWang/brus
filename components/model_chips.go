package components

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func ModelChips(models []string, removePrefix string, onRemove func(int)) {
	if len(models) == 0 {
		return
	}
	if removePrefix == "" {
		removePrefix = "Remove "
	}
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
		for i, m := range models {
			i, m := i, m
			ui.Row().Key("model-chip:"+m).Style(
				s.Height(25),
				s.MaxWidth(260),
				s.Padding(0, 7),
				s.Gap(5),
				s.Align(s.Center),
				s.Radius(theme.RadiusMD),
				s.Background(theme.Colors.Component),
			).Children(func() {
				ui.Text(m).Style(s.FontSize(11.5), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
				b := action.ButtonSlot(removePrefix+m, action.ButtonProps{Variant: action.Transparent, Size: action.SizeXS}).Tooltip(removePrefix+m).Style(s.Width(18), s.Height(18), s.Radius(theme.RadiusSM), s.Padding(0))
				b.Children(func() {
					ui.Icon(lucide.Close).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
				})
				b.OnClick(func() {
					if onRemove != nil {
						onRemove(i)
					}
				})
			})
		}
	})
}
