package feedback

import (
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DialogTitleSize selects the dialog title scale.
type DialogTitleSize int

const (
	DialogTitleBase DialogTitleSize = iota // 16px
	DialogTitleSM                          // 14px
	DialogTitleLG                          // 18px
)

// DialogProps configures a modal Dialog.
type DialogProps struct {
	Title          string
	Description    string
	TitleSize      DialogTitleSize
	BorderedHeader bool
	BorderedFooter bool
	HideClose      bool
	Danger         bool
	Width          float32
}

// Dialog renders an elevated modal dialog with optional header, close button,
// body, and footer slots.
func Dialog(open *ui.Signal[bool], p DialogProps, body func(), footer func()) {
	if open == nil {
		return
	}
	w := p.Width
	if w <= 0 {
		w = 440
	}
	titleFS := float32(16)
	switch p.TitleSize {
	case DialogTitleSM:
		titleFS = 14
	case DialogTitleLG:
		titleFS = 18
	}
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Background(theme.Colors.Overlay), s.Align(s.Center), s.Justify(s.Center))
		borderCol := s.Palette.Border
		if p.Danger {
			borderCol = theme.Colors.DangerBorder
		}
		panel.Style(
			s.Width(w),
			s.MaxWidth(s.Percent(92)),
			s.Background(theme.Colors.Modal),
			s.BorderWidth(1),
			s.BorderColor(borderCol),
			s.Radius(theme.RadiusXL),
			theme.ShadowExtraLarge,
			s.Overflow(s.Clip),
		)
		if p.Title != "" || p.Description != "" || !p.HideClose {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Padding(18, 20, 12, 20), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					if p.Title != "" {
						col := s.Palette.Text
						if p.Danger {
							col = theme.Colors.ForegroundDanger
						}
						ui.Text(p.Title).Style(s.FontSize(titleFS), s.FontWeight(s.Semibold), s.TextColor(col))
					}
					if p.Description != "" {
						ui.Text(p.Description).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					}
				})
				if !p.HideClose {
					cb := ui.ButtonBase().Role(ui.RoleButton).Label("Close").Style(
						s.Width(24),
						s.Height(24),
						s.Radius(theme.RadiusSM),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Hover(s.Background(theme.Colors.Component)),
						theme.FocusRing,
					)
					cb.Children(func() {
						ui.Icon(lucide.Close).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					})
					cb.OnClick(func() { open.Set(false) })
				}
			})
			if p.BorderedHeader {
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
			}
		}
		if body != nil {
			ui.Column().Style(s.Width(s.Fill), s.Padding(4, 20, 18, 20), s.Gap(14)).Children(body)
		}
		if footer != nil {
			if p.BorderedFooter {
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(12, 20), s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Background(theme.Colors.Card)).Children(footer)
		}
	})
}
