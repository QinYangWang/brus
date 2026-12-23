package display

import (
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Text renders a plain UI text element.
func Text[V ui.StringValue](value V) ui.Element { return ui.Text(value) }

// Textf renders a formatted UI text element.
func Textf(format string, args ...any) ui.Element { return ui.Textf(format, args...) }

// TextMuted renders secondary caption-sized muted text.
func TextMuted[V ui.StringValue](value V) ui.Element {
	return Text(value).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
}

// HeadingSize selects one of six heading scales.
type HeadingSize int

const (
	Heading6 HeadingSize = iota // 20px / 24px (default)
	Heading1                    // 56px / 56px
	Heading2                    // 44px / 56px
	Heading3                    // 36px / 44px
	Heading4                    // 28px / 36px
	Heading5                    // 24px / 32px
)

// HeadingProps configures Heading.
type HeadingProps struct {
	Size   HeadingSize
	Weight s.Weight
}

// Heading renders a display or section heading.
func Heading(text string, props ...HeadingProps) ui.Element {
	var p HeadingProps
	if len(props) > 0 {
		p = props[0]
	}
	w := p.Weight
	if w == 0 {
		w = s.Semibold
	}
	var fs, lh float32
	switch p.Size {
	case Heading1:
		fs, lh = 56, 56
	case Heading2:
		fs, lh = 44, 56
	case Heading3:
		fs, lh = 36, 44
	case Heading4:
		fs, lh = 28, 36
	case Heading5:
		fs, lh = 24, 32
	default:
		fs, lh = 20, 24
	}
	return ui.Text(text).Style(
		s.FontSize(fs),
		s.FixedLineHeight(lh),
		s.FontWeight(w),
		s.LetterSpacing(-0.01*fs),
		s.TextColor(s.Palette.Text),
	)
}

// TextSize selects body text scale.
type TextSize int

const (
	TextBase TextSize = iota // 15px / 24px (default)
	TextLG                   // 18px / 24px
	TextSM                   // 13px / 20px
)

// BodyTextProps configures BodyText.
type BodyTextProps struct {
	Size   TextSize
	Weight s.Weight
	Color  s.Color
}

// BodyText renders body copy with explicit size and weight tokens.
func BodyText(text string, props ...BodyTextProps) ui.Element {
	var p BodyTextProps
	if len(props) > 0 {
		p = props[0]
	}
	w := p.Weight
	if w == 0 {
		w = s.Regular
	}
	col := p.Color
	if !col.IsSet() {
		col = theme.Colors.ForegroundParagraph
	}
	var fs, lh float32
	switch p.Size {
	case TextLG:
		fs, lh = 18, 24
	case TextSM:
		fs, lh = 13, 20
	default:
		fs, lh = 15, 24
	}
	return ui.Text(text).Style(
		s.FontSize(fs),
		s.FixedLineHeight(lh),
		s.FontWeight(w),
		s.TextColor(col),
	)
}

// CaptionSize selects caption scale.
type CaptionSize int

const (
	CaptionBase CaptionSize = iota // 11px / 16px (default)
	CaptionLG                      // 12px / 16px
	CaptionSM                      // 10px / 16px
	CaptionXS                      // 8px / 12px
)

// CaptionProps configures Caption.
type CaptionProps struct {
	Size      CaptionSize
	Weight    s.Weight
	Uppercase bool
	Compact   bool
}

// Caption renders a subtle metadata or sidebar group label.
func Caption(title string, props ...CaptionProps) ui.Element {
	var p CaptionProps
	if len(props) > 0 {
		p = props[0]
	}
	w := p.Weight
	if w == 0 {
		w = s.Medium
	}
	var fs, lh float32
	switch p.Size {
	case CaptionLG:
		fs, lh = 12, 16
	case CaptionSM:
		fs, lh = 10, 16
	case CaptionXS:
		fs, lh = 8, 12
	default:
		fs, lh = 11, 16
	}
	attrs := s.Of(
		s.FontSize(fs),
		s.FixedLineHeight(lh),
		s.FontWeight(w),
		s.TextColor(s.Palette.TextMuted),
	)
	if !p.Compact {
		attrs = s.Of(attrs, s.Margin(12, 0, 4, 8))
	}
	if p.Uppercase {
		attrs = s.Of(attrs, s.LetterSpacing(0.05*fs))
	}
	return ui.Text(title).Style(attrs)
}

// CodeSize selects inline code size.
type CodeSize int

const (
	CodeBase CodeSize = iota // 13px
	CodeSM                   // 12px
	CodeXS                   // 11px
)

// CodeColor selects inline code foreground tone.
type CodeColor int

const (
	CodeSecondary CodeColor = iota
	CodeTertiary
	CodeBrand
	CodeDanger
)

// InlineCodeProps configures InlineCode.
type InlineCodeProps struct {
	Size  CodeSize
	Color CodeColor
}

// InlineCode renders an inline monospace code span.
func InlineCode(code string, props ...InlineCodeProps) ui.Element {
	var p InlineCodeProps
	if len(props) > 0 {
		p = props[0]
	}
	var fs, px, py float32
	switch p.Size {
	case CodeSM:
		fs, px, py = 12, 5, 1
	case CodeXS:
		fs, px, py = 11, 4, 1
	default:
		fs, px, py = 13, 6, 2
	}
	fg := theme.Colors.ForegroundSecondary
	switch p.Color {
	case CodeTertiary:
		fg = theme.Colors.ForegroundTertiary
	case CodeBrand:
		fg = theme.Colors.ForegroundBrand
	case CodeDanger:
		fg = theme.Colors.ForegroundDanger
	}
	return ui.Text(code).Selectable().Style(
		s.FontSize(fs),
		s.Font(theme.FontMono),
		s.TextColor(fg),
		s.Background(theme.Colors.Component),
		s.BorderWidth(1),
		s.BorderColor(theme.Colors.BorderSubtle),
		s.Radius(theme.RadiusSM),
		s.Padding(py, px),
	)
}

// LabelProps configures Label.
type LabelProps struct {
	Required bool
	Hint     string
}

// Label renders a form field label with optional required marker or hint.
func Label(text string, props ...LabelProps) ui.Element {
	var p LabelProps
	if len(props) > 0 {
		p = props[0]
	}
	return ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.Text(text).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
		if p.Required {
			ui.Text("*").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Colors.ForegroundDanger))
		}
		if p.Hint != "" {
			ui.Text(p.Hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	})
}
