package layout

import (
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SectionHeader renders a sidebar section label that reveals trailing actions on hover.
func SectionHeader(label string, trailing func()) ui.Element {
	hovered := ui.NewSignal(false)
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(26),
		s.Padding(0, 4, 0, 8),
		s.Align(s.Center),
		s.Gap(4),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		ui.Text(label).Style(
			s.FontSize(11.5),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.TextMuted),
			s.MaxLines(1),
			s.Ellipsis("…"),
		)
		ui.Spacer()
		if trailing != nil {
			ui.Show(hovered.Get, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(trailing)
			})
		}
	})
	return row
}

// SessionRowProps configures a sidebar conversation row without a leading icon.
type SessionRowProps struct {
	Label         string
	Hint          string
	Selected      bool
	Running       bool
	Pinned        bool
	Disabled      bool
	OnClick       func()
	HoverTrailing func()
}

// SessionRow renders a sidebar conversation item showing a loading indicator while
// running, and swapping trailing status for hover actions when hovered.
func SessionRow(p SessionRowProps) ui.Element {
	hovered := ui.NewSignal(false)
	bg := s.Transparent
	if p.Selected {
		bg = theme.Colors.Component
	}
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(28),
		s.Align(s.Center),
		s.Radius(theme.RadiusMD),
		s.Padding(0, 4, 0, 10),
		s.Gap(4),
		s.Background(bg),
		s.Hover(s.Background(theme.Colors.Component)),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		b := ui.ButtonBase().Role(ui.RoleButton).Label(p.Label).Disabled(p.Disabled).Style(
			s.Grow(1),
			s.MinWidth(0),
			s.Height(s.Fill),
			s.Justify(s.Start),
			s.Align(s.Center),
			s.Padding(0),
			s.Gap(4),
			s.Background(s.Transparent),
			theme.FocusRing,
		)
		b.Children(func() {
			l := ui.Text(p.Label).Style(
				s.FontSize(12.5),
				s.Grow(1),
				s.MinWidth(0),
				s.MaxLines(1),
				s.Ellipsis("…"),
			)
			if p.Selected {
				l.Style(s.FontWeight(s.Medium))
			}
		})
		if p.OnClick != nil {
			b.OnClick(p.OnClick)
		}

		if p.HoverTrailing != nil {
			ui.Show(hovered.Get, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(p.HoverTrailing)
			})
		}
		ui.Show(func() bool { return !hovered.Get() || p.HoverTrailing == nil }, func() {
			if p.Running {
				ui.Row().Style(s.Align(s.Center), s.Padding(0, 4, 0, 0), s.NoShrink(true)).Children(func() {
					feedback.Spinner(feedback.SpinnerProps{Size: 14})
				})
				return
			}
			if p.Pinned || p.Hint != "" {
				ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Padding(0, 4, 0, 0), s.NoShrink(true)).Children(func() {
					if p.Pinned {
						ui.Icon(lucide.Pin).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
					}
					if p.Hint != "" {
						ui.Text(p.Hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					}
				})
			}
		})
	})
	return row
}
