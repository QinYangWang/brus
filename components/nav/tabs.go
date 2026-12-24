package nav

import (
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TabsVariant selects segmented-pill or underline tab presentation.
type TabsVariant int

const (
	TabsDefault TabsVariant = iota
	TabsUnderline
)

// TabsSize selects tab height across sm..2xl.
type TabsSize int

const (
	TabsMD  TabsSize = iota // 30px (default)
	TabsSM                  // 26px
	TabsLG                  // 34px
	TabsXL                  // 38px
	Tabs2XL                 // 44px
)

// TabsProps configures Tabs.
type TabsProps struct {
	Variant TabsVariant
	Size    TabsSize
}

// Tabs renders a tab strip backed by ui.TabsBase.
func Tabs(active *ui.Signal[int], labels []string, props ...TabsProps) ui.Element {
	var p TabsProps
	if len(props) > 0 {
		p = props[0]
	}
	h, fs, px := float32(30), float32(12.5), float32(12)
	switch p.Size {
	case TabsSM:
		h, fs, px = 26, 12, 10
	case TabsLG:
		h, fs, px = 34, 13, 14
	case TabsXL:
		h, fs, px = 38, 13.5, 16
	case Tabs2XL:
		h, fs, px = 44, 14, 18
	}
	parts := ui.TabsBase(active)
	if p.Variant == TabsUnderline {
		parts.List.Style(
			s.Gap(4),
			s.BorderColor(s.Palette.Border),
			s.BorderWidth(s.Pad(0, 0, 1, 0).Logical()),
		).Children(func() {
			for i, label := range labels {
				i := i
				parts.Tab().Label(label).Style(
					s.Height(h),
					s.Padding(0, px),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.TextColor(s.Palette.TextMuted),
					s.Hover(s.TextColor(s.Palette.Text)),
					s.Dynamic(func() s.Attr {
						if active.Get() == i {
							return s.Of(s.TextColor(s.Palette.Text), s.BorderColor(s.Palette.Text), s.BorderWidth(s.Pad(0, 0, 2, 0).Logical()))
						}
						return s.Of(s.BorderWidth(s.Pad(0, 0, 2, 0).Logical()), s.BorderColor(s.Transparent))
					}),
					theme.FocusRing,
				).Children(func() {
					ui.Text(label).Style(s.FontSize(fs), s.FontWeight(s.Medium))
				})
			}
		})
		return parts.List
	}
	parts.List.Style(
		s.Padding(3),
		s.Gap(2),
		s.Radius(theme.RadiusLG),
		s.Background(theme.Colors.Sunken),
		s.BorderWidth(1),
		s.BorderColor(theme.Colors.BorderSubtle),
	).Children(func() {
		for _, label := range labels {
			parts.Tab().Label(label).Style(
				s.Height(h-6),
				s.Padding(0, px),
				s.Radius(theme.RadiusMD),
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
				ui.Text(label).Style(s.FontSize(fs), s.FontWeight(s.Medium))
			})
		}
	})
	return parts.List
}

// TabTitle renders the active session title inside the window content toolbar.
func TabTitle(title func() string, icon *ui.SVG) {
	titleBar := ui.Current().TitleBar()
	tab := ui.ButtonBase().Label(title).Tooltip(title).Style(
		s.Dynamic(func() s.Attr {
			return s.Height(max(float32(40), titleBar.Get().Height))
		}),
		s.MaxWidth(360),
		s.Justify(s.Start),
		s.Padding(0, 8),
		s.Gap(6),
		s.Background(s.Palette.Surface),
	)
	tab.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
	})
}

// WorkspaceTab renders a closable right-sidebar workspace tab with an optional leading icon.
func WorkspaceTab(label, closeLabel, tip string, active bool, selectTab, closeTab func(), icon ...*ui.SVG) {
	bg := s.Transparent
	if active {
		bg = theme.Colors.Component
	}
	hasIcon := len(icon) > 0 && icon[0] != nil
	padLeft := float32(10)
	if hasIcon {
		padLeft = 8
	}
	pill := ui.Row().Style(
		s.Height(28),
		s.MaxWidth(230),
		s.Padding(0, 4, 0, padLeft),
		s.Gap(4),
		s.Align(s.Center),
		s.Radius(theme.RadiusLG),
		s.Background(bg),
	)
	pill.Children(func() {
		tb := ui.ButtonBase().Label(label).Style(
			s.Height(26),
			s.MinWidth(0),
			s.Shrink(1),
			s.Justify(s.Start),
			s.Align(s.Center),
			s.Padding(0),
			s.Gap(6),
			s.Background(s.Transparent),
		)
		tb.Children(func() {
			if hasIcon {
				icColor := s.Palette.TextMuted
				if active {
					icColor = s.Palette.Text
				}
				ui.Icon(icon[0]).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(icColor))
			}
			ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		})
		tb.OnClick(selectTab)
		cb := ui.ButtonBase().Label(closeLabel).Style(
			s.Width(22),
			s.Height(22),
			s.Padding(0),
			s.Justify(s.Center),
			s.Align(s.Center),
			s.Radius(theme.RadiusSM),
			s.Background(s.Transparent),
			s.Hover(s.Background(theme.Colors.ComponentHover)),
		).Tooltip(tip)
		cb.Children(func() {
			ui.Icon(lucide.Close).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
		})
		cb.OnClick(closeTab)
	})
}
