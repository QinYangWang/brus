// Package code provides framed code viewers with headers, line numbers,
// highlighted lines, scrolling bodies, and copy controls.
package code

import (
	"slices"
	"strconv"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CodeBlockProps configures CodeBlock.
type CodeBlockProps struct {
	Filename        string
	Language        string
	Icon            *ui.SVG
	HighlightLines  []int // 1-indexed line numbers to emphasize
	MaxHeight       float32
	ShowLineNumbers bool
	OnCopy          func(string)
}

// CodeBlock renders a framed code viewer with optional file header, copy button,
// line-number gutter, highlighted lines, and scrollable body.
func CodeBlock(source string, props ...CodeBlockProps) ui.Element {
	var p CodeBlockProps
	if len(props) > 0 {
		p = props[0]
	}
	lines := strings.Split(source, "\n")
	card := layout.Card().Style(s.Overflow(s.Clip))
	card.Children(func() {
		if p.Filename != "" || p.Language != "" || p.OnCopy != nil {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Height(36),
				s.Padding(0, 10, 0, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Background(theme.Colors.Card),
			).Children(func() {
				ic := p.Icon
				if ic == nil && p.Filename != "" {
					ic = lucide.FileText
				}
				if ic != nil {
					ui.Icon(ic).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				}
				title := p.Filename
				if title == "" {
					title = p.Language
				}
				if title != "" {
					ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
				} else {
					ui.Spacer()
				}
				if p.Filename != "" && p.Language != "" {
					display.Badge(p.Language, display.BadgeProps{Size: display.BadgeSM, Variant: display.BadgeTransparent})
				}
				if p.OnCopy != nil {
					action.CopyButton(source, action.CopyButtonProps{OnCopy: p.OnCopy})
				}
			})
			layout.Divider()
		}
		body := func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 0)).Children(func() {
				for idx, line := range lines {
					lineNo := idx + 1
					highlighted := slices.Contains(p.HighlightLines, lineNo)
					bg, bar := s.Transparent, s.Transparent
					if highlighted {
						bg = theme.Colors.BrandSubtle
						bar = theme.Colors.BrandSolid
					}
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(1, 12, 1, 10),
						s.Gap(12),
						s.Background(bg),
						s.BorderColor(bar),
						s.BorderWidth(s.Pad(0, 0, 0, 2).Logical()),
					).Children(func() {
						if p.ShowLineNumbers {
							ui.Text(strconv.Itoa(lineNo)).Style(
								s.Width(28),
								s.NoShrink(true),
								s.FontSize(12),
								s.Font(theme.FontMono),
								s.TextColor(theme.Colors.ForegroundTertiary),
							)
						}
						if line == "" {
							line = " "
						}
						ui.Text(line).Selectable().Style(
							s.FontSize(12.5),
							s.Font(theme.FontMono),
							s.TextColor(s.Palette.Text),
							s.Grow(1),
							s.MinWidth(0),
						)
					})
				}
			})
		}
		if p.MaxHeight > 0 {
			layout.ScrollAreaMax(p.MaxHeight).Children(body)
		} else {
			body()
		}
	})
	return card
}
