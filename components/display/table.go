package display

import (
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Table renders a framed data table container.
func Table(content func()) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(theme.Radius2XL),
		theme.ShadowDefault,
		s.Overflow(s.Clip),
	).Children(content)
}

// TableHeader groups header rows inside a subtle tinted band.
func TableHeader(content func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Background(theme.Colors.Card)).Children(content)
}

// TableBody groups data rows inside a Table.
func TableBody(content func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill)).Children(content)
}

// TableFooter groups summary rows at the bottom of a Table.
func TableFooter(content func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Background(theme.Colors.Card)).Children(content)
}

// TableRow renders a horizontal row with a bottom hairline border.
func TableRow(content func()) ui.Element {
	return ui.Row().Style(
		s.Width(s.Fill),
		s.MinHeight(40),
		s.Padding(0, 12),
		s.Gap(12),
		s.Align(s.Center),
		s.BorderColor(s.Palette.Border),
		s.BorderWidth(s.Pad(0, 0, 1, 0).Logical()),
		s.Hover(s.Background(theme.Colors.Card)),
	).Children(content)
}

// TableHead renders a muted table column header cell.
func TableHead(label string, align ...s.Alignment) ui.Element {
	al := s.Start
	if len(align) > 0 {
		al = align[0]
	}
	return ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(al), s.Align(s.Center), s.Padding(8, 0)).Children(func() {
		ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	})
}

// TableCell renders a flexible table cell aligned to Start by default.
func TableCell(content func(), align ...s.Alignment) ui.Element {
	al := s.Start
	if len(align) > 0 {
		al = align[0]
	}
	return ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(al), s.Align(s.Center), s.Padding(8, 0)).Children(content)
}
