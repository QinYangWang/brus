package components

import (
	"fmt"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ModelDropdownText holds optional localized labels for ModelDropdown.
type ModelDropdownText struct {
	SelectModels      string
	SelectedCountFmt  string
	SearchPlaceholder string
	SearchSuffix      string
	SelectAllLabel    string
	SelectAll         string
	ClearLabel        string
	Clear             string
	EmptyText         string
	ScrollUp          string
	ScrollDown        string
}

func (t *ModelDropdownText) defaults() ModelDropdownText {
	out := ModelDropdownText{
		SelectModels:      "选择模型",
		SelectedCountFmt:  "已选 %d 个模型",
		SearchPlaceholder: "搜索模型…",
		SearchSuffix:      "搜索",
		SelectAllLabel:    "全选模型",
		SelectAll:         "全选",
		ClearLabel:        "清空模型选择",
		Clear:             "清空",
		EmptyText:         "没有匹配的模型",
	}
	if t == nil {
		return out
	}
	if t.SelectModels != "" {
		out.SelectModels = t.SelectModels
	}
	if t.SelectedCountFmt != "" {
		out.SelectedCountFmt = t.SelectedCountFmt
	}
	if t.SearchPlaceholder != "" {
		out.SearchPlaceholder = t.SearchPlaceholder
	}
	if t.SearchSuffix != "" {
		out.SearchSuffix = t.SearchSuffix
	}
	if t.SelectAllLabel != "" {
		out.SelectAllLabel = t.SelectAllLabel
	}
	if t.SelectAll != "" {
		out.SelectAll = t.SelectAll
	}
	if t.ClearLabel != "" {
		out.ClearLabel = t.ClearLabel
	}
	if t.Clear != "" {
		out.Clear = t.Clear
	}
	if t.EmptyText != "" {
		out.EmptyText = t.EmptyText
	}
	if t.ScrollUp != "" {
		out.ScrollUp = t.ScrollUp
	}
	if t.ScrollDown != "" {
		out.ScrollDown = t.ScrollDown
	}
	if out.ScrollUp == "" || out.ScrollDown == "" {
		out.ScrollUp, out.ScrollDown = field.DefaultScrollLabels()
	}
	return out
}

// ModelDropdownState holds the open state and search query for a ModelDropdown.
type ModelDropdownState struct {
	Open  *ui.Signal[bool]
	Query *ui.Signal[string]
	Text  *ModelDropdownText
}

func (st *ModelDropdownState) init() {
	if st.Open == nil {
		st.Open = ui.NewSignal(false)
	}
	if st.Query == nil {
		st.Query = ui.NewSignal("")
	}
}

// ModelDropdown renders a compact searchable multi/single-select model picker.
func ModelDropdown(label string, options, selected []string, st *ModelDropdownState, single bool, disabled bool, onChange func([]string), fallbackBrand ...string) {
	brandFallback := ""
	if len(fallbackBrand) > 0 {
		brandFallback = fallbackBrand[0]
	}
	if st == nil {
		st = &ModelDropdownState{}
	}
	st.init()
	txt := st.Text.defaults()
	summary := txt.SelectModels
	if len(selected) == 1 {
		summary = selected[0]
	} else if len(selected) > 1 {
		summary = fmt.Sprintf(txt.SelectedCountFmt, len(selected))
	}

	trigger := ui.ButtonBase().Label(label).Style(
		s.Height(30),
		s.Width(168),
		s.MinWidth(104),
		s.Shrink(1),
		s.Radius(theme.RadiusLG),
		s.Padding(0, 10),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Background(theme.Colors.ComponentOnContainerStrong),
		theme.ShadowDefault,
		s.Hover(s.Background(theme.Colors.ComponentOnContainerStrongHv)),
		theme.FocusRing,
	).Disabled(disabled || len(options) == 0).Tooltip(summary)
	trigger.Children(func() {
		ui.Text(summary).Style(s.FontSize(12.5), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"), s.TextColor(s.Palette.Text))
		ui.Icon(lucide.ChevronDown).Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
	})
	trigger.OnClick(func() {
		st.Open.Set(!st.Open.Peek())
		st.Query.Set("")
	})

	ui.PopoverBase(trigger, st.Open, func(panel ui.Element) {
		panel.Style(field.SelectPanelStyle(), s.Width(380), s.MaxWidth(s.Percent(92)), s.Padding(8), s.Gap(8))

		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(34),
			s.Padding(0, 10),
			s.Gap(8),
			s.Align(s.Center),
			s.Radius(theme.RadiusMD),
			s.Background(theme.Colors.Component),
		).Children(func() {
			ui.Icon(lucide.Search).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			qi := ui.TextInputBase(st.Query).Placeholder(txt.SearchPlaceholder).OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					st.Open.Set(false)
					return true
				}
				return false
			})
			qi.Label(label+txt.SearchSuffix).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0), s.Padding(2, 0)).AutoFocus()
		})

		if !single {
			ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Padding(0, 6), s.Gap(14), s.Align(s.Center)).Children(func() {
				selAll := action.Button(txt.SelectAll, action.ButtonProps{Variant: action.Link, Size: action.SizeSM}).Label(txt.SelectAllLabel).Style(s.Height(24))
				selAll.OnClick(func() {
					if onChange != nil {
						onChange(append([]string(nil), options...))
					}
				})
				clr := action.Button(txt.Clear, action.ButtonProps{Variant: action.Link, Size: action.SizeSM}).Label(txt.ClearLabel).Style(s.Height(24))
				clr.OnClick(func() {
					if onChange != nil {
						onChange(nil)
					}
				})
				ui.Spacer()
				ui.Text(fmt.Sprintf(txt.SelectedCountFmt, len(selected))).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			})
		}

		// Six complete 44px rows with 4px gaps = 284px: never half-clips a row.
		field.ScrollArrows(ui.NewScrollState(), 284, txt.ScrollUp, txt.ScrollDown, func() {
			ui.Dynamic(func() {
				query := strings.ToLower(strings.TrimSpace(st.Query.Get()))
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					count := 0
					for _, opt := range options {
						if query != "" && !strings.Contains(strings.ToLower(opt), query) {
							continue
						}
						count++
						opt := opt
						name, route := splitModelRoute(opt)
						isSel := containsString(selected, opt)
						row := ui.ButtonBase().Label(opt).Key("model-opt:"+opt).Role(ui.RoleOption).Checked(isSel).Style(
							s.Width(s.Fill),
							s.Height(44),
							s.NoShrink(true),
							s.Radius(theme.RadiusMD),
							s.Padding(0, 12),
							s.Gap(10),
							s.Align(s.Center),
							s.Justify(s.Start),
							s.Background(s.Transparent),
							s.Hover(s.Background(theme.Colors.Component)),
							theme.FocusRing,
						).Tooltip(opt)
						row.Children(func() {
							providerLogoSlot(ModelBrandKey(opt, brandFallback), 16, 18)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Justify(s.Center)).Children(func() {
								ui.Text(name).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
								if route != "" {
									ui.Text(route).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.Ellipsis("…"))
								}
							})
							if isSel {
								ui.Icon(lucide.Check).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(theme.Colors.ForegroundBrand))
							}
						})
						row.OnClick(func() {
							if single {
								st.Open.Set(false)
								st.Query.Set("")
								if onChange != nil {
									onChange([]string{opt})
								}
							} else if onChange != nil {
								onChange(toggleString(selected, opt))
							}
						})
					}
					if count == 0 {
						ui.Text(txt.EmptyText).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(10, 8))
					}
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}

