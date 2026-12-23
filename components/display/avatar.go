package display

import (
	"hash/fnv"
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// AvatarSize selects an avatar diameter/edge token (xs..4xl).
type AvatarSize float32

const (
	AvatarXS  AvatarSize = 20
	AvatarSM  AvatarSize = 24
	AvatarMD  AvatarSize = 28
	AvatarLG  AvatarSize = 32
	AvatarXL  AvatarSize = 40
	Avatar2XL AvatarSize = 48
	Avatar3XL AvatarSize = 56
	Avatar4XL AvatarSize = 64
)

// AvatarShape selects circular or rounded-square corners.
type AvatarShape int

const (
	AvatarCircle AvatarShape = iota
	AvatarSquare
)

// AvatarProps configures Avatar.
type AvatarProps struct {
	Size    AvatarSize
	Shape   AvatarShape
	Outline bool
	Tooltip string
}

var ditherCache = struct {
	sync.Mutex
	m map[string]*ui.Bitmap
}{m: make(map[string]*ui.Bitmap)}

// DitherAvatar renders a deterministic Bayer-dithered pixel tile for a name,
// avoiding letter-based initials avatars.
func DitherAvatar(name string) *ui.Bitmap {
	ditherCache.Lock()
	defer ditherCache.Unlock()
	if b := ditherCache.m[name]; b != nil {
		return b
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	seed := h.Sum32()
	const n = 32
	bayer := [4][4]float32{
		{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5},
	}
	palettes := [][3]color.NRGBA{
		{{0xff, 0xe6, 0xd5, 0xff}, {0xff, 0x7a, 0x59, 0xff}, {0xd9, 0x35, 0x4b, 0xff}},
		{{0xd9, 0xef, 0xff, 0xff}, {0x4d, 0xa3, 0xff, 0xff}, {0x1f, 0x5f, 0xd8, 0xff}},
		{{0xe4, 0xf5, 0xe9, 0xff}, {0x45, 0xb8, 0x7a, 0xff}, {0x1c, 0x7c, 0x4d, 0xff}},
	}
	pal := palettes[seed%uint32(len(palettes))]
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	angle := float32(seed%628) / 100.0
	dx, dy := float32(0.5)+0.4*float32(math.Cos(float64(angle))), float32(0.5)+0.4*float32(math.Sin(float64(angle)))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			v := ((float32(x)/n)*dx + (float32(y)/n)*dy) * 1.15
			threshold := (bayer[y%4][x%4] + 0.5) / 16.0
			idx := 0
			if v > threshold+0.22 {
				idx = 2
			} else if v > threshold {
				idx = 1
			}
			c := pal[idx]
			img.SetRGBA(x, y, color.RGBA{R: c.R, G: c.G, B: c.B, A: 0xff})
		}
	}
	b := ui.NewBitmap(img).Pixelated()
	ditherCache.m[name] = b
	return b
}

// Avatar renders a bitmap image or initials fallback.
func Avatar(name string, img *ui.Bitmap, props ...AvatarProps) ui.Element {
	var p AvatarProps
	if len(props) > 0 {
		p = props[0]
	}
	dim := float32(p.Size)
	if dim <= 0 {
		dim = float32(AvatarMD)
	}
	radius := dim / 2
	if p.Shape == AvatarSquare {
		radius = theme.RadiusMD
		if dim >= 40 {
			radius = theme.RadiusLG
		}
	}
	attrs := s.Of(
		s.Width(dim),
		s.Height(dim),
		s.NoShrink(true),
		s.Radius(radius),
		s.Background(theme.Colors.Component),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Overflow(s.Clip),
	)
	if p.Outline {
		attrs = s.Of(attrs, s.BorderWidth(1), s.BorderColor(theme.Colors.BorderStrong))
	}
	box := ui.Box().Style(attrs).Label(name)
	if p.Tooltip != "" {
		box.Tooltip(p.Tooltip)
	}
	if img == nil {
		img = DitherAvatar(name)
	}
	box.Children(func() {
		ui.Image(img).Style(s.Width(dim), s.Height(dim))
	})
	return box
}

// AvatarGroup renders overlapping avatars in a horizontal stack.
func AvatarGroup(content func()) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(-6)).Children(content)
}
