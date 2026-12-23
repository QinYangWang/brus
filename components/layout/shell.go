package layout

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ToolbarHeight is the standard height of window and pane toolbars in DIPs.
const ToolbarHeight = 40

// Item describes a navigation or action row entry.
type Item struct {
	Icon                         *ui.SVG
	Label, Hint                  string
	Selected, Disabled, Emphasis bool
}

// SidebarShell lays out a collapsible full-height sidebar, central content area,
// and optional right pane so vertical hairline dividers span the full window height.
// rightOpen tells whether a right pane reaches the window's top-right corner;
// when closed, the center toolbar keeps clear of native window buttons itself.
func SidebarShell(width func() float32, showSidebar func() bool, sidebarBar, sidebar, toolbar, content, right func(), rightOpen ...func() bool) {
	isRightOpen := func() bool {
		return len(rightOpen) > 0 && rightOpen[0] != nil && rightOpen[0]()
	}
	bar := ui.Current().TitleBar()
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Gap(0), s.Align(s.Stretch)).Children(func() {
		ui.Show(showSidebar, func() {
			ui.Column().Style(
				s.Width(width),
				s.MinHeight(0),
				s.Background(s.Palette.Background),
				s.BorderColor(s.Palette.Border),
				s.BorderWidth(s.Pad(0, 1, 0, 0).Logical()),
			).Children(func() {
				ui.Row().Style(
					s.Dynamic(func() s.Attr {
						b := bar.Get()
						return s.Of(s.Height(max(ToolbarHeight, b.Height)), s.Padding(0, 8, 0, b.Left+8))
					}),
					s.Gap(2),
					s.Align(s.Center),
				).DragWindow().Children(sidebarBar)
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(0)).Children(sidebar)
			})
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Background(s.Palette.Surface)).Children(func() {
			ui.Row().Style(
				s.Dynamic(func() s.Attr {
					b := bar.Get()
					left := float32(10)
					if !showSidebar() {
						left = b.Left + 8
					}
					rightPad := b.Right + 8
					if isRightOpen() {
						rightPad = 8
					}
					return s.Of(s.Height(max(ToolbarHeight, b.Height)), s.Padding(0, rightPad, 0, left))
				}),
				s.Gap(4),
				s.Align(s.Center),
				s.Background(s.Palette.Surface),
			).DragWindow().Children(toolbar)
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch)).Children(content)
		})
		if right != nil {
			right()
		}
	})
}

// Panel returns a right-side pane separated from content by a full-height 1px hairline.
func Panel() ui.Element {
	return ui.Column().Style(
		s.Background(s.Palette.Surface),
		s.BorderColor(s.Palette.Border),
		s.BorderWidth(s.Pad(0, 0, 0, 1).Logical()),
	)
}

// ContentPanel returns the flexible central surface container inside SidebarShell.
func ContentPanel() ui.Element {
	return ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Percent(100)), s.Background(s.Palette.Surface), s.Overflow(s.Clip))
}

// Toolbar returns a right-pane header row synchronized with the native title bar.
// It reserves room on the right for native window buttons on Windows (b.Right is 0 on macOS).
func Toolbar(paddingLeft float32, draggable bool) ui.Element {
	bar := ui.Current().TitleBar()
	row := ui.Row().Style(
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(
				s.Height(max(ToolbarHeight, b.Height)),
				s.Padding(0, b.Right+8, 0, paddingLeft),
			)
		}),
		s.Gap(4),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
	)
	if draggable {
		row.DragWindow()
	}
	return row
}

// NavItem renders a flat sidebar navigation row.
func NavItem(item Item, onClick func()) ui.Element {
	iconColor := s.Palette.TextMuted
	if item.Selected || item.Emphasis {
		iconColor = s.Palette.Text
	}
	b := action.ButtonSlot(item.Label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Selected: item.Selected}).Style(
		s.Height(28),
		s.Width(s.Fill),
		s.Justify(s.Start),
		s.Radius(theme.RadiusLG),
		s.Padding(0, 9),
		s.Gap(9),
	).Disabled(item.Disabled)
	b.Children(func() {
		if item.Icon != nil {
			ui.Icon(item.Icon).Style(s.Width(16), s.Height(16), s.TextColor(iconColor))
		}
		l := ui.Text(item.Label).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		if item.Emphasis || item.Selected {
			l.Style(s.FontWeight(s.Medium))
		}
		if item.Hint != "" {
			ui.Text(item.Hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// SidebarList renders a virtualized sidebar list bound to a ScrollState.
func SidebarList[T any](scroll *ui.ScrollState, items []T, key func(T) string, row func(T, ui.ListRow)) {
	ui.List(items, key, row).TrackScroll(scroll).Style(s.Grow(1), s.MinHeight(0), s.Gap(2))
}

// EmptyState renders a centered placeholder with an optional primary action.
func EmptyState(icon *ui.SVG, size float32, title, sub string, act Item, onClick func()) {
	ui.Column().Style(s.Align(s.Center)).Children(func() {
		if icon != nil {
			display.IconBadge(icon, size)
		}
		ui.Text(title).Style(s.FontWeight(s.Semibold), s.FontSize(13+(size-36)/4), s.Margin(16, 0, 0, 0))
		if sub != "" {
			ui.Text(sub).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12.5), s.Margin(6, 0, 0, 0))
		}
		if act.Label == "" {
			return
		}
		b := action.Button(act.Label, action.ButtonProps{Variant: action.Primary, Size: action.SizeLG, Icon: act.Icon}).Style(s.Margin(22, 0, 0, 0)).Disabled(act.Disabled)
		if onClick != nil {
			b.OnClick(onClick)
		}
	})
}
