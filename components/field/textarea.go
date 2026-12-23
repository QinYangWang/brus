package field

import (
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TextareaProps configures Textarea.
type TextareaProps struct {
	Variant     InputVariant
	Size        InputSize
	Placeholder string
	Invalid     bool
	Disabled    bool
	MinLines    int
	MaxLines    int
}

// Textarea renders a multi-line auto-growing text area.
func Textarea(value *ui.Signal[string], label string, props ...TextareaProps) *ui.TextAreaElement {
	p := TextareaProps{MinLines: 3, MaxLines: 8}
	if len(props) > 0 {
		p = props[0]
		if p.MinLines <= 0 {
			p.MinLines = 3
		}
		if p.MaxLines <= 0 {
			p.MaxLines = max(8, p.MinLines)
		}
	}
	_, fs, px, _, radius := inputMetrics(p.Size)
	var border s.Attr
	if p.Variant == InputGhost {
		border = s.Of(
			s.Background(s.Transparent),
			s.Hover(s.Background(theme.Colors.Component)),
			s.Focused(s.Background(theme.Colors.Component), s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
		)
		if p.Invalid {
			border = s.Of(border, s.BorderWidth(1), s.BorderColor(theme.Colors.DangerBorder))
		}
	} else {
		col := theme.Colors.BorderStrong
		if p.Invalid {
			col = theme.Colors.DangerBorder
		}
		border = s.Of(
			s.Background(theme.Colors.ComponentOnContainerStrong),
			s.BorderWidth(1),
			s.BorderColor(col),
			theme.ShadowDefault,
			s.Focused(s.BorderColor(s.Palette.Focus)),
		)
	}
	ta := ui.TextAreaBase(value).Placeholder(p.Placeholder).Lines(p.MinLines, p.MaxLines)
	ta.Label(label).Disabled(p.Disabled).Style(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Padding(8, px),
		s.FontSize(fs),
		s.Radius(radius),
		border,
	)
	return ta
}
