package choice

import (
	"strconv"
	"time"

	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Reaction renders an emoji reaction pill with a counter.
func Reaction(emoji string, count int, selected bool, onClick func()) ui.Element {
	bg, hoverBg, border, fg := theme.Colors.Component, theme.Colors.ComponentHover, theme.Colors.BorderSubtle, s.Palette.TextMuted
	if selected {
		bg, hoverBg, border, fg = theme.Colors.BrandSubtle, theme.Colors.BrandSubtleHover, theme.Colors.BrandBorder, theme.Colors.ForegroundBrand
	}
	b := ui.ButtonBase().Role(ui.RoleButton).Label(emoji).Checked(selected).Style(
		s.Height(26),
		s.Padding(0, 8),
		s.Gap(5),
		s.Radius(theme.RadiusFull),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Hover(s.Background(hoverBg)),
		theme.FocusRing,
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 100 * time.Millisecond, Ease: ui.EaseOut}}),
	)
	b.Children(func() {
		ui.Text(emoji).Style(s.FontSize(13))
		ui.Text(strconv.Itoa(count)).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(fg))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// ReactionGroup lays out a wrapping row of reactions with an optional "+" trigger.
func ReactionGroup(content func(), onAdd func()) ui.Element {
	return ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
		if content != nil {
			content()
		}
		if onAdd != nil {
			b := ui.ButtonBase().Role(ui.RoleButton).Label("Add reaction").Style(
				s.Width(28),
				s.Height(26),
				s.Radius(theme.RadiusFull),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(theme.Colors.Component),
				s.BorderWidth(1),
				s.BorderColor(theme.Colors.BorderSubtle),
				s.Hover(s.Background(theme.Colors.ComponentHover)),
				theme.FocusRing,
			)
			b.Children(func() {
				ui.Icon(lucide.Plus).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
			})
			b.OnClick(onAdd)
		}
	})
}
