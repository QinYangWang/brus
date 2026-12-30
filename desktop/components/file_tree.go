package components

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
)

type FileTreeDirRowProps struct {
	AccessLabel string // full directory path (accessible button label)
	Label       string // visible folder name
	Indent      float32
	Collapsed   bool
	OnToggle    func()
}

func FileTreeDirRow(p FileTreeDirRowProps) {
	ic := lucide.ChevronDown
	if p.Collapsed {
		ic = lucide.ChevronRight
	}
	label := p.AccessLabel
	if label == "" {
		label = p.Label
	}
	btn := action.ButtonSlot(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(
		s.Width(s.Fill), s.Height(28), s.Padding(0, 10, 0, 10+float32(p.Indent)*14), s.Gap(5), s.Justify(s.Start), s.Align(s.Center),
		s.Radius(theme.RadiusMD), s.Background(s.Transparent), s.Hover(s.Background(theme.Colors.Card)),
	)
	btn.Children(func() {
		display.IconMuted(ic, 12)
		display.IconMuted(lucide.Folder, 14)
		display.Text(p.Label).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
	})
	if p.OnToggle != nil {
		btn.OnClick(p.OnToggle)
	}
}

type FileTreeRowProps struct {
	AccessLabel    string // full relative path (accessible button label)
	Label          string // visible file name
	Status         string // M, A, D, U, R, or "" for unchanged files
	Hint           string
	Added, Deleted int
	Indent         float32
	Selected       bool
	OnClick        func()
}

func FileTreeRow(p FileTreeRowProps) {
	label := p.AccessLabel
	if label == "" {
		label = p.Label
	}
	attrs := []s.Attr{
		s.Width(s.Fill), s.Height(28), s.Padding(0, 10, 0, 14+float32(p.Indent)*14), s.Gap(6), s.Justify(s.Start), s.Align(s.Center),
		s.Radius(theme.RadiusMD), s.Background(s.Transparent), s.Hover(s.Background(theme.Colors.Card)),
	}
	if p.Selected {
		attrs = append(attrs, s.Background(theme.Colors.Component))
	}
	btn := action.ButtonSlot(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(attrs...)
	btn.Children(func() {
		if p.Status != "" {
			col := s.Palette.Warning
			switch p.Status {
			case "A", "U":
				col = theme.Colors.PositiveSolid
			case "D":
				col = s.Palette.Danger
			case "M", "R":
				col = s.Palette.Warning
			}
			display.Text(p.Status).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(col), s.NoShrink(true), s.Width(12))
		} else {
			display.IconMuted(lucide.FileText, 14)
		}
		display.Text(p.Label).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		if p.Hint != "" {
			display.Text(p.Hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		if p.Added > 0 {
			display.Textf("+%d", p.Added).Style(s.FontSize(11), s.TextColor(s.Palette.Success), s.NoShrink(true))
		}
		if p.Deleted > 0 {
			display.Textf("−%d", p.Deleted).Style(s.FontSize(11), s.TextColor(s.Palette.Danger), s.NoShrink(true))
		}
	})
	if p.OnClick != nil {
		btn.OnClick(p.OnClick)
	}
}
