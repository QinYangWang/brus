package choice

import (
	"time"

	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SwitchProps configures Switch.
type SwitchProps struct {
	Disabled bool
}

// Switch renders a pill toggle switch backed by ui.SwitchBase.
func Switch(on *ui.Signal[bool], label string, props ...SwitchProps) ui.Element {
	var p SwitchProps
	if len(props) > 0 {
		p = props[0]
	}
	sw := ui.SwitchBase(on).Label(label).Disabled(p.Disabled).Style(
		s.Width(36),
		s.Height(20),
		s.Padding(2),
		s.Align(s.Center),
		s.Radius(theme.RadiusFull),
		s.NoShrink(true),
		s.Dynamic(func() s.Attr {
			if on.Get() {
				return s.Of(s.Background(theme.Colors.BrandSolid), s.BorderWidth(1), s.BorderColor(theme.Colors.BrandSolid))
			}
			return s.Of(s.Background(theme.Colors.Component), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderStrong))
		}),
		theme.FocusRing,
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}),
	)
	sw.Children(func() {
		ui.Box().Style(
			s.Width(14),
			s.Height(14),
			s.Radius(theme.RadiusFull),
			s.Background(s.Palette.Surface),
			theme.ShadowDefault,
			s.X(func() float32 {
				if on.Get() {
					return 16
				}
				return 0
			}),
			ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}),
		)
	})
	return sw
}

// SwitchLabeled pairs a Switch beside a text label.
func SwitchLabeled(on *ui.Signal[bool], label string, props ...SwitchProps) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		Switch(on, label, props...)
		ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
	})
}
