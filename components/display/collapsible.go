package display

import (
	"time"

	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CollapsibleProps configures Collapsible.
type CollapsibleProps struct {
	// Instant disables chevron rotation animation.
	Instant bool
}

// Collapsible renders a disclosure trigger and expandable panel.
func Collapsible(open *ui.Signal[bool], label string, content func(), props ...CollapsibleProps) ui.Element {
	var p CollapsibleProps
	if len(props) > 0 {
		p = props[0]
	}
	parts := ui.CollapsibleBase(open)
	trig := parts.Trigger.Style(
		s.AlignSelf(s.Start),
		s.Align(s.Center),
		s.Gap(6),
		s.Padding(4, 8),
		s.Radius(theme.RadiusMD),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(theme.Colors.Component)),
		theme.FocusRing,
	)
	trig.Children(func() {
		iconAttrs := s.Of(
			s.Width(14),
			s.Height(14),
			s.TextColor(s.Palette.TextMuted),
			s.Dynamic(func() s.Attr {
				if open.Get() {
					return s.Rotate(90)
				}
				return s.Rotate(0)
			}),
		)
		if !p.Instant {
			iconAttrs = s.Of(iconAttrs, ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}))
		}
		ui.Icon(lucide.ChevronRight).Style(iconAttrs)
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium))
	})
	parts.Panel(func(panel ui.Element) {
		panel.Style(
			s.Width(s.Fill),
			s.Margin(4, 0, 0, 6),
			s.Padding(4, 0, 4, 12),
			s.BorderColor(s.Palette.Border),
			s.BorderWidth(s.Pad(0, 0, 0, 1).Logical()),
			s.Gap(4),
		)
		content()
	})
	return trig
}
