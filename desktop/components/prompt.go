package components

import (
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var arrowUpIcon = lucide.ArrowUp

// PromptOptions leaves attachment data, model selection and submission policy
// with the caller. Both new and existing conversations render the same layout.
type PromptOptions struct {
	Label, Placeholder, SendLabel, StopLabel, AttachLabel string
	ModeLabel                                             string
	Mode                                                  *ui.Signal[int]
	ModeLabels                                            []string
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
									prefix = "移除 "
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

func modeSelect(o PromptOptions) {
	sel := ui.SelectBase(o.Mode)
	current := func() string {
		i := o.Mode.Get()
		if i < 0 || i >= len(o.ModeLabels) {
			i = 0
		}
		return o.ModeLabels[i]
	}
	icon := func() *ui.SVG {
		switch o.Mode.Get() {
		case 1:
			return lucide.Lock
		case 2:
			return lucide.LockOpen
		default:
			return lucide.ShieldCheck
		}
	}
	trigger := sel.Trigger.Label(o.ModeLabel).Value(current).Style(
		s.Height(28),
		s.MinWidth(0),
		s.Shrink(1),
		s.Radius(theme.RadiusFull),
		s.Padding(0, 8),
		s.Gap(5),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Background(s.Transparent),
		s.Hover(s.Background(theme.Colors.Component)),
		theme.FocusRing,
	).Disabled(o.isBusy)
	trigger.Children(func() {
		ui.Icon(icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.Dynamic(func() s.Attr {
			if o.Mode.Get() == 2 {
				return s.TextColor(s.Palette.Warning)
			}
			return s.TextColor(s.Palette.TextMuted)
		}))
		ui.Text(current).Style(s.FontSize(12.5), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"), s.Dynamic(func() s.Attr {
			if o.Mode.Get() == 2 {
				return s.TextColor(s.Palette.Warning)
			}
			return s.TextColor(s.Palette.TextMuted)
		}))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(field.SelectPanelStyle(), s.Gap(field.SelectOptionGap), s.MinWidth(156), s.MaxHeight(240))
		for i, name := range o.ModeLabels {
			sel.Item(i).Label(name).Style(field.SelectRowStyle()).Children(func() {
				ui.Text(name).Style(field.SelectLabelStyle())
				ui.Box().Style(s.Width(15), s.Height(15), s.NoShrink(true)).Children(func() {
					ui.Show(func() bool { return o.Mode.Get() == i }, field.SelectCheck)
				})
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 6})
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
	canSend := func(text string) bool {
		return !o.isBusy() && !o.isDisabled() && o.Submit != nil && (strings.TrimSpace(text) != "" || len(o.files()) > 0)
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

		ui.Column().Style(
			s.Width(s.Fill),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(theme.Colors.BorderDefault),
			s.Radius(theme.Radius4XL),
			s.Padding(12, 14, 10, 14),
			s.Gap(10),
			s.FocusWithin(s.BorderColor(theme.Colors.BorderStrong)),
		).Children(func() {
			attachmentChips(o)

			var inputEl ui.Element
			input := ui.TextAreaBase(draft).Placeholder(o.Placeholder).Lines(1, 6).ReadOnly(o.isBusy).OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape && st.Open.Peek() {
					st.Open.Set(false)
					return true
				}
				if k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods == ui.Cmd) {
					if text := k.Text(); canSend(text) {
						o.Submit(text)
						st.Open.Set(false)
					}
					return true
				}
				return false
			})
			inputEl = input.Label(o.Label).Style(s.Padding(2, 2), s.FontSize(14), s.Width(s.Fill))
			if o.Focus {
				inputEl.AutoFocus()
			}

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
				plusLabel := o.AttachLabel
				if plusLabel == "" {
					plusLabel = "添加附件"
				}
				if o.Attach != nil {
					action.IconButton(lucide.Plus, plusLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(s.Width(28), s.Height(28), s.Padding(0), s.Radius(theme.RadiusFull)).Disabled(o.isBusy).OnClick(func() {
						o.Attach()
					})
				}
				if o.Leading != nil {
					o.Leading()
				}
				if o.Mode != nil && len(o.ModeLabels) > 0 {
					modeSelect(o)
				}
				ui.Spacer()

				thinkingModelSelect(o, st, func() {
					if inputEl.Valid() {
						inputEl.Focus()
					}
				})

				sendLabel := func() string {
					if o.hasStop() {
						if o.StopLabel != "" {
							return o.StopLabel
						}
						return "停止"
					}
					if o.SendLabel != "" {
						return o.SendLabel
					}
					return "发送"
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
					ui.Dynamic(func() {
						fg := s.Palette.AccentText
						if sendDisabled() {
							fg = theme.Colors.ForegroundDisabled
						}
						if o.isBusy() && !o.hasStop() {
							feedback.Spinner(feedback.SpinnerProps{Size: 14})
						} else if o.hasStop() {
							ui.Box().Style(s.Width(10), s.Height(10), s.Radius(theme.RadiusXS), s.Background(fg))
						} else {
							ui.Icon(arrowUpIcon).Style(s.Width(16), s.Height(16), s.TextColor(fg))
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
						st.Open.Set(false)
					}
				})
			})
		})
	})
}
