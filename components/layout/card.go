// Package layout provides cards, dividers, scroll areas, application shells,
// sidebar navigation items, empty states, and settings page layouts.
package layout

import (
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CardSurface selects a card surface treatment.
type CardSurface int

const (
	CardContainer CardSurface = iota
	CardSubtle
	CardStrong
	CardDanger
)

// CardProps configures Card.
type CardProps struct {
	Surface CardSurface
	Flat    bool // When true, omits border and elevation shadow.
}

// Card renders a framed surface container.
func Card(props ...CardProps) ui.Element {
	var p CardProps
	if len(props) > 0 {
		p = props[0]
	}
	bg, border := s.Palette.Surface, s.Palette.Border
	switch p.Surface {
	case CardSubtle:
		bg, border = theme.Colors.Card, s.Palette.Border
	case CardStrong:
		bg, border = theme.Colors.ComponentOnContainerStrong, theme.Colors.BorderStrong
	case CardDanger:
		bg, border = s.Palette.Surface, theme.Colors.DangerBorder
	}
	attrs := s.Of(
		s.Width(s.Fill),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Radius(theme.RadiusLG),
		s.Overflow(s.Clip),
	)
	if p.Flat {
		attrs = s.Of(attrs, s.BorderWidth(0))
	} else if p.Surface != CardSubtle {
		attrs = s.Of(attrs, theme.ShadowDefault)
	}
	return ui.Column().Style(attrs)
}

// CardSection adds a padded section inside a divided Card, preceded by a hairline when !first.
func CardSection(first bool, content func()) {
	if !first {
		Divider()
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(6)).Children(content)
}
