package components

import (
	"strconv"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	kitTheme "github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func CountPill(n int) ui.Element {
	return ui.Box().Style(
		s.Height(18),
		s.MinWidth(18),
		s.Padding(0, 5),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(kitTheme.RadiusFull),
		s.Background(kitTheme.Colors.Component),
		s.NoShrink(true),
	).Children(func() {
		display.Text(strconv.Itoa(n)).Style(
			s.FontSize(11),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.TextMuted),
		)
	})
}

func SummaryNavRow(icon *ui.SVG, label, accessLabel string, trailing func(), onClick func()) ui.Element {
	btn := action.ButtonSlot(accessLabel, action.ButtonProps{
		Variant: action.Transparent,
		Size:    action.SizeMD,
	}).Style(
		s.Width(s.Fill),
		s.Height(32),
		s.Padding(0, 10),
		s.Gap(10),
		s.Justify(s.Start),
		s.Align(s.Center),
		s.Radius(kitTheme.RadiusMD),
	)
	btn.Children(func() {
		if icon != nil {
			display.IconMuted(icon, 16)
		}
		display.Text(label).Style(
			s.FontSize(13),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.Text),
			s.MaxLines(1),
			s.Ellipsis("…"),
		)
		if trailing != nil {
			trailing()
		}
	})
	if onClick != nil {
		btn.OnClick(onClick)
	}
	return btn
}

func SummarySectionToggle(title string, count int, open *ui.Signal[bool]) {
	btn := action.ButtonSlot(title, action.ButtonProps{
		Variant: action.Transparent,
		Size:    action.SizeSM,
	}).Style(
		s.Height(24),
		s.Padding(0, 4, 0, 2),
		s.Gap(6),
		s.Justify(s.Start),
		s.Align(s.Center),
		s.Radius(kitTheme.RadiusSM),
	)
	btn.Children(func() {
		display.Text(title).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.TextMuted),
		)
		if count > 0 {
			CountPill(count)
		}
		ui.Icon(func() *ui.SVG {
			if open.Get() {
				return lucide.ChevronDown
			}
			return lucide.ChevronRight
		}).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
	btn.OnClick(func() { open.Set(!open.Peek()) })
}

type SummaryActivityProps struct {
	Title, Tooltip, Status, StopLabel string
	Color                             s.Color
	Elapsed                           func() string
	OnOpen, OnStop                    func()
	Stopping                          *ui.Signal[bool]
}

func SummaryActivityRow(p SummaryActivityProps) {
	ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Align(s.Center), s.Gap(6), s.Padding(0, 8, 0, 10)).Children(func() {
		LedgerDot(p.Color)
		title := func() {
			display.Text(p.Title).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0), s.Grow(1))
		}
		if p.OnOpen != nil {
			action.ButtonSlot(p.Title, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM, Tooltip: p.Tooltip}).Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 3), s.Justify(s.Start)).Children(title).OnClick(p.OnOpen)
		} else {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 3)).Tooltip(p.Tooltip).Children(title)
		}
		if p.Elapsed != nil {
			display.TextMuted(p.Elapsed).Style(s.FontSize(11), s.NoShrink(true))
		}
		display.Text(p.Status).Style(s.FontSize(11.5), s.TextColor(p.Color), s.NoShrink(true))
		if p.OnStop != nil {
			action.IconButton(lucide.StopCircle, p.StopLabel, action.ButtonProps{Size: action.SizeIconSM, Variant: action.Transparent}).Style(s.NoShrink(true), s.TextColor(s.Palette.Danger)).Disabled(p.Stopping.Get).OnClick(p.OnStop)
		} else if p.OnOpen != nil {
			display.IconMuted(lucide.ChevronRight, 12)
		}
	})
}
