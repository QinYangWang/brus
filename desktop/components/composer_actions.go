package components

import (
	"strings"
	"unicode"

	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type ComposerAction struct {
	ID          string
	Label       string
	Description string
}

type ComposerActionsState struct {
	Open       *ui.Signal[bool]
	Query      *ui.Signal[string]
	Index      *ui.Signal[int]
	Inline     *ui.Signal[bool]
	TokenStart *ui.Signal[int]
}

func (st *ComposerActionsState) init() {
	if st.Open == nil {
		st.Open = ui.NewSignal(false)
	}
	if st.Query == nil {
		st.Query = ui.NewSignal("")
	}
	if st.Index == nil {
		st.Index = ui.NewSignal(0)
	}
	if st.Inline == nil {
		st.Inline = ui.NewSignal(false)
	}
	if st.TokenStart == nil {
		st.TokenStart = ui.NewSignal(-1)
	}
}

func (o PromptOptions) actions() []ComposerAction {
	if o.ActionsFunc != nil {
		return o.ActionsFunc()
	}
	return o.Actions
}

func (o PromptOptions) hasActions() bool {
	return o.Actions != nil || o.ActionsFunc != nil || o.OnAction != nil
}

func (o PromptOptions) actionLabels() PromptPickerLabels {
	l := o.ActionLabels
	if l.Trigger == "" {
		l.Trigger = "Commands"
	}
	if l.SearchPlaceholder == "" {
		l.SearchPlaceholder = "Search commands…"
	}
	if l.SearchLabel == "" {
		l.SearchLabel = "Search commands"
	}
	if l.Empty == "" {
		l.Empty = "No matching commands"
	}
	return l
}

func filterComposerActions(list []ComposerAction, query string) []ComposerAction {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return list
	}
	var tiers [4][]ComposerAction
	for _, it := range list {
		id := strings.ToLower(it.ID)
		label := strings.ToLower(it.Label)
		trimmedLabel := strings.TrimPrefix(label, "/")
		switch {
		case id == q || trimmedLabel == q:
			tiers[0] = append(tiers[0], it)
		case strings.HasPrefix(id, q) || (strings.HasPrefix(label, "/") && strings.HasPrefix(trimmedLabel, q)):
			tiers[1] = append(tiers[1], it)
		case strings.HasPrefix(trimmedLabel, q):
			tiers[2] = append(tiers[2], it)
		case strings.Contains(id+" "+label+" "+strings.ToLower(it.Description), q):
			tiers[3] = append(tiers[3], it)
		}
	}
	out := make([]ComposerAction, 0, len(list))
	for _, tier := range tiers {
		out = append(out, tier...)
	}
	return out
}

func inlineSlashToken(text string, start int) (query string, tokenEnd int, ok bool) {
	r := []rune(text)
	if start < 0 || start >= len(r) || r[start] != '/' {
		return "", 0, false
	}
	end := start + 1
	for end < len(r) && !unicode.IsSpace(r[end]) {
		end++
	}
	return string(r[start+1 : end]), end, true
}

func stepComposerActionIndex(st *ComposerActionsState, n int, key ui.Key) {
	if n <= 0 {
		return
	}
	delta := 1
	if key == ui.KeyUp {
		delta = -1
	}
	st.Index.Set((max(0, st.Index.Peek()) + n + delta) % n)
}

func composerActionMenu(
	anchor ui.Element,
	st *ComposerActionsState,
	labels PromptPickerLabels,
	items func() []ComposerAction,
	onPick func(ComposerAction),
	focusInput func(),
) {
	st.init()
	ui.Watch(st.Open.Get, func(open, _ bool) {
		if !open {
			st.Query.Set("")
			st.Index.Set(0)
			st.Inline.Set(false)
			st.TokenStart.Set(-1)
		}
	})
	ui.Watch(st.Query.Get, func(q, prev string) {
		if q != prev {
			st.Index.Set(0)
		}
	})

	ui.PopoverBase(anchor, st.Open, func(panel ui.Element) {
		panel.Style(field.SelectPanelStyle(), s.Width(s.Fill), s.Gap(4))
		filtered := func() []ComposerAction {
			return filterComposerActions(items(), st.Query.Get())
		}
		pickAt := func(idx int) {
			list := filtered()
			if len(list) == 0 {
				return
			}
			it := list[max(0, min(idx, len(list)-1))]
			onPick(it)
		}

		ui.Show(func() bool { return !st.Inline.Get() }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(lucide.Search).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
				input := ui.TextInputBase(st.Query).Placeholder(labels.SearchPlaceholder).OnTextKey(func(k ui.TextKey) bool {
					switch k.Key {
					case ui.KeyUp, ui.KeyDown:
						stepComposerActionIndex(st, len(filtered()), k.Key)
					case ui.KeyEnter:
						pickAt(st.Index.Peek())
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
				input.Label(labels.SearchLabel).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0), s.Padding(0)).AutoFocus()
			})
			layout.Divider()
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(256)).Scrollbars(false).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(field.SelectOptionGap)).Role(ui.RoleListBox).Label(labels.Trigger).Children(func() {
				listKey := func() string {
					list := filtered()
					parts := make([]string, 0, len(list)+2)
					parts = append(parts, st.Query.Get())
					for _, it := range list {
						parts = append(parts, it.ID+"\x1f"+it.Label+"\x1f"+it.Description)
					}
					return strings.Join(parts, "\x1e")
				}
				ui.DynamicOn(listKey, func(string) {
					list := filtered()
					if len(list) == 0 {
						ui.Row().Style(s.Height(44), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(labels.Empty).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
						return
					}
					isSel := ui.NewSelector(st.Index)
					rowEls := make([]ui.Element, len(list))
					for i, it := range list {
						i, it := i, it
						title := it.Label
						if title == "" {
							title = it.ID
						}
						baseStyle := s.Of(field.SelectRowStyle(), s.Width(s.Fill), s.MinHeight(34), s.Padding(4, 8))
						row := ui.ButtonBase().Label(title).Key(i).Role(ui.RoleOption).PositionInSet(i+1, len(list)).
							Style(baseStyle, s.When(func() bool { return isSel.Is(i) }, s.Background(theme.Colors.Component)))
						if it.Description != "" {
							row.Tooltip(it.Description)
						} else {
							row.Tooltip(title)
						}
						rowEls[i] = row
						row.Children(func() {
							ui.Icon(lucide.Slash).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
								ui.Text(title).Style(s.FontSize(12.5), s.MaxLines(1), s.Ellipsis("…"))
								if it.Description != "" {
									ui.Text(it.Description).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.Ellipsis("…"))
								}
							})
						})
						row.OnHover(func(in bool) {
							if in && st.Index.Peek() != i {
								st.Index.Set(i)
							}
						})
						row.OnClick(func() {
							onPick(it)
						})
					}
					ui.Watch(st.Index.Get, func(idx int, _ int) {
						if idx >= 0 && idx < len(rowEls) && rowEls[idx].Valid() {
							rowEls[idx].ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
				})
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 8, MatchWidth: true})
}
