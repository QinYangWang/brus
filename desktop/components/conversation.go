package components

import (
	"math"
	"strings"
	"time"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	conversationGutter = 28
	conversationWidth  = 760
	composerBottom     = 16
)

func conversationColumn() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(conversationWidth), s.MinWidth(0), s.AlignSelf(s.Center), s.Gap(12))
}

// Conversation mounts the scrolling transcript with a floating composer whose
// measured height sets bottom clearance on the final turn.
func Conversation(transcript func(*ui.Signal[float32]), prompt func()) {
	ConversationWithScrollJump(nil, "", transcript, prompt)
}

// ConversationWithScrollJump adds an OpenCode-style floating scroll-to-bottom
// button in a separate PassThrough layer so composer clearance stays unchanged.
func ConversationWithScrollJump(scroll *ui.ScrollState, jumpLabel string, transcript func(*ui.Signal[float32]), prompt func()) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Width(s.Fill)).Children(func() {
		clearance := ui.NewSignal(float32(0))
		transcript(clearance)
		if scroll != nil && jumpLabel != "" {
			ui.Row().Style(
				s.Position(s.Absolute),
				s.Left(conversationGutter),
				s.Right(conversationGutter),
				s.Justify(s.Center),
				s.Dynamic(func() s.Attr { return s.Bottom(clearance.Get() + 8) }),
			).PassThrough(true).Children(func() {
				ui.Show(func() bool {
					return scroll.MaxY()-scroll.Y() > 80
				}, func() {
					b := action.ButtonSlot(jumpLabel, action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM}).Key("scroll-to-bottom").Style(
						s.Height(28),
						s.Padding(0, 12),
						s.Gap(5),
						s.Radius(theme.RadiusFull),
						s.Background(theme.Colors.Modal),
						s.BorderWidth(1),
						s.BorderColor(theme.Colors.BorderDefault),
						theme.ShadowDefault,
						s.Enter(s.Opacity(0), s.Translate(0, 6)),
						s.Exit(s.Opacity(0), s.Translate(0, 6)),
						ui.Animate(&ui.Transition{
							Opacity: true, Pose: true,
							Animation:    ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0}},
							ExitDuration: 150 * time.Millisecond, ExitEase: ui.EaseOut,
						}),
					).Tooltip(jumpLabel)
					b.Children(func() {
						ui.Icon(lucide.ChevronDown).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
						ui.Text(jumpLabel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
					})
					b.OnClick(func() {
						scroll.ScrollTo(0, scroll.MaxY())
					})
				})
			})
		}
		overlay := ui.Column().Style(s.Position(s.Absolute), s.Left(conversationGutter), s.Right(conversationGutter), s.Bottom(composerBottom))
		overlay.PassThrough(true).Children(func() {
			column := conversationColumn()
			column.Children(func() {
				// Cover only the gap under the card, leaving the scroll track untouched.
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(-composerBottom), s.Height(composerBottom+16), s.Background(s.Palette.Surface))
				prompt()
			})
		})
		size := overlay.Size()
		ui.Watch(func() float32 { return size.Get().Height + composerBottom + 16 }, func(h, _ float32) {
			clearance.Set(h)
		})
	})
}

// ConversationList renders the virtualized transcript list with a flush scrollbar.
func ConversationList[T any](scroll *ui.ScrollState, items func() []T, key func(T) string, row func(T, ui.ListRow)) {
	list := ui.List(items, key, row)
	list.FollowEnd().TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0), s.Gap(20)).ScrollbarStyle(ui.ScrollbarStyle{Flush: true, TrackWidth: 14, ThumbWidth: 7})
}

// ConversationTurn wraps one conversation turn inside the centered 800 DIP column.
func ConversationTurn(first, last func() bool, clearance *ui.Signal[float32], content func()) {
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(0, conversationGutter)).Children(func() {
		ui.Show(first, func() {
			ui.Box().Style(s.Height(18))
		})
		conversationColumn().Children(content)
		ui.Show(last, func() {
			ui.Box().Style(s.Dynamic(func() s.Attr { return s.Height(clearance.Get()) }))
		})
	})
}