func splitModelRoute(id string) (name, route string) {
	if i := strings.LastIndex(id, "/"); i > 0 && i < len(id)-1 {
		return id[i+1:], id[:i]
	}
	return id, ""
}

func containsString(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func toggleString(list []string, v string) []string {
	out := make([]string, 0, len(list)+1)
	found := false
	for _, item := range list {
		if item == v {
			found = true
			continue
		}
		out = append(out, item)
	}
	if !found {
		out = append(out, v)
	}
	return out
}

// ModelBrandKey resolves the brand icon key for a model from its route/model
// family first, then from the provider fallback label or base URL.
func ModelBrandKey(modelID, fallbackProvider string) string {
	if k, ok := normalizeBrandKey(modelID); ok {
		return k
	}
	if k, ok := normalizeBrandKey(fallbackProvider); ok {
		return k
	}
	return fallbackProvider
}

// ModelChip renders a model tag with its provider logo for the Devices page.
func ModelChip(label, modelID, fallbackProvider string) ui.Element {
	return ui.Row().Style(
		s.Height(26),
		s.Padding(0, 9),
		s.Gap(6),
		s.Align(s.Center),
		s.Radius(theme.RadiusMD),
		s.Background(theme.Colors.ComponentOnContainerStrong),
		theme.ShadowDefault,
	).Children(func() {
		providerLogoSlot(ModelBrandKey(modelID, fallbackProvider), 14, 14)
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
	})
}

func providerLogoSlot(brandKey string, iconSize, slotWidth float32) ui.Element {
	return ui.Box().Style(
		s.Width(slotWidth),
		s.Height(iconSize),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	).Children(func() {
		ProviderBrandIcon(brandKey, iconSize, s.Palette.Text)
	})
}
