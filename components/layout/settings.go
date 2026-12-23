package layout

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/phosphor"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SettingsPage renders a centered scrollable settings page shell.
func SettingsPage(title string, content func()) {
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(720), s.Margin(0, s.AutoMargin, 0, s.AutoMargin), s.Padding(24, 28, 40), s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.FontSize(22), s.FixedLineHeight(28), s.FontWeight(s.Semibold), s.LetterSpacing(-0.3), s.Margin(0, 0, 2, 0))
			content()
		})
	})
}

// SettingsIntro renders muted introductory text beneath a settings page title.
func SettingsIntro(text string) {
	ui.Text(text).Style(s.Margin(2, 0, 6, 0), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
}

// SettingsGroup renders a borderless tonal card that groups settings rows.
func SettingsGroup(content func()) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Background(theme.Colors.Card),
		s.Radius(theme.Radius2XL),
		s.Overflow(s.Clip),
	).Children(content)
}

// IconTile renders a small raised square icon container on tonal cards.
func IconTile(icon *ui.SVG, size, iconSize float32) ui.Element {
	return ui.Box().Style(
		s.Width(size),
		s.Height(size),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(theme.RadiusLG),
		s.Background(theme.Colors.ComponentOnContainerStrong),
		theme.ShadowDefault,
	).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(s.Palette.Text))
		}
	})
}

// StatusDot renders a small round status indicator dot.
func StatusDot(color s.Color) ui.Element {
	return ui.Box().Style(s.Width(7), s.Height(7), s.NoShrink(true), s.Radius(theme.RadiusFull), s.Background(color))
}

// ChipButton renders a clickable chip matching Chip's finish.
func ChipButton(label string, onClick func()) ui.Element {
	b := action.ButtonSlot(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(
		s.Height(26),
		s.Padding(0, 9),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(theme.RadiusMD),
		s.Background(theme.Colors.ComponentOnContainerStrong),
		s.Hover(s.Background(theme.Colors.ComponentOnContainerStrongHv)),
		theme.ShadowDefault,
	)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoShrink(true))
	})
	b.OnClick(onClick)
	return b
}

// Chip renders a borderless tonal tag for workspace or model names.
func Chip(label string, icon *ui.SVG) ui.Element {
	return ui.Row().Style(
		s.Height(26),
		s.Padding(0, 9),
		s.Gap(6),
		s.Align(s.Center),
		s.Radius(theme.RadiusMD),
		s.Background(theme.Colors.ComponentOnContainerStrong),
		theme.ShadowDefault,
	).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
	})
}

// SettingsDivider emits a subtle half-pixel hairline unless first is true.
func SettingsDivider(first bool) {
	if !first {
		Divider(DividerProps{Size: DividerA, Tone: DividerSubtle})
	}
}

// SettingsSection groups related settings rows inside a flat tonal card.
func SettingsSection(title string, content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Margin(14, 0, 0, 0)).Children(func() {
		ui.Text(title).Style(s.FontWeight(s.Semibold), s.FontSize(13.5), s.TextColor(s.Palette.Text))
		SettingsGroup(content)
	})
}

// SettingsRow lays out a labeled settings row with a right-aligned control.
func SettingsRow(first bool, title, description string, control func()) {
	SettingsDivider(first)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.MinHeight(48), s.Padding(10, 14)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
			if description != "" {
				ui.Text(description).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
			}
		})
		control()
	})
}

// SettingsItem renders a clickable row inside a settings group.
func SettingsItem(first bool, icon *ui.SVG, title, actLabel, activeLabel string, active, disabled bool, run func()) {
	SettingsDivider(first)
	b := action.ButtonSlot(title, action.ButtonProps{Variant: action.Transparent, Size: action.SizeLG}).Key(title).Style(
		s.Width(s.Fill),
		s.Height(48),
		s.Padding(0, 14),
		s.Gap(10),
		s.Radius(0),
	).Disabled(disabled).Tooltip(title)
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		if active {
			display.Badge(activeLabel, display.BadgeProps{Variant: display.BadgeDefault, Size: display.BadgeSM})
			return
		}
		if actLabel != "" {
			ui.Text(actLabel).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		ui.Icon(phosphor.CaretRight).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
	})
	b.OnClick(run)
}
