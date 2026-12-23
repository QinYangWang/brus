// Package action provides buttons, icon buttons, copy buttons, and segmented controls.
package action

import (
	"time"

	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ButtonVariant selects a button visual style.
type ButtonVariant int

const (
	Primary ButtonVariant = iota
	Secondary
	Tertiary
	Brand
	Danger
	DangerSubtle
	Warning
	Transparent
	Link
	LinkPrimary
)

// ButtonSize selects button dimensions.
type ButtonSize int

const (
	SizeLG     ButtonSize = iota // 32px height (default)
	SizeXS                       // 20px height
	SizeSM                       // 24px height
	SizeMD                       // 28px height
	SizeXL                       // 40px height
	SizeIcon                     // 30x30 square icon button
	SizeIconSM                   // 24x24 square icon button
)

// ButtonProps configures Button, ButtonSlot, and IconButton.
type ButtonProps struct {
	Variant   ButtonVariant
	Size      ButtonSize
	Icon      *ui.SVG
	EndIcon   *ui.SVG
	Pill      bool
	Selected  bool
	Pending   bool
	Tooltip   string
	IconColor s.Color
}

func buildButtonAttrs(p ButtonProps, iconOnly bool) (s.Attr, s.Color, float32) {
	var h, px, gap, fs, radius, iconSz float32
	switch p.Size {
	case SizeXS:
		h, px, gap, fs, radius, iconSz = 20, 6, 4, 11, theme.RadiusSM, 12
	case SizeSM:
		h, px, gap, fs, radius, iconSz = 24, 8, 5, 11.5, theme.RadiusSM, 13
	case SizeMD:
		h, px, gap, fs, radius, iconSz = 28, 10, 6, 12.5, theme.RadiusMD, 14
	case SizeXL:
		h, px, gap, fs, radius, iconSz = 40, 16, 8, 14, theme.RadiusLG, 16
	case SizeIcon:
		h, px, gap, fs, radius, iconSz = 30, 0, 0, 13, theme.RadiusMD, 16
	case SizeIconSM:
		h, px, gap, fs, radius, iconSz = 24, 0, 0, 12, theme.RadiusSM, 14
	default:
		h, px, gap, fs, radius, iconSz = 32, 12, 6, 13, theme.RadiusMD, 14
	}
	if p.Pill {
		radius = h / 2
	}

	var bg, hoverBg, pressBg, fg, border s.Color
	var borderW float32
	var shadow s.Attr
	var hasShadow bool
	switch p.Variant {
	case Primary:
		bg, hoverBg, pressBg, fg = s.Palette.Accent, s.Palette.AccentHover, s.Palette.AccentPressed, s.Palette.AccentText
		shadow, hasShadow = theme.ShadowDefault, true
	case Secondary:
		bg, hoverBg, pressBg, fg = theme.Colors.ComponentOnContainerStrong, theme.Colors.ComponentOnContainerStrongHv, s.Palette.SurfacePressed, s.Palette.Text
		border, borderW = s.Palette.Border, 1
		shadow, hasShadow = theme.ShadowDefault, true
	case Tertiary:
		bg, hoverBg, pressBg, fg = theme.Colors.Component, theme.Colors.ComponentHover, theme.Colors.ComponentActive, s.Palette.Text
	case Brand:
		bg, hoverBg, pressBg, fg = theme.Colors.BrandSolid, theme.Colors.BrandHover, theme.Colors.BrandHover, theme.Colors.OnBrandSolid
		shadow, hasShadow = theme.ShadowDefault, true
	case Danger:
		bg, hoverBg, pressBg, fg = theme.Colors.DangerSolid, theme.Colors.DangerHover, theme.Colors.DangerHover, theme.Colors.OnBrandSolid
		shadow, hasShadow = theme.ShadowDefault, true
	case DangerSubtle:
		bg, hoverBg, pressBg, fg = theme.Colors.DangerSubtle, theme.Colors.DangerSubtleHover, theme.Colors.DangerSubtleHover, theme.Colors.ForegroundDanger
	case Warning:
		bg, hoverBg, pressBg, fg = theme.Colors.WarningSolid, theme.Colors.WarningHover, theme.Colors.WarningHover, theme.Colors.OnBrandSolid
		shadow, hasShadow = theme.ShadowDefault, true
	case Link:
		bg, hoverBg, pressBg, fg = s.Transparent, s.Transparent, s.Transparent, s.Palette.TextMuted
		px = 0
	case LinkPrimary:
		bg, hoverBg, pressBg, fg = s.Transparent, s.Transparent, s.Transparent, theme.Colors.ForegroundBrand
		px = 0
	default: // Transparent
		bg, hoverBg, pressBg, fg = s.Transparent, theme.Colors.Component, theme.Colors.ComponentHover, s.Palette.Text
		if p.Selected {
			bg, hoverBg = theme.Colors.Component, theme.Colors.ComponentHover
		}
	}

	attrs := s.Of(
		s.Height(h),
		s.Padding(0, px),
		s.Gap(gap),
		s.Radius(radius),
		s.FontSize(fs),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(bg),
		s.TextColor(fg),
		s.Hover(s.Background(hoverBg)),
		s.Pressed(s.Background(pressBg)),
		theme.FocusRing,
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 100 * time.Millisecond, Ease: ui.EaseOut}}),
	)
	if p.Variant == Link {
		attrs = s.Of(attrs, s.Hover(s.TextColor(s.Palette.Text)))
	}
	if iconOnly || p.Size == SizeIcon || p.Size == SizeIconSM {
		attrs = s.Of(attrs, s.Width(h), s.Padding(0), s.Gap(0))
	}
	if borderW > 0 {
		attrs = s.Of(attrs, s.BorderWidth(borderW), s.BorderColor(border))
	}
	if hasShadow {
		attrs = s.Of(attrs, shadow)
	}
	return attrs, fg, iconSz
}

