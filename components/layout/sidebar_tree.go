package layout

import (
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func SectionHeader(label string, trailing func()) ui.Element {
	hovered := ui.NewSignal(false)
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(28),
		s.Padding(0, 6, 0, 9),
		s.Align(s.Center),
		s.Gap(4),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		ui.Text(label).Style(
			s.FontSize(12),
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

// ProjectRowProps configures a sidebar project row with no hover background
// and trailing actions revealed on hover. The *Func fields are optional
// reactive getters so callers can update values without rebuilding the row.
type ProjectRowProps struct {
	Icon          *ui.SVG
	Label         string
	LabelFunc     func() string
	Pinned        bool
	PinnedFunc    func() bool
	Disabled      bool
	DisabledFunc  func() bool
	OnClick       func()
	HoverTrailing func()
}

// ProjectRow renders a full-width sidebar project group row. Trailing actions
// and the pin badge occupy fixed absolute slots on the right, so hovering never
// changes label geometry or remounts the label button.
func ProjectRow(p ProjectRowProps) ui.Element {
	hovered := ui.NewSignal(false)
	c := ui.Current()
	labelFn := p.LabelFunc
	if labelFn == nil {
		labelFn = func() string { return p.Label }
	}
	pinnedFn := p.PinnedFunc
	if pinnedFn == nil {
		pinnedFn = func() bool { return p.Pinned }
	}
	disabledFn := p.DisabledFunc
	if disabledFn == nil {
		disabledFn = func() bool { return p.Disabled }
	}
	showTrailing := func() bool { return hovered.Get() || (c != nil && c.PopoverMenuOpen()) }
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(28),
		s.Align(s.Center),
		s.Radius(theme.RadiusLG),
		s.Dynamic(func() s.Attr {
			if showTrailing() {
				return s.Padding(0, 58, 0, 9)
			}
			if pinnedFn() {
				return s.Padding(0, 26, 0, 9)
			}
			return s.Padding(0, 6, 0, 9)
		}),
		s.Gap(4),
		s.Background(s.Transparent),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		b := ui.ButtonBase().Role(ui.RoleButton).Label(labelFn).Disabled(disabledFn).Style(
			s.Grow(1),
			s.MinWidth(0),
			s.Height(s.Fill),
			s.Justify(s.Start),
			s.Align(s.Center),
			s.Padding(0),
			s.Gap(9),
			s.Background(s.Transparent),
			theme.FocusRing,
		)
		b.Children(func() {
			if p.Icon != nil {
				ui.Icon(p.Icon).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			}
			ui.Text(labelFn).Style(
				s.FontSize(13),
				s.Grow(1),
				s.MinWidth(0),
				s.MaxLines(1),
				s.Ellipsis("…"),
				s.TextColor(s.Palette.Text),
			)
		})
		if p.OnClick != nil {
			b.OnClick(p.OnClick)
		}
		ui.Show(func() bool { return pinnedFn() && (!showTrailing() || p.HoverTrailing == nil) }, func() {
			ui.Row().Style(
				s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(9),
				s.Align(s.Center), s.NoShrink(true),
			).Children(func() {
				ui.Icon(lucide.Pin).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
			})
		})
		if p.HoverTrailing != nil {
			ui.Show(showTrailing, func() {
				ui.Row().Style(
					s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(6),
					s.Align(s.Center), s.Gap(2),
				).Children(p.HoverTrailing)
			})
		}
	})
	return row
}

type SessionRowProps struct {
	Label         string
	LabelFunc     func() string
	Hint          string
	Indent        float32
	Selected      bool
	SelectedFunc  func() bool
	Running       bool
	RunningFunc   func() bool
	Pinned        bool
	PinnedFunc    func() bool
	Disabled      bool
	DisabledFunc  func() bool
	DotColor      s.Color
	DotColorFunc  func() s.Color
	OnClick       func()
	HoverTrailing func()
}

func SessionRow(p SessionRowProps) ui.Element {
	hovered := ui.NewSignal(false)
	c := ui.Current()
	labelFn := p.LabelFunc
	if labelFn == nil {
		labelFn = func() string { return p.Label }
	}
	selectedFn := p.SelectedFunc
	if selectedFn == nil {
		selectedFn = func() bool { return p.Selected }
	}
	runningFn := p.RunningFunc
	if runningFn == nil {
		runningFn = func() bool { return p.Running }
	}
	pinnedFn := p.PinnedFunc
	if pinnedFn == nil {
		pinnedFn = func() bool { return p.Pinned }
	}
	disabledFn := p.DisabledFunc
	if disabledFn == nil {
		disabledFn = func() bool { return p.Disabled }
	}
	dotFn := p.DotColorFunc
	if dotFn == nil {
		dotFn = func() s.Color { return p.DotColor }
	}
	showTrailing := func() bool { return hovered.Get() || (c != nil && c.PopoverMenuOpen()) }
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(28),
		s.Align(s.Center),
		s.Radius(theme.RadiusLG),
		s.Dynamic(func() s.Attr {
			if showTrailing() {
				return s.Padding(0, 58+p.Indent, 0, 9+p.Indent)
			}
			return s.Padding(0, 8, 0, 9+p.Indent)
		}),
		s.Gap(4),
		s.Dynamic(func() s.Attr {
			if selectedFn() {
				return s.Background(theme.Colors.Component)
			}
			return s.Background(s.Transparent)
		}),
		s.Hover(s.Background(theme.Colors.Component)),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		b := ui.ButtonBase().Role(ui.RoleButton).Label(labelFn).Disabled(disabledFn).Style(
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
			ui.Text(labelFn).Style(
				s.FontSize(13),
				s.Grow(1),
				s.MinWidth(0),
				s.MaxLines(1),
				s.Ellipsis("…"),
				s.Dynamic(func() s.Attr {
					if selectedFn() {
						return s.FontWeight(s.Medium)
					}
					return s.FontWeight(s.Regular)
				}),
			)
		})
		if p.OnClick != nil {
			b.OnClick(p.OnClick)
		}

		ui.Show(func() bool { return !showTrailing() || p.HoverTrailing == nil }, func() {
			ui.Row().Style(
				s.Align(s.Center), s.Gap(4), s.NoShrink(true),
			).Children(func() {
				ui.Show(runningFn, func() {
					ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
						feedback.Spinner(feedback.SpinnerProps{Size: 13})
					})
				})
				ui.Show(func() bool { return !runningFn() && dotFn().IsSet() }, func() {
					ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(theme.RadiusFull), s.Dynamic(func() s.Attr {
							return s.Background(dotFn())
						}))
					})
				})
				ui.Show(func() bool { return !runningFn() && !dotFn().IsSet() && (pinnedFn() || p.Hint != "") }, func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
						ui.Show(pinnedFn, func() {
							ui.Icon(lucide.Pin).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
						})
						if p.Hint != "" {
							ui.Text(p.Hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						}
					})
				})
			})
		})
		if p.HoverTrailing != nil {
			ui.Show(showTrailing, func() {
				ui.Row().Style(
					s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(6),
					s.Align(s.Center), s.Gap(2),
				).Children(p.HoverTrailing)
			})
		}
	})
	return row
}
