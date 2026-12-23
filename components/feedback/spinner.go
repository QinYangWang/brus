// Package feedback provides loaders, alerts, progress bars, modal dialogs,
// edge-anchored drawers, and toast notifications.
package feedback

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SpinnerProps configures Spinner.
type SpinnerProps struct {
	Size float32
}

// Spinner renders a geometric 3x3 dot-matrix loading indicator.
func Spinner(props ...SpinnerProps) ui.Element {
	var p SpinnerProps
	if len(props) > 0 {
		p = props[0]
	}
	size := p.Size
	if size <= 0 {
		size = 16
	}
	loop := ui.Loop(900*time.Millisecond, ui.Linear)
	order := [8][2]int{
		{0, 0}, {1, 0}, {2, 0}, {2, 1},
		{2, 2}, {1, 2}, {0, 2}, {0, 1},
	}
	el := ui.Box().Role(ui.RoleGroup).Label("Loading").Style(s.Width(size), s.Height(size), s.NoShrink(true))
	el.Draw(func(painter *ui.Painter, r ui.Rect) {
		phase := loop.Get() * float32(len(order))
		cell := min(r.W, r.H) / 3
		dot := cell * 0.68
		off := (cell - dot) / 2
		ox := r.X + (r.W-cell*3)/2
		oy := r.Y + (r.H-cell*3)/2
		painter.Fill(ui.Rect{X: ox + cell + off, Y: oy + cell + off, W: dot, H: dot}, s.Palette.TextMuted.Alpha(0.22), dot*0.25)
		for i, pt := range order {
			dist := float32(i) - phase
			if dist < 0 {
				dist += float32(len(order))
			}
			t := float32(math.Exp(float64(-dist * 0.65)))
			alpha := 0.16 + 0.84*t
			painter.Fill(ui.Rect{
				X: ox + float32(pt[0])*cell + off,
				Y: oy + float32(pt[1])*cell + off,
				W: dot,
				H: dot,
			}, s.Palette.Text.Alpha(alpha), dot*0.28)
		}
		painter.AnimationFrame()
	})
	return el
}
