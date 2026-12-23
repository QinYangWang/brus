// Package overlay provides command palettes (inline and modal), popovers,
// styled menus, context menus, and tooltips with embedded shortcut keycaps.
package overlay

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CommandOption represents an actionable item in Command or CommandDialog.
type CommandOption struct {
	Title, Hint string
	Icon        *ui.SVG
	Run         func()
}

// CommandProps configures Command and CommandDialog.
type CommandProps struct {
	Title, Group, Placeholder, Empty, Confirm, Dismiss string
	TitleFunc, GroupFunc, PlaceholderFunc, EmptyFunc   func() string
	ConfirmFunc, DismissFunc                           func() string
	Disabled                                           bool
	DisabledFunc                                       func() bool
	Rows                                               []CommandOption
	RowsFunc                                           func() []CommandOption
	MaxListHeight                                      float32
}

func strOr(fn func() string, fallback string) string {
	if fn != nil {
		return fn()
	}
	return fallback
}

func renderCommandBody(query *ui.Signal[string], opts CommandProps, maxH float32, onChoose func(CommandOption)) {
	rows := func() []CommandOption {
		if opts.RowsFunc != nil {
			return opts.RowsFunc()
		}
		return opts.Rows
	}
	isDisabled := func() bool {
		if opts.DisabledFunc != nil {
			return opts.DisabledFunc()
		}
		return opts.Disabled
	}
	cursor := ui.NewSignal(0)
	moved := false
	choose := func(idx int) {
		list := rows()
		if isDisabled() || idx < 0 || idx >= len(list) {
			return
		}
		row := list[idx]
		if onChoose != nil {
			onChoose(row)
		} else if row.Run != nil {
			row.Run()
		}
	}

	ui.Row().Style(s.Height(48), s.Padding(0, 14), s.Gap(10), s.Align(s.Center)).Children(func() {
		placeholder := func() string { return strOr(opts.PlaceholderFunc, opts.Placeholder) }
		ui.Icon(lucide.Search).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		title := func() string { return strOr(opts.TitleFunc, opts.Title) }
		ui.Show(func() bool { return title() != "" }, func() {
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
		})
		input := ui.TextInputBase(query).Placeholder(placeholder).OnTextKey(func(k ui.TextKey) bool {
			list := rows()
			if k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown) || len(list) == 0 {
				return false
			}
			step := 1
			if k.Key == ui.KeyUp {
				step = -1
			}
			cursor.Set((cursor.Peek() + step + len(list)) % len(list))
			moved = true
			return true
		}).OnSubmit(func() {
			choose(cursor.Peek())
		})
		input.Label(placeholder).Style(s.FontSize(14), s.Grow(1)).AutoFocus()
	})
	ui.Watch(query.Get, func(q, prev string) {
		if q != prev {
			cursor.Set(0)
			moved = true
		}
	})
	layout.Divider()
	group := func() string { return strOr(opts.GroupFunc, opts.Group) }
	ui.Show(func() bool { return group() != "" }, func() {
		ui.Text(group).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Margin(10, 12, 5))
	})
	ui.ScrollView().Style(s.MaxHeight(maxH)).Children(func() {
		ui.Dynamic(func() {
			list := rows()
			disabled := isDisabled()
			idx := cursor.Get()
			if idx >= len(list) {
				idx = 0
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 6, 8)).Children(func() {
				if len(list) == 0 {
					ui.Text(func() string { return strOr(opts.EmptyFunc, opts.Empty) }).Style(s.Padding(10), s.TextColor(s.Palette.TextMuted))
					return
				}
				for i, row := range list {
					i, row := i, row
					active := i == idx
					st := s.Of(s.Height(36), s.Width(s.Fill), s.Justify(s.Start), s.Padding(0, 10), s.Gap(10), s.Radius(theme.RadiusMD))
					if active {
						st = s.Of(st, s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(theme.Colors.Component))
					}
					b := action.ButtonSlot(row.Title, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Selected: active}).Key(i).Style(st).Disabled(disabled)
					if active && moved {
						b.ScrollIntoView(ui.ScrollIntoViewOptions{})
						moved = false
					}
					b.Children(func() {
						if row.Icon != nil {
							ui.Icon(row.Icon).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
						}
						ui.Text(row.Title).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
						if row.Hint != "" {
							ui.Text(row.Hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						}
						ui.Icon(lucide.Next).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					})
					b.OnClick(func() { choose(i) })
				}
			})
		})
	})
}

// Command renders an inline embeddable command list.
func Command(query *ui.Signal[string], opts CommandProps) ui.Element {
	if query == nil {
		query = ui.NewSignal("")
	}
	maxH := opts.MaxListHeight
	if maxH <= 0 {
		maxH = 260
	}
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(theme.Radius2XL),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		theme.ShadowDefault,
		s.Overflow(s.Clip),
	).Children(func() {
		renderCommandBody(query, opts, maxH, nil)
	})
}

// CommandDialog renders a modal command palette dialog.
func CommandDialog(open *ui.Signal[bool], query *ui.Signal[string], opts CommandProps) {
	if open == nil || query == nil {
		return
	}
	size := ui.Current().Size()
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(
			s.Background(theme.Colors.Overlay),
			s.Justify(s.Start),
			s.Dynamic(func() s.Attr { return s.Padding(size.Get().Height*.107, 0, 0, 0) }),
		)
		panel.Style(
			s.Width(640),
			s.MaxWidth(s.Percent(92)),
			s.Radius(theme.Radius2XL),
			s.Background(theme.Colors.Modal),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			theme.ShadowExtraLarge,
			s.Overflow(s.Clip),
		)
		maxH := ui.Untrack(func() float32 {
			h := size.Get().Height * 0.48
			if h <= 0 {
				return 320
			}
			return h
		})
		renderCommandBody(query, opts, maxH, func(row CommandOption) {
			if !open.Peek() {
				return
			}
			open.Set(false)
			if row.Run != nil {
				row.Run()
			}
		})
		layout.Divider()
		ui.Row().Style(s.Height(38), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Background(theme.Colors.Card)).Children(func() {
			display.Kbd("↵", display.KbdProps{Size: display.KbdSM})
			ui.Text(func() string { return strOr(opts.ConfirmFunc, opts.Confirm) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			display.Kbd("esc", display.KbdProps{Size: display.KbdSM, Fit: true})
			ui.Text(func() string { return strOr(opts.DismissFunc, opts.Dismiss) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	})
}
