# MyGo Native Desktop UI

Built with `github.com/egoist/mygo v1.0.0-beta.15`'s retained-mode Signal engine (`ui.View`, `ui.NewSignal`, `ui.Dynamic`, `ui.DynamicOn`, `ui.Show`, `ui.List`, `ui.ScrollState`, `style`, `markdown.View` / `markdown.Stream`, and `ui.Shortcut`). Message lists use `FollowEnd()`. `App.WhenReady` opens the native window; network and storage calls run on background goroutines and marshal state changes back onto the UI thread via `Window.Update` and `syncState()`. Switching sessions cancels the prior watch subscription and guards callbacks with a selection epoch.

`ui.NewTester` validates layouts, light/dark themes, and locales with software rendering. Verify native window chrome, IME input, and GPU rendering on target platforms before release.

## Layout & Navigation

The window uses native title bar buttons and a draggable toolbar. `layout.SidebarShell` (from `github.com/QinYangWang/brus/components/layout`) stretches the sidebar from `y=0` to the bottom with a full-height 1px divider. The sidebar header places **Search** and **Collapse sidebar** icons on the right; when collapsed, the expand icon appears beside the traffic lights. The sidebar contains **New chat**, a collapsible **Projects** tree grouping conversations directly under each project (without leading message icons), and the bottom-left settings button. Hovering the **Projects** header reveals **Create project (`+`)**, opening a dialog with project name, server selector, and folder chooser/path input backed by `WorkspacesClient.AddWorkspace`. Running conversations show a trailing spinner that swaps on hover to **Archive** and **More** (Rename, Pin/Unpin, Copy Name/ID/Project, Fork, Stop, Archive, Delete). The content toolbar displays the active session title tab on the left (text only, no leading icon) and only **Summary** and **Right sidebar** toggle icons on the right (mutually exclusive). History back/forward uses `Ctrl/Cmd+[` and `Ctrl/Cmd+]`. Pending file changes automatically open the **Changes** tab in the right sidebar for approval or rejection.

The right sidebar supports multiple tabs (each with an inline `×` close button), a `+` button to add a new tab, and a collapse button. Closing the last tab collapses the pane. Right-sidebar views include New tab, Changes (`editor.DiffView` / read-only `editor.View`), Run details, Output, and snapshot File viewer.

Conversation messages are grouped by run (`RunID`, `Status`, `Created`, `Finished` from the `run` table; no schema change required). The virtual list fills the chat pane down to the bottom edge. Its scrollbar is flush with the right edge of that pane. Each turn and the floating composer share a centered column up to 800 DIPs wide with 28 DIP side gutters. The last turn reserves the measured composer height plus its bottom margin and a 16 DIP gap. Wrapping text and adding attachments update this clearance without shortening the scroll track. Streaming updates replace list items while keeping the scroll container mounted. All UI icons use Lucide 24×24, 2px stroke SVG paths; provider and model icons embed `@lobehub/icons-static-svg` assets rendered by `components.ProviderBrandIcon`.

## Internationalization (i18n)

Brus Desktop uses `github.com/egoist/mygo/i18n` for BCP 47 normalization and CLDR locale matching, supporting **English (`en`)** and **Simplified Chinese (`zh-Hans`)**, plus a **System** mode that follows the OS locale.

- `RunTargets` registers supported languages with `mygo.App.SetLanguages("en", "zh-Hans")` and applies any saved override via `mygo.App.SetLocale`.
- Users can switch languages live in **Settings → General → Language**; the choice is persisted in `preferences.json` (`language` field, omitted when set to `system`).
- Internal navigation IDs (`projects`, `devices`, `providers`, `appearance`, `general`, `shortcuts`, dialog IDs, and side-tab IDs) are canonical with legacy Chinese compatibility helpers in `desktop/i18n.go`.
- In headless `ui.NewTester` runs without an explicit `SetLocale`, locale defaults to `zh-Hans` so existing Chinese UI tests remain intact; `desktop/i18n_test.go` verifies `en`, `zh-CN` → `zh-Hans`, `fr-FR` → `en` fallback, and live switching.

## Settings & Providers

General, Appearance, Shortcuts, Devices, Providers, and Projects share a centered scrollable card layout (`components/layout`, `desktop/settings.go`, `desktop/settings_pages.go`).

- **General**: Language selector, default model, reasoning effort, and file permissions. Only language, effort, appearance, and shortcut overrides persist in `<UserConfigDir>/brus/preferences.json` (`0600`). Model selection and file permissions reset on restart.
- **Appearance**: Default/Verbose tool trace expansion, Theme (System/Light/Dark), Contrast, Font, and Message size.
- **Shortcuts**: Searchable navigation bindings shared with live shortcut handlers. Recording pauses active shortcuts and rejects conflicts or reserved editing combos.
- **Devices & Providers**: Shows runtime status, workspaces, models, read-only flag, and server switcher. Provider cards call the optional `client.ProvidersClient` interface — the desktop never accesses external provider APIs directly or writes plaintext keys to disk. Model lists use the searchable multi-select `components.ModelDropdown` widget.

## Reusable Components

Brus ships a modular, standalone public MyGo UI component library under `github.com/QinYangWang/brus/components/...`. It depends only on the Go standard library and `github.com/egoist/mygo` (`style` + `ui`) so external MyGo apps can import individual packages directly. See [`components/README.md`](../../components/README.md) for the full catalog, and run `go run ./components/catalog` (`make catalog`) to explore the interactive showcase app.

- **Categorized Packages**: Layered as an acyclic graph: `theme` and `lucide` → `display` → `feedback` → `action` → `{choice, field, nav, layout}` → `{overlay, code}` → `catalog`.
- **Design Tokens & Theme Switching (`components/theme`)**: Light/Dark/System palettes built on Radix Gray + semantic Blue/Green/Orange/Tomato/Iris scales, allocated once at package init via `style.LightDark`. Includes `RadiusXS` (2) → `Radius5XL` (24) and `RadiusFull`, font tokens (`FontSans`, `FontMono`, `FontSerif`), shared elevation styles (`ShadowBorder`, `ShadowDefault`, `ShadowLarge`, `ShadowExtraLarge`), and `FocusRing`. `Apply` / `ApplyCustom` register both palettes with `SetThemes(light, dark)` and call `SetTheme(nil)` in `System` mode so OS appearance changes apply live.
- **Desktop Composites (`desktop/components`)**: Keeps only Brus-specific views (`Conversation`, `PromptInput`, `ModelDropdown`, `ProviderBadge`, `ProviderPopover`, `ProviderBrandIcon`, and Markdown/Editor wrappers) composed on top of `components/*`.
- **Boundary Enforcement**: `desktop/components_boundary_test.go` ensures `desktop/*.go` pages never call raw `ui.*` widget constructors or `style.Radius` directly.

`TestReviewEndToEnd` runs the full MyGo view against both local embedded and remote HTTP/SSE backends using temporary SQLite databases.
