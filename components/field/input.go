// Package field provides text inputs, affix inputs, OTP inputs, textareas, and selects.
package field

import (
	"github.com/QinYangWang/brus/components/phosphor"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// InputVariant selects bordered default or ghost input styling.
type InputVariant int

const (
	InputDefault InputVariant = iota
	InputGhost
)

// InputSize selects input height and typography scale.
type InputSize int

const (
	InputLG InputSize = iota // 34px (default)
	InputSM                  // 24px
	InputMD                  // 28px
	InputXL                  // 40px
)

// InputProps configures Input, PasswordInput, SearchInput, and AffixInput.
type InputProps struct {
	Variant     InputVariant
	Size        InputSize
	Placeholder string
	Invalid     bool
	Password    bool
	Icon        *ui.SVG
	Disabled    bool
}

func inputMetrics(sz InputSize) (h, fs, px, iconSz, radius float32) {
	switch sz {
	case InputSM:
		return 24, 11.5, 8, 13, theme.RadiusSM
	case InputMD:
		return 28, 12.5, 9, 14, theme.RadiusMD
	case InputXL:
		return 40, 14, 12, 16, theme.RadiusLG
	default:
		return 34, 13, 10, 15, theme.RadiusMD
	}
}

func inputFrameStyle(p InputProps) s.Attr {
	h, _, _, _, radius := inputMetrics(p.Size)
	if p.Variant == InputGhost {
		attrs := s.Of(
			s.Width(s.Fill),
			s.MinWidth(0),
			s.Height(h),
			s.Radius(radius),
			s.Background(s.Transparent),
			s.Hover(s.Background(theme.Colors.Component)),
			s.FocusWithin(s.Background(theme.Colors.Component), s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
		)
		if p.Invalid {
			attrs = s.Of(attrs, s.BorderWidth(1), s.BorderColor(theme.Colors.DangerBorder))
		}
		return attrs
	}
	border := theme.Colors.BorderDefault
	if p.Invalid {
		border = theme.Colors.DangerBorder
	}
	return s.Of(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Height(h),
		s.Radius(radius),
		s.Background(theme.Colors.ComponentOnContainerStrong),
		s.BorderWidth(1),
		s.BorderColor(border),
		theme.ShadowDefault,
		s.FocusWithin(s.BorderColor(s.Palette.Focus)),
	)
}

// Input renders a single-line text field.
func Input(value *ui.Signal[string], label string, props ...InputProps) *ui.TextInputElement {
	var p InputProps
	if len(props) > 0 {
		p = props[0]
	}
	_, fs, px, iconSz, _ := inputMetrics(p.Size)
	if p.Icon == nil {
		input := ui.TextInputBase(value).Placeholder(p.Placeholder).Password(p.Password)
		input.Label(label).Disabled(p.Disabled).Style(
			inputFrameStyle(p),
			s.Padding(0, px),
			s.FontSize(fs),
		)
		return input
	}
	var input *ui.TextInputElement
	ui.Row().Style(inputFrameStyle(p), s.Padding(0, px), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(p.Icon).Style(s.Width(iconSz), s.Height(iconSz), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		input = ui.TextInputBase(value).Placeholder(p.Placeholder).Password(p.Password)
		input.Label(label).Disabled(p.Disabled).Style(s.Grow(1), s.MinWidth(0), s.FontSize(fs))
	})
	return input
}

// PasswordInput renders a masked single-line text field.
func PasswordInput(value *ui.Signal[string], label string, props ...InputProps) *ui.TextInputElement {
	var p InputProps
	if len(props) > 0 {
		p = props[0]
	}
	p.Password = true
	return Input(value, label, p)
}

// SearchInput renders an Input with a leading Search icon.
func SearchInput(value *ui.Signal[string], label string, props ...InputProps) *ui.TextInputElement {
	var p InputProps
	if len(props) > 0 {
		p = props[0]
	}
	if p.Icon == nil {
		p.Icon = phosphor.Search
	}
	return Input(value, label, p)
}

// AffixInput renders an Input flanked by optional prefix and suffix slots.
func AffixInput(value *ui.Signal[string], label string, prefix, suffix func(), props ...InputProps) *ui.TextInputElement {
	var p InputProps
	if len(props) > 0 {
		p = props[0]
	}
	_, fs, px, _, _ := inputMetrics(p.Size)
	var input *ui.TextInputElement
	ui.Row().Style(inputFrameStyle(p), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
		if prefix != nil {
			ui.Row().Style(s.Height(s.Fill), s.Padding(0, px), s.Align(s.Center), s.Background(theme.Colors.Card)).Children(prefix)
			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.NoShrink(true), s.Background(s.Palette.Border))
		}
		input = ui.TextInputBase(value).Placeholder(p.Placeholder).Password(p.Password)
		input.Label(label).Disabled(p.Disabled).Style(s.Grow(1), s.MinWidth(0), s.Padding(0, px), s.FontSize(fs))
		if suffix != nil {
			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.NoShrink(true), s.Background(s.Palette.Border))
			ui.Row().Style(s.Height(s.Fill), s.Padding(0, px), s.Align(s.Center), s.Background(theme.Colors.Card)).Children(suffix)
		}
	})
	return input
}
