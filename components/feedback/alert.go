package feedback

import (
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type AlertTone int

const (
	AlertInfo AlertTone = iota
	AlertSuccess
	AlertWarning
	AlertDanger
)

type AlertProps struct {
	Tone        AlertTone
	Title       string
	Description string
	Icon        *ui.SVG
	Open        func() bool
	OnDismiss   func()
}

var alertShadow = s.Shadow(s.BoxShadow{
	Y: 1, Blur: 2,
	Color: s.LightDark(s.RGBA(0, 0, 0, 0.04), s.RGBA(0, 0, 0, 0.24)),
})

func Alert(p AlertProps) ui.Element {
	dismissed := ui.NewSignal(false)
	isOpen := func() bool {
		if p.Open != nil {
			return p.Open()
		}
		return !dismissed.Get()
	}
	dismiss := func() {
		if p.Open == nil {
			dismissed.Set(true)
		}
		if p.OnDismiss != nil {
			p.OnDismiss()
		}
	}
	return ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			if isOpen() {
				alertBox(p, dismiss)
			}
		})
	})
}

func alertBox(p AlertProps, onDismiss func()) ui.Element {
	icon, iconColor := p.Icon, s.Color{}
	switch p.Tone {
	case AlertSuccess:
		if icon == nil {
			icon = lucide.Check
		}
		iconColor = s.LightDark(s.Hex("#00812e"), s.Hex("#52d678"))
	case AlertWarning:
		if icon == nil {
			icon = lucide.AlertTriangle
		}
		iconColor = s.LightDark(s.Hex("#af6200"), s.Hex("#ffbc36"))
	case AlertDanger:
		if icon == nil {
			icon = lucide.XCircle
		}
		iconColor = s.LightDark(s.Hex("#cd1526"), s.Hex("#ff6e6e"))
	default:
		if icon == nil {
			icon = lucide.Info
		}
		iconColor = s.LightDark(s.Hex("#0f67e0"), s.Hex("#59a4ff"))
	}
	role := ui.RoleStatus
	if p.Tone == AlertDanger {
		role = ui.RoleAlert
	}
	return ui.Row().Role(role).Style(
		s.Width(s.Fill),
		s.Align(s.Start),
		s.Gap(12),
		s.Padding(16),
		s.Radius(14),
		s.Background(s.LightDark(s.Hex("#ffffff"), s.Hex("#151516"))),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.Hex("#ececec"), s.Hex("#252526"))),
		alertShadow,
	).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(18), s.Height(18), s.NoShrink(true), s.TextColor(iconColor), s.Margin(1, 0, 0, 0))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			if p.Title != "" {
				ui.Text(p.Title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
			}
			if p.Description != "" {
				top := float32(0)
				if p.Title != "" {
					top = 4
				}
				ui.Text(p.Description).Style(s.Margin(top, 0, 0, 0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		})
		if p.OnDismiss != nil {
			label := "Dismiss"
			if p.Title != "" {
				label = "Dismiss: " + p.Title
			}
			cb := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(
				s.Width(32),
				s.Height(32),
				s.Margin(-7, -7, -7, 0),
				s.NoShrink(true),
				s.Radius(theme.RadiusLG),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Hover(s.Background(theme.Colors.Component)),
			)
			cb.Children(func() {
				ui.Icon(lucide.Close).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
			})
			cb.OnClick(onDismiss)
		}
	})
}
