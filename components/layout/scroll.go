package layout

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ScrollArea returns a vertically scrolling region that fills available height.
func ScrollArea() ui.Element {
	return ui.ScrollView().Style(s.Grow(1), s.MinHeight(0))
}

// ScrollAreaMax returns a vertically scrolling region capped at maxHeight DIPs.
func ScrollAreaMax(maxHeight float32) ui.Element {
	return ui.ScrollView().Style(s.MaxHeight(maxHeight))
}

// ScrollAreaX returns a horizontally scrolling region suitable for tab bars.
func ScrollAreaX() ui.Element {
	return ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.MinWidth(0), s.Grow(1))
}
