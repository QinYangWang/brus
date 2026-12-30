package layout

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func ScrollArea() ui.Element {
	return ui.ScrollView().Style(s.Grow(1), s.MinHeight(0))
}

func ScrollAreaMax(maxHeight float32) ui.Element {
	return ui.ScrollView().Style(s.MaxHeight(maxHeight))
}

func ScrollAreaX() ui.Element {
	return ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.MinWidth(0), s.Grow(1))
}
