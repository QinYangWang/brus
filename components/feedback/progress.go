package feedback

import (
	"fmt"
	"time"

	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ProgressVariant selects progress bar fill tone.
type ProgressVariant int

const (
	ProgressDefault ProgressVariant = iota
	ProgressBrand
	ProgressSuccess
	ProgressWarning
	ProgressDanger
)

// ProgressSize selects progress bar track height.
type ProgressSize float32

const (
	ProgressSM ProgressSize = 4
	ProgressMD ProgressSize = 6
	ProgressLG ProgressSize = 8
)

// ProgressProps configures Progress.
type ProgressProps struct {
	Variant   ProgressVariant
	Size      ProgressSize
	Label     string
	ShowValue bool
}

// Progress renders a determinate linear progress bar (value clamped to [0, 100]).
func Progress(value float32, props ...ProgressProps) ui.Element {
	var p ProgressProps
	if len(props) > 0 {
		p = props[0]
	}
	v := max(float32(0), min(float32(100), value))
	h := float32(p.Size)
	if h <= 0 {
		h = float32(ProgressMD)
	}
	fill := s.Palette.Accent
	switch p.Variant {
	case ProgressBrand:
		fill = theme.Colors.BrandSolid
	case ProgressSuccess:
		fill = theme.Colors.PositiveSolid
	case ProgressWarning:
		fill = theme.Colors.WarningSolid
	case ProgressDanger:
		fill = theme.Colors.DangerSolid
	}
	return ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		if p.Label != "" || p.ShowValue {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				if p.Label != "" {
					ui.Text(p.Label).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				}
				if p.ShowValue {
					ui.Text(fmt.Sprintf("%.0f%%", v)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			})
		}
		ui.Box().Role(ui.RoleGroup).Label(p.Label).Style(
			s.Width(s.Fill),
			s.Height(h),
			s.Radius(theme.RadiusFull),
			s.Background(theme.Colors.Component),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Box().Style(
				s.Width(s.Percent(v)),
				s.Height(s.Fill),
				s.Radius(theme.RadiusFull),
				s.Background(fill),
				ui.Animate(&ui.Transition{Width: true, Colors: true, Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}}),
			)
		})
	})
}
