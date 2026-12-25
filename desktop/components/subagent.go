package components

import (
	"time"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// subagentGrowSpring matches OpenCode's ROW_GROWTH (0.32s, no bounce).
func subagentGrowSpring() ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}}
}

// BindSubagentClock drives a shared 1 Hz wall-clock seconds signal until the view unmounts.
func BindSubagentClock(sig *ui.Signal[int64]) {
	if sig == nil {
		return
	}
	c := ui.Current()
	var cancel func()
	var tick func()
	tick = func() {
		next := time.Now().Unix()
		if cur := sig.Peek(); next <= cur {
			next = cur + 1
		}
		sig.Set(next)
		cancel = c.After(time.Second, tick)
	}
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
}

// SubagentRowProps configures an OpenCode-style subagent event or list row.
type SubagentRowProps struct {
	Title, FullTitle, StatusLabel, Meta, Output, EmptyOutput string
	MetaFunc                                                 func() string
	StatusColor                                              s.Color
	Dot                                                      bool
	HideStatus                                               bool
	CanOpen                                                  bool
	Open                                                     *ui.Signal[bool]
	AnimateIn                                                bool
	ExpandLabel, CollapseLabel                               string
	OnOpen                                                   func()
}

// SubagentRow renders a subagent event row: status bar or dot, status label,
// single-line task title, right-aligned tabular meta, and optional result drawer.
func SubagentRow(p SubagentRowProps) {
	root := ui.Column().Style(s.Width(s.Fill), s.Gap(2))
	if p.AnimateIn {
		root.Style(
			s.Enter(s.Opacity(0), s.Translate(0, 6)),
			ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: subagentGrowSpring()}),
		)
	}
	root.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Radius(theme.RadiusSM)).Children(func() {
			btn := action.ButtonSlot(p.Title, action.ButtonProps{
				Variant: action.Transparent,
				Size:    action.SizeMD,
			}).Style(
				s.Height(28),
				s.Padding(0, 6, 0, 4),
				s.Gap(8),
				s.Justify(s.Start),
				s.Align(s.Center),
				s.Grow(1),
				s.MinWidth(0),
				s.Background(s.Transparent),
				s.Hover(s.Background(theme.Colors.Card)),
			)
			if p.FullTitle != "" {
				btn = btn.Tooltip(p.FullTitle)
			}
			btn = btn.Disabled(!p.CanOpen)
			btn.Children(func() {
				if p.Dot {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(p.StatusColor), s.NoShrink(true))
				} else {
					ui.Box().Style(s.Width(3), s.Height(10), s.Radius(1.5), s.Background(p.StatusColor), s.NoShrink(true))
				}
				if p.StatusLabel != "" && (!p.Dot || !p.HideStatus) {
					display.Text(p.StatusLabel).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(p.StatusColor), s.NoShrink(true))
				}
				display.Text(p.Title).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
				if p.MetaFunc != nil {
					display.Text(p.MetaFunc).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				} else if p.Meta != "" {
					display.Text(p.Meta).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}
			})
			if p.CanOpen && p.OnOpen != nil {
				btn.OnClick(func() { p.OnOpen() })
			}
			if p.Open != nil {
				exp := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM}).Style(
					s.Width(24), s.Height(24), s.Padding(0), s.NoShrink(true), s.Radius(theme.RadiusSM),
					s.Hover(s.Background(theme.Colors.Card)),
				)
				exp.Label(func() string {
					if p.Open.Get() {
						return p.CollapseLabel
					}
					return p.ExpandLabel
				})
				exp.Children(func() {
					ui.Icon(lucide.ChevronRight).Style(
						s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted),
						s.Dynamic(func() s.Attr {
							if p.Open.Get() {
								return s.Rotate(90)
							}
							return s.Rotate(0)
						}),
						ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.05}}}),
					)
				})
				exp.OnClick(func() { p.Open.Set(!p.Open.Peek()) })
			}
		})
		if p.Open != nil {
			ui.Show(p.Open.Get, func() {
				ui.Column().Style(
					s.Width(s.Fill), s.Margin(2, 0, 6, 22), s.Padding(8, 12),
					s.Radius(theme.RadiusLG), s.Background(theme.Colors.Card),
					s.Overflow(s.Clip),
					s.Enter(s.Collapse(true), s.Opacity(0)),
					s.Exit(s.Collapse(true), s.Opacity(0)),
					ui.Animate(&ui.Transition{Opacity: true, Animation: subagentGrowSpring(), ExitDuration: 180 * time.Millisecond, ExitEase: ui.EaseOut}),
				).Children(func() {
					layout.ScrollAreaMax(160).Children(func() {
						body := p.Output
						if body == "" {
							body = p.EmptyOutput
						}
						display.Text(body).Selectable().Style(s.Font(theme.FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})
				})
			})
		}
	})
}

// SubagentRunningBarItem is one running subagent row inside the running bar popover.
type SubagentRunningBarItem struct {
	ChildID, Title, Meta string
	MetaFunc             func() string
}

// SubagentRunningBarProps configures the running-subagent bar above the composer.
// Its width, radius (Radius4XL) and surface match the composer card below it.
type SubagentRunningBarProps struct {
	Label    func() string
	Hint     string
	Open     *ui.Signal[bool]
	Items    func() []SubagentRunningBarItem
	OnSelect func(childID string)
}

