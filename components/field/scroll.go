package field

import (
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/phosphor"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DefaultScrollLabels returns localized labels for scroll-arrow buttons.
func DefaultScrollLabels() (up, down string) {
	if c := ui.Current(); c != nil && strings.HasPrefix(c.Locale(), "zh") {
		return "向上滚动", "向下滚动"
	}
	return "Scroll up", "Scroll down"
}

// ScrollArrows renders a scrollbar-free scroll list whose top/bottom chevron
// buttons sit centered horizontally and appear only while more content can
// scroll in that direction. When content fits without scrolling, neither
// arrow is rendered. Clicking an arrow scrolls by three rows smoothly.
func ScrollArrows(scroll *ui.ScrollState, maxHeight float32, upLabel, downLabel string, content func()) {
	if scroll == nil {
		scroll = ui.NewScrollState()
	}
	if upLabel == "" || downLabel == "" {
		du, dd := DefaultScrollLabels()
		if upLabel == "" {
			upLabel = du
		}
		if downLabel == "" {
			downLabel = dd
		}
	}

	ui.Column().Style(s.Width(s.Fill), s.MaxHeight(maxHeight), s.MinHeight(0)).Children(func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(maxHeight), s.MinHeight(0)).TrackScroll(scroll).Scrollbars(false).Children(content)

		arrowBtn := func(icon *ui.SVG, label string, up bool) {
			b := action.ButtonSlot(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(
				s.Width(30),
				s.Height(20),
				s.NoShrink(true),
				s.Radius(theme.RadiusFull),
				s.Padding(0),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(theme.Colors.ComponentOnContainerStrong),
				theme.ShadowDefault,
				s.Hover(s.Background(theme.Colors.ComponentOnContainerStrongHv)),
			).Key("scroll-arrow:" + label)
			b.Children(func() {
				ui.Icon(icon).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
			})
			b.OnClick(func() {
				step := float32(138)
				targetY := min(scroll.MaxY(), scroll.Y()+step)
				if up {
					targetY = max(0, scroll.Y()-step)
				}
				scroll.ScrollTo(0, targetY, ui.Smooth)
			})
		}

		top := ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(22), s.Justify(s.Center), s.Align(s.Center))
		top.PassThrough(true)
		top.Children(func() {
			ui.Show(func() bool { return scroll.MaxY() > 1 && scroll.Y() > 1 }, func() {
				arrowBtn(phosphor.CaretUp, upLabel, true)
			})
		})

		bottom := ui.Row().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(22), s.Justify(s.Center), s.Align(s.Center))
		bottom.PassThrough(true)
		bottom.Children(func() {
			ui.Show(func() bool { return scroll.MaxY()-scroll.Y() > 1 }, func() {
				arrowBtn(phosphor.CaretDown, downLabel, false)
			})
		})
	})
}
