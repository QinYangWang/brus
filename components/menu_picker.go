package components

import (
	"strings"

	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type MenuPickerItem struct {
	Value    string
	Label    string
	Icon     *ui.SVG
	Checked  bool
	Disabled bool
}

type MenuPickerAction struct {
	Label string
	Icon  *ui.SVG
	Run   func()
}

type MenuPickerText struct {
	SearchPlaceholder string
	SearchLabel       string
	Empty             string
}

func (t MenuPickerText) defaults() MenuPickerText {
	if t.SearchPlaceholder == "" {
		t.SearchPlaceholder = "Search…"
	}
	if t.SearchLabel == "" {
		t.SearchLabel = t.SearchPlaceholder
	}
	if t.Empty == "" {
		t.Empty = "No matches"
	}
	return t
}

type MenuPickerState struct {
	Open   *ui.Signal[bool]
	Query  *ui.Signal[string]
	Index  *ui.Signal[int]
	reveal bool
}

func (s *MenuPickerState) init() {
	if s.Open == nil {
		s.Open = ui.NewSignal(false)
	}
	if s.Query == nil {
		s.Query = ui.NewSignal("")
	}
	if s.Index == nil {
		s.Index = ui.NewSignal(0)
	}
}

func (s *MenuPickerState) Close() {
	if s != nil && s.Open != nil {
		s.Open.Set(false)
	}
}

type MenuPickerProps struct {
	LabelFunc       func() string
	Icon            *ui.SVG
	ItemIcon        *ui.SVG
	Tooltip         string
	Disabled        func() bool
	OnOpen          func()
	State           *MenuPickerState
	ItemsFunc       func() []MenuPickerItem
	OnPick          func(value string)
	ActionsFunc     func() []MenuPickerAction
	Text            MenuPickerText
	Width           float32
	TriggerMaxWidth float32
}

func menuPickerFilter(items []MenuPickerItem, query string) []MenuPickerItem {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return items
	}
	out := make([]MenuPickerItem, 0, len(items))
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.Label+" "+it.Value), q) {
			out = append(out, it)
		}
	}
	return out
}

