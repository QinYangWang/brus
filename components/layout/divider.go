package layout

import (
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DividerSize sets the thickness of a Divider.
type DividerSize int

const (
	DividerB DividerSize = iota // 1px (default)
	DividerA                    // 0.5px
	DividerC                    // 1.2px
	DividerD                    // 1.5px
	DividerE                    // 2px
)

// DividerTone selects border opacity token.
type DividerTone int

const (
	DividerDefault DividerTone = iota
	DividerSubtle
	DividerStrong
)

// DividerOrientation selects horizontal or vertical layout.
type DividerOrientation int

const (
	DividerHorizontal DividerOrientation = iota
	DividerVertical
)

// DividerPadding controls symmetric outer margin around a Divider.
type DividerPadding float32

const (
	DividerPadNone DividerPadding = 0
	DividerPadXS   DividerPadding = 4
	DividerPadSM   DividerPadding = 8
	DividerPadMD   DividerPadding = 12
	DividerPadLG   DividerPadding = 16
)

// DividerProps configures Divider.
type DividerProps struct {
	Size        DividerSize
	Tone        DividerTone
	Orientation DividerOrientation
	Padding     DividerPadding
}

// Divider renders a hairline separator.
func Divider(props ...DividerProps) ui.Element {
	var p DividerProps
	if len(props) > 0 {
		p = props[0]
	}
	var thick float32
	switch p.Size {
	case DividerA:
		thick = 0.5
	case DividerC:
		thick = 1.2
	case DividerD:
		thick = 1.5
	case DividerE:
		thick = 2
	default:
		thick = 1
	}
	col := s.Palette.Border
	switch p.Tone {
	case DividerSubtle:
		col = theme.Colors.BorderSubtle
	case DividerStrong:
		col = theme.Colors.BorderStrong
	}
	if p.Orientation == DividerVertical {
		return ui.Box().Style(s.Width(thick), s.Height(s.Fill), s.NoShrink(true), s.Background(col), s.Margin(0, float32(p.Padding)))
	}
	return ui.Box().Style(s.Width(s.Fill), s.Height(thick), s.NoShrink(true), s.Background(col), s.Margin(float32(p.Padding), 0))
}
