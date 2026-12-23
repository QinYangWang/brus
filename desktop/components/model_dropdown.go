package components

import (
	"fmt"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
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
func ModelDropdown(label string, options, selected []string, st *ModelDropdownState, single bool, disabled bool, onChange func([]string)) {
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

	trigger := ui.ButtonBase().Label(label).Style(field.SelectTriggerStyle(), s.Width(160), s.MinWidth(108)).Disabled(disabled || len(options) == 0).Tooltip(summary)
	trigger.Children(func() {
		ui.Text(summary).Style(field.SelectLabelStyle())
		field.SelectArrow()
	})
	trigger.OnClick(func() {
		st.Open.Set(!st.Open.Peek())
		st.Query.Set("")
	})

	ui.PopoverBase(trigger, st.Open, func(panel ui.Element) {
		panel.Style(field.SelectPanelStyle(), s.Width(280), s.Gap(4))

		ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 6), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(lucide.Search).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
			qi := ui.TextInputBase(st.Query).Placeholder(txt.SearchPlaceholder).OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					st.Open.Set(false)
					return true
				}
				return false
			})
			qi.Label(label+txt.SearchSuffix).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0), s.Padding(2, 0)).AutoFocus()
		})

		layout.Divider()

		if !single {
			ui.Row().Style(s.Width(s.Fill), s.Height(26), s.Padding(0, 4), s.Gap(6), s.Align(s.Center)).Children(func() {
				action.Button(txt.SelectAll, action.ButtonProps{Variant: action.Tertiary, Size: action.SizeSM}).Label(txt.SelectAllLabel).OnClick(func() {
					if onChange != nil {
						onChange(append([]string(nil), options...))
					}
				})
				action.Button(txt.Clear, action.ButtonProps{Variant: action.Tertiary, Size: action.SizeSM}).Label(txt.ClearLabel).OnClick(func() {
					if onChange != nil {
						onChange(nil)
					}
				})
			})
		}

		layout.ScrollAreaMax(240).Scrollbars(false).Children(func() {
			ui.Dynamic(func() {
				query := strings.ToLower(strings.TrimSpace(st.Query.Get()))
				ui.Column().Style(s.Width(s.Fill), s.Gap(field.SelectOptionGap)).Children(func() {
					count := 0
					for _, opt := range options {
						if query != "" && !strings.Contains(strings.ToLower(opt), query) {
							continue
						}
						count++
						opt := opt
						isSel := containsString(selected, opt)
						row := ui.ButtonBase().Label(opt).Key("model-opt:"+opt).Role(ui.RoleOption).Checked(isSel).Style(field.SelectRowStyle(), s.Width(s.Fill), s.Height(30), s.Hover(s.Background(theme.Colors.Component))).Tooltip(opt)
						row.Children(func() {
							ui.Text(opt).Style(field.SelectLabelStyle())
							if isSel {
								field.SelectCheck()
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
						ui.Text(txt.EmptyText).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 6))
					}
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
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
