package components

import (
	"strings"
	"unicode"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

var sendIcon = lucide.Send

type PromptMention struct {
	Name        string
	Description string
	Kind        string // "skill", "plugin", or "file"
	Insert      string // text inserted for a mention; defaults to "@" + Name + " "
}

type PromptRichText struct {
	Toggle, Toolbar                string
	Bold, Italic, Code, Link, List string
}

type PromptPickerLabels struct {
	Trigger, SearchPlaceholder, SearchLabel, Empty string
}

type PromptMenuState struct {
	Open  *ui.Signal[bool]
	Query *ui.Signal[string]
	Index *ui.Signal[int]
}

func (m *PromptMenuState) init() {
	if m.Open == nil {
		m.Open = ui.NewSignal(false)
	}
	if m.Query == nil {
		m.Query = ui.NewSignal("")
	}
	if m.Index == nil {
		m.Index = ui.NewSignal(0)
	}
}

// PromptOptions leaves attachment data, model selection and submission policy
// with the caller. Both new and existing conversations render the same layout.
type PromptOptions struct {
	Label, Placeholder, SendLabel, StopLabel, AttachLabel string
	RemovePrefix                                          string
	PickerText                                            *ModelPickerText
	Focus                                                 bool
	Files                                                 []string
	FilesFunc                                             func() []string
	Models                                                []PromptModel
	ModelsFunc                                            func() []PromptModel
	Model                                                 string
	ModelFunc                                             func() string
	Effort                                                string // "", "low", "medium", "high"
	EffortFunc                                            func() string
	OnModel                                               func(string)
	OnEffort                                              func(string)
	Header                                                func()
	HeaderVisible                                         func() bool
	Leading                                               func()
	Attach                                                func()
	Remove                                                func(int)
	Submit                                                func(string)
	Stop                                                  func()
	HasStopFunc                                           func() bool
	Busy, Disabled, LockProfile                           bool
	BusyFunc, DisabledFunc, LockProfileFunc               func() bool
	State                                                 *PromptState
	FocusSignal                                           *ui.Signal[int]

	RichText         PromptRichText
	Mention          PromptPickerLabels
	FileRef          PromptPickerLabels
	MentionItems     []PromptMention
	MentionItemsFunc func() []PromptMention
	OnMentionOpen    func()
	FileItems        []string
	FileItemsFunc    func() []string
	OnFileOpen       func()
	OnFileRef        func(string)
	Actions          []ComposerAction
	ActionsFunc      func() []ComposerAction
	OnAction         func(id string)
	OnInlineInsert   func(id string) (text string, ok bool)
	OnFollowUp       func()
	OnTakeBack       func()
	ActionLabels     PromptPickerLabels
	ActionsState     *ComposerActionsState
	OnImagePaste     func(png []byte) bool
}

func (o PromptOptions) files() []string {
	if o.FilesFunc != nil {
		return o.FilesFunc()
	}
	return o.Files
}

func (o PromptOptions) isBusy() bool {
	if o.BusyFunc != nil {
		return o.BusyFunc()
	}
	return o.Busy
}

func (o PromptOptions) isDisabled() bool {
	if o.DisabledFunc != nil {
		return o.DisabledFunc()
	}
	return o.Disabled
}

func (o PromptOptions) isLockProfile() bool {
	if o.LockProfileFunc != nil {
		return o.LockProfileFunc()
	}
	return o.LockProfile
}

func (o PromptOptions) hasStop() bool {
	if o.HasStopFunc != nil {
		return o.HasStopFunc()
	}
	return o.Stop != nil
}

func (o PromptOptions) mentions() []PromptMention {
	if o.MentionItemsFunc != nil {
		return o.MentionItemsFunc()
	}
	return o.MentionItems
}

func (o PromptOptions) fileItems() []string {
	if o.FileItemsFunc != nil {
		return o.FileItemsFunc()
	}
	return o.FileItems
}

func attachmentChips(o PromptOptions) {
	ui.Show(func() bool { return len(o.files()) > 0 }, func() {
		layout.ScrollAreaMax(62).Children(func() {
			ui.Dynamic(func() {
				files := o.files()
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
					for i, name := range files {
						i, name := i, name
						ui.Row().Key(i).Style(
							s.Height(25),
							s.MaxWidth(220),
							s.Padding(0, 7),
							s.Gap(5),
							s.Align(s.Center),
							s.Radius(theme.RadiusMD),
							s.Background(theme.Colors.Component),
						).Children(func() {
							ui.Icon(lucide.FileText).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
							ui.Text(name).Style(s.FontSize(11.5), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
							if o.Remove != nil {
								prefix := o.RemovePrefix
								if prefix == "" {
									prefix = "Remove "
								}
								b := action.ButtonSlot(prefix+name, action.ButtonProps{Variant: action.Transparent, Size: action.SizeXS}).Style(s.Width(18), s.Height(18), s.Radius(theme.RadiusSM), s.Padding(0)).Disabled(o.isBusy)
								b.Children(func() {
									ui.Icon(lucide.Close).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
								})
								b.OnClick(func() { o.Remove(i) })
							}
						})
					}
				})
			})
		})
	})
}

