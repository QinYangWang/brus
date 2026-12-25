// Package components provides Brus-specific desktop composites built on top
// of the public github.com/QinYangWang/brus/components packages.
package components

import (
	"time"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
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
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Width(s.Fill)).Children(func() {
		clearance := ui.NewSignal(float32(0))
		transcript(clearance)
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
	parts := ui.CollapsibleBase(open)
	trig := parts.Trigger.Style(
		s.AlignSelf(s.Start),
		s.Align(s.Center),
		s.Height(26),
		s.Gap(5),
		s.Padding(0, 6, 0, 0),
		s.Radius(theme.RadiusMD),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.TextColor(s.Palette.Text)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut}}),
	)
	trig.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(13.5), s.Height(13.5), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(traceLabel).Style(s.FontSize(12.5), s.FontWeight(s.Medium))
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

// TraceRowProps configures one tool row and its optional expandable output.
// ExpandLabel is non-empty when the verb text should reflect open state.
type TraceRowProps struct {
	Icon                      *ui.SVG
	Verb, Detail, ExpandLabel string
	CollapseLabel             string
	Add, Del                  int
	HasAdd                    bool
	Output                    string
	Open                      *ui.Signal[bool]
}

// TraceRow renders a clean icon + verb + detail line with inline +/− stats and
// optional progressive-disclosure tool output.
func TraceRow(p TraceRowProps) {
	expandable := p.Output != "" && p.Open != nil
	verbText := func() string {
		if p.ExpandLabel == "" {
			return p.Verb
		}
		if p.Open != nil && p.Open.Get() {
			return p.CollapseLabel
		}
		return p.ExpandLabel
	}
	if expandable {
		btn := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(
			s.Width(s.Fill),
			s.Height(26),
			s.Justify(s.Start),
			s.Gap(8),
			s.Padding(0, 4, 0, 0),
			s.Radius(theme.RadiusSM),
			s.Background(s.Transparent),
			s.Hover(s.Background(theme.Colors.Card)),
		).Key("trace-row:" + p.Verb + ":" + p.Detail)
		if p.ExpandLabel != "" {
			btn.Label(verbText).Tooltip(p.Detail)
		}
		btn.Children(func() { traceRowContent(p, true) })
		btn.OnClick(func() { p.Open.Set(!p.Open.Peek()) })
		ui.Show(p.Open.Get, func() { traceOutputPanel(p.Output) })
		return
	}
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(26),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(0, 4, 0, 0),
		s.Radius(theme.RadiusSM),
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
	if p.Icon != nil {
		ui.Icon(p.Icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
	}
	ui.Text(func() string { return verbLabel(p) }).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
	if p.Detail != "" {
		ui.Text(p.Detail).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.Shrink(1), s.MaxLines(1), s.Ellipsis("…"))
	}
	if p.HasAdd {
		ui.Row().Style(s.Gap(5), s.NoShrink(true)).Children(func() {
			ui.Textf("+%d", p.Add).Style(s.FontSize(11.5), s.TextColor(s.Palette.Success))
			ui.Textf("−%d", p.Del).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
		})
	}
	if expandable {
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

// MarkdownStream renders streaming Markdown content.
func MarkdownStream(content string, done bool, size float32) {
	markdown.Stream(content, done, markdownOptions(size)).Style(s.Width(s.Fill), s.MinWidth(0))
}

func markdownOptions(size float32) *markdown.Options {
	if size <= 0 {
		return nil
	}
	return &markdown.Options{Theme: &markdown.Theme{FontSize: size}}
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
