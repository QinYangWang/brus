package display

import (
	"time"

	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SkeletonShape selects placeholder corner rounding.
type SkeletonShape int

const (
	SkeletonBlock SkeletonShape = iota
	SkeletonText
	SkeletonCircle
	SkeletonCard
)

// SkeletonProps configures Skeleton.
type SkeletonProps struct {
	Shape SkeletonShape
}

// Skeleton renders a softly pulsing loading placeholder.
func Skeleton(w, h float32, props ...SkeletonProps) ui.Element {
	var p SkeletonProps
	if len(props) > 0 {
		p = props[0]
	}
	radius := theme.RadiusMD
	switch p.Shape {
	case SkeletonText:
		radius = theme.RadiusSM
	case SkeletonCircle:
		radius = theme.RadiusFull
	case SkeletonCard:
		radius = theme.Radius2XL
	}
	pulse := ui.Loop(1400*time.Millisecond, ui.Bounce(ui.EaseInOut))
	return ui.Box().Style(
		s.Width(w),
		s.Height(h),
		s.Radius(radius),
		s.Background(theme.Colors.Component),
		ui.LiveOpacity(func() float32 { return 0.45 + 0.55*pulse.Get() }),
	)
}
