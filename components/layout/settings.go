package layout

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SettingsPage renders a centered scrollable settings page shell.
func SettingsPage(title string, content func()) {
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(646), s.Margin(0, s.AutoMargin, 0, s.AutoMargin), s.Padding(16, 20), s.Gap(12)).Children(func() {
			display.Heading(title, display.HeadingProps{Size: display.Heading6, Weight: s.Semibold})
			content()
		})
	})
}

// SettingsIntro renders muted introductory text beneath a settings page title.
func SettingsIntro(text string) {
	ui.Text(text).Style(s.Margin(-4, 0, 0, 0), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
}

// SettingsDivider emits a horizontal hairline unless first is true.
func SettingsDivider(first bool) {
	if !first {
		Divider()
	}
}

// SettingsSection groups related settings rows inside an elevated Card.
func SettingsSection(title string, content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Margin(14, 0, 0, 0)).Children(func() {
		ui.Text(title).Style(s.FontWeight(s.Semibold), s.FontSize(13.5), s.TextColor(s.Palette.Text))
		Card().Children(content)
	})
}

// SettingsRow lays out a labeled settings row with a right-aligned control.
func SettingsRow(first bool, title, description string, control func()) {
	SettingsDivider(first)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.MinHeight(46), s.Padding(8, 12)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
			if description != "" {
				ui.Text(description).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12.5))
			}
		})
		control()
	})
}

// SettingsItem renders a clickable row inside a SettingsSection.
func SettingsItem(first bool, icon *ui.SVG, title, actLabel, activeLabel string, active, disabled bool, run func()) {
	SettingsDivider(first)
	b := action.ButtonSlot(title, action.ButtonProps{Variant: action.Transparent, Size: action.SizeLG}).Key(title).Style(
		s.Width(s.Fill),
		s.Height(46),
		s.Padding(0, 12),
		s.Gap(10),
		s.Radius(0),
	).Disabled(disabled).Tooltip(title)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		if active {
			display.Badge(activeLabel, display.BadgeProps{Variant: display.BadgeDefault, Size: display.BadgeSM})
			return
		}
		ui.Text(actLabel).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
		ui.Icon(lucide.Next).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
	})
	b.OnClick(run)
}
