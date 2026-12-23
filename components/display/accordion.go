package display

import (
	"time"

	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// AccordionProps configures Accordion.
type AccordionProps struct {
	// Multiple allows more than one item to stay open simultaneously.
	// When false (default), opening one item closes any other open item.
	Multiple bool
}

// AccordionHandle wraps ui.AccordionParts with single/multiple open tracking.
type AccordionHandle struct {
	parts    *ui.AccordionParts
	multiple bool
	items    []*ui.Signal[bool]
}

// Accordion renders a vertical stack of collapsible sections separated by hairlines.
func Accordion(fn func(acc *AccordionHandle), props ...AccordionProps) ui.Element {
	var p AccordionProps
	if len(props) > 0 {
		p = props[0]
	}
	parts := ui.AccordionBase()
	h := &AccordionHandle{parts: parts, multiple: p.Multiple}
	parts.Root.Style(
		s.Width(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(theme.Radius2XL),
		theme.ShadowDefault,
		s.Overflow(s.Clip),
	)
	parts.Root.Children(func() {
		fn(h)
	})
	return parts.Root
}

// AccordionItem appends an expandable section to an Accordion.
func AccordionItem(acc *AccordionHandle, title string, open *ui.Signal[bool], content func()) {
	acc.items = append(acc.items, open)
	if !acc.multiple {
		ui.Watch(open.Get, func(isOpen, prev bool) {
			if isOpen && !prev {
				for _, other := range acc.items {
					if other != open && other.Peek() {
						other.Set(false)
					}
				}
			}
		})
	}
	item := acc.parts.Item(open)
	trig := item.Trigger.Style(
		s.Width(s.Fill),
		s.MinHeight(42),
		s.Padding(10, 14),
		s.Gap(8),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Background(s.Transparent),
		s.Hover(s.Background(theme.Colors.Card)),
		theme.FocusRing,
	)
	trig.Children(func() {
		ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0))
		ui.Icon(lucide.ChevronRight).Style(
			s.Width(15),
			s.Height(15),
			s.NoShrink(true),
			s.TextColor(s.Palette.TextMuted),
			s.Dynamic(func() s.Attr {
				if open.Get() {
					return s.Rotate(90)
				}
				return s.Rotate(0)
			}),
			ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut}}),
		)
	})
	item.Panel(func(panel ui.Element) {
		panel.Style(
			s.Width(s.Fill),
			s.Padding(0, 14, 14, 14),
			s.Gap(6),
			s.BorderColor(s.Palette.Border),
			s.BorderWidth(s.Pad(0, 0, 1, 0).Logical()),
		)
		content()
	})
}
