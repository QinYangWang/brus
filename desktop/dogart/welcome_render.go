package dogart

import (
	"context"
	"image"

	"github.com/egoist/mygo/plugins/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WelcomeComposition builds a looping MyGo plugins/render composition of the
// animated black-and-white line-art welcome dog, peeking over a ledge,
// blinking and ducking back down. Setting dark=true automatically
// inverts the line-art dog and canvas surface for Dark mode.
func WelcomeComposition(dark bool, width, height int, withTitle bool) render.Composition {
	bg := s.Hex("#ffffff")
	ink := s.Hex("#18181b")
	muted := s.Hex("#666666")
	if dark {
		bg = s.Hex("#121212")
		ink = s.Hex("#f2f2f4")
		muted = s.Hex("#a3a3a3")
	}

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
				).Children(func() {
					// The native player renders two ticks per hand-drawn pose.
					pose := int(f.Loop(120).Index()) / 2
					if withTitle {
						pose = (pose + 21) % 60
					}
					ui.Image(WelcomeFrameBitmap(pose, dark)).Style(
						s.Width(dogW),
						s.Height(dogH),
					)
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

// WelcomePlayer creates a live looping ui.VideoPlayer backed by MyGo's plugins/render
// for embedding directly inside the Brus NativeUI welcome screen.
func WelcomePlayer(dark bool) (*ui.VideoPlayer, error) {
	comp := WelcomeComposition(dark, 440, 330, false)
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
