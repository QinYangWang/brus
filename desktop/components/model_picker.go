package components

import (
	"strings"
	"time"

	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PromptModel keeps the full route for selection and search.
type PromptModel struct {
	Value, Label, Provider string
	NoEffort               bool
}

func (m PromptModel) label() string {
	if m.Label != "" {
		return m.Label
	}
	return m.Value
}

type ModelPickerText struct {
	OtherGroup        string
	DefaultEffort     string
	ModelFallback     string
	TriggerLabel      string
	SearchPlaceholder string
	SearchLabel       string
	ListLabel         string
	EmptyText         string
	EffortTitle       string
	EffortSliderLabel string
}

func (t *ModelPickerText) defaults() ModelPickerText {
	out := ModelPickerText{
		OtherGroup:        "Other models",
		DefaultEffort:     "Default",
		ModelFallback:     "Model",
		TriggerLabel:      "Select model and reasoning effort",
		SearchPlaceholder: "Search models or providers…",
		SearchLabel:       "Search models",
		ListLabel:         "Model list",
		EmptyText:         "No matching models",
		EffortTitle:       "Reasoning effort",
		EffortSliderLabel: "Reasoning effort slider",
	}
	if t == nil {
		return out
	}
	if t.OtherGroup != "" {
		out.OtherGroup = t.OtherGroup
	}
	if t.DefaultEffort != "" {
		out.DefaultEffort = t.DefaultEffort
	}
	if t.ModelFallback != "" {
		out.ModelFallback = t.ModelFallback
	}
	if t.TriggerLabel != "" {
		out.TriggerLabel = t.TriggerLabel
	}
	if t.SearchPlaceholder != "" {
		out.SearchPlaceholder = t.SearchPlaceholder
	}
	if t.SearchLabel != "" {
		out.SearchLabel = t.SearchLabel
	}
	if t.ListLabel != "" {
		out.ListLabel = t.ListLabel
	}
	if t.EmptyText != "" {
		out.EmptyText = t.EmptyText
	}
	if t.EffortTitle != "" {
		out.EffortTitle = t.EffortTitle
	}
	if t.EffortSliderLabel != "" {
		out.EffortSliderLabel = t.EffortSliderLabel
	}
	return out
}

func groupedModels(models []PromptModel, query string, otherGroup ...string) []PromptModel {
	fallback := "Other models"
	if len(otherGroup) > 0 && otherGroup[0] != "" {
		fallback = otherGroup[0]
	}
	groups := make(map[string][]PromptModel)
	var order []string
	for _, m := range models {
		if m.Provider == "" {
			if prefix, _, ok := strings.Cut(m.Value, "/"); ok {
				m.Provider = prefix
			}
			if m.Provider == "" {
				m.Provider = fallback
			}
		}
		if query != "" && !strings.Contains(strings.ToLower(m.Value+" "+m.Label+" "+m.Provider), query) {
			continue
		}
		if _, ok := groups[m.Provider]; !ok {
			order = append(order, m.Provider)
		}
		groups[m.Provider] = append(groups[m.Provider], m)
	}
	list := make([]PromptModel, 0, len(models))
	for _, name := range order {
		list = append(list, groups[name]...)
	}
	return list
}

type PromptState struct {
	Open    *ui.Signal[bool]
	Query   *ui.Signal[string]
	Index   *ui.Signal[int]
	Rich    *ui.Signal[bool]
	Mention PromptMenuState
	FileRef PromptMenuState
	reveal  bool
}

func (st *PromptState) init() {
	if st.Open == nil {
		st.Open = ui.NewSignal(false)
	}
	if st.Query == nil {
		st.Query = ui.NewSignal("")
	}
	if st.Index == nil {
		st.Index = ui.NewSignal(-1)
	}
	if st.Rich == nil {
		st.Rich = ui.NewSignal(false)
	}
	st.Mention.init()
	st.FileRef.init()
}

var EffortLevels = []string{"", "low", "medium", "high"}
var effortShortLabels = []string{"Default", "Low", "Medium", "High"}

func effortIndex(e string) int {
	for i, v := range EffortLevels {
		if e == v {
			return i
		}
	}
	return 0
}

func modelIcon(m PromptModel, size float32) {
	if icon, _ := BrandIcon(m.Value); icon != nil {
		ProviderBrandIcon(m.Value, size, s.Palette.Text)
	} else {
		ui.Icon(lucide.Code).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
	}
}

func thinkingModelSelect(o PromptOptions, st *PromptState, focusInput func()) {
	st.init()
	txt := func() ModelPickerText { return o.PickerText.defaults() }
	effortLabel := func(idx int) string {
		if idx == 0 {
			return txt().DefaultEffort
		}
		return effortShortLabels[idx]
	}
	models := func() []PromptModel {
		if o.ModelsFunc != nil {
			return o.ModelsFunc()
		}
		return o.Models
	}
	curModelVal := func() string {
		if o.ModelFunc != nil {
			return o.ModelFunc()
		}
		return o.Model
	}
	curEffortVal := func() string {
		if o.EffortFunc != nil {
			return o.EffortFunc()
		}
		return o.Effort
	}
	isDisabled := func() bool {
		return o.isBusy() || o.isDisabled() || o.isLockProfile() || len(models()) == 0
	}
	current := func() PromptModel {
		val := curModelVal()
		for _, m := range models() {
			if m.Value == val {
				return m
			}
		}
		return PromptModel{Label: txt().ModelFallback, NoEffort: true}
	}

	ui.Watch(isDisabled, func(d, _ bool) {
		if d {
			st.Open.Set(false)
			st.Query.Set("")
		}
	})
	ui.Watch(st.Open.Get, func(open, _ bool) {
		if !open {
			st.Query.Set("")
			st.Index.Set(-1)
		}
	})

	trigger := ui.ButtonBase().Label(txt().TriggerLabel).Style(
		s.Height(28),
		s.Radius(theme.RadiusFull),
		s.MinWidth(0),
		s.Shrink(1),
		s.Padding(0, 9),
		s.Gap(5),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Background(s.Transparent),
		s.Hover(s.Background(theme.Colors.Component)),
		s.Pressed(s.Background(theme.Colors.ComponentActive)),
		theme.FocusRing,
	).Disabled(isDisabled).Tooltip(func() string { return current().Value })
	trigger.Children(func() {
		ui.Text(func() string { return current().label() }).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MinWidth(0), s.Shrink(1), s.MaxWidth(170), s.MaxLines(1), s.Ellipsis("…"))
		ui.Show(func() bool { return !current().NoEffort }, func() {
			ui.Text(func() string { return effortLabel(effortIndex(curEffortVal())) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
	})
	trigger.OnClick(func() {
		next := !st.Open.Peek()
		st.Query.Set("")
		idx := -1
		if next {
			list := groupedModels(models(), "", txt().OtherGroup)
			idx = 0
			val := curModelVal()
			for i, m := range list {
				if m.Value == val {
					idx = i
					break
				}
			}
		}
		st.Index.Set(idx)
		st.reveal = true
		st.Open.Set(next)
	})
	pick := func(m PromptModel) {
		st.Open.Set(false)
		if m.Value != curModelVal() && o.OnModel != nil {
			o.OnModel(m.Value)
		}
		if focusInput != nil {
			focusInput()
		}
	}

	ui.PopoverBase(trigger, st.Open, func(panel ui.Element) {
		panel.Style(field.SelectPanelStyle(), s.Width(316), s.Gap(4))
		filtered := func() []PromptModel {
			q := strings.ToLower(strings.TrimSpace(st.Query.Get()))
			return groupedModels(models(), q, txt().OtherGroup)
		}
		ui.Watch(st.Query.Get, func(q, prev string) {
			if q != prev {
				st.Index.Set(0)
				st.reveal = true
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(lucide.Search).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
			input := ui.TextInputBase(st.Query).Placeholder(txt().SearchPlaceholder).OnTextKey(func(k ui.TextKey) bool {
				list := groupedModels(models(), strings.ToLower(strings.TrimSpace(st.Query.Peek())), txt().OtherGroup)
				switch k.Key {
				case ui.KeyUp, ui.KeyDown:
					if n := len(list); n > 0 {
						delta := 1
						if k.Key == ui.KeyUp {
							delta = -1
						}
						cur := st.Index.Peek()
						if cur < 0 {
							cur = 0
						}
						st.Index.Set((cur + n + delta) % n)
						st.reveal = true
					}
				case ui.KeyEnter:
					if len(list) > 0 {
						idx := max(0, min(st.Index.Peek(), len(list)-1))
						pick(list[idx])
					}
				case ui.KeyEscape:
					st.Open.Set(false)
					if focusInput != nil {
						focusInput()
					}
				default:
					return false
				}
				return true
			})
			input.Label(txt().SearchLabel).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0), s.Padding(0)).AutoFocus()
		})

		layout.Divider()

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(288)).Scrollbars(false).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(field.SelectOptionGap)).Role(ui.RoleListBox).Label(txt().ListLabel).Children(func() {
				ui.Dynamic(func() {
					list := filtered()
					if len(list) == 0 {
						ui.Row().Style(s.Height(48), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(txt().EmptyText).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
						return
					}
					isSel := ui.NewSelector(st.Index)
					rowEls := make([]ui.Element, len(list))
					curModel := curModelVal()
					baseRowStyle := s.Of(field.SelectRowStyle(), s.Width(s.Fill), s.Height(34))
					for i, m := range list {
						i, m := i, m
						if i == 0 || list[i-1].Provider != m.Provider {
							headerStyle := s.Of(s.Width(s.Fill), s.Height(23), s.Padding(0, 9), s.Align(s.Center))
							if i > 0 {
								headerStyle = s.Of(headerStyle, s.Margin(5, 0, 0, 0))
							}
							ui.Row().Key("provider:" + m.Provider).Style(headerStyle).Children(func() {
								ui.Text(m.Provider).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
							})
						}
						active := m.Value == curModel
						row := ui.ButtonBase().Label(m.label()).Key(m.Value).Role(ui.RoleOption).Checked(active).PositionInSet(i+1, len(list)).
							Style(baseRowStyle, s.When(func() bool { return isSel.Is(i) }, s.Background(theme.Colors.Component))).Tooltip(m.Value)
						rowEls[i] = row
						row.Children(func() {
							modelIcon(m, 16)
							ui.Text(m.label()).Style(s.FontSize(13), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
							ui.Spacer()
							if active {
								field.SelectCheck()
							}
						})
						row.OnHover(func(in bool) {
							if in && st.Index.Peek() != i {
								st.Index.Set(i)
							}
						})
						row.OnClick(func() { pick(m) })
					}
					reveal := func(idx int) {
						if st.reveal && idx >= 0 && idx < len(rowEls) {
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

		ui.Show(func() bool { return !current().NoEffort && o.OnEffort != nil }, func() {
			effortFooter(panel, func() int { return effortIndex(curEffortVal()) }, o.OnEffort, txt())
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 6})
}

func effortFooter(panel ui.Element, getLevel func() int, change func(string), txt ModelPickerText) {
	effortLabel := func(idx int) string {
		if idx == 0 {
			return txt.DefaultEffort
		}
		return effortShortLabels[idx]
	}
	layout.Divider()
	last := len(EffortLevels) - 1
	val := ui.NewSignal(ui.Untrack(func() float64 { return float64(getLevel()) }))
	ui.Watch(func() float64 { return float64(getLevel()) }, func(lvl, _ float64) {
		if val.Peek() != lvl {
			val.Set(lvl)
		}
	})
	step := func(delta int) {
		n := (getLevel() + delta + len(EffortLevels)) % len(EffortLevels)
		val.Set(float64(n))
		change(EffortLevels[n])
	}
	panel.OnShortcut(0, ui.KeyTab, func() { step(1) })
	panel.OnShortcut(ui.Shift, ui.KeyTab, func() { step(-1) })

	pos := ui.AnimateTo(func() float32 { return float32(val.Get()) }, ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut})
	ui.Column().Style(s.Width(s.Fill), s.Padding(6, 9, 2), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(txt.EffortTitle).Style(s.FontSize(12), s.FontWeight(s.Medium))
			ui.Text(func() string {
				return effortLabel(max(0, min(int(val.Get()+0.5), last)))
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			display.Kbd("Tab", display.KbdProps{Size: display.KbdSM, Fit: true})
		})
		slider := ui.SliderBase(val, 0, float64(last), ui.SliderOptions{Step: 1}).Style(s.Width(s.Fill), s.Height(26), s.Padding(0, 8, 0, 8)).Label(txt.EffortSliderLabel)
		slider.Value(func() string { return effortLabel(max(0, min(int(val.Get()+0.5), last))) })
		ui.Watch(val.Get, func(v, _ float64) {
			idx := max(0, min(int(v+0.5), last))
			if idx != getLevel() {
				change(EffortLevels[idx])
			}
		})
		ui.Effect(func() {
			pos.Get()
			slider.Repaint()
		})
		slider.Draw(func(p *ui.Painter, r ui.Rect) {
			x, y := r.X+8, r.Y+r.H/2
			gap := (r.W - 16) / float32(last)
			cp := pos.Peek()
			p.Fill(ui.Rect{X: x, Y: y - 1.5, W: r.W - 16, H: 3}, s.Palette.Border, 1.5)
			p.Fill(ui.Rect{X: x, Y: y - 1.5, W: gap * cp, H: 3}, s.Palette.Accent, 1.5)
			for i := 0; i <= last; i++ {
				color := s.Palette.TextMuted
				if float32(i) <= cp {
					color = s.Palette.Accent
				}
				p.Fill(ui.Rect{X: x + gap*float32(i) - 2.5, Y: y - 2.5, W: 5, H: 5}, color, 2.5)
			}
			center := x + gap*cp
			p.Fill(ui.Rect{X: center - 7, Y: y - 7, W: 14, H: 14}, s.Palette.Accent, 7)
			p.Fill(ui.Rect{X: center - 4.5, Y: y - 4.5, W: 9, H: 9}, s.Palette.Surface, 4.5)
		})
	})
}
