package choice

import (
	"time"

	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SliderProps configures Slider.
type SliderProps struct {
	Min       float64
	Max       float64
	Step      float64
	Label     string
	Disabled  bool
	ShowStops bool
}

// Slider renders a continuous or stepped range slider backed by ui.SliderBase.
func Slider(value *ui.Signal[float64], p SliderProps) ui.Element {
	lo, hi := p.Min, p.Max
	if hi <= lo {
		lo, hi = 0, 100
	}
	opts := ui.SliderOptions{Step: p.Step}
	lbl := p.Label
	if lbl == "" {
		lbl = "Slider"
	}
	pos := ui.AnimateTo(func() float32 {
		v := (value.Get() - lo) / (hi - lo)
		return max(0, min(1, float32(v)))
	}, ui.Animation{Duration: 90 * time.Millisecond, Ease: ui.EaseOut})

	slider := ui.SliderBase(value, lo, hi, opts).Label(lbl).Disabled(p.Disabled).Style(
		s.Width(s.Fill),
		s.Height(26),
		s.Padding(0, 8),
	)
	ui.Effect(func() {
		pos.Get()
		slider.Repaint()
	})
	slider.Draw(func(painter *ui.Painter, r ui.Rect) {
		x := r.X + 8
		trackW := max(0, r.W-16)
		y := r.Y + r.H/2
		frac := pos.Peek()
		painter.Fill(ui.Rect{X: x, Y: y - 2, W: trackW, H: 4}, theme.Colors.BorderStrong, 2)
		painter.Fill(ui.Rect{X: x, Y: y - 2, W: trackW * frac, H: 4}, theme.Colors.BrandSolid, 2)
		if p.ShowStops && p.Step > 0 {
			steps := int((hi-lo)/p.Step + 0.5)
			if steps > 0 && steps <= 20 {
				for i := 0; i <= steps; i++ {
					sf := float32(i) / float32(steps)
					col := s.Palette.TextMuted
					if sf <= frac {
						col = theme.Colors.BrandSolid
					}
					painter.Fill(ui.Rect{X: x + trackW*sf - 2.5, Y: y - 2.5, W: 5, H: 5}, col, 2.5)
				}
			}
		}
		cx := x + trackW*frac
		painter.Fill(ui.Rect{X: cx - 7, Y: y - 7, W: 14, H: 14}, s.Palette.Accent, 7)
		painter.Fill(ui.Rect{X: cx - 4.5, Y: y - 4.5, W: 9, H: 9}, s.Palette.Surface, 4.5)
	})
	return slider
}
