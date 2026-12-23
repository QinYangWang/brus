package field

import (
	"slices"

	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SelectOptionGap is the vertical spacing between select menu rows in DIPs.
const SelectOptionGap float32 = 2

// SelectTriggerStyle returns the shared select trigger style.
func SelectTriggerStyle() s.Attr {
	return s.Of(
		s.Height(30),
		s.Radius(theme.RadiusMD),
		s.MinWidth(0),
		s.Shrink(1),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Padding(0, 10),
		s.Gap(6),
		s.Background(theme.Colors.ComponentOnContainerStrong),
		s.BorderWidth(1),
		s.BorderColor(theme.Colors.BorderDefault),
		theme.ShadowDefault,
		s.Hover(s.Background(theme.Colors.ComponentOnContainerStrongHv)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		theme.FocusRing,
	)
}

// SelectPanelStyle returns the shared dropdown panel surface style.
func SelectPanelStyle() s.Attr {
	return s.Of(
		s.Padding(4),
		s.Background(theme.Colors.Modal),
		s.BorderWidth(1),
		s.BorderColor(theme.Colors.BorderDefault),
		s.Radius(theme.RadiusLG),
		theme.ShadowLarge,
	)
}

// SelectRowStyle returns the shared dropdown row style.
func SelectRowStyle() s.Attr {
	return s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.MinHeight(28),
		s.NoShrink(true),
		s.Padding(0, 8),
		s.Gap(8),
		s.Radius(theme.RadiusMD),
		s.Background(s.Transparent),
		s.Focused(s.Background(theme.Colors.Component)),
	)
}

// SelectLabelStyle returns the shared truncated single-line option label style.
func SelectLabelStyle() s.Attr {
	return s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
}

// SelectArrow renders the trailing chevron indicator for select triggers.
func SelectArrow() {
	ui.Icon(lucide.ChevronDown).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
}

// SelectCheck renders the selected-row checkmark icon.
func SelectCheck() {
	ui.Icon(lucide.Check).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(s.Palette.Text))
}

// Select renders a string-backed select menu invoking choose on change.
func Select(label, value string, options []string, width float32, choose func(int)) {
	if len(options) == 0 {
		return
	}
	index := ui.NewSignal(max(0, slices.Index(options, value)))
	selectIndex(label, index, options, width).OnChange(func() {
		if choose != nil {
			choose(index.Peek())
		}
	})
}

// SelectIndex binds a select menu directly to a reactive index signal.
func SelectIndex(label string, index *ui.Signal[int], options []string, width float32) {
	if index == nil || len(options) == 0 {
		return
	}
	selectIndex(label, index, options, width)
}

func selectIndex(label string, index *ui.Signal[int], options []string, width float32) ui.Element {
	sel := ui.SelectBase(index)
	current := func() string {
		i := index.Get()
		if i < 0 || i >= len(options) {
			i = 0
		}
		return options[i]
	}
	trigger := sel.Trigger.Label(label).Value(current).Style(SelectTriggerStyle(), s.Width(width))
	trigger.Children(func() {
		ui.Text(current).Style(SelectLabelStyle())
		SelectArrow()
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(SelectPanelStyle(), s.MinWidth(max(width, 144)), s.MaxWidth(max(width, 360)), s.Overflow(s.Clip))
		ScrollArrows(ui.NewScrollState(), 238, "", "", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(SelectOptionGap)).Children(func() {
				for i, name := range options {
					i, name := i, name
					sel.Item(i).Label(name).Style(SelectRowStyle()).Children(func() {
						ui.Text(name).Style(SelectLabelStyle())
						ui.Box().Style(s.Width(15), s.Height(15), s.NoShrink(true)).Children(func() {
							ui.Show(func() bool { return index.Get() == i }, SelectCheck)
						})
					})
				}
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
	return trigger
}

// SelectOption describes an item in SelectRich.
type SelectOption struct {
	Value       string
	Label       string
	Description string
	Group       string
	Danger      bool
	Disabled    bool
}

// SelectProps configures SelectRich.
type SelectProps struct {
	Width       float32
	Size        InputSize
	Placeholder string
	Invalid     bool
	Disabled    bool
}

// SelectRich renders a select dropdown supporting groups, descriptions,
// danger items, sizes, invalid borders, and disabled states.
func SelectRich(label string, selected *ui.Signal[string], options []SelectOption, props ...SelectProps) ui.Element {
	if selected == nil {
		selected = ui.NewSignal("")
	}
	var p SelectProps
	if len(props) > 0 {
		p = props[0]
	}
	w := p.Width
	if w <= 0 {
		w = 200
	}
	h := float32(30)
	switch p.Size {
	case InputSM:
		h = 24
	case InputMD:
		h = 28
	case InputXL:
		h = 40
	case InputLG:
		h = 34
	}
	idx := ui.NewSignal(0)
	for i, opt := range options {
		if opt.Value == selected.Peek() {
			idx.Set(i)
			break
		}
	}
	sel := ui.SelectBase(idx)
	current := func() string {
		val := selected.Get()
		for _, opt := range options {
			if opt.Value == val {
				if opt.Label != "" {
					return opt.Label
				}
				return opt.Value
			}
		}
		if p.Placeholder != "" {
			return p.Placeholder
		}
		return label
	}
	trigStyle := s.Of(SelectTriggerStyle(), s.Height(h), s.Width(w))
	if p.Invalid {
		trigStyle = s.Of(trigStyle, s.BorderColor(theme.Colors.DangerBorder))
	}
	trigger := sel.Trigger.Label(label).Value(current).Disabled(p.Disabled).Style(trigStyle)
	trigger.Children(func() {
		ui.Text(current).Style(SelectLabelStyle())
		SelectArrow()
	})
	trigger.OnChange(func() {
		i := idx.Peek()
		if i >= 0 && i < len(options) {
			selected.Set(options[i].Value)
		}
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(SelectPanelStyle(), s.Gap(SelectOptionGap), s.MinWidth(max(w, 180)), s.MaxWidth(max(w, 360)), s.MaxHeight(320), s.Overflow(s.Scroll)).Scrollbars(false)
		lastGroup := ""
		for i, opt := range options {
			if opt.Group != "" && opt.Group != lastGroup {
				lastGroup = opt.Group
				ui.Text(opt.Group).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(6, 8, 2, 8))
			}
			lbl := opt.Label
			if lbl == "" {
				lbl = opt.Value
			}
			item := sel.Item(i).Label(lbl).Disabled(opt.Disabled).Style(SelectRowStyle(), s.Padding(4, 8))
			fg := s.Palette.Text
			if opt.Danger {
				fg = theme.Colors.ForegroundDanger
			}
			item.Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					ui.Text(lbl).Style(s.FontSize(13), s.TextColor(fg), s.MaxLines(1), s.Ellipsis("…"))
					if opt.Description != "" {
						ui.Text(opt.Description).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(2), s.Ellipsis("…"))
					}
				})
				ui.Box().Style(s.Width(15), s.Height(15), s.NoShrink(true)).Children(func() {
					ui.Show(func() bool { return selected.Get() == opt.Value }, SelectCheck)
				})
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4})
	return trigger
}
