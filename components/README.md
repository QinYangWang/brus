# Brus UI Components (`components`)

A modular, standalone, zero-app-dependency MyGo UI component library organized into cohesive subpackages so any MyGo desktop application can import only the packages it needs.

Every library package under `github.com/QinYangWang/brus/components/...` depends only on the Go standard library, `github.com/egoist/mygo` (`style` and `ui`), and sibling `components` packages.

## Quick Start

```go
package main

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func view() {
	theme.Apply(theme.System)
	name := ui.NewSignal("")
	ui.Column().Style(s.Padding(20), s.Gap(12), s.Background(s.Palette.Surface)).Children(func() {
		display.Heading("Workspace settings", display.HeadingProps{Size: display.Heading5})
		display.Label("Workspace name", display.LabelProps{Required: true})
		field.Input(name, "Workspace name", field.InputProps{Placeholder: "Acme Inc."})
		action.Button("Save changes", action.ButtonProps{
			Variant: action.VariantPrimary,
			Size:    action.SizeLG,
		}).OnClick(func() {
			feedback.ShowToast(feedback.ToastSuccess, "Saved", name.Peek())
		})
	})
	feedback.ToastViewport()
}
```

## Interactive Catalog

Run the native showcase app to browse every package, state, and live `System | Light | Dark` theme switcher:

```sh
go run ./components/catalog
# or:
make catalog
```

## Theming & Design Tokens (`components/theme`)

- **Theme Modes**: `theme.System`, `theme.Light`, and `theme.Dark`.
  - `theme.Apply(mode)` registers both `LightTheme()` and `DarkTheme()` with `SetThemes(light, dark)` and calls `SetTheme(nil)` for `theme.System`, so `System` mode genuinely follows live OS appearance changes while `Light` and `Dark` lock the window to the chosen palette.
  - `theme.ApplyCustom(mode, customize)` lets host apps customize contrast, fonts, or metrics on both themes before applying.
  - `theme.Theme(mode, systemDark)` returns the concrete `*ui.Theme` for callers that need it directly.
  - `theme.SetTheme(mode)` is an alias for `theme.Apply(mode)`.
- **Adaptive Colors (`theme.Colors`)**: Neutral light/dark surfaces (`#f5f5f5` shell, `#ffffff` surface; `#0a0a0a` shell, `#121212` surface in dark mode) with `LightDark` semantic pairs allocated once at package init to stay well below MyGo's 224 `LightDark` pair limit.
- **Typography & Avatars**: Bundled `Inter Variable` (SIL OFL) is registered automatically and used as `FontSans`; `display.Avatar` falls back to deterministic Bayer-dither pixel art (`display.DitherAvatar`) instead of letter initials.
- **Scale & Typography**: `RadiusXS` (2) through `Radius5XL` (24) and `RadiusFull` (9999), `FontSans`, `FontMono`, `FontSerif`, and `WeightSemimedium`.
- **Elevation & Focus**: Shared package-level `ShadowBorder`, `ShadowDefault`, `ShadowLarge`, `ShadowExtraLarge`, and `FocusRing`.

## Package Catalog

Packages are layered with a strict acyclic dependency tree (`theme`, `lucide`, `phosphor` → `display` → `feedback` → `action` → `{choice, field, nav, layout}` → `{overlay, code}` → `catalog`).

| Package | Description | Key Exports |
| --- | --- | --- |
| `components/theme` | Tokens, palettes, shadows, focus ring, and window theme application | `LightTheme`, `DarkTheme`, `Theme`, `Apply`, `ApplyCustom`, `SetTheme`, `Colors`, `Radius*`, `Font*`, `Shadow*`, `FocusRing` |
| `components/lucide` | 24×24, 2px stroke Lucide icon builder and built-in icon set | `Icon`, 50+ icon definitions |
| `components/phosphor` | Phosphor regular-weight SVG icons (MIT) plus rounded-corner sidebar toggle icons | `Icon`, `Side`, `Details` (custom rounded SVGs) |
| `components/display` | Typography, media, badges, disclosure, tables, and skeletons | `Icon`, `IconMuted`, `Heading`, `BodyText`, `Text`, `Textf`, `TextMuted`, `Caption`, `InlineCode`, `Label`, `Avatar`, `AvatarGroup`, `Badge`, `StatusBadge`, `IconBadge`, `Kbd`, `KbdGroup`, `Accordion`, `AccordionItem`, `Collapsible`, `Table`, `TableHeader`, `TableBody`, `TableFooter`, `TableRow`, `TableHead`, `TableCell`, `Skeleton` |
| `components/feedback` | Inline feedback, progress indicators, overlays, and toasts | `Spinner`, `Alert`, `Progress`, `Dialog`, `Drawer`, `ShowToast`, `ToastViewport` |
| `components/action` | Buttons, copy action, and segmented controls | `Button`, `ButtonSlot`, `IconButton`, `RowButton`, `CopyButton`, `SegmentedControl`, `SegmentedControlControlled` |
| `components/choice` | Selection toggles, sliders, and emoji reactions | `Checkbox`, `CheckboxState`, `RadioGroup`, `RadioItem`, `Switch`, `SwitchLabeled`, `Slider`, `Reaction`, `ReactionGroup` |
| `components/field` | Text entry, OTP input, and dropdown selects | `Input`, `PasswordInput`, `SearchInput`, `AffixInput`, `InputOTP`, `Textarea`, `Select`, `SelectIndex`, `SelectRich` |
| `components/nav` | Breadcrumbs and tabs | `Breadcrumb`, `Tabs`, `TabTitle`, `WorkspaceTab` |
| `components/layout` | Surfaces, dividers, scrolling, app shell, and settings pages | `Card`, `CardSection`, `Divider`, `ScrollArea`, `ScrollAreaMax`, `ScrollAreaX`, `SidebarShell`, `Panel`, `ContentPanel`, `Toolbar`, `NavItem`, `SidebarList`, `EmptyState`, `SettingsPage`, `SettingsIntro`, `SettingsGroup`, `IconTile`, `Chip`, `StatusDot`, `SettingsDivider`, `SettingsSection`, `SettingsRow`, `SettingsItem` |
| `components/overlay` | Command palette, popovers, menus, and tooltips | `Command`, `CommandDialog`, `Popover`, `MenuButton`, `ContextMenu`, `MenuItem`, `StyleMenu`, `Tooltip` |
| `components/code` | Code block with copy button | `CodeBlock` |
| `components/catalog` | Standalone interactive MyGo showcase app | `go run ./components/catalog` |
