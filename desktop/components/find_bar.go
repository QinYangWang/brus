package components

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type FindBarProps struct {
	Query       *ui.Signal[string]
	Label       string
	Placeholder string
	PrevLabel   string
	NextLabel   string
	CloseLabel  string
	CountText   func() string
	HasMatches  func() bool
	OnNext      func()
	OnPrev      func()
	OnClose     func()
}

func FindBar(p FindBarProps) {
	if p.Query == nil {
		return
	}
	hasMatches := func() bool { return p.HasMatches != nil && p.HasMatches() }
	ui.Row().Style(
		s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8),
		s.Padding(8, 20),
		s.Background(theme.Colors.Card),
		s.BorderWidth(1), s.BorderColor(theme.Colors.BorderSubtle),
	).Children(func() {
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(460)).Children(func() {
			in := field.Input(p.Query, p.Label, field.InputProps{Placeholder: p.Placeholder, Size: field.InputMD, Icon: lucide.Search})
			in.OnTextKey(func(k ui.TextKey) bool {
				switch k.Key {
				case ui.KeyEnter:
					if k.Mods&ui.Shift != 0 {
						if p.OnPrev != nil {
							p.OnPrev()
						}
					} else if p.OnNext != nil {
						p.OnNext()
					}
					return true
				case ui.KeyEscape:
					if p.OnClose != nil {
						p.OnClose()
					}
					return true
				}
				return false
			})
			in.AutoFocus()
		})
		if p.CountText != nil {
			display.Text(p.CountText).Role(ui.RoleStatus).Style(s.FontSize(12), s.MinWidth(42), s.NoWrap(true), s.TextColor(s.Palette.TextMuted))
		}
		action.IconButton(lucide.ChevronUp, p.PrevLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: p.PrevLabel}).Disabled(func() bool { return !hasMatches() }).OnClick(func() {
			if p.OnPrev != nil {
				p.OnPrev()
			}
		})
		action.IconButton(lucide.ChevronDown, p.NextLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: p.NextLabel}).Disabled(func() bool { return !hasMatches() }).OnClick(func() {
			if p.OnNext != nil {
				p.OnNext()
			}
		})
		action.IconButton(lucide.Close, p.CloseLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: p.CloseLabel}).OnClick(func() {
			if p.OnClose != nil {
				p.OnClose()
			}
		})
	})
}
