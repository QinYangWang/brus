package action

import (
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SegmentedControl renders a rounded segmented switcher.
// Checked segments keep a stable elevated surface without hover flicker.
func SegmentedControl(active *ui.Signal[int], labels []string, icons []*ui.SVG) ui.Element {
	parts := ui.SegmentedBase(active)
	parts.Group.Style(
		s.Padding(3),
		s.Radius(theme.RadiusLG),
		s.Background(theme.Colors.Sunken),
		s.BorderWidth(1),
		s.BorderColor(theme.Colors.BorderSubtle),
	).Children(func() {
		for i, label := range labels {
			parts.Segment().Label(label).Tooltip(label).Style(
				s.Height(26),
				s.Radius(theme.RadiusMD),
				s.Padding(0, 10),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.TextColor(s.Palette.TextMuted),
				s.Checked(
					s.Background(s.Palette.Surface),
					s.TextColor(s.Palette.Text),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					theme.ShadowDefault,
				),
				theme.FocusRing,
			).Children(func() {
				if i < len(icons) && icons[i] != nil {
					ui.Icon(icons[i]).Style(s.Width(15), s.Height(15))
				} else {
					ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Medium))
				}
			})
		}
	})
	return parts.Group
}

// SegmentedControlControlled wraps SegmentedControl with an integer callback.
func SegmentedControlControlled(labels []string, icons []*ui.SVG, selected int, choose func(int)) ui.Element {
	active := ui.NewSignal(selected)
	el := SegmentedControl(active, labels, icons)
	el.OnChange(func() {
		if choose != nil {
			choose(active.Peek())
		}
	})
	return el
}
