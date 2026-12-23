package display

import (
	"strings"
	"unicode"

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

func avatarInitials(name string) string {
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return "?"
	}
	first := []rune(parts[0])
	if len(parts) == 1 {
		return string(unicode.ToUpper(first[0]))
	}
	last := []rune(parts[len(parts)-1])
	return string([]rune{unicode.ToUpper(first[0]), unicode.ToUpper(last[0])})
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
	box.Children(func() {
		if img != nil {
			ui.Image(img).Style(s.Width(dim), s.Height(dim))
			return
		}
		fs := max(float32(10), dim*0.38)
		ui.Text(avatarInitials(name)).Style(s.FontSize(fs), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
	})
	return box
}

// AvatarGroup renders overlapping avatars in a horizontal stack.
func AvatarGroup(content func()) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(-6)).Children(content)
}
