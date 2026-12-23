package choice

import (
	"time"

	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// RadioVariant selects radio presentation layout.
type RadioVariant int

const (
	RadioDefault RadioVariant = iota // Inline circle + label
	RadioRow                         // Full-width choice row
	RadioCard                        // Choice card with description
	RadioTile                        // Compact stacked tile choice box
)

// RadioProps configures RadioItem.
type RadioProps struct {
	Variant  RadioVariant
	Disabled bool
	Invalid  bool
}

// RadioGroup wraps a group of RadioItem options.
func RadioGroup(fn func()) ui.Element {
	return ui.RadioGroup(fn)
}

// RadioItem renders a radio option backed by ui.RadioBase.
func RadioItem[T comparable](selected *ui.Signal[T], value T, label, description string, props ...RadioProps) ui.Element {
	var p RadioProps
	if len(props) > 0 {
		p = props[0]
	}
	rb := ui.RadioBase(selected, value).Label(label).Disabled(p.Disabled)
	indicator := func() {
		ui.Box().Style(
			s.Width(16),
			s.Height(16),
			s.NoShrink(true),
			s.Radius(theme.RadiusFull),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				if selected.Get() == value {
					return s.Of(s.Background(theme.Colors.BrandSolid), s.BorderWidth(1), s.BorderColor(theme.Colors.BrandSolid))
				}
				bc := theme.Colors.BorderStrong
				if p.Invalid {
					bc = theme.Colors.DangerBorder
				}
				return s.Of(s.Background(theme.Colors.ComponentOnContainerStrong), s.BorderWidth(1), s.BorderColor(bc), theme.ShadowDefault)
			}),
			ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}}),
		).Children(func() {
			ui.Show(func() bool { return selected.Get() == value }, func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(theme.RadiusFull), s.Background(theme.Colors.OnBrandSolid))
			})
		})
	}
	if p.Variant == RadioDefault {
		rb.Style(s.Gap(8), s.Align(s.Center), s.Radius(theme.RadiusSM), theme.FocusRing).Children(func() {
			indicator()
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
				if description != "" {
					ui.Text(description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			})
		})
		return rb
	}
	boxStyle := s.Of(
		s.Gap(10),
		s.Padding(10, 12),
		s.Radius(theme.RadiusXL),
		s.Dynamic(func() s.Attr {
			if selected.Get() == value {
				return s.Of(s.Background(theme.Colors.BrandSubtle), s.BorderWidth(1), s.BorderColor(theme.Colors.BrandBorder))
			}
			bc := s.Palette.Border
			if p.Invalid {
				bc = theme.Colors.DangerBorder
			}
			return s.Of(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(bc), theme.ShadowDefault, s.Hover(s.Background(theme.Colors.Card)))
		}),
		theme.FocusRing,
	)
	switch p.Variant {
	case RadioRow:
		rb.Style(boxStyle, s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			indicator()
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0))
			if description != "" {
				ui.Text(description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		})
	case RadioTile:
		rb.Style(boxStyle, s.Direction(s.Vertical), s.MinWidth(116), s.Align(s.Start), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium))
				indicator()
			})
			if description != "" {
				ui.Text(description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		})
	default:
		rb.Style(boxStyle, s.Width(s.Fill), s.Align(s.Start)).Children(func() {
			indicator()
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				if description != "" {
					ui.Text(description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			})
		})
	}
	return rb
}