// ConversationEmpty anchors the empty conversation content directly above the
// composer instead of leaving it stranded in the middle of a blank pane.
func ConversationEmpty(clearance *ui.Signal[float32], content func()) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Justify(s.End), s.Padding(24, conversationGutter, 0)).Children(func() {
		conversationColumn().Style(s.Gap(0)).Children(func() {
			content()
			ui.Box().Style(s.Dynamic(func() s.Attr { return s.Height(clearance.Get() + 12) }))
		})
	})
}

// DayDivider renders a quiet centered date label flanked by faint hairlines.
func DayDivider(label string) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(4, 0)).Children(func() {
		ui.Box().Style(s.Grow(1), s.Height(1), s.Background(theme.Colors.BorderSubtle))
		display.Text(label).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Box().Style(s.Grow(1), s.Height(1), s.Background(theme.Colors.BorderSubtle))
	})
}

// UserMessage renders a borderless, right-aligned user prompt bubble.
func UserMessage(text string, size float32) {
	ui.Text(text).Selectable().Style(
		s.FontSize(size),
		s.FixedLineHeight(size*1.55),
		s.TextColor(s.Palette.Text),
		s.Background(theme.Colors.Component),
		s.Radius(theme.Radius3XL),
		s.Padding(9, 16),
		s.MaxWidth(s.Percent(72)),
	)
}

// CollapsibleTrace renders a collapsible tool-execution trace with rotating chevron.
// When icon is nil, only the label and chevron render for a minimal editorial look.
func CollapsibleTrace(open *ui.Signal[bool], traceLabel string, icon *ui.SVG, content func()) {
	CollapsibleTraceLive(open, func() string { return traceLabel }, nil, icon, content)
}

// CollapsibleTraceLive renders an OpenCode-style collapsible trace header with
// an optional live spinner and cosine-pulsed text shimmer while working() is true.
// Idle headers mount zero continuous animation loops.
func CollapsibleTraceLive(open *ui.Signal[bool], label func() string, working func() bool, icon *ui.SVG, content func()) {
	parts := ui.CollapsibleBase(open)
	trig := parts.Trigger.Style(
		s.AlignSelf(s.Start),
		s.Align(s.Center),
		s.Height(26),
		s.Gap(6),
		s.Padding(0, 6, 0, 0),
		s.Radius(theme.RadiusMD),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.TextColor(s.Palette.Text)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut}}),
	)
	isWorking := func() bool { return working != nil && working() }
	trig.Children(func() {
		ui.Show(isWorking, func() {
			ui.Box().Style(
				s.Enter(s.Opacity(0), s.Scale(0.8)),
				s.Exit(s.Opacity(0), s.Scale(0.8)),
				ui.Animate(&ui.Transition{
					Opacity: true, Pose: true,
					Animation:    ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0}},
					ExitDuration: 140 * time.Millisecond, ExitEase: ui.EaseOut,
				}),
			).Children(func() {
				feedback.Spinner(feedback.SpinnerProps{Size: 13})
			})
		})
		if icon != nil {
			ui.Show(func() bool { return !isWorking() }, func() {
				ui.Icon(icon).Style(s.Width(13.5), s.Height(13.5), s.TextColor(s.Palette.TextMuted))
			})
		}
		TextShimmer(label, isWorking)
		ui.Icon(lucide.ChevronRight).Style(
			s.Width(11),
			s.Height(11),
			s.TextColor(s.Palette.TextMuted),
			s.Dynamic(func() s.Attr {
				if open.Get() {
					return s.Rotate(90)
				}
				return s.Rotate(0)
			}),
			ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.05}}}),
		)
	})
	parts.Panel(func(panel ui.Element) {
		panel.Style(
			s.Width(s.Fill),
			s.Margin(2, 0, 0, 6),
			s.Padding(0, 0, 0, 12),
			s.BorderColor(theme.Colors.BorderSubtle),
			s.BorderWidth(s.Pad(0, 0, 0, 1).Logical()),
			s.Gap(2),
			s.Overflow(s.Clip),
			s.Enter(s.Collapse(true), s.Opacity(0)),
			s.Exit(s.Collapse(true), s.Opacity(0)),
			ui.Animate(&ui.Transition{
				Opacity:      true,
				Animation:    ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}},
				ExitDuration: 180 * time.Millisecond, ExitEase: ui.EaseOut,
			}),
		)
		content()
	})
}

