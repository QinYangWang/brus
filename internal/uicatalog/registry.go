package uicatalog

import (
	"slices"

	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type Demo struct {
	Slug     string
	Name     string
	Category string
	Summary  string
	Height   int
	Wide     bool
	API      []string
	Code     string
	Render   func()
}

var demos []Demo

func register(d Demo) {
	if d.Height <= 0 {
		d.Height = 340
	}
	demos = append(demos, d)
}

func All() []Demo {
	out := slices.Clone(demos)
	rank := map[string]int{}
	for i, c := range Categories() {
		rank[c] = i
	}
	slices.SortStableFunc(out, func(a, b Demo) int {
		return rank[a.Category] - rank[b.Category]
	})
	return out
}

func BySlug(slug string) (Demo, bool) {
	for _, d := range demos {
		if d.Slug == slug {
			return d, true
		}
	}
	return Demo{}, false
}

func Categories() []string {
	return []string{
		"General", "Data Entry", "Data Display", "Feedback",
		"Navigation", "Layout", "Composer", "Conversation",
		"Agent", "Brand",
	}
}

func Preview(render func(), wide bool) {
	theme.Apply(theme.System)
	ui.Column().Style(
		s.Width(s.Fill), s.MinHeight(s.Fill), s.Grow(1),
		s.Align(s.Center), s.Justify(s.Start),
		s.Padding(24, 28), s.Gap(14),
		s.Background(s.Palette.Background),
	).Children(func() {
		box := ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() { render() })
		if !wide {
			box.Style(s.MaxWidth(640))
		}
	})
}

func card(title string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		display.Caption(title, display.CaptionProps{Compact: true, Uppercase: true, Weight: s.Semibold})
		layout.Card(layout.CardProps{Surface: layout.CardContainer}).Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(body)
	})
}