func referencePicker(
	anchor ui.Element,
	mst *PromptMenuState,
	labels PromptPickerLabels,
	items func() []PromptMention,
	iconFor func(PromptMention) *ui.SVG,
	onPick func(PromptMention),
	focusInput func(),
) {
	mst.init()
	ui.Watch(mst.Open.Get, func(open, _ bool) {
		if !open {
			mst.Query.Set("")
			mst.Index.Set(0)
		}
	})
	ui.PopoverBase(anchor, mst.Open, func(panel ui.Element) {
		panel.Style(field.SelectPanelStyle(), s.Width(300), s.Gap(4))
		filtered := func() []PromptMention {
			q := strings.ToLower(strings.TrimSpace(mst.Query.Get()))
			all := items()
			if q == "" {
				return all
			}
			out := make([]PromptMention, 0, len(all))
			for _, it := range all {
				if strings.Contains(strings.ToLower(it.Name+" "+it.Description), q) {
					out = append(out, it)
					if len(out) >= 100 {
						break
					}
				}
			}
			return out
		}
		ui.Watch(mst.Query.Get, func(q, prev string) {
			if q != prev {
				mst.Index.Set(0)
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(lucide.Search).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
			input := ui.TextInputBase(mst.Query).Placeholder(labels.SearchPlaceholder).OnTextKey(func(k ui.TextKey) bool {
				list := filtered()
				switch k.Key {
				case ui.KeyUp, ui.KeyDown:
					if n := len(list); n > 0 {
						delta := 1
						if k.Key == ui.KeyUp {
							delta = -1
						}
						mst.Index.Set((max(0, mst.Index.Peek()) + n + delta) % n)
					}
				case ui.KeyEnter:
					if len(list) > 0 {
						idx := max(0, min(mst.Index.Peek(), len(list)-1))
						mst.Open.Set(false)
						onPick(list[idx])
						if focusInput != nil {
							focusInput()
						}
					}
				case ui.KeyEscape:
					mst.Open.Set(false)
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

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(256)).Scrollbars(false).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(field.SelectOptionGap)).Role(ui.RoleListBox).Label(labels.Trigger).Children(func() {
				// Key rows by item identity, not hover/selection index: rebuilding
				// rows on hover destroys the pressed button before mouse release.
				listKey := func() string {
					list := filtered()
					parts := make([]string, 0, len(list)+1)
					parts = append(parts, mst.Query.Get())
					for _, it := range list {
						parts = append(parts, it.Kind+"\x1f"+it.Name+"\x1f"+it.Description)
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
					isSel := ui.NewSelector(mst.Index)
					rowEls := make([]ui.Element, len(list))
					for i, it := range list {
						i, it := i, it
						baseStyle := s.Of(field.SelectRowStyle(), s.Width(s.Fill), s.Height(34))
						row := ui.ButtonBase().Label(it.Name).Key(i).Role(ui.RoleOption).PositionInSet(i+1, len(list)).
							Style(baseStyle, s.When(func() bool { return isSel.Is(i) }, s.Background(theme.Colors.Component)))
						if it.Description != "" {
							row.Tooltip(it.Name + " — " + it.Description)
						} else {
							row.Tooltip(it.Name)
						}
						rowEls[i] = row
						row.Children(func() {
							ui.Icon(iconFor(it)).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
							ui.Text(it.Name).Style(s.FontSize(12.5), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
							ui.Spacer()
							if it.Kind != "" {
								ui.Text(it.Kind).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							}
						})
						row.OnHover(func(in bool) {
							if in && mst.Index.Peek() != i {
								mst.Index.Set(i)
							}
						})
						row.OnClick(func() {
							mst.Open.Set(false)
							onPick(it)
							if focusInput != nil {
								focusInput()
							}
						})
					}
					ui.Watch(mst.Index.Get, func(idx int, _ int) {
						if idx >= 0 && idx < len(rowEls) && rowEls[idx].Valid() {
							rowEls[idx].ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
				})
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6})
}

// PromptInput renders the unified composer used by both new and existing
// conversations. The caller updates the bound draft on submission.
func PromptInput(draft *ui.Signal[string], o PromptOptions) {
	if draft == nil {
		draft = ui.NewSignal("")
	}
	st := o.State
	if st == nil {
		st = &PromptState{}
	}
	st.init()
	actionSt := o.ActionsState
	if actionSt == nil {
		actionSt = &ComposerActionsState{}
	}
	actionSt.init()
	canSend := func(text string) bool {
		return !o.isBusy() && !o.isDisabled() && o.Submit != nil && (strings.TrimSpace(text) != "" || len(o.files()) > 0)
	}
	closeMenus := func() {
		st.Open.Set(false)
		st.Mention.Open.Set(false)
		st.FileRef.Open.Set(false)
		actionSt.Open.Set(false)
	}
	showHeader := func() bool {
		if o.Header == nil {
			return false
		}
		if o.HeaderVisible != nil {
			return o.HeaderVisible()
		}
		return true
	}

	richLabels := o.RichText
	if richLabels.Toggle == "" {
		richLabels.Toggle = "Rich text input (Enter for newline, ⌘/Ctrl+Enter to send)"
	}
	if richLabels.Toolbar == "" {
		richLabels.Toolbar = "Text formatting"
	}
	if richLabels.Bold == "" {
		richLabels.Bold = "Bold"
	}
	if richLabels.Italic == "" {
		richLabels.Italic = "Italic"
	}
	if richLabels.Code == "" {
		richLabels.Code = "Code"
	}
	if richLabels.Link == "" {
		richLabels.Link = "Link"
	}
	if richLabels.List == "" {
		richLabels.List = "List"
	}
	mentionLabels := o.Mention
	if mentionLabels.Trigger == "" {
		mentionLabels.Trigger = "Reference skill or plugin"
	}
	if mentionLabels.SearchPlaceholder == "" {
		mentionLabels.SearchPlaceholder = "Search skills or plugins…"
	}
	if mentionLabels.SearchLabel == "" {
		mentionLabels.SearchLabel = "Search references"
	}
	if mentionLabels.Empty == "" {
		mentionLabels.Empty = "No matching skills or plugins"
	}
	fileLabels := o.FileRef
	if fileLabels.Trigger == "" {
		fileLabels.Trigger = "Reference file"
	}
	if fileLabels.SearchPlaceholder == "" {
		fileLabels.SearchPlaceholder = "Search workspace files…"
	}
	if fileLabels.SearchLabel == "" {
		fileLabels.SearchLabel = "Search files"
	}
	if fileLabels.Empty == "" {
		fileLabels.Empty = "No matching files"
	}
	actLabels := o.actionLabels()

	ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
		ui.Show(showHeader, func() {
			ui.Box().Style(s.Width(s.Fill), s.Padding(0, 14), s.Margin(0, 0, -14, 0)).Children(func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(6, 12, 18, 12),
					s.Gap(10),
					s.Align(s.Center),
					s.Radius(theme.Radius3XL),
					s.Background(theme.Colors.Card),
					s.BorderWidth(1),
					s.BorderColor(theme.Colors.BorderSubtle),
				).Children(o.Header)
			})
		})

		card := ui.Column().Style(
			s.Width(s.Fill),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(theme.Colors.BorderDefault),
			s.Radius(theme.Radius4XL),
			s.Padding(12, 14, 10, 14),
			s.Gap(8),
			s.FocusWithin(s.BorderColor(theme.Colors.BorderStrong)),
		)
		card.Children(func() {
			attachmentChips(o)

			var input *ui.TextAreaElement
			var inputEl ui.Element
			focusInput := func() {
				if inputEl.Valid() {
					inputEl.Focus()
				}
			}
			clearAction := func() {
				wasInline := actionSt.Inline.Peek()
				tokenStart := actionSt.TokenStart.Peek()
				actionSt.Open.Set(false)
				if wasInline && tokenStart >= 0 {
					_, tokenEnd, ok := inlineSlashToken(draft.Peek(), tokenStart)
					if ok {
						if input != nil {
							input.ReplaceText(tokenStart, tokenEnd, "")
							input.SetTextSelection(tokenStart, tokenStart)
						} else {
							r := []rune(draft.Peek())
							draft.Set(string(r[:tokenStart]) + string(r[tokenEnd:]))
						}
					}
				}
			}
			pickAction := func(it ComposerAction) {
				wasInline := actionSt.Inline.Peek()
				tokenStart := actionSt.TokenStart.Peek()
				beforePickText := draft.Peek()
				if wasInline && o.OnInlineInsert != nil && input != nil && tokenStart >= 0 {
					if text, ok := o.OnInlineInsert(it.ID); ok {
						if _, tokenEnd, tokOK := inlineSlashToken(draft.Peek(), tokenStart); tokOK {
							actionSt.Open.Set(false)
							input.ReplaceText(tokenStart, tokenEnd, text)
							pos := tokenStart + len([]rune(text))
							input.SetTextSelection(pos, pos)
							focusInput()
							return
						}
					}
				}
				clearAction()
				if o.OnAction != nil {
					o.OnAction(it.ID)
				}
				if input != nil {
					now := draft.Peek()
					if !wasInline && now != beforePickText {
						input.ReplaceText(0, len([]rune(beforePickText)), now)
					}
					pos := len([]rune(now))
					input.SetTextSelection(pos, pos)
				}
				focusInput()
			}
			wrapSelection := func(before, after, placeholder string) {
				if input == nil || o.isBusy() {
					return
				}
				runes := []rune(draft.Peek())
				start, end := input.TextSelection()
				start = max(0, min(start, len(runes)))
				end = max(start, min(end, len(runes)))
				sel := string(runes[start:end])
				if sel == "" {
					sel = placeholder
				}
				repl := before + sel + after
				input.ReplaceText(start, end, repl)
				selStart := start + len([]rune(before))
				input.SetTextSelection(selStart, selStart+len([]rune(sel)))
				focusInput()
			}
			insertToken := func(token string) {
				if input != nil {
					runes := []rune(draft.Peek())
					start, end := input.TextSelection()
					start = max(0, min(start, len(runes)))
					end = max(start, min(end, len(runes)))
					input.ReplaceText(start, end, token)
					pos := start + len([]rune(token))
					input.SetTextSelection(pos, pos)
					focusInput()
					return
				}
				draft.Set(draft.Peek() + token)
			}

			ui.Show(func() bool { return st.Rich.Get() }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2)).Children(func() {
					action.IconButton(lucide.Bold, richLabels.Bold, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: richLabels.Bold}).OnClick(func() {
						wrapSelection("**", "**", "text")
					})
					action.IconButton(lucide.Italic, richLabels.Italic, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: richLabels.Italic}).OnClick(func() {
						wrapSelection("*", "*", "text")
					})
					action.IconButton(lucide.Code, richLabels.Code, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: richLabels.Code}).OnClick(func() {
						wrapSelection("`", "`", "code")
					})
					action.IconButton(lucide.Link, richLabels.Link, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: richLabels.Link}).OnClick(func() {
						wrapSelection("[", "](https://)", "link")
					})
					action.IconButton(lucide.List, richLabels.List, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: richLabels.List}).OnClick(func() {
						wrapSelection("- ", "", "item")
					})
				})
			})

			pasteCtx := ui.Current()
			input = ui.TextAreaBase(draft).Placeholder(o.Placeholder).Lines(1, 6).ReadOnly(o.isBusy).OnPaste(func(text string) bool {
				if o.OnImagePaste == nil || pasteCtx == nil {
					return false
				}
				b, err := pasteCtx.Clipboard().Data(transfer.PNG).Read(transfer.PNG)
				if err != nil || len(b) == 0 {
					return false
				}
				return o.OnImagePaste(b)
			}).OnTextKey(func(k ui.TextKey) bool {
				if input != nil && input.Composing() {
					return false
				}
				if k.Mods == ui.Alt {
					if k.Key == ui.KeyEnter && o.OnFollowUp != nil {
						closeMenus()
						o.OnFollowUp()
						return true
					}
					if k.Key == ui.KeyUp && o.OnTakeBack != nil {
						closeMenus()
						o.OnTakeBack()
						return true
					}
				}
				if actionSt.Open.Peek() && actionSt.Inline.Peek() {
					list := filterComposerActions(o.actions(), actionSt.Query.Peek())
					switch k.Key {
					case ui.KeyHome, ui.KeyLeft, ui.KeyRight, ui.KeyEnd:
						actionSt.Open.Set(false)
						return false
					case ui.KeyEscape:
						clearAction()
						return true
					case ui.KeyUp, ui.KeyDown:
						if k.Mods == 0 && len(list) > 0 {
							stepComposerActionIndex(actionSt, len(list), k.Key)
							return true
						}
					case ui.KeyEnter:
						if k.Mods == 0 {
							if len(list) > 0 {
								pickAction(list[max(0, min(actionSt.Index.Peek(), len(list)-1))])
								return true
							}
							actionSt.Open.Set(false)
						}
					}
				}
				if k.Key == ui.KeyEscape {
					if actionSt.Open.Peek() {
						actionSt.Open.Set(false)
						return true
					}
					if st.Mention.Open.Peek() {
						st.Mention.Open.Set(false)
						return true
					}
					if st.FileRef.Open.Peek() {
						st.FileRef.Open.Set(false)
						return true
					}
					if st.Open.Peek() {
						st.Open.Set(false)
						return true
					}
				}
				if k.Key == ui.KeyEnter {
					if st.Rich.Peek() {
						if k.Mods == ui.Cmd || k.Mods == ui.Ctrl {
							if text := k.Text(); canSend(text) {
								o.Submit(text)
								closeMenus()
							}
							return true
						}
						// Rich mode: plain or Shift+Enter inserts a newline.
						return false
					}
					if k.Mods == 0 || k.Mods == ui.Cmd || k.Mods == ui.Ctrl {
						if text := k.Text(); canSend(text) {
							o.Submit(text)
							closeMenus()
						}
						return true
					}
				}
				return false
			})
			inputEl = input.Label(o.Label).Style(s.Padding(2, 2), s.FontSize(14), s.Width(s.Fill))
			if o.Focus {
				inputEl.AutoFocus()
			}
			if o.FocusSignal != nil {
				ui.Watch(o.FocusSignal.Get, func(v, prev int) {
					if v != prev {
						focusInput()
					}
				})
			}

			triggering := false
			ui.Watch(draft.Get, func(cur, prev string) {
				if triggering || !inputEl.Focused() || input.Composing() || o.isBusy() {
					return
				}
				if st.Mention.Open.Peek() || st.FileRef.Open.Peek() || actionSt.Open.Peek() {
					return
				}
				curRunes, prevRunes := []rune(cur), []rune(prev)
				if o.hasActions() && strings.HasPrefix(strings.TrimLeftFunc(cur, unicode.IsSpace), "/") {
					start := len(curRunes) - len([]rune(strings.TrimLeftFunc(cur, unicode.IsSpace)))
					q, end, ok := inlineSlashToken(cur, start)
					pos, _ := input.TextSelection()
					if ok && end == len(curRunes) && pos == end && !strings.Contains(q, "/") {
						st.Open.Set(false)
						actionSt.TokenStart.Set(start)
						actionSt.Query.Set(q)
						actionSt.Index.Set(0)
						actionSt.Inline.Set(true)
						actionSt.Open.Set(true)
					}
					return
				}
				if len(curRunes) != len(prevRunes)+1 {
					return
				}
				start, _ := input.TextSelection()
				if start < 1 || start > len(curRunes) {
					return
				}
				typed := curRunes[start-1]
				switch typed {
				case '@':
					if start > 1 && !unicode.IsSpace(curRunes[start-2]) {
						return
					}
				case '/':
					if strings.TrimSpace(string(curRunes[:start-1])) != "" {
						return
					}
				default:
					return
				}
				triggering = true
				input.ReplaceText(start-1, start, "")
				input.SetTextSelection(start-1, start-1)
				triggering = false
				if typed == '@' {
					st.FileRef.Open.Set(false)
					st.Mention.Query.Set("")
					st.Mention.Index.Set(0)
					st.Mention.Open.Set(true)
					if o.OnMentionOpen != nil {
						o.OnMentionOpen()
					}
				} else {
					st.Mention.Open.Set(false)
					st.FileRef.Query.Set("")
					st.FileRef.Index.Set(0)
					st.FileRef.Open.Set(true)
					if o.OnFileOpen != nil {
						o.OnFileOpen()
					}
				}
			})

			ui.Watch(draft.Get, func(cur, _ string) {
				if !actionSt.Open.Peek() || !actionSt.Inline.Peek() {
					return
				}
				q, tokenEnd, ok := inlineSlashToken(cur, actionSt.TokenStart.Peek())
				// A path separator or trailing space means the user is typing a
				// path or arguments, not filtering commands.
				if !ok || strings.Contains(q, "/") || tokenEnd < len([]rune(cur)) {
					actionSt.Open.Set(false)
					return
				}
				if q != actionSt.Query.Peek() {
					actionSt.Query.Set(q)
				}
			})

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
				plusLabel := o.AttachLabel
				if plusLabel == "" {
					plusLabel = "Add attachment"
				}
				if o.Attach != nil {
					action.IconButton(lucide.Plus, plusLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(s.Width(28), s.Height(28), s.Padding(0), s.Radius(theme.RadiusFull)).Disabled(o.isBusy).OnClick(func() {
						closeMenus()
						o.Attach()
					})
				}

				aa := action.Button("Aa", action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM, Tooltip: richLabels.Toggle})
				aa.Style(
					s.Width(30),
					s.Height(28),
					s.Padding(0),
					s.Radius(theme.RadiusMD),
					s.Dynamic(func() s.Attr {
						if st.Rich.Get() {
							return s.Of(s.Background(theme.Colors.Component), s.TextColor(s.Palette.Text))
						}
						return s.Of(s.Background(s.Transparent), s.Hover(s.Background(theme.Colors.Component)))
					}),
				).Disabled(o.isBusy).OnClick(func() {
					closeMenus()
					st.Rich.Set(!st.Rich.Peek())
					focusInput()
				})

				mentionBtn := action.IconButton(lucide.AtSign, mentionLabels.Trigger, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: mentionLabels.Trigger}).Style(s.Width(28), s.Height(28), s.Padding(0), s.Radius(theme.RadiusFull)).Disabled(o.isBusy).OnClick(func() {
					next := !st.Mention.Open.Peek()
					st.FileRef.Open.Set(false)
					actionSt.Open.Set(false)
					st.Open.Set(false)
					st.Mention.Query.Set("")
					st.Mention.Index.Set(0)
					st.Mention.Open.Set(next)
					if next && o.OnMentionOpen != nil {
						o.OnMentionOpen()
					}
				})
				referencePicker(mentionBtn, &st.Mention, mentionLabels, o.mentions, func(it PromptMention) *ui.SVG {
					if it.Kind == "plugin" {
						return lucide.Globe
					}
					if it.Kind == "file" {
						return lucide.FileText
					}
					return lucide.Sparkles
				}, func(it PromptMention) {
					if it.Kind == "file" && o.OnFileRef != nil {
						o.OnFileRef(it.Name)
						focusInput()
						return
					}
					tok := it.Insert
					if tok == "" {
						tok = "@" + it.Name + " "
					}
					insertToken(tok)
				}, focusInput)

				fileBtn := action.IconButton(lucide.SquareSlash, fileLabels.Trigger, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: fileLabels.Trigger}).Style(s.Width(28), s.Height(28), s.Padding(0), s.Radius(theme.RadiusFull)).Disabled(o.isBusy).OnClick(func() {
					next := !st.FileRef.Open.Peek()
					st.Mention.Open.Set(false)
					actionSt.Open.Set(false)
					st.Open.Set(false)
					st.FileRef.Query.Set("")
					st.FileRef.Index.Set(0)
					st.FileRef.Open.Set(next)
					if next && o.OnFileOpen != nil {
						o.OnFileOpen()
					}
				})
				refFiles := func() []PromptMention {
					paths := o.fileItems()
					out := make([]PromptMention, len(paths))
					for i, p := range paths {
						out[i] = PromptMention{Name: p, Kind: "file"}
					}
					return out
				}
				referencePicker(fileBtn, &st.FileRef, fileLabels, refFiles, func(PromptMention) *ui.SVG {
					return lucide.FileText
				}, func(it PromptMention) {
					if o.OnFileRef != nil {
						o.OnFileRef(it.Name)
					} else {
						insertToken("@" + it.Name + " ")
					}
					focusInput()
				}, focusInput)

				ui.Show(o.hasActions, func() {
					action.IconButton(lucide.Terminal, actLabels.Trigger, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: actLabels.Trigger}).Style(s.Width(28), s.Height(28), s.Padding(0), s.Radius(theme.RadiusFull)).Disabled(o.isBusy).OnClick(func() {
						next := !actionSt.Open.Peek()
						st.Mention.Open.Set(false)
						st.FileRef.Open.Set(false)
						st.Open.Set(false)
						actionSt.Query.Set("")
						actionSt.Index.Set(0)
						actionSt.Inline.Set(false)
						actionSt.TokenStart.Set(-1)
						actionSt.Open.Set(next)
					})
					composerActionMenu(card, actionSt, actLabels, o.actions, pickAction, focusInput)
				})

				if o.Leading != nil {
					o.Leading()
				}
				ui.Spacer()

				thinkingModelSelect(o, st, focusInput)

				sendLabel := func() string {
					if o.hasStop() {
						if o.StopLabel != "" {
							return o.StopLabel
						}
						return "Stop"
					}
					if o.SendLabel != "" {
						return o.SendLabel
					}
					return "Send"
				}
				sendDisabled := func() bool {
					if o.hasStop() {
						return false
					}
					return !canSend(draft.Get())
				}
				sb := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Label(sendLabel).Tooltip(sendLabel).Disabled(sendDisabled).Style(
					s.Width(32),
					s.Height(32),
					s.Radius(theme.RadiusFull),
					s.Padding(0),
					s.Dynamic(func() s.Attr {
						if sendDisabled() {
							return s.Of(s.Background(theme.Colors.Component), s.TextColor(theme.Colors.ForegroundTertiary))
						}
						return s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText), s.Hover(s.Background(s.Palette.AccentHover)))
					}),
				)
				sb.Children(func() {
					fg := func() s.Color {
						if sendDisabled() {
							return theme.Colors.ForegroundDisabled
						}
						return s.Palette.AccentText
					}
					ui.DynamicOn(func() [2]bool { return [2]bool{o.isBusy() && !o.hasStop(), o.hasStop()} }, func(k [2]bool) {
						if k[0] {
							feedback.Spinner(feedback.SpinnerProps{Size: 14})
						} else if k[1] {
							ui.Box().Style(s.Width(10), s.Height(10), s.Radius(theme.RadiusXS), s.Background(fg))
						} else {
							ui.Icon(sendIcon).Style(s.Width(16), s.Height(16), s.TextColor(fg))
						}
					})
				})
				sb.OnClick(func() {
					if sendDisabled() {
						return
					}
					if o.hasStop() && o.Stop != nil {
						o.Stop()
					} else if o.Submit != nil {
						o.Submit(draft.Peek())
						closeMenus()
					}
				})
			})
		})
	})
}