// TextShimmer renders quiet status text that gently pulses opacity only while active() is true.
func TextShimmer(label func() string, active func() bool) {
	ui.Show(func() bool { return active != nil && active() }, func() {
		pulse := ui.Loop(1600*time.Millisecond, ui.Linear)
		ui.Text(label).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Medium),
			s.Dynamic(func() s.Attr {
				t := float64(pulse.Get())
				op := 0.52 + 0.48*(0.5+0.5*math.Cos(t*2*math.Pi))
				return s.Opacity(float32(op))
			}),
		)
	})
	ui.Show(func() bool { return active == nil || !active() }, func() {
		ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Medium))
	})
}

// ReasoningRowProps configures one live-streaming or persisted reasoning block
// inside a turn's collapsible trace.
type ReasoningRowProps struct {
	Key           string
	Title         string
	TitleFunc     func() string
	Content       string
	ContentFunc   func() string
	FontSize      float32
	Open          *ui.Signal[bool]
	Streaming     bool
	StreamingFunc func() bool
	AnimateIn     bool
}

// ReasoningRow renders an OpenCode-style collapsible reasoning step inside a
// turn trace as quiet muted Markdown. While streaming is true it shows a
// spinner and shimmer header and streams Markdown in place via ContentFunc;
// when collapsed it previews the first non-empty line inline.
func ReasoningRow(p ReasoningRowProps) {
	if p.Open == nil {
		return
	}
	rowKey := p.Key
	if rowKey == "" {
		rowKey = "reasoning-row:" + p.Title
	}
	isStreaming := func() bool {
		if p.StreamingFunc != nil {
			return p.StreamingFunc()
		}
		return p.Streaming
	}
	titleFn := func() string {
		if p.TitleFunc != nil {
			return p.TitleFunc()
		}
		return p.Title
	}
	motion := s.Of(
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}),
	)
	if p.AnimateIn {
		motion = s.Of(
			s.Enter(s.Opacity(0), s.Translate(0, 6)),
			ui.Animate(&ui.Transition{Opacity: true, Pose: true, Colors: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}}}),
		)
	}
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		btn := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(
			s.Width(s.Fill),
			s.Height(26),
			s.Justify(s.Start),
			s.Gap(8),
			s.Padding(0, 4, 0, 0),
			s.Radius(theme.RadiusSM),
			s.Background(s.Transparent),
			s.Hover(s.Background(theme.Colors.Card)),
			motion,
		).Key(rowKey)
		previewFn := func() string {
			if p.ContentFunc != nil {
				return firstNonEmptyLine(p.ContentFunc())
			}
			return firstNonEmptyLine(p.Content)
		}
		btn.Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Show(isStreaming, func() {
					feedback.Spinner(feedback.SpinnerProps{Size: 13})
					TextShimmer(titleFn, isStreaming)
				}, func() {
					ui.Icon(lucide.Sparkles).Style(s.Width(13.5), s.Height(13.5), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					ui.Text(titleFn).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
				})
			})
			ui.Show(func() bool { return !p.Open.Get() && previewFn() != "" }, func() {
				ui.Text(previewFn).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.Shrink(1), s.MaxLines(1), s.Ellipsis("…"))
			})
			ui.Icon(lucide.ChevronRight).Style(
				s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted),
				s.Dynamic(func() s.Attr {
					if p.Open.Get() {
						return s.Rotate(90)
					}
					return s.Rotate(0)
				}),
				ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.05}}}),
			)
		})
		btn.OnClick(func() { p.Open.Set(!p.Open.Peek()) })
		reasoningSize := p.FontSize
		if reasoningSize <= 0 {
			reasoningSize = 12.5
		}
		ui.Show(p.Open.Get, func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Margin(2, 0, 6, 10),
				s.Padding(4, 10, 4, 12),
				s.BorderColor(theme.Colors.BorderSubtle),
				s.BorderWidth(s.Pad(0, 0, 0, 1).Logical()),
				s.Overflow(s.Clip),
				s.Enter(s.Collapse(true), s.Opacity(0)),
				s.Exit(s.Collapse(true), s.Opacity(0)),
				ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}}, ExitDuration: 180 * time.Millisecond, ExitEase: ui.EaseOut}),
			).Children(func() {
				if p.ContentFunc != nil {
					MarkdownStreamMuted(p.ContentFunc, func() bool { return !isStreaming() }, reasoningSize)
				} else {
					MarkdownMuted(p.Content, reasoningSize)
				}
			})
		})
	})
}

