package feedback

import (
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DrawerSide selects the viewport edge a Drawer anchors to.
type DrawerSide int

const (
	DrawerBottom DrawerSide = iota
	DrawerTop
	DrawerRight
	DrawerLeft
)

// DrawerProps configures Drawer.
type DrawerProps struct {
	Side        DrawerSide
	Title       string
	Description string
	ShowClose   bool
	Size        float32 // height for top/bottom, width for left/right
}

// Drawer renders an edge-anchored slide-over sheet.
func Drawer(open *ui.Signal[bool], p DrawerProps, content func()) {
	if open == nil {
		return
	}
	sz := p.Size
	if sz <= 0 {
		sz = 360
	}
	ui.DialogBase(open, func(back, panel ui.Element) {
		var backAlign, panelSize, radius s.Attr
		switch p.Side {
		case DrawerTop:
			backAlign = s.Of(s.Justify(s.Start), s.Align(s.Stretch))
			panelSize = s.Of(s.Width(s.Fill), s.Height(sz), s.MaxHeight(s.Percent(85)))
			radius = s.Radius(0, 0, theme.Radius3XL, theme.Radius3XL)
		case DrawerRight:
			backAlign = s.Of(s.Direction(s.Horizontal), s.Justify(s.End), s.Align(s.Stretch))
			panelSize = s.Of(s.Width(sz), s.MaxWidth(s.Percent(90)), s.Height(s.Fill))
			radius = s.Radius(theme.Radius3XL, 0, 0, theme.Radius3XL)
		case DrawerLeft:
			backAlign = s.Of(s.Direction(s.Horizontal), s.Justify(s.Start), s.Align(s.Stretch))
			panelSize = s.Of(s.Width(sz), s.MaxWidth(s.Percent(90)), s.Height(s.Fill))
			radius = s.Radius(0, theme.Radius3XL, theme.Radius3XL, 0)
		default:
			backAlign = s.Of(s.Justify(s.End), s.Align(s.Stretch))
			panelSize = s.Of(s.Width(s.Fill), s.Height(sz), s.MaxHeight(s.Percent(85)))
			radius = s.Radius(theme.Radius3XL, theme.Radius3XL, 0, 0)
		}
		back.Style(s.Background(theme.Colors.Overlay), s.Padding(0), backAlign)
		panel.Style(
			panelSize,
			s.Background(theme.Colors.Modal),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			radius,
			theme.ShadowExtraLarge,
			s.Overflow(s.Clip),
		)
		if p.Side == DrawerBottom {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(8, 0, 0, 0)).Children(func() {
				ui.Box().Style(s.Width(36), s.Height(4), s.Radius(theme.RadiusFull), s.Background(theme.Colors.BorderStrong))
			})
		}
		if p.Title != "" || p.Description != "" || p.ShowClose {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Padding(14, 16, 10, 16), s.Gap(10)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					if p.Title != "" {
						ui.Text(p.Title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					}
					if p.Description != "" {
						ui.Text(p.Description).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					}
				})
				if p.ShowClose {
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
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
		}
		if content != nil {
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(14, 16), s.Gap(10)).Children(content)
		}
	})
}
