# Brus Desktop UI 开发约定

## 1. 原生组件优先原则

修改或新增任何桌面页面前，先查阅 [`components/README.md`](../components/README.md) 及 `components/` 下对应子包，直接组合公共组件库 `github.com/QinYangWang/brus/components/*`，避免手写底层 `ui.*` 控件或重复造轮子。

## 2. 参考截图规则

当用户提供参考截图或外部应用截图时：

- 只对齐**信息架构、分组层级和交互流程**。
- **不要**逐像素复刻参考图的按钮、胶囊标签页、搜索框、卡片样式或独立色值。
- 所有视觉控件与颜色统一改用 Brus 自己的 `components/*` 组件以及 `theme.Colors` / `s.Palette` / `theme.Radius*` 令牌，确保浅色/深色主题一致性。

## 3. 常用场景 → 原生组件速查表

| 场景 | 优先使用的组件 |
| --- | --- |
| 设置页框架 | `layout.SettingsPage`、`layout.SettingsSection`、`layout.SettingsGroup`、`layout.SettingsDivider`、`layout.SettingsRow`、`layout.SettingsItem`、`layout.IconTile`、`layout.EmptyState` |
| 卡片与滚动 | `layout.Card`、`layout.CardSection`、`layout.Divider`、`layout.ScrollArea` / `layout.ScrollAreaMax` |
| 标签页与导航 | `nav.Tabs`、`nav.Breadcrumb`、`nav.WorkspaceTab` |
| 输入与筛选 | `field.SearchInput`、`field.Input`、`field.PasswordInput`、`field.Textarea`、`field.Select` / `field.SelectIndex` / `field.SelectRich` |
| 按钮与分段切换 | `action.Button`、`action.IconButton`、`action.RowButton`、`action.CopyButton`、`action.SegmentedControl` |
| 开关与选择 | `choice.Switch` / `choice.SwitchLabeled`、`choice.Checkbox`、`choice.RadioGroup`、`choice.Slider` |
| 文本、图标、徽章、折叠 | `display.Heading`、`display.Text` / `display.TextMuted` / `display.Caption`、`display.Badge` / `display.StatusBadge` / `display.IconBadge`、`display.Icon` / `display.IconMuted`（图标来自 `components/lucide`）、`display.Collapsible`、`display.Accordion`、`display.Avatar` |
| 弹窗、菜单、提示 | `feedback.Dialog`、`feedback.Drawer`、`feedback.Alert`、`feedback.Spinner`、`feedback.ShowToast`、`overlay.Popover`、`overlay.MenuButton`、`overlay.ContextMenu`、`overlay.StyleMenu`、`overlay.Tooltip`、`overlay.CommandDialog` |

## 4. 目录边界

- `desktop/*.go`：只负责页面装配与状态绑定，禁止直接调用底层 `ui.*` 控件构造器、`style.Radius` 或硬编码颜色（`s.Hex` / `s.RGB` / `s.RGBA` / `s.LightDark` / `style.*`），由 `desktop/components_boundary_test.go` 中的 `TestControlsBelongToComponents` 强制校验。
- `desktop/components/`：仅存放 Brus 领域复合视图（会话轨迹、Composer、模型选择器、Summary 账本、子代理栏、终端壳）。严禁在其中重复实现通用控件或写死十六进制/RGB 颜色（`TestDesktopComponentsReusePublicPrimitives` 强制校验；`terminal.go` 与 `avatar_studio.go` 为显式豁免）。如果确实缺少某个通用控件，应先补到 `components/*` 再复用。

## 5. 验证命令

修改 UI 后执行：

```sh
gofmt -w .
go test ./desktop/...
make test race build
```