// MenuPicker renders a compact trigger with an upward-anchored searchable menu
// and optional pinned action rows at the bottom of the panel.
func MenuPicker(p MenuPickerProps) {
	st := p.State
	if st == nil {
		st = &MenuPickerState{}
	}
	st.init()
	txt := p.Text.defaults()
	width := p.Width
	if width <= 0 {
		width = 272
	}
	triggerMaxW := p.TriggerMaxWidth
	if triggerMaxW <= 0 {
		triggerMaxW = 220
	}

	items := func() []MenuPickerItem {
		if p.ItemsFunc != nil {
			return p.ItemsFunc()
		}
		return nil
	}
	filtered := func() []MenuPickerItem {
		return menuPickerFilter(items(), st.Query.Peek())
	}
	isDisabled := func() bool {
		return p.Disabled != nil && p.Disabled()
	}
	label := func() string {
		if p.LabelFunc != nil {
			return p.LabelFunc()
		}
		return ""
	}

	ui.Watch(isDisabled, func(d, _ bool) {
		if d {
			st.Open.Set(false)
		}
	})
	ui.Watch(st.Query.Get, func(q, prev string) {
		if q != prev {
			st.Index.Set(0)
			st.reveal = true
		}
	})
	ui.Watch(st.Open.Get, func(open, _ bool) {
		if !open {
			st.Query.Set("")
		}
	})

	trigger := ui.ButtonBase().Role(ui.RoleMenuButton).Label(label).Tooltip(p.Tooltip).Style(
		s.Height(28),
		s.Radius(theme.RadiusMD),
		s.MinWidth(0),
		s.MaxWidth(triggerMaxW),
		s.Shrink(1),
		s.Padding(0, 8),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Background(s.Transparent),
		s.Hover(s.Background(theme.Colors.Component)),
		s.Pressed(s.Background(theme.Colors.ComponentHover)),
		theme.FocusRing,
	).Disabled(isDisabled)
	triggerEl := trigger
	trigger.Children(func() {
		if p.Icon != nil {
			ui.Icon(p.Icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MinWidth(0), s.Shrink(1), s.MaxLines(1), s.Ellipsis("…"))
		ui.DynamicOn(st.Open.Get, func(open bool) {
			ic := lucide.ChevronDown
			if open {
				ic = lucide.ChevronUp
			}
			ui.Icon(ic).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		})
	})
	trigger.OnClick(func() {
		next := !st.Open.Peek()
		st.Query.Set("")
		idx := 0
		if next {
			list := items()
			for i, it := range list {
				if it.Checked {
					idx = i
					break
				}
			}
			if p.OnOpen != nil {
				p.OnOpen()
			}
		}
		st.Index.Set(idx)
		st.reveal = true
		st.Open.Set(next)
	})

	pick := func(it MenuPickerItem) {
		if it.Disabled {
			return
		}
		st.Open.Set(false)
		if p.OnPick != nil {
			p.OnPick(it.Value)
		}
		if triggerEl.Valid() {
			triggerEl.Focus()
		}
	}

	ui.PopoverBase(trigger, st.Open, func(panel ui.Element) {
		panel.Style(field.SelectPanelStyle(), s.Width(width), s.Radius(theme.Radius2XL), s.Padding(6), s.Gap(4))

		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(34),
			s.Padding(0, 10),
			s.Gap(8),
			s.Align(s.Center),
			s.Radius(theme.RadiusLG),
			s.Background(theme.Colors.Component),
		).Children(func() {
			ui.Icon(lucide.Search).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			input := ui.TextInputBase(st.Query).Placeholder(txt.SearchPlaceholder).OnTextKey(func(k ui.TextKey) bool {
				list := filtered()
				switch k.Key {
				case ui.KeyUp, ui.KeyDown:
					if len(list) > 0 {
						delta := 1
						if k.Key == ui.KeyUp {
							delta = -1
						}
						cur := st.Index.Peek()
						st.Index.Set((cur + len(list) + delta) % len(list))
						st.reveal = true
						return true
					}
				case ui.KeyEnter:
					if k.Mods == 0 && len(list) > 0 {
						pick(list[max(0, min(st.Index.Peek(), len(list)-1))])
						return true
					}
					return false
				case ui.KeyEscape:
					st.Open.Set(false)
					if triggerEl.Valid() {
						triggerEl.Focus()
					}
					return true
				}
				return false
			})
			input.Label(txt.SearchLabel).Style(s.FontSize(12.5), s.Grow(1), s.MinWidth(0), s.Padding(0)).AutoFocus()
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Scrollbars(false).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(field.SelectOptionGap)).Role(ui.RoleListBox).Label(txt.SearchLabel).Children(func() {
				ui.Dynamic(func() {
					_ = st.Query.Get()
					list := filtered()
					if len(list) == 0 {
						ui.Row().Style(s.Height(64), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(0, 12)).Children(func() {
							ui.Text(txt.Empty).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.Ellipsis("…"))
						})
						return
					}
					isSel := ui.NewSelector(st.Index)
					rowEls := make([]ui.Element, len(list))
					for i, it := range list {
						i, it := i, it
						itLabel := it.Label
						if itLabel == "" {
							itLabel = it.Value
						}
						icon := it.Icon
						if icon == nil {
							icon = p.ItemIcon
						}
						checked := it.Checked
						row := ui.ButtonBase().Label(itLabel).Key(it.Value).Role(ui.RoleOption).Checked(checked).PositionInSet(i+1, len(list)).Disabled(it.Disabled).
							Style(
								field.SelectRowStyle(),
								s.Width(s.Fill),
								s.MinHeight(34),
								s.Padding(0, 8),
								s.Gap(8),
								s.Hover(s.Background(theme.Colors.Component)),
								s.When(func() bool { return isSel.Is(i) }, s.Background(theme.Colors.Component)),
							)
						rowEls[i] = row
						row.Children(func() {
							if icon != nil {
								ui.Icon(icon).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
							}
							ui.Text(itLabel).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
							ui.Spacer()
							if checked {
								field.SelectCheck()
							}
						})
						row.OnHover(func(in bool) {
							if in && st.Index.Peek() != i {
								st.Index.Set(i)
							}
						})
						row.OnClick(func() { pick(it) })
					}
					reveal := func(idx int) {
						if st.reveal && idx >= 0 && idx < len(rowEls) && rowEls[idx].Valid() {
							rowEls[idx].ScrollIntoView(ui.ScrollIntoViewOptions{})
							st.reveal = false
						}
					}
					reveal(st.Index.Peek())
					ui.Watch(st.Index.Get, func(idx, _ int) {
						reveal(idx)
					})
				})
			})
		})

		ui.Dynamic(func() {
			var actions []MenuPickerAction
			if p.ActionsFunc != nil {
				actions = p.ActionsFunc()
			}
			if len(actions) == 0 {
				return
			}
			layout.Divider()
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, act := range actions {
					act := act
					row := ui.ButtonBase().Label(act.Label).Role(ui.RoleMenuItem).Style(
						field.SelectRowStyle(),
						s.Width(s.Fill),
						s.MinHeight(34),
						s.Padding(0, 8),
						s.Gap(10),
						s.Hover(s.Background(theme.Colors.Component)),
					)
					row.Children(func() {
						if act.Icon != nil {
							ui.Icon(act.Icon).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(s.Palette.Text))
						}
						ui.Text(act.Label).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
					})
					row.OnClick(func() {
						st.Open.Set(false)
						if act.Run != nil {
							act.Run()
						}
					})
				}
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6})
}
