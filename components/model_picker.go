package components

import (
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type PromptModel struct {
	Value, Label, Provider, Subtitle string
	NoEffort                         bool
}

func (m PromptModel) label() string {
	if m.Label != "" {
		return m.Label
	}
	return m.Value
}

func (m PromptModel) subtitle() string {
	if m.Subtitle != "" {
		return m.Subtitle
	}
	return m.Provider
}

type ModelPickerText struct {
	OtherGroup            string
	DefaultEffort         string
	ModelFallback         string
	TriggerLabel          string
	SearchPlaceholder     string
	SearchLabel           string
	ListLabel             string
	EmptyText             string
	EffortTitle           string
	RecentGroup           string
	SwitchProviderLabel   string
	EffortMenuDescription string
}

func (t *ModelPickerText) defaults() ModelPickerText {
	out := ModelPickerText{
		OtherGroup:            "Other models",
		DefaultEffort:         "Default",
		ModelFallback:         "Model",
		TriggerLabel:          "Select model and reasoning effort",
		SearchPlaceholder:     "Search models",
		SearchLabel:           "Search models",
		ListLabel:             "Model list",
		EmptyText:             "No matching models",
		EffortTitle:           "Reasoning effort",
		RecentGroup:           "Recently used",
		SwitchProviderLabel:   "Switch provider",
		EffortMenuDescription: "Deeper reasoning for complex tasks, uses more tokens.",
	}
	if t == nil {
		return out
	}
	for _, kv := range [][2]*string{
		{&out.OtherGroup, &t.OtherGroup},
		{&out.DefaultEffort, &t.DefaultEffort},
		{&out.ModelFallback, &t.ModelFallback},
		{&out.TriggerLabel, &t.TriggerLabel},
		{&out.SearchPlaceholder, &t.SearchPlaceholder},
		{&out.SearchLabel, &t.SearchLabel},
		{&out.ListLabel, &t.ListLabel},
		{&out.EmptyText, &t.EmptyText},
		{&out.EffortTitle, &t.EffortTitle},
		{&out.RecentGroup, &t.RecentGroup},
		{&out.SwitchProviderLabel, &t.SwitchProviderLabel},
		{&out.EffortMenuDescription, &t.EffortMenuDescription},
	} {
		if *kv[1] != "" {
			*kv[0] = *kv[1]
		}
	}
	return out
}

type PromptState struct {
	Open            *ui.Signal[bool]
	Query           *ui.Signal[string]
	Index           *ui.Signal[int]
	Rich            *ui.Signal[bool]
	EffortMenu      *ui.Signal[bool]
	ProviderMenu    *ui.Signal[bool]
	ContextOpen     *ui.Signal[bool]
	ContextExpanded *ui.Signal[bool]
	Mention         PromptMenuState
	reveal          bool

	thumbs     map[string]*ui.Bitmap
	attachSeen map[string]bool
	attachAnim map[string]*ui.Animated
	attachProg map[string]func() float32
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
	if st.EffortMenu == nil {
		st.EffortMenu = ui.NewSignal(false)
	}
	if st.ProviderMenu == nil {
		st.ProviderMenu = ui.NewSignal(false)
	}
	if st.ContextOpen == nil {
		st.ContextOpen = ui.NewSignal(false)
	}
	if st.ContextExpanded == nil {
		st.ContextExpanded = ui.NewSignal(false)
	}
	st.Mention.init()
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

func modelProvider(m PromptModel, otherGroup string) string {
	if m.Provider != "" {
		return m.Provider
	}
	if prefix, _, ok := strings.Cut(m.Value, "/"); ok && prefix != "" {
		return prefix
	}
	return otherGroup
}

type modelSection struct {
	key    string
	title  string
	models []PromptModel
}

func modelSections(models []PromptModel, recent []string, query, otherGroup string) ([]modelSection, []PromptModel) {
	norm := make([]PromptModel, 0, len(models))
	byValue := make(map[string]PromptModel, len(models))
	groups := make(map[string][]PromptModel)
	var order []string
	for _, m := range models {
		m.Provider = modelProvider(m, otherGroup)
		norm = append(norm, m)
		if _, ok := byValue[m.Value]; !ok {
			byValue[m.Value] = m
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	for _, m := range norm {
		if q != "" && !strings.Contains(strings.ToLower(m.Value+" "+m.Label+" "+m.Provider), q) {
			continue
		}
		if _, ok := groups[m.Provider]; !ok {
			order = append(order, m.Provider)
		}
		groups[m.Provider] = append(groups[m.Provider], m)
	}

	var sections []modelSection
	var flat []PromptModel
	if q == "" {
		var recentModels []PromptModel
		seen := map[string]bool{}
		for _, v := range recent {
			m, ok := byValue[v]
			if !ok || seen[v] {
				continue
			}
			seen[v] = true
			recentModels = append(recentModels, m)
			if len(recentModels) >= 2 {
				break
			}
		}
		if len(recentModels) > 0 {
			sections = append(sections, modelSection{key: "recent", models: recentModels})
			flat = append(flat, recentModels...)
		}
	}
	for _, p := range order {
		sections = append(sections, modelSection{key: "prov:" + p, title: p, models: groups[p]})
		flat = append(flat, groups[p]...)
	}
	return sections, flat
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
	recent := func() []string {
		if o.RecentModelsFunc != nil {
			return o.RecentModelsFunc()
		}
		return o.RecentModels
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
				m.Provider = modelProvider(m, txt().OtherGroup)
				return m
			}
		}
		return PromptModel{Label: txt().ModelFallback, NoEffort: true}
	}

	ui.Watch(isDisabled, func(d, _ bool) {
		if d {
			st.Open.Set(false)
			st.Query.Set("")
			st.EffortMenu.Set(false)
			st.ProviderMenu.Set(false)
		}
	})
	ui.Watch(st.Query.Get, func(q, prev string) {
		if q != prev {
			st.Index.Set(0)
			st.reveal = true
		}
	})
	ui.Watch(st.Open.Get, func(open, _ bool) {
		st.EffortMenu.Set(false)
		st.ProviderMenu.Set(false)
		if !open {
			st.Query.Set("")
			st.Index.Set(-1)
		}
	})

	trigger := ui.ButtonBase().Label(txt().TriggerLabel).Style(
		s.Height(32),
		s.Radius(theme.Radius2XL),
		s.MinWidth(0),
		s.Shrink(1),
		s.Padding(0, 4, 0, 8),
		s.Gap(2),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Background(theme.Colors.ComposerCard),
		s.Hover(s.Background(theme.Colors.ComposerHover)),
		theme.FocusRing,
	).Disabled(isDisabled).Tooltip(func() string { return current().Value })
	trigger.Children(func() {
		ui.Text(func() string { return current().label() }).Style(s.FontSize(14), s.FixedLineHeight(20), s.FontWeight(s.Medium), s.Padding(0, 2), s.TextColor(theme.Colors.LabelSecondary), s.MinWidth(0), s.Shrink(1), s.MaxWidth(170), s.MaxLines(1), s.Ellipsis("…"))
		ui.Show(func() bool { return !current().NoEffort }, func() {
			ui.Text(func() string { return "· " + effortLabel(effortIndex(curEffortVal())) }).Style(s.FontSize(12), s.FixedLineHeight(18), s.TextColor(theme.Colors.LabelTertiary), s.NoShrink(true))
		})
		ui.DynamicOn(st.Open.Get, func(open bool) {
			ic := lucide.ChevronDown
			if open {
				ic = lucide.ChevronUp
			}
			ui.Icon(ic).Style(s.Width(18), s.Height(18), s.NoShrink(true), s.TextColor(theme.Colors.LabelSecondary))
		})
	})
	trigger.OnClick(func() {
		next := !st.Open.Peek()
		st.Query.Set("")
		idx := 0
		if next {
			_, flat := modelSections(models(), recent(), "", txt().OtherGroup)
			for i, m := range flat {
				if m.Value == curModelVal() {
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
		panel.Style(field.SelectPanelStyle(), s.Width(332), s.Radius(theme.Radius2XL), s.Padding(6), s.Gap(2))

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(350)).Scrollbars(false).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(field.SelectOptionGap)).Role(ui.RoleListBox).Label(txt().ListLabel).Children(func() {
				ui.DynamicOn(func() string {
					_, flat := modelSections(models(), recent(), st.Query.Get(), txt().OtherGroup)
					parts := make([]string, 0, len(flat)+2)
					parts = append(parts, st.Query.Get(), curModelVal())
					for _, m := range flat {
						parts = append(parts, m.Value)
					}
					return strings.Join(parts, "\x1e")
				}, func(string) {
					sections, flat := modelSections(models(), recent(), st.Query.Peek(), txt().OtherGroup)
					if len(flat) == 0 {
						ui.Row().Style(s.Height(48), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(txt().EmptyText).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
						return
					}
					isSel := ui.NewSelector(st.Index)
					rowEls := make([]ui.Element, len(flat))
					curModel := curModelVal()
					flatIdx := 0
					for secIdx, sec := range sections {
						if sec.title != "" || sec.key == "recent" {
							if secIdx > 0 {
								layout.Divider()
							}
							ui.Row().Key(sec.key).Style(s.Width(s.Fill), s.Height(26), s.Padding(4, 10, 2, 10), s.Align(s.Center)).Children(func() {
								label := sec.title
								if sec.key == "recent" {
									label = txt().RecentGroup
								}
								ui.Text(label).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.Ellipsis("…"))
							})
						}
						for _, m := range sec.models {
							i := flatIdx
							m := m
							flatIdx++
							active := m.Value == curModel
							sub := m.subtitle()
							baseStyle := s.Of(field.SelectRowStyle(), s.Width(s.Fill), s.MinHeight(44), s.Padding(5, 10), s.Align(s.Center))
							row := ui.ButtonBase().Label(m.label()).Key(sec.key+":"+m.Value).Role(ui.RoleOption).Checked(active).PositionInSet(i+1, len(flat)).
								Style(baseStyle, s.When(func() bool { return isSel.Is(i) }, s.Background(theme.Colors.Component))).Tooltip(m.Value)
							rowEls[i] = row
							row.Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
									ui.Text(m.label()).Style(s.FontSize(13), s.MaxLines(1), s.Ellipsis("…"), s.TextColor(s.Palette.Text))
									if sub != "" {
										ui.Text(sub).Style(s.FontSize(11.5), s.MaxLines(1), s.Ellipsis("…"), s.TextColor(s.Palette.TextMuted))
									}
								})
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

		layout.Divider()

		providerRow := action.ButtonSlot(txt().SwitchProviderLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).
			Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Radius(theme.RadiusMD), s.Background(s.Transparent), s.Hover(s.Background(theme.Colors.Component)))
		providerRow.Children(func() {
			ui.Text(txt().SwitchProviderLabel).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
			ui.Spacer()
			ui.Text(func() string { return current().Provider }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxWidth(130), s.MaxLines(1), s.Ellipsis("…"))
			ui.Icon(lucide.ChevronRight).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
		})
		providerRow.OnClick(func() {
			st.EffortMenu.Set(false)
			st.ProviderMenu.Set(!st.ProviderMenu.Peek())
		})

		ui.Show(func() bool { return !current().NoEffort && o.OnEffort != nil }, func() {
			effortRow := action.ButtonSlot(txt().EffortTitle, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).
				Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Radius(theme.RadiusMD), s.Background(s.Transparent), s.Hover(s.Background(theme.Colors.Component)))
			effortRow.Children(func() {
				ui.Text(txt().EffortTitle).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
				ui.Spacer()
				ui.Text(func() string { return effortLabel(effortIndex(curEffortVal())) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Icon(lucide.ChevronRight).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			})
			effortRow.OnClick(func() {
				st.ProviderMenu.Set(false)
				st.EffortMenu.Set(!st.EffortMenu.Peek())
			})

			ui.PopoverBase(effortRow, st.EffortMenu, func(fly ui.Element) {
				fly.Style(field.SelectPanelStyle(), s.Width(252), s.Radius(theme.RadiusXL), s.Padding(6), s.Gap(2))
				ui.Text(txt().EffortMenuDescription).Style(s.FontSize(11.5), s.FixedLineHeight(17), s.TextColor(s.Palette.TextMuted), s.Padding(4, 6, 8, 6))
				curIdx := effortIndex(curEffortVal())
				for i, lvl := range EffortLevels {
					i, lvl := i, lvl
					lbl := effortLabel(i)
					active := i == curIdx
					r := ui.ButtonBase().Label(lbl).Role(ui.RoleOption).Checked(active).Style(
						field.SelectRowStyle(), s.Width(s.Fill), s.Height(32), s.Padding(0, 8),
						s.Hover(s.Background(theme.Colors.Component)),
						s.When(func() bool { return active }, s.Background(theme.Colors.Component)),
					)
					r.Children(func() {
						ui.Text(lbl).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
						ui.Spacer()
						if active {
							field.SelectCheck()
						}
					})
					r.OnClick(func() {
						if o.OnEffort != nil {
							o.OnEffort(lvl)
						}
						st.EffortMenu.Set(false)
						st.Open.Set(false)
						if focusInput != nil {
							focusInput()
						}
					})
				}
			}, ui.Placement{Side: ui.SideRight, Offset: 6})
		})

		layout.Divider()

		ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(lucide.Search).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			input := ui.TextInputBase(st.Query).Placeholder(txt().SearchPlaceholder).OnTextKey(func(k ui.TextKey) bool {
				_, list := modelSections(models(), recent(), st.Query.Peek(), txt().OtherGroup)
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
					if k.Mods == 0 && len(list) > 0 {
						idx := max(0, min(st.Index.Peek(), len(list)-1))
						pick(list[idx])
						return true
					}
					return false
				case ui.KeyEscape:
					if st.EffortMenu.Peek() {
						st.EffortMenu.Set(false)
						return true
					}
					if st.ProviderMenu.Peek() {
						st.ProviderMenu.Set(false)
						return true
					}
					st.Open.Set(false)
					if focusInput != nil {
						focusInput()
					}
				default:
					return false
				}
				return true
			})
			input.Label(txt().SearchLabel).Style(s.FontSize(12.5), s.Grow(1), s.MinWidth(0), s.Padding(0)).AutoFocus()
		})

		ui.PopoverBase(providerRow, st.ProviderMenu, func(fly ui.Element) {
			fly.Style(field.SelectPanelStyle(), s.Width(224), s.Radius(theme.RadiusXL), s.Padding(6), s.Gap(2))
			type provEntry struct {
				name  string
				model PromptModel
			}
			var provs []provEntry
			seen := map[string]bool{}
			for _, m := range models() {
				p := modelProvider(m, txt().OtherGroup)
				if seen[p] {
					continue
				}
				seen[p] = true
				m.Provider = p
				provs = append(provs, provEntry{name: p, model: m})
			}
			curProv := current().Provider
			for _, pe := range provs {
				pe := pe
				active := pe.name == curProv
				r := ui.ButtonBase().Label(pe.name).Role(ui.RoleOption).Checked(active).Style(
					field.SelectRowStyle(), s.Width(s.Fill), s.Height(32), s.Padding(0, 8),
					s.Hover(s.Background(theme.Colors.Component)),
				)
				r.Children(func() {
					ui.Text(pe.name).Style(s.FontSize(12.5), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
					ui.Spacer()
					if active {
						field.SelectCheck()
					}
				})
				r.OnClick(func() { pick(pe.model) })
			}
		}, ui.Placement{Side: ui.SideRight, Offset: 6})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 6})
}
