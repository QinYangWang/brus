package feedback

import (
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// AlertVariant selects an Alert semantic tone.
type AlertVariant int

const (
	AlertDefault AlertVariant = iota
	AlertInfo
	AlertSuccess
	AlertWarning
	AlertDanger
)

// AlertProps configures Alert.
type AlertProps struct {
	Variant     AlertVariant
	Title       string
	Description string
	Icon        *ui.SVG
	ActionLabel string
	OnAction    func()
	OnClose     func()
}

// Alert renders a contextual banner message with optional action and dismiss controls.
func Alert(p AlertProps) ui.Element {
	bg, border, fg := theme.Colors.Card, s.Palette.Border, s.Palette.Text
	icon := p.Icon
	switch p.Variant {
	case AlertInfo:
		bg, border, fg = theme.Colors.BrandSubtle, theme.Colors.BrandBorder, theme.Colors.ForegroundBrand
		if icon == nil {
			icon = lucide.Info
		}
	case AlertSuccess:
		bg, border, fg = theme.Colors.PositiveSubtle, theme.Colors.PositiveBorder, theme.Colors.ForegroundPositive
		if icon == nil {
			icon = lucide.CheckCircle
		}
	case AlertWarning:
		bg, border, fg = theme.Colors.WarningSubtle, theme.Colors.WarningBorder, theme.Colors.ForegroundWarning
		if icon == nil {
			icon = lucide.AlertTriangle
		}
	case AlertDanger:
		bg, border, fg = theme.Colors.DangerSubtle, theme.Colors.DangerBorder, theme.Colors.ForegroundDanger
		if icon == nil {
			icon = lucide.AlertCircle
		}
	}
	return ui.Row().Role(ui.RoleStatus).Style(
		s.Width(s.Fill),
		s.Align(s.Start),
		s.Gap(10),
		s.Padding(10, 12),
		s.Radius(theme.RadiusXL),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(border),
	).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(fg), s.Margin(1, 0, 0, 0))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			if p.Title != "" {
				ui.Text(p.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(fg))
			}
			if p.Description != "" {
				ui.Text(p.Description).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			}
			if p.ActionLabel != "" && p.OnAction != nil {
				b := ui.ButtonBase().Role(ui.RoleButton).Label(p.ActionLabel).Style(
					s.AlignSelf(s.Start),
					s.Margin(6, 0, 0, 0),
					s.Height(24),
					s.Padding(0, 8),
					s.Radius(theme.RadiusSM),
					s.Background(theme.Colors.ComponentOnContainerStrong),
					s.BorderWidth(1),
					s.BorderColor(border),
					s.Hover(s.Background(theme.Colors.ComponentHover)),
				)
				b.Children(func() {
					ui.Text(p.ActionLabel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(fg))
				})
				b.OnClick(p.OnAction)
			}
		})
		if p.OnClose != nil {
			cb := ui.ButtonBase().Role(ui.RoleButton).Label("Dismiss alert").Style(
				s.Width(22),
				s.Height(22),
				s.Radius(theme.RadiusSM),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Hover(s.Background(theme.Colors.Component)),
			)
			cb.Children(func() {
				ui.Icon(lucide.Close).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
			})
			cb.OnClick(p.OnClose)
		}
	})
}
