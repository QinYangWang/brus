package action

import (
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CopyButtonProps configures CopyButton.
type CopyButtonProps struct {
	Size          ButtonSize
	Tooltip       string
	CopiedTooltip string
	OnCopy        func(string)
}

// CopyButton renders a square icon button that swaps from Copy to Check when clicked.
func CopyButton(text string, props ...CopyButtonProps) ui.Element {
	var p CopyButtonProps
	if len(props) > 0 {
		p = props[0]
	}
	sz := p.Size
	if sz == 0 {
		sz = SizeIconSM
	}
	tip := p.Tooltip
	if tip == "" {
		tip = "Copy"
	}
	copiedTip := p.CopiedTooltip
	if copiedTip == "" {
		copiedTip = "Copied"
	}
	copied := ui.NewSignal(false)
	label := func() string {
		if copied.Get() {
			return copiedTip
		}
		return tip
	}
	b := ButtonSlot("", ButtonProps{Variant: Transparent, Size: sz}).Label(label).Tooltip(label)
	b.Children(func() {
		ui.DynamicOn(copied.Get, func(ok bool) {
			if ok {
				ui.Icon(lucide.Check).Style(s.Width(13), s.Height(13), s.TextColor(theme.Colors.ForegroundPositive))
			} else {
				ui.Icon(lucide.Copy).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
	b.OnClick(func() {
		copied.Set(true)
		if p.OnCopy != nil {
			p.OnCopy(text)
		}
	})
	return b
}
