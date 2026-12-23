package feedback

import (
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ToastKind classifies toast notification tone and icon.
type ToastKind string

const (
	ToastDefault ToastKind = ""
	ToastSuccess ToastKind = "success"
	ToastError   ToastKind = "error"
	ToastWarning ToastKind = "warning"
	ToastInfo    ToastKind = "info"
	ToastLoading ToastKind = "loading"
)

// ToastAction configures an optional action button inside a toast.
type ToastAction struct {
	Label   string
	OnClick func()
}

// ShowToast displays a toast notification through the active window context.
func ShowToast(kind ToastKind, title, description string, action ...ToastAction) string {
	t := ui.Toast{
		Type:        string(kind),
		Title:       title,
		Description: description,
	}
	if len(action) > 0 {
		t.Action = action[0].Label
		t.OnAction = action[0].OnClick
	}
	return ui.Current().AddToast(t)
}

// ToastViewport mounts the toast notification region in the bottom-right corner.
func ToastViewport() {
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(s.Position(s.Absolute), s.Bottom(16), s.Right(16), s.Gap(8), s.Align(s.End))
	}, func(t ui.ToastParts) {
		borderCol := s.Palette.Border
		var ic *ui.SVG
		icCol := s.Palette.TextMuted
		switch ToastKind(t.Type) {
		case ToastSuccess:
			ic, icCol, borderCol = lucide.CheckCircle, theme.Colors.ForegroundPositive, theme.Colors.PositiveBorder
		case ToastError:
			ic, icCol, borderCol = lucide.XCircle, theme.Colors.ForegroundDanger, theme.Colors.DangerBorder
		case ToastWarning:
			ic, icCol, borderCol = lucide.AlertTriangle, theme.Colors.ForegroundWarning, theme.Colors.WarningBorder
		case ToastInfo:
			ic, icCol, borderCol = lucide.Info, theme.Colors.ForegroundBrand, theme.Colors.BrandBorder
		}
		t.Root.Style(
			s.Direction(s.Horizontal),
			s.Align(s.Start),
			s.Gap(10),
			s.MinWidth(280),
			s.MaxWidth(400),
			s.Padding(12, 14),
			s.Radius(theme.RadiusXL),
			s.Background(theme.Colors.Modal),
			s.BorderWidth(1),
			s.BorderColor(borderCol),
			theme.ShadowLarge,
		)
		if ToastKind(t.Type) == ToastLoading {
			Spinner(SpinnerProps{Size: 16})
		} else if ic != nil {
			ui.Icon(ic).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(icCol), s.Margin(1, 0, 0, 0))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			if t.Title != "" {
				ui.Text(t.Title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
			}
			if t.Description != "" {
				ui.Text(t.Description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
			if t.Action != "" {
				t.ActionButton().Style(
					s.AlignSelf(s.Start),
					s.Margin(6, 0, 0, 0),
					s.Height(24),
					s.Padding(0, 8),
					s.Radius(theme.RadiusSM),
					s.Background(theme.Colors.Component),
					s.Hover(s.Background(theme.Colors.ComponentHover)),
				).Children(func() {
					ui.Text(t.Action).Style(s.FontSize(12), s.FontWeight(s.Medium))
				})
			}
		})
		t.CloseButton().Label("Dismiss").Style(
			s.Width(20),
			s.Height(20),
			s.Radius(theme.RadiusSM),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Hover(s.Background(theme.Colors.Component)),
		).Children(func() {
			ui.Icon(lucide.Close).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
		})
	})
}
