// Package choice provides checkboxes, radio groups, switches, sliders, and reaction pills.
package choice

import (
	"time"

	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CheckboxProps configures Checkbox and CheckboxState.
type CheckboxProps struct {
	Disabled bool
}

// Checkbox renders a two-state checkbox.
func Checkbox(checked *ui.Signal[bool], label string, props ...CheckboxProps) ui.Element {
	var p CheckboxProps
	if len(props) > 0 {
		p = props[0]
	}
	cb := ui.CheckboxBase(checked).Label(label).Disabled(p.Disabled).Style(
		s.Gap(8),
		s.Align(s.Center),
		s.Radius(theme.RadiusSM),
		theme.FocusRing,
	)
	cb.Children(func() {
		ui.Box().Style(
			s.Width(16),
			s.Height(16),
			s.NoShrink(true),
			s.Radius(theme.RadiusSM),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				if checked.Get() {
					return s.Of(s.Background(theme.Colors.BrandSolid), s.BorderWidth(1), s.BorderColor(theme.Colors.BrandSolid))
				}
				return s.Of(s.Background(theme.Colors.ComponentOnContainerStrong), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderStrong), theme.ShadowDefault)
			}),
			ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}}),
		).Children(func() {
			ui.Show(checked.Get, func() {
				ui.Icon(lucide.Check).Style(s.Width(12), s.Height(12), s.TextColor(theme.Colors.OnBrandSolid))
			})
		})
		if label != "" {
			ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
		}
	})
	return cb
}

// CheckboxState renders a tri-state checkbox (off, on, mixed/indeterminate).
func CheckboxState(state *ui.Signal[ui.CheckState], label string, props ...CheckboxProps) ui.Element {
	var p CheckboxProps
	if len(props) > 0 {
		p = props[0]
	}
	cb := ui.CheckboxStateBase(state).Label(label).Disabled(p.Disabled).Style(
		s.Gap(8),
		s.Align(s.Center),
		s.Radius(theme.RadiusSM),
		theme.FocusRing,
	)
	cb.Children(func() {
		ui.Box().Style(
			s.Width(16),
			s.Height(16),
			s.NoShrink(true),
			s.Radius(theme.RadiusSM),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				st := state.Get()
				if st == ui.CheckOn || st == ui.CheckMixed {
					return s.Of(s.Background(theme.Colors.BrandSolid), s.BorderWidth(1), s.BorderColor(theme.Colors.BrandSolid))
				}
				return s.Of(s.Background(theme.Colors.ComponentOnContainerStrong), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderStrong), theme.ShadowDefault)
			}),
			ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}}),
		).Children(func() {
			ui.DynamicOn(state.Get, func(st ui.CheckState) {
				switch st {
				case ui.CheckOn:
					ui.Icon(lucide.Check).Style(s.Width(12), s.Height(12), s.TextColor(theme.Colors.OnBrandSolid))
				case ui.CheckMixed:
					ui.Icon(lucide.Minus).Style(s.Width(12), s.Height(12), s.TextColor(theme.Colors.OnBrandSolid))
				}
			})
		})
		if label != "" {
			ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
		}
	})
	return cb
}
