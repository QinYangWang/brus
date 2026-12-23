// Package display provides typography, avatars, badges, keycaps, disclosure
// widgets, tables, and loading skeletons built on components/theme.
package display

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Icon renders an SVG icon at the given square DIP size.
func Icon(icon *ui.SVG, size float32) ui.Element {
	return ui.Icon(icon).Style(s.Width(size), s.Height(size))
}

// IconMuted renders an SVG icon colored with Palette.TextMuted.
func IconMuted(icon *ui.SVG, size float32) ui.Element {
	return Icon(icon, size).Style(s.TextColor(s.Palette.TextMuted))
}