// TraceNote renders intermediate assistant commentary inline inside the turn trace.
func TraceNote(text string) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(2, 4, 4, 2)).Children(func() {
		display.Text(text).Selectable().Style(s.FontSize(12.5), s.FixedLineHeight(19), s.TextColor(s.Palette.TextMuted))
	})
}

func firstNonEmptyLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// TraceRowProps configures one tool row and its optional expandable output.
// ExpandLabel is non-empty when the verb text should reflect open state.
type TraceRowProps struct {
	Key                       string
	Icon                      *ui.SVG
	Verb, Detail, ExpandLabel string
	DetailFunc                func() string
	CollapseLabel             string
	Add, Del                  int
	HasAdd                    bool
	Output                    string
	OutputFunc                func() string
	Open                      *ui.Signal[bool]
	AnimateIn                 bool
	Running                   bool
	RunningFunc               func() bool
}

// TraceRow renders a clean icon + verb + detail line with inline +/− stats and
// optional progressive-disclosure tool output.
func TraceRow(p TraceRowProps) {
	hasLive := p.OutputFunc != nil
	expandable := (p.Output != "" || hasLive) && p.Open != nil
	verbText := func() string {
		if p.ExpandLabel == "" {
			return p.Verb
		}
		if p.Open != nil && p.Open.Get() {
			return p.CollapseLabel
		}
		return p.ExpandLabel
	}
	motion := s.Of(
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}),
	)
	if p.AnimateIn {
		motion = s.Of(
			s.Enter(s.Opacity(0), s.Translate(0, 6)),
			ui.Animate(&ui.Transition{Opacity: true, Pose: true, Colors: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}}}),
		)
	}
	if expandable {
		rowKey := p.Key
		if rowKey == "" {
			rowKey = "trace-row:" + p.Verb + ":" + p.Detail
		}
		btn := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(
			s.Width(s.Fill),
			s.Height(26),
			s.Justify(s.Start),
			s.Gap(8),
			s.Padding(0, 4, 0, 0),
			s.Radius(theme.RadiusSM),
			s.Background(s.Transparent),
			s.Hover(s.Background(theme.Colors.Card)),
			motion,
		).Key(rowKey)
		if p.ExpandLabel != "" {
			btn.Label(verbText).Tooltip(p.Detail)
		}
		btn.Children(func() { traceRowContent(p, true) })
		btn.OnClick(func() {
			if hasLive && p.OutputFunc() == "" {
				return
			}
			p.Open.Set(!p.Open.Peek())
		})
		if hasLive {
			ui.Show(func() bool { return p.Open.Get() && p.OutputFunc() != "" }, func() { traceOutputPanelLive(p.OutputFunc) })
		} else {
			ui.Show(p.Open.Get, func() { traceOutputPanel(p.Output) })
		}
		return
	}
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(26),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(0, 4, 0, 0),
		s.Radius(theme.RadiusSM),
		motion,
	).Children(func() { traceRowContent(p, false) })
}