// SubagentRunningBar renders a full-width running-subagent bar whose trigger and
// popover layer stay mounted across data refreshes (only label and inner rows bind).
func SubagentRunningBar(p SubagentRunningBarProps) {
	btn := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(
		s.Width(s.Fill),
		s.Height(38),
		s.Padding(0, 14),
		s.Gap(10),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Radius(theme.Radius4XL),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(theme.Colors.BorderDefault),
	)
	btn.Label(p.Label)
	if p.Hint != "" {
		btn = btn.Tooltip(p.Hint)
	}
	btn.Children(func() {
		feedback.Spinner(feedback.SpinnerProps{Size: 16})
		display.Text(p.Label).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		ui.Icon(lucide.ChevronDown).Style(
			s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.TextMuted),
			s.Dynamic(func() s.Attr {
				if p.Open.Get() {
					return s.Rotate(180)
				}
				return s.Rotate(0)
			}),
			ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.05}}}),
		)
	})
	btn.OnClick(func() { p.Open.Set(!p.Open.Peek()) })

	anchorSize := btn.Size()
	panelWidth := s.Dynamic(func() s.Attr {
		w := anchorSize.Get().Width
		if w < 260 {
			w = 260
		}
		return s.Width(w)
	})
	ui.PopoverBase(btn, p.Open, func(panel ui.Element) {
		panel.Style(
			field.SelectPanelStyle(),
			panelWidth,
			s.MaxWidth(s.Percent(96)),
			s.Padding(4),
			s.Gap(2),
			s.Radius(theme.Radius3XL),
			s.Enter(s.Opacity(0), s.Translate(0, 6)),
			s.Exit(s.Opacity(0), s.Translate(0, 4)),
			ui.Animate(&ui.Transition{
				Opacity: true, Pose: true, Flip: true,
				Animation:    ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut},
				ExitDuration: 120 * time.Millisecond, ExitEase: ui.EaseOut,
			}),
		)
		layout.ScrollAreaMax(262).Children(func() {
			ui.Dynamic(func() {
				items := p.Items()
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					for _, item := range items {
						item := item
						SubagentRow(SubagentRowProps{
							Title: item.Title, FullTitle: item.Title, Meta: item.Meta, MetaFunc: item.MetaFunc,
							StatusColor: theme.Colors.BrandSolid, Dot: true, HideStatus: true,
							CanOpen: true,
							OnOpen: func() {
								if p.OnSelect != nil {
									p.OnSelect(item.ChildID)
								}
							},
						})
					}
				})
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 8})
}

// SubagentStatusBarProps configures the quiet status line on a child session page.
type SubagentStatusBarProps struct {
	StatusLabel, Elapsed, Model, BackLabel, EscLabel string
	ElapsedFunc                                      func() string
	Running, Danger, Warning, Stopped, ShowEsc       bool
	OnBack                                           func()
}

// SubagentStatusBar renders status icon, dot-separated run metadata, and Main session / Esc.
func SubagentStatusBar(p SubagentStatusBarProps) {
	ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8, 0, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Width(16), s.Height(16), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			switch {
			case p.Running:
				feedback.Spinner(feedback.SpinnerProps{Size: 15})
			case p.Danger, p.Stopped:
				col := s.Palette.Danger
				if p.Stopped {
					col = s.Palette.TextMuted
				}
				ui.Icon(lucide.XCircle).Style(s.Width(14), s.Height(14), s.TextColor(col))
			case p.Warning:
				ui.Icon(lucide.AlertCircle).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Warning))
			default:
				ui.Icon(lucide.CheckCircle).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			}
		})

		statusColor := s.Palette.TextMuted
		if p.Danger {
			statusColor = s.Palette.Danger
		} else if p.Warning {
			statusColor = s.Palette.Warning
		}
		sep := func() {
			display.Text("·").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		shown := 0
		if p.StatusLabel != "" {
			display.Text(p.StatusLabel).Style(s.FontSize(12), s.TextColor(statusColor), s.MaxLines(1), s.NoShrink(true))
			shown++
		}
		if p.ElapsedFunc != nil || p.Elapsed != "" {
			if shown > 0 {
				sep()
			}
			if p.ElapsedFunc != nil {
				display.Text(p.ElapsedFunc).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
			} else {
				display.Text(p.Elapsed).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
			}
			shown++
		}
		if p.Model != "" {
			if shown > 0 {
				sep()
			}
			display.Text(p.Model).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		}
		ui.Spacer().Style(s.Grow(1))

		back := action.ButtonSlot(p.BackLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(
			s.Height(24),
			s.Padding(0, 6),
			s.Gap(6),
			s.Align(s.Center),
			s.Radius(theme.RadiusSM),
			s.NoShrink(true),
		).Children(func() {
			display.Text(p.BackLabel).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
			if p.ShowEsc {
				ui.Box().Style(s.Padding(0, 4), s.Radius(theme.RadiusXS), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderDefault)).Children(func() {
					display.Text(p.EscLabel).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
				})
			}
		})
		if p.OnBack != nil {
			back.OnClick(func() { p.OnBack() })
		}
	})
}
