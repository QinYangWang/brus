package components

import (
	"time"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// LedgerHeaderProps configures an OpenCode Context ledger section header:
// plain 12px muted title on the left, whisper-quiet tabular hint on the right
// (no pill badge), and an optional chevron/collapse toggle or trailing controls.
type LedgerHeaderProps struct {
	Title, Hint string
	Open        *ui.Signal[bool]
	Trailing    func()
}

func LedgerHeader(p LedgerHeaderProps) {
	render := func() {
		display.Text(p.Title).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		if p.Hint != "" {
			display.Text(p.Hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		if p.Open != nil {
			ui.Icon(lucide.ChevronRight).Style(
				s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true),
				s.Dynamic(func() s.Attr {
					if p.Open.Get() {
						return s.Rotate(90)
					}
					return s.Rotate(0)
				}),
				ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.05}}}),
			)
		}
		if p.Trailing != nil {
			p.Trailing()
		}
	}
	if p.Open != nil {
		btn := action.ButtonSlot(p.Title, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(
			s.Width(s.Fill), s.Height(24), s.Padding(0, 2), s.Gap(6), s.Align(s.Center), s.Justify(s.Start), s.Radius(theme.RadiusSM),
		)
		btn.Children(render)
		btn.OnClick(func() { p.Open.Set(!p.Open.Peek()) })
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Padding(0, 2), s.Gap(6), s.Align(s.Center)).Children(render)
}

// LedgerCard renders OpenCode Context's hairline-bordered flat ledger card
// (6px corners, no tonal fill or heavy shadow, inner rows clipped to corners).
func LedgerCard(content func()) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(6),
		s.BorderWidth(1),
		s.BorderColor(theme.Colors.BorderSubtle),
		s.Background(s.Palette.Surface),
		s.Overflow(s.Clip),
	).Children(content)
}

// LedgerDot renders a small 6px status/category dot for LedgerRow.Leading slots.
func LedgerDot(col s.Color) ui.Element {
	return ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(col), s.NoShrink(true))
}

// LedgerStatusCard renders OpenCode Context's quiet bordered empty/status card.
func LedgerStatusCard(text string) {
	ui.Column().Style(
		s.Width(s.Fill), s.Radius(6), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderSubtle),
		s.Padding(14, 16), s.Align(s.Center),
	).Children(func() {
		display.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

// LedgerRowProps configures one 28px Context ledger row: icon/leading mark,
// label, whisper hint, proportional mini bar, and right-aligned tabular columns.
type LedgerRowProps struct {
	Label, Hint, Value, Meta, AccessLabel string
	ValueFunc                             func() string
	Icon                                  *ui.SVG
	Leading                               func()
	ShowBar                               bool
	BarRatio                              float32
	BarColor                              s.Color
	Trailing                              func()
	Chevron                               bool
	Divider                               bool
	OnClick                               func()
}

func LedgerRow(p LedgerRowProps) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		if p.Divider {
			ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(theme.Colors.BorderSubtle), s.NoShrink(true))
		}
		label := p.AccessLabel
		if label == "" {
			label = p.Label
		}
		body := func() {
			if p.Leading != nil {
				p.Leading()
			} else if p.Icon != nil {
				display.IconMuted(p.Icon, 14)
			}
			display.Text(p.Label).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
			if p.Hint != "" {
				display.Text(p.Hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
			if p.ShowBar {
				ratio := min(max(p.BarRatio, 0), 1)
				ui.Box().Style(s.Width(44), s.Height(3), s.Radius(1.5), s.Background(theme.Colors.Component), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
					ui.Box().Style(
						s.Height(3), s.Radius(1.5), s.Width(s.Percent(ratio*100)), s.Background(p.BarColor),
						ui.Animate(&ui.Transition{Width: true, Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}}),
					)
				})
			}
			if p.Trailing != nil {
				p.Trailing()
			}
			if p.ValueFunc != nil {
				display.Text(p.ValueFunc).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoShrink(true))
			} else if p.Value != "" {
				display.Text(p.Value).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoShrink(true))
			}
			if p.Meta != "" {
				display.Text(p.Meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
			if p.Chevron {
				display.IconMuted(lucide.ChevronRight, 12)
			}
		}
		if p.OnClick != nil {
			btn := action.ButtonSlot(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(
				s.Width(s.Fill), s.Height(28), s.Padding(0, 12), s.Gap(8), s.Justify(s.Start), s.Align(s.Center),
				s.Radius(0), s.Background(s.Transparent),
				s.Hover(s.Background(theme.Colors.Card)),
				ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 100 * time.Millisecond, Ease: ui.EaseOut}}),
			)
			btn.Children(body)
			btn.OnClick(func() { p.OnClick() })
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 12), s.Gap(8), s.Align(s.Center)).Children(body)
	})
}

// ContextUsageHeaderProps configures the Context-style usage hero, share rail, and micro footer.
type ContextUsageHeaderProps struct {
	TotalText, UnitText, CostText, StatusText, InputLegend, OutputLegend string
	InputRatio                                                           float32 // < 0 when no tokens (empty rail)
	ExportLabel, MoreLabel                                               string
	ExportDisabled                                                       bool
	OnExport                                                             func()
	MoreMenu                                                             func(*ui.Menu)
}

func ContextUsageHeader(p ContextUsageHeaderProps) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
				display.Text(p.TotalText).Style(s.FontSize(16), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoShrink(true))
				ui.Box().Style(s.Width(3), s.Height(3), s.Radius(1.5), s.Background(theme.Colors.BorderDefault), s.NoShrink(true))
				display.Text(p.UnitText).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
			action.IconButton(lucide.Download, p.ExportLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: p.ExportLabel}).Style(s.Width(26), s.Height(26), s.Padding(0)).Disabled(p.ExportDisabled).OnClick(func() {
				if p.OnExport != nil {
					p.OnExport()
				}
			})
			if p.MoreMenu != nil {
				action.IconButton(lucide.MoreVertical, p.MoreLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: p.MoreLabel}).Style(s.Width(26), s.Height(26), s.Padding(0)).Menu(p.MoreMenu)
			}
		})

		// Full-width 4px share rail with 1px gaps, like OpenCode Context's railNode.
		ui.Row().Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(theme.Colors.Component), s.Overflow(s.Clip), s.Gap(1)).Children(func() {
			if p.InputRatio >= 0 {
				inR := min(max(p.InputRatio, 0), 1)
				outR := 1 - inR
				if inR > 0 {
					ui.Box().Style(s.Height(4), s.Background(theme.Colors.BrandSolid), s.Grow(inR), s.NoShrink(false))
				}
				if outR > 0 {
					ui.Box().Style(s.Height(4), s.Background(theme.Colors.PositiveSolid), s.Grow(outR), s.NoShrink(false))
				}
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			legend := func(text string, dot s.Color) {
				ui.Row().Style(s.Align(s.Center), s.Gap(5), s.MinWidth(0)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(dot), s.NoShrink(true))
					display.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.Ellipsis("…"))
				})
			}
			legend(p.InputLegend, theme.Colors.BrandSolid)
			legend(p.OutputLegend, theme.Colors.PositiveSolid)
			ui.Spacer().Style(s.Grow(1))
			if p.CostText != "" {
				display.Text(p.CostText).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
			if p.StatusText != "" {
				display.Text(p.StatusText).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
		})
	})
}
