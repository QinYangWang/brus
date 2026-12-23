// Package components provides Brus-specific desktop composites built on top
// of the public github.com/QinYangWang/brus/components packages.
package components

import (
	"time"

	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	conversationGutter = 28
	conversationWidth  = 800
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
	list.FollowEnd().TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0), s.Gap(24)).ScrollbarStyle(ui.ScrollbarStyle{Flush: true, TrackWidth: 14, ThumbWidth: 7})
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

// ConversationEmpty centers the empty conversation view while reserving composer clearance.
func ConversationEmpty(clearance *ui.Signal[float32], content func()) {
	layout.ScrollArea().Style(s.Dynamic(func() s.Attr { return s.Padding(18, conversationGutter, clearance.Get()) })).Children(func() {
		conversationColumn().Style(s.Grow(1)).Children(content)
	})
}

// UserMessage renders a right-aligned user prompt bubble.
func UserMessage(text string, size float32) {
	ui.Text(text).Selectable().Style(
		s.FontSize(size),
		s.TextColor(s.Palette.Text),
		s.Background(theme.Colors.Component),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(theme.Radius2XL),
		s.Padding(9, 14),
		s.MaxWidth(680),
	)
}

// CollapsibleTrace renders a collapsible tool-execution trace with rotating chevron.
func CollapsibleTrace(open *ui.Signal[bool], traceLabel string, icon *ui.SVG, content func()) {
	parts := ui.CollapsibleBase(open)
	trig := parts.Trigger.Style(
		s.AlignSelf(s.Start),
		s.Align(s.Center),
		s.Gap(5),
		s.Padding(2, 6, 2, 0),
		s.Radius(theme.RadiusMD),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.TextColor(s.Palette.Text)),
	)
	trig.Children(func() {
		ui.Text(traceLabel).Style(s.FontSize(12.5))
		ui.Icon(icon).Style(
			s.Width(13),
			s.Height(13),
			s.TextColor(s.Palette.TextMuted),
			s.Dynamic(func() s.Attr {
				if open.Get() {
					return s.Rotate(90)
				}
				return s.Rotate(0)
			}),
			ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}),
		)
	})
	parts.Panel(func(panel ui.Element) {
		panel.Style(
			s.Width(s.Fill),
			s.Margin(2, 0, 0, 1),
			s.Padding(0, 0, 0, 13),
			s.BorderColor(s.Palette.Border),
			s.BorderWidth(s.Pad(0, 0, 0, 1).Logical()),
			s.Gap(3),
		)
		content()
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

// EditorDiff mounts a side-by-side or unified diff viewer.
func EditorDiff(state *editor.DiffState) {
	editor.DiffView(state).Style(s.Grow(1), s.Width(s.Fill))
}