// Button renders a styled button with optional leading/trailing icons and pending state.
func Button(label string, props ...ButtonProps) ui.Element {
	p := ButtonProps{Variant: Primary, Size: SizeLG}
	if len(props) > 0 {
		p = props[0]
	}
	attrs, fg, iconSz := buildButtonAttrs(p, false)
	b := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(attrs)
	if p.Tooltip != "" {
		b.Tooltip(p.Tooltip)
	}
	if p.Pending {
		b.Disabled(true)
	}
	b.Children(func() {
		if p.Pending {
			feedback.Spinner(feedback.SpinnerProps{Size: iconSz})
		} else if p.Icon != nil {
			ui.Icon(p.Icon).Style(s.Width(iconSz), s.Height(iconSz), s.NoShrink(true), s.TextColor(fg))
		}
		if label != "" {
			ui.Text(label).Style(s.FontWeight(s.Medium), s.TextColor(fg), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		}
		if p.EndIcon != nil && !p.Pending {
			ui.Icon(p.EndIcon).Style(s.Width(iconSz), s.Height(iconSz), s.NoShrink(true), s.TextColor(fg))
		}
	})
	return b
}

// ButtonSlot returns a styled ButtonBase without children for custom compositions.
func ButtonSlot(label string, props ...ButtonProps) ui.Element {
	p := ButtonProps{Variant: Transparent, Size: SizeMD}
	if len(props) > 0 {
		p = props[0]
	}
	attrs, _, _ := buildButtonAttrs(p, false)
	b := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(attrs)
	if p.Tooltip != "" {
		b.Tooltip(p.Tooltip)
	}
	if p.Pending {
		b.Disabled(true)
	}
	return b
}

// IconButton renders a square icon-only button.
func IconButton(icon *ui.SVG, label string, props ...ButtonProps) ui.Element {
	p := ButtonProps{Variant: Transparent, Size: SizeIcon, Tooltip: label}
	if len(props) > 0 {
		p = props[0]
		if p.Variant == 0 {
			p.Variant = Transparent
		}
		if p.Size == 0 {
			p.Size = SizeIcon
		}
		if p.Tooltip == "" {
			p.Tooltip = label
		}
	}
	attrs, fg, iconSz := buildButtonAttrs(p, true)
	b := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(attrs)
	if p.Tooltip != "" {
		b.Tooltip(p.Tooltip)
	}
	if p.Pending {
		b.Disabled(true)
	}
	ic := s.Palette.TextMuted
	if p.Selected || (p.Variant != Transparent && p.Variant != Link) {
		ic = fg
	}
	if p.IconColor.IsSet() {
		ic = p.IconColor
	}
	b.Children(func() {
		if p.Pending {
			feedback.Spinner(feedback.SpinnerProps{Size: iconSz})
			return
		}
		if icon != nil {
			ui.Icon(icon).Style(s.Width(iconSz), s.Height(iconSz), s.TextColor(ic))
		}
	})
	return b
}

// RowButton returns a full-width, left-aligned transparent button for list rows.
func RowButton(label string) ui.Element {
	return ButtonSlot(label, ButtonProps{Variant: Transparent, Size: SizeMD}).Style(
		s.Width(s.Fill),
		s.Height(30),
		s.Justify(s.Start),
		s.Padding(0, 8),
		s.Gap(8),
	)
}
