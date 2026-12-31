package components

import (
	"path"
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

var sendIcon = lucide.ArrowUp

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
	RecentModels                                          []string
	RecentModelsFunc                                      func() []string
	Context                                               *ContextMeterProps
	AttachmentsFunc                                       func() []PromptAttachment
	Branch, Project                                       string
	BranchFunc, ProjectFunc                               func() string
	OnModel                                               func(string)
	OnEffort                                              func(string)
	Header                                                func()
	HeaderVisible                                         func() bool
	Footer                                                func()
	FooterVisible                                         func() bool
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

	RichText       PromptRichText
	Mention        PromptPickerLabels
	FileItems      []string
	FileItemsFunc  func() []string
	OnFileOpen     func()
	OnFileRef      func(string)
	Actions        []ComposerAction
	ActionsFunc    func() []ComposerAction
	OnAction       func(id string)
	OnInlineInsert func(id string) (text string, ok bool)
	OnFollowUp     func()
	OnTakeBack     func()
	ActionLabels   PromptPickerLabels
	ActionsState   *ComposerActionsState
	OnImagePaste   func(png []byte) bool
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

func (o PromptOptions) fileItems() []string {
	if o.FileItemsFunc != nil {
		return o.FileItemsFunc()
	}
	return o.FileItems
}

var (
	sendButtonGradient      = ui.LinearGradient{From: theme.Colors.AccentBlueTop, To: theme.Colors.AccentBlueBottom, Angle: 180}
	sendButtonGradientHover = ui.LinearGradient{From: theme.Colors.AccentBlueHoverTop, To: theme.Colors.AccentBlueHoverBot, Angle: 180}
)

func filePicker(
	anchor ui.Element,
	mst *PromptMenuState,
	labels PromptPickerLabels,
	items func() []string,
	onPick func(string),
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
		panel.Style(field.SelectPanelStyle(), s.Width(360), s.Gap(4))
		filtered := func() []string {
			q := strings.ToLower(strings.TrimSpace(mst.Query.Get()))
			all := items()
			out := make([]string, 0, min(len(all), 100))
			for _, rel := range all {
				if q != "" && !strings.Contains(strings.ToLower(rel), q) {
					continue
				}
				out = append(out, rel)
				if len(out) >= 100 {
					break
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

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(280)).Scrollbars(false).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(field.SelectOptionGap)).Role(ui.RoleListBox).Label(labels.Trigger).Children(func() {
				listKey := func() string {
					list := filtered()
					parts := make([]string, 0, len(list)+1)
					parts = append(parts, mst.Query.Get())
					parts = append(parts, list...)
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
					for i, rel := range list {
						i, rel := i, rel
						baseStyle := s.Of(field.SelectRowStyle(), s.Width(s.Fill), s.MinHeight(38), s.Padding(4, 8))
						row := ui.ButtonBase().Label(rel).Key(i).Role(ui.RoleOption).PositionInSet(i+1, len(list)).
							Style(baseStyle, s.When(func() bool { return isSel.Is(i) }, s.Background(theme.Colors.Component)))
						row.Tooltip(rel)
						rowEls[i] = row
						row.Children(func() {
							ui.Icon(lucide.FileText).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
								ui.Text(path.Base(rel)).Style(s.FontSize(12.5), s.MaxLines(1), s.Ellipsis("…"), s.TextColor(s.Palette.Text))
								if dir := path.Dir(rel); dir != "." {
									ui.Text(dir).Style(s.FontSize(11), s.MaxLines(1), s.Ellipsis("…"), s.TextColor(s.Palette.TextMuted))
								}
							})
						})
						row.OnHover(func(in bool) {
							if in && mst.Index.Peek() != i {
								mst.Index.Set(i)
							}
						})
						row.OnClick(func() {
							mst.Open.Set(false)
							onPick(rel)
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
	hasAttachments := func() bool {
		if o.AttachmentsFunc != nil {
			return len(o.AttachmentsFunc()) > 0
		}
		return len(o.files()) > 0
	}
	canSend := func(text string) bool {
		return !o.isBusy() && !o.isDisabled() && o.Submit != nil && (strings.TrimSpace(text) != "" || hasAttachments())
	}
	closeMenus := func() {
		st.Open.Set(false)
		st.Mention.Open.Set(false)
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
	showFooter := func() bool {
		if o.Footer == nil {
			return false
		}
		if o.FooterVisible != nil {
			return o.FooterVisible()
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
		mentionLabels.Trigger = "Reference file"
	}
	if mentionLabels.SearchPlaceholder == "" {
		mentionLabels.SearchPlaceholder = "Search workspace files…"
	}
	if mentionLabels.SearchLabel == "" {
		mentionLabels.SearchLabel = "Search files"
	}
	if mentionLabels.Empty == "" {
		mentionLabels.Empty = "No matching files"
	}
	actLabels := o.actionLabels()

	branchFn := func() string {
		if o.BranchFunc != nil {
			return o.BranchFunc()
		}
		return o.Branch
	}
	projectFn := func() string {
		if o.ProjectFunc != nil {
			return o.ProjectFunc()
		}
		return o.Project
	}
	showStatusTab := func() bool {
		return showFooter() || o.Context != nil || branchFn() != "" || projectFn() != ""
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
		ui.Show(showHeader, func() {
			ui.Box().Style(s.Width(s.Fill), s.Padding(0, 14, 6, 14)).Children(func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(6, 12),
					s.Gap(10),
					s.Align(s.Center),
					s.Radius(theme.Radius3XL),
					s.Background(theme.Colors.ComposerCard),
					s.BorderWidth(1),
					s.BorderColor(theme.Colors.BorderSubtle),
				).Children(o.Header)
			})
		})

		// ComposerStatusTab: 34px grey strip inset 28px on each side, rounded 16
		// at the top only, hanging flush off the card's top edge.
		ui.Show(showStatusTab, func() {
			ui.Box().Style(s.Width(s.Fill), s.Padding(0, 28)).Children(func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(34),
					s.Padding(4, 8),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(12),
					s.Radius(16, 16, 0, 0),
					s.Background(theme.Colors.ComposerTab),
				).Children(func() {
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(12)).Children(func() {
						ui.Show(func() bool { return branchFn() != "" }, func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(4), s.MinWidth(0), s.MaxWidth(180), s.NoShrink(true)).Children(func() {
								ui.Icon(lucide.Git).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(theme.Colors.LabelSecondary))
								ui.Text(branchFn).Style(s.FontSize(13), s.FixedLineHeight(18), s.FontWeight(s.Medium), s.TextColor(theme.Colors.LabelSecondary), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0))
							})
						})
						ui.Show(showFooter, func() {
							if o.Footer != nil {
								o.Footer()
							}
						}, func() {
							ui.Show(func() bool { return projectFn() != "" }, func() {
								ui.Row().Style(s.Align(s.Center), s.Gap(4), s.MinWidth(0)).Children(func() {
									ui.Icon(lucide.Folder).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(theme.Colors.LabelSecondary))
									ui.Text(projectFn).Style(s.FontSize(13), s.FixedLineHeight(18), s.FontWeight(s.Medium), s.TextColor(theme.Colors.LabelSecondary), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0))
								})
							})
						})
					})
					if o.Context != nil {
						ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
							cp := *o.Context
							cp.Open = st.ContextOpen
							cp.Expanded = st.ContextExpanded
							ContextMeter(cp)
						})
					}
				})
			})
		})

		// ComposerPanel card: radius 24, primary surface, p-2.5 (10px), no border,
		// BoardUI's raw two-layer 2% shadow.
		card := ui.Column().Style(
			s.Width(s.Fill),
			s.Background(theme.Colors.ComposerCard),
			s.Radius(theme.Radius5XL),
			s.Padding(10),
			s.Gap(0),
			theme.ShadowComposer,
		)
		card.Children(func() {
			attachmentTiles(o, st)

			ui.Column().Style(s.Width(s.Fill), s.Padding(6, 0, 0, 0), s.Gap(20)).Children(func() {
				var input *ui.TextAreaElement
				var inputEl ui.Element
				focusInput := func() {
					if inputEl.Valid() {
						inputEl.Focus()
					}
				}
				clearAction := func() {
					tokenStart := actionSt.TokenStart.Peek()
					actionSt.Open.Set(false)
					if tokenStart >= 0 {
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
					if o.OnInlineInsert != nil {
						if text, ok := o.OnInlineInsert(it.ID); ok {
							actionSt.Open.Set(false)
							if input != nil {
								runes := []rune(draft.Peek())
								input.ReplaceText(0, len(runes), text)
								pos := len([]rune(text))
								input.SetTextSelection(pos, pos)
							} else {
								draft.Set(text)
							}
							focusInput()
							return
						}
					}
					beforePickText := draft.Peek()
					clearAction()
					if o.OnAction != nil {
						o.OnAction(it.ID)
					}
					if input != nil {
						now := draft.Peek()
						if now != beforePickText {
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

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Show(func() bool { return st.Rich.Get() }, func() {
						ui.Row().Style(s.Width(s.Fill), s.Padding(0, 6), s.Align(s.Center), s.Gap(2)).Children(func() {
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

					// px-1.5 around the field: 10px card padding + 6px here = 16px inset.
					ui.Box().Style(s.Width(s.Fill), s.Padding(0, 6)).Children(func() {
						pasteCtx := ui.Current()
						input = ui.TextAreaBase(draft).Placeholder(o.Placeholder).Lines(1, 10).ReadOnly(o.isBusy).OnPaste(func(text string) bool {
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
							if actionSt.Open.Peek() {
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
						inputEl = input.Label(o.Label).Style(
							s.Padding(0),
							s.FontSize(14),
							s.FixedLineHeight(20),
							s.Width(s.Fill),
							s.PlaceholderColor(theme.Colors.PlaceholderHint),
							s.CaretColor(theme.Colors.AccentBlue),
						)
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
							if st.Mention.Open.Peek() || actionSt.Open.Peek() {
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
							if typed != '@' || (start > 1 && !unicode.IsSpace(curRunes[start-2])) {
								return
							}
							triggering = true
							input.ReplaceText(start-1, start, "")
							input.SetTextSelection(start-1, start-1)
							triggering = false
							actionSt.Open.Set(false)
							st.Mention.Query.Set("")
							st.Mention.Index.Set(0)
							st.Mention.Open.Set(true)
							if o.OnFileOpen != nil {
								o.OnFileOpen()
							}
						})

						ui.Watch(draft.Get, func(cur, _ string) {
							if !actionSt.Open.Peek() {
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

					})
				})

				// Bottom control row: add, mention, rich toggle (and caller Leading)
				// on the left; model picker and send on the right.
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
						plusLabel := o.AttachLabel
						if plusLabel == "" {
							plusLabel = "Add attachment"
						}
						if o.Attach != nil {
							addBtn := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeIcon}).Label(plusLabel).Tooltip(plusLabel)
							addBtn.Disabled(o.isBusy).Style(
								s.Width(36), s.Height(36), s.Padding(0),
								s.Radius(theme.RadiusFull),
								s.Align(s.Center), s.Justify(s.Center),
								s.Background(theme.Colors.ComposerAdd),
								s.Hover(s.Background(theme.Colors.ComposerAddHover)),
								theme.FocusRing,
							).Children(func() {
								ui.Icon(lucide.Plus).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.Text))
							}).OnClick(func() {
								closeMenus()
								o.Attach()
							})
						}

						mentionBtn := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Label(mentionLabels.Trigger).Tooltip(mentionLabels.Trigger)
						mentionBtn.Disabled(o.isBusy).Style(
							s.Width(32), s.Height(32), s.Padding(0),
							s.Radius(theme.RadiusFull),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(s.Transparent),
							s.Hover(s.Background(theme.Colors.ComposerHover)),
						).Children(func() {
							ui.Icon(lucide.AtSign).Style(s.Width(17), s.Height(17), s.TextColor(theme.Colors.LabelSecondary))
						}).OnClick(func() {
							next := !st.Mention.Open.Peek()
							actionSt.Open.Set(false)
							st.Open.Set(false)
							st.Mention.Query.Set("")
							st.Mention.Index.Set(0)
							st.Mention.Open.Set(next)
							if next && o.OnFileOpen != nil {
								o.OnFileOpen()
							}
						})
						filePicker(mentionBtn, &st.Mention, mentionLabels, o.fileItems, func(rel string) {
							if o.OnFileRef != nil {
								o.OnFileRef(rel)
							} else {
								insertToken("@" + rel + " ")
							}
							focusInput()
						}, focusInput)

						aa := action.Button("Aa", action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM, Tooltip: richLabels.Toggle})
						aa.Style(
							s.Width(32),
							s.Height(32),
							s.Padding(0),
							s.Radius(theme.RadiusFull),
							s.Dynamic(func() s.Attr {
								if st.Rich.Get() {
									return s.Of(s.Background(theme.Colors.ComposerAdd), s.TextColor(s.Palette.Text))
								}
								return s.Of(s.Background(s.Transparent), s.TextColor(theme.Colors.LabelSecondary), s.Hover(s.Background(theme.Colors.ComposerHover)))
							}),
						).Disabled(o.isBusy).OnClick(func() {
							closeMenus()
							st.Rich.Set(!st.Rich.Peek())
							focusInput()
						})

						ui.Show(o.hasActions, func() {
							composerActionMenu(card, actionSt, actLabels, o.actions, pickAction, focusInput)
						})

						if o.Leading != nil {
							o.Leading()
						}
					})

					ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(16)).Children(func() {
						thinkingModelSelect(o, st, focusInput)

						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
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
								s.Width(36),
								s.Height(36),
								s.Radius(theme.RadiusFull),
								s.Padding(0),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.Opacity(func() float32 {
									if sendDisabled() {
										return 0.4
									}
									return 1
								}),
								ui.GradientFill(sendButtonGradient),
								s.Hover(ui.GradientFill(sendButtonGradientHover)),
								theme.FocusRing,
							)
							sb.Children(func() {
								ui.DynamicOn(func() [2]bool { return [2]bool{o.isBusy() && !o.hasStop(), o.hasStop()} }, func(k [2]bool) {
									if k[0] {
										feedback.Spinner(feedback.SpinnerProps{Size: 15})
									} else if k[1] {
										ui.Box().Style(s.Width(10), s.Height(10), s.Radius(theme.RadiusXS), s.Background(theme.Colors.IconOnSend))
									} else {
										ui.Icon(sendIcon).Style(s.Width(20), s.Height(20), s.TextColor(theme.Colors.IconOnSend))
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
			})
		})
	})
}
