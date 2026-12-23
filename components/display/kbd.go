package display

import (
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// KbdSize selects keycap dimensions.
type KbdSize int

const (
	KbdMD KbdSize = iota
	KbdSM
)

// KbdProps configures Kbd.
type KbdProps struct {
	Size     KbdSize
	Fit      bool
	Inverted bool
	Disabled bool
}

// Kbd renders a keyboard shortcut keycap badge.
func Kbd(label string, props ...KbdProps) ui.Element {
	var p KbdProps
	if len(props) > 0 {
		p = props[0]
	}
	fs, h, px := float32(11.5), float32(22), float32(6)
	if p.Size == KbdSM {
		fs, h, px = 10.5, 18, 4
	}
	if p.Fit {
		px += 3
	}
	bg, fg, border := theme.Colors.Component, s.Palette.TextMuted, s.Palette.Border
	if p.Inverted {
		bg, fg, border = s.RGBA(255, 255, 255, 0.14), s.Palette.InverseText, s.RGBA(255, 255, 255, 0.18)
	}
	if p.Disabled {
		fg = theme.Colors.ForegroundDisabled
	}
	return ui.Box().Style(
		s.MinWidth(h),
		s.Height(h),
		s.Padding(0, px),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Radius(theme.RadiusSM),
		theme.ShadowBorder,
	).Children(func() {
		ui.Text(label).Style(s.FontSize(fs), s.FontWeight(s.Medium), s.TextColor(fg))
	})
}

// KbdGroup renders a horizontal sequence of keyboard keycaps.
func KbdGroup(keys ...string) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
		for _, k := range keys {
			Kbd(k, KbdProps{Fit: len([]rune(k)) > 1})
		}
	})
}
