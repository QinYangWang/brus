package display

import (
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// BadgeVariant selects a badge semantic tone.
type BadgeVariant int

const (
	BadgeDefault BadgeVariant = iota
	BadgeTransparent
	BadgeInverted
	BadgeOutline
	BadgeDanger
	BadgeBrand
	BadgeSuccess
	BadgeWarning
	BadgeEnterprise
)

// BadgeSize selects badge padding and font size.
type BadgeSize int

const (
	BadgeMD BadgeSize = iota
	BadgeSM
	BadgeLG
)

// BadgeShape selects rounded or pill badge corners.
type BadgeShape int

const (
	BadgeRounded BadgeShape = iota
	BadgePill
)

// BadgeProps configures Badge.
type BadgeProps struct {
	Variant BadgeVariant
	Size    BadgeSize
	Shape   BadgeShape
	Ringed  bool
}

// Badge renders a status or metadata badge.
func Badge(label string, props ...BadgeProps) ui.Element {
	var p BadgeProps
	if len(props) > 0 {
		p = props[0]
	}
	fs, py, px := float32(11.5), float32(2), float32(8)
	switch p.Size {
	case BadgeSM:
		fs, py, px = 10.5, 1, 6
	case BadgeLG:
		fs, py, px = 12.5, 3, 10
	}
	radius := theme.RadiusMD
	if p.Shape == BadgePill {
		radius = theme.RadiusFull
	}
	bg, fg, border := theme.Colors.Component, s.Palette.Text, s.Palette.Border
	hasBorder := p.Ringed
	switch p.Variant {
	case BadgeTransparent:
		bg, fg = s.Transparent, s.Palette.TextMuted
	case BadgeInverted:
		bg, fg, border = s.Palette.Accent, s.Palette.AccentText, s.Palette.Accent
	case BadgeOutline:
		bg, fg, hasBorder = s.Palette.Surface, s.Palette.Text, true
	case BadgeDanger:
		bg, fg, border = theme.Colors.DangerSubtle, theme.Colors.ForegroundDanger, theme.Colors.DangerBorder
	case BadgeBrand:
		bg, fg, border = theme.Colors.BrandSubtle, theme.Colors.ForegroundBrand, theme.Colors.BrandBorder
	case BadgeSuccess:
		bg, fg, border = theme.Colors.PositiveSubtle, theme.Colors.ForegroundPositive, theme.Colors.PositiveBorder
	case BadgeWarning:
		bg, fg, border = theme.Colors.WarningSubtle, theme.Colors.ForegroundWarning, theme.Colors.WarningBorder
	case BadgeEnterprise:
		bg, fg, border = theme.Colors.EnterpriseSubtle, theme.Colors.EnterpriseForeground, theme.Colors.EnterpriseBorder
	}
	attrs := s.Of(
		s.FontSize(fs),
		s.FontWeight(s.Medium),
		s.TextColor(fg),
		s.Background(bg),
		s.Padding(py, px),
		s.Radius(radius),
	)
	if hasBorder {
		attrs = s.Of(attrs, s.BorderWidth(1), s.BorderColor(border))
	}
	return ui.Text(label).Style(attrs)
}

// StatusDot renders a compact 6px semantic status indicator dot.
func StatusDot(color s.Color) ui.Element {
	return ui.Box().Style(
		s.Width(6),
		s.Height(6),
		s.Radius(theme.RadiusFull),
		s.Background(color),
		s.NoShrink(true),
	)
}

// StatusBadge renders a pill status badge colored with a semantic foreground color.
func StatusBadge(label string, color s.Color) ui.Element {
	return ui.Text(label).Style(
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.TextColor(color),
		s.Padding(2, 8),
		s.Background(theme.Colors.Component),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(theme.RadiusFull),
	)
}

// IconBadge renders a framed square icon container suitable for empty states.
func IconBadge(icon *ui.SVG, size float32) ui.Element {
	return ui.Box().Style(
		s.Width(size),
		s.Height(size),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(theme.Colors.Component),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(theme.RadiusXL),
		theme.ShadowDefault,
	).Children(func() {
		ui.Icon(icon).Style(s.Width(size/2), s.Height(size/2), s.TextColor(s.Palette.TextMuted))
	})
}
