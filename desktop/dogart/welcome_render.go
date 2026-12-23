package dogart

import (
	"context"
	"image"
	"math"

	"github.com/egoist/mygo/plugins/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WelcomeComposition builds a looping MyGo plugins/render composition of the
// animated black-and-white line-art welcome dog, gently breathing, waving, and
// wagging with minimal editorial ink accents. Setting dark=true automatically
// inverts the line-art dog and canvas surface for Dark mode.
func WelcomeComposition(dark bool, width, height int, withTitle bool) render.Composition {
	bg := s.Hex("#ffffff")
	ink := s.Hex("#18181b")
	muted := s.Hex("#666666")
	dotColor := s.RGBA(24, 24, 27, 0.22)
	if dark {
		bg = s.Hex("#121212")
		ink = s.Hex("#f2f2f4")
		muted = s.Hex("#a3a3a3")
		dotColor = s.RGBA(242, 242, 244, 0.24)
	}

	frameA := WelcomeFrameBitmap(0, dark)
	frameB := WelcomeFrameBitmap(1, dark)
	logo := LogoBitmap(dark)

	scale := float32(2)
	if width <= 420 {
		scale = 2
	}

	return render.Composition{
		Width:      width,
		Height:     height,
		FPS:        30,
		Frames:     120, // 4-second seamless loop
		Scale:      scale,
		Dark:       dark,
		Background: bg,
		View: func(f render.Frame) {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(10),
			).Children(func() {
				// Subtle editorial stage holding the animated line-art dog
				stageW := float32(width) / scale * 0.72
				stageH := float32(height) / scale * 0.68
				if !withTitle {
					stageW = float32(width) / scale * 0.92
					stageH = float32(height) / scale * 0.92
				}
				dogH := min(stageH, stageW*0.75)
				dogW := dogH * (4.0 / 3.0)

				ui.Box().Style(
					s.Width(dogW),
					s.Height(dogH),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Opacity(func() float32 {
						if !withTitle {
							return 1
						}
						return float32(f.Interpolate([]float64{0, 10}, []float64{0, 1}))
					}),
					s.Y(func() float32 {
						// Spring entrance + gentle breathing bob across the loop
						enter := float32(14 * (1 - f.Spring(ui.Bouncy.Spring)))
						t := f.Loop(60).Progress()
						bob := float32(math.Sin(t*2*math.Pi) * 2.5)
						return enter + bob
					}),
					s.Scale(func() float32 {
						t := f.Loop(60).Progress()
						return 1.0 + float32(math.Sin(t*2*math.Pi)*0.015)
					}),
				).Children(func() {
					// Frame A (paw raised high)
					ui.Image(frameA).Style(
						s.Position(s.Absolute),
						s.Width(dogW),
						s.Height(dogH),
						s.Opacity(func() float32 {
							phase := f.Loop(36).Index()
							if phase < 18 {
								return 1
							}
							return 0
						}),
					)
					// Frame B (head tilt + wagging tail + happy smile)
					ui.Image(frameB).Style(
						s.Position(s.Absolute),
						s.Width(dogW),
						s.Height(dogH),
						s.Opacity(func() float32 {
							phase := f.Loop(36).Index()
							if phase >= 18 {
								return 1
							}
							return 0
						}),
					)

					// Three minimal geometric ink accents orbiting softly
					accentDot(f, dotColor, dogW*0.14, dogH*0.24, 5, 0)
					accentDot(f, dotColor, dogW*0.84, dogH*0.18, 4, 20)
					accentDot(f, dotColor, dogW*0.88, dogH*0.58, 3.5, 40)
				})

				if withTitle {
					ui.Row().Style(
						s.Align(s.Center),
						s.Gap(8),
						s.Opacity(func() float32 {
							return float32(f.Interpolate([]float64{8, 24}, []float64{0, 1}))
						}),
						s.Y(func() float32 {
							in := f.Shift(8, 112).Spring(ui.Smooth.Spring)
							return float32(10 * (1 - in))
						}),
					).Children(func() {
						ui.Image(logo).Style(s.Width(22), s.Height(22))
						ui.Text("Brus").Style(
							s.FontSize(22),
							s.FontWeight(s.Semibold),
							s.LetterSpacing(-0.4),
							s.TextColor(ink),
						)
					})
					ui.Text("Your local-first coding companion").Style(
						s.FontSize(13),
						s.TextColor(muted),
						s.Opacity(func() float32 {
							return float32(f.Interpolate([]float64{16, 32}, []float64{0, 1}))
						}),
					)
				}
			})
		},
	}
}

func accentDot(f render.Frame, col s.Color, x, y, size float32, phaseShift int) {
	ui.Box().Style(
		s.Position(s.Absolute),
		s.Left(x),
		s.Top(y),
		s.Width(size),
		s.Height(size),
		s.Radius(size/2),
		s.Background(col),
		s.Y(func() float32 {
			t := f.Loop(60).Progress()
			ang := t*2*math.Pi + float64(phaseShift)*0.1
			return float32(math.Sin(ang) * 4.0)
		}),
		s.Opacity(func() float32 {
			t := f.Loop(60).Progress()
			ang := t*2*math.Pi + float64(phaseShift)*0.1
			return float32(0.45 + 0.55*(0.5+0.5*math.Cos(ang)))
		}),
	)
}

// WelcomePlayer creates a live looping ui.VideoPlayer backed by MyGo's plugins/render
// for embedding directly inside the Brus NativeUI welcome screen.
func WelcomePlayer(dark bool) (*ui.VideoPlayer, error) {
	comp := WelcomeComposition(dark, 440, 300, false)
	player, err := render.NewPlayer(comp)
	if err != nil {
		return nil, err
	}
	player.SetLoop(true)
	player.Play()
	return player, nil
}

// RenderWelcomeVideo exports the animated welcome screen composition to an MP4 video
// using MyGo plugins/render with the FFmpeg encoder.
func RenderWelcomeVideo(ctx context.Context, dark bool, outPath string) error {
	comp := WelcomeComposition(dark, 1280, 720, true)
	return render.Video(ctx, comp, outPath, render.Options{
		Renderer: render.CPU,
		Encoder:  render.FFmpeg,
		Workers:  2,
	})
}

// RenderWelcomeStill renders a single frame of the welcome composition for tests and previews.
func RenderWelcomeStill(dark bool, frame int, withTitle bool) (*image.RGBA, error) {
	comp := WelcomeComposition(dark, 960, 540, withTitle)
	return render.Still(comp, frame, render.Options{
		Renderer: render.CPU,
	})
}