func verbLabel(p TraceRowProps) string {
	if p.ExpandLabel == "" {
		return p.Verb
	}
	if p.Open != nil && p.Open.Get() {
		return p.CollapseLabel
	}
	return p.ExpandLabel
}

func traceRowContent(p TraceRowProps, expandable bool) {
	isRunning := func() bool {
		if p.RunningFunc != nil {
			return p.RunningFunc()
		}
		return p.Running
	}
	if p.RunningFunc != nil {
		ui.Show(isRunning, func() {
			feedback.Spinner(feedback.SpinnerProps{Size: 13})
		})
		if p.Icon != nil {
			ui.Show(func() bool { return !isRunning() }, func() {
				ui.Icon(p.Icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			})
		}
		ui.Show(isRunning, func() {
			pulse := ui.Loop(1400*time.Millisecond, ui.Linear)
			ui.Text(func() string { return verbLabel(p) }).Style(
				s.FontSize(12.5),
				s.TextColor(s.Palette.Text),
				s.MaxLines(1),
				s.Ellipsis("…"),
				s.Dynamic(func() s.Attr {
					t := float64(pulse.Get())
					return s.Opacity(float32(0.55 + 0.45*(0.5+0.5*math.Cos(t*2*math.Pi))))
				}),
			)
		})
		ui.Show(func() bool { return !isRunning() }, func() {
			ui.Text(func() string { return verbLabel(p) }).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
		})
	} else {
		if p.Running {
			feedback.Spinner(feedback.SpinnerProps{Size: 13})
		} else if p.Icon != nil {
			ui.Icon(p.Icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		}
		if p.Running {
			pulse := ui.Loop(1400*time.Millisecond, ui.Linear)
			ui.Text(func() string { return verbLabel(p) }).Style(
				s.FontSize(12.5),
				s.TextColor(s.Palette.Text),
				s.MaxLines(1),
				s.Ellipsis("…"),
				s.Dynamic(func() s.Attr {
					t := float64(pulse.Get())
					return s.Opacity(float32(0.55 + 0.45*(0.5+0.5*math.Cos(t*2*math.Pi))))
				}),
			)
		} else {
			ui.Text(func() string { return verbLabel(p) }).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
		}
	}
	if p.DetailFunc != nil {
		ui.Show(func() bool { return p.DetailFunc() != "" }, func() {
			ui.Text(p.DetailFunc).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.Shrink(1), s.MaxLines(1), s.Ellipsis("…"))
		})
	} else if p.Detail != "" {
		ui.Text(p.Detail).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.Shrink(1), s.MaxLines(1), s.Ellipsis("…"))
	}
	if p.HasAdd {
		ui.Row().Style(s.Gap(5), s.NoShrink(true)).Children(func() {
			ui.Textf("+%d", p.Add).Style(s.FontSize(11.5), s.TextColor(s.Palette.Success))
			ui.Textf("−%d", p.Del).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
		})
	}
	if expandable {
		showChevron := func() bool {
			return p.OutputFunc == nil || p.OutputFunc() != ""
		}
		ui.Show(showChevron, func() {
			ui.Icon(lucide.ChevronRight).Style(
				s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted),
				s.Dynamic(func() s.Attr {
					if p.Open.Get() {
						return s.Rotate(90)
					}
					return s.Rotate(0)
				}),
				ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.05}}}),
			)
		})
	}
}

// StarterRow renders a borderless, icon-led prompt starter row for the new-task view.
func StarterRow(icon *ui.SVG, label, key string, disabled bool, onClick func()) {
	b := action.ButtonSlot(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeLG}).Style(
		s.Width(s.Fill),
		s.Height(38),
		s.Justify(s.Start),
		s.Gap(10),
		s.Padding(0, 8),
		s.Radius(theme.RadiusLG),
		s.Background(s.Transparent),
		s.Hover(s.Background(theme.Colors.Component)),
	).Key(key).Disabled(disabled)
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(label).Style(s.FontSize(13.5), s.TextColor(s.Palette.Text), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
	})
	b.OnClick(onClick)
}

func traceOutputPanel(output string) {
	traceOutputPanelLive(func() string { return output })
}

func traceOutputPanelLive(output func() string) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Margin(2, 0, 6, 20),
		s.Padding(8, 12),
		s.Radius(theme.RadiusLG),
		s.Background(theme.Colors.Card),
		s.Overflow(s.Clip),
		s.Enter(s.Collapse(true), s.Opacity(0)),
		s.Exit(s.Collapse(true), s.Opacity(0)),
		ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}}, ExitDuration: 180 * time.Millisecond, ExitEase: ui.EaseOut}),
	).Children(func() {
		layout.ScrollAreaMax(200).Children(func() {
			display.Text(output).Selectable().Style(s.Font(theme.FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		})
	})
}

// CollapsibleOutput folds long tool outputs with a line-count caption and preview.
func CollapsibleOutput(open *ui.Signal[bool], label, lines, content, preview string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(lines).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Collapsible(label, open, func() {
			ui.Text(content).Selectable()
		})
	})
	ui.Show(func() bool { return !open.Get() }, func() {
		ui.Text(preview).Selectable().Style(s.TextColor(s.Palette.TextMuted))
	})
}

// Markdown renders static Markdown content.
func Markdown(content string, size float32) {
	markdown.View(content, markdownOptions(size)).Style(s.Width(s.Fill), s.MinWidth(0))
}

// MarkdownMuted renders static Markdown in muted secondary colors (for persisted reasoning).
func MarkdownMuted(content string, size float32) {
	markdown.View(content, markdownMutedOptions(size)).Style(s.Width(s.Fill), s.MinWidth(0))
}

// MarkdownStream renders streaming Markdown content.
func MarkdownStream(content string, done bool, size float32) {
	markdown.Stream(content, done, markdownOptions(size)).Style(s.Width(s.Fill), s.MinWidth(0))
}

// MarkdownStreamLive renders reactive streaming Markdown without remounting per chunk.
func MarkdownStreamLive(src func() string, done func() bool, size float32) {
	markdown.Stream(src, done, markdownOptions(size)).Style(s.Width(s.Fill), s.MinWidth(0))
}

// MarkdownStreamMuted renders reactive streaming Markdown in muted secondary colors.
func MarkdownStreamMuted(src func() string, done func() bool, size float32) {
	markdown.Stream(src, done, markdownMutedOptions(size)).Style(s.Width(s.Fill), s.MinWidth(0))
}

func markdownOptions(size float32) *markdown.Options {
	if size <= 0 {
		return nil
	}
	return &markdown.Options{Theme: &markdown.Theme{FontSize: size}}
}

func markdownMutedOptions(size float32) *markdown.Options {
	if size <= 0 {
		size = 12.5
	}
	return &markdown.Options{
		Theme: &markdown.Theme{
			FontSize:   size,
			LineHeight: 1.5,
			Text:       s.Palette.TextMuted,
			Muted:      s.Palette.TextMuted,
			Strong:     s.Palette.TextMuted,
		},
	}
}

// Editor mounts a read-only or editable code editor view.
func Editor(state *editor.State) { editor.View(state).Style(s.Grow(1), s.Width(s.Fill)) }

// EditorDiff mounts a side-by-side or unified diff viewer with classic +/- gutters.
func EditorDiff(state *editor.DiffState) {
	if state != nil {
		state.Indicators = editor.DiffClassic
		state.Wrap = true
	}
	editor.DiffView(state).Style(s.Grow(1), s.Width(s.Fill))
}
