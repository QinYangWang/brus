# 子代理与摘要参考 OpenCode 桌面端重设计 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在保留右侧停靠摘要面板的前提下，把 Brus 的子代理时间线显示、运行中胶囊、子会话底部状态栏与摘要内部视觉改为参考 OpenCode 桌面端的设计。

**Architecture:** 在 `durable.Task` 上通过纯 SQL 派生字段暴露 `CallID` 与子会话最新 run 起止时间（不改 schema）；在 `desktop/subagent.go` 做纯数据映射/状态与耗时格式化；所有新可视组件（事件行、胶囊+Popover、底部状态栏、紧凑摘要行）集中在 `desktop/components/subagent.go` 与 `desktop/components/summary.go`；页面层 `trace.go` / `conversation.go` / `summary.go` 只组装 props 与回调并接入 i18n 和快捷键。

**Tech Stack:** Go 1.27、MyGo Native UI (`ui`, `style`, `ui.PopoverBase`, `ui.Shortcut`, `ui.NewTester`)、SQLite (`database/sql`)、项目内 `components/*`（`action`, `display`, `feedback`, `layout`, `lucide`, `theme`）与 `desktop/components`。

**Spec:** `docs/superpowers/specs/2026-12-24-subagent-summary-opencode-design.md`

## Global Constraints

- 不执行 `git add` / `git commit`：工作区已有大量用户未提交改动，且设计稿与计划均保持未提交状态；所有改动用局部 `edit` 精准修改，绝不整文件覆盖用户已有文件或回退无关改动。
- 不改数据库 schema、不升存储版本、不新增迁移；桌面端只通过 `client` 接口拿数据，不直接访问数据库。
- `desktop/*.go`（非 `_test.go`）禁止调用 `ui.Icon`、`ui.Text`、`ui.Textf`、`ui.PopoverBase`、`s.Radius` 等底层构造函数（`desktop/components_boundary_test.go` 强制检查）；这些调用只能出现在 `desktop/components/` 下。
- 中英文 i18n 同步添加/修改（`desktop/i18n.go` 中文 map 与英文 map），颜色只用 `s.Palette.*` / `theme.Colors.*`，圆角用 `theme.Radius*`，图标用 `components/lucide`。
- 不记录令牌、环境变量或模型凭据；不引入外部新依赖。
- 每个 Task 完成后运行对应包的 `go test` 与 `gofmt`；最后跑 `go test ./...`、`go vet ./...`、`CGO_ENABLED=0 go build ./...`（或 Makefile build 等价命令）以及可行的 race 测试，不执行 git commit。

## Review Focus

1. **非 JSON / 空 `task.input` 导致 `json_extract` 报错**：`model` 任务的 `input` 是空字符串 `""`，SQLite `json_extract('', ...)` 会直接报错导致快照加载失败；SQL 必须加 `json_valid(t.input)` 保护（Task 1 测试覆盖 `model` 任务）。
2. **同一轮多个并行 `delegate` 调用串号**：标题前缀可能相同，必须用 `CallID == call.ID` 精确匹配子会话，禁止退化为按顺序或同标题误配（Task 2 测试覆盖两个相似 prompt 的 delegate）。
3. **子会话不在 `a.sessions` 缓存里**：分页未加载或列表尚未刷新时，`sessionByID` 返回空结构；必须回退到 task/output 推断状态、显示标题且不崩溃、不打开空 session ID（Task 2 测试覆盖）。
4. **`Esc` 快捷键冲突**：胶囊弹层打开时按 `Esc` 只能关闭弹层、不能同时跳回父会话；快捷键录制中也不能触发返回（Task 4 测试覆盖弹层打开时按 Esc 与 `a.recording != ""`）。
5. **Summary 空/多子代理与重复任务**：0 个子代理时隐藏整个子代理区块（不显示 `暂无子会话`）；`task.Child != ""` 的 delegate 任务不再出现在 Tasks 里；超过 6 个子代理时默认只显示 6 个并提供展开剩余开关（Task 5 测试覆盖）。

---

### Task 1: `durable.Task` 派生字段（`CallID`、`Created`、`Finished`）

**Files:**
- Modify: `durable/flow.go`（`Task` struct 第 56–60 行、`Snapshot.details` 第 315–327 行）
- Test: `durable/task_meta_test.go`（新建）

**Interfaces:**
- Produces: `durable.Task` 新增字段 `CallID string `json:",omitempty"``、`Created int64 `json:",omitempty"``、`Finished int64 `json:",omitempty"``。后续桌面任务通过 `task.CallID`、`task.Created`、`task.Finished` 读取（`Finished == 0` 表示子会话仍在运行或未结束）。

- [ ] **Step 1: 写失败测试 `durable/task_meta_test.go`**

测试名 `TestSnapshotDelegateTaskMeta`。使用现有测试 helper 起一个临时库 runtime（参考 `durable/flow_test.go` 顶部写法：`New`/`Open` 与 `Engine.Tools["delegate"] = tools.Delegate()`，先读 `durable/flow_test.go` 第 1–45 行确认构造函数名）。提交包含 `delegate read demo` 的 prompt 后等待子会话进入 completed，获取父会话 `Snapshot(ctx, parentID)`（用包里已有的 snapshot 读取函数/方法，与 `flow_test.go` 一致），断言：
- 找到 `Child != ""` 的 task：`CallID != ""` 且等于父会话 entries 中 `delegate` 调用的 `ai.Call.ID`；`Created > 0` 且 `Finished >= Created`。
- 同一 `Snapshot.Tasks` 里的 `model` 任务（`input == ""`）存在且 `CallID == ""`、`Created == 0`，`Snapshot` 查询整体无 SQL 错误（验证 `json_valid` 保护）。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./durable -run TestSnapshotDelegateTaskMeta -count=1 -v`
Expected: 编译失败，提示 `Task` 没有 `CallID` 字段。

- [ ] **Step 3: 实现 `Task` 字段与 `Snapshot.details` 查询**

`durable/flow.go` 的 `Task` 增加：
```go
CallID          string `json:",omitempty"`
Created         int64  `json:",omitempty"`
Finished        int64  `json:",omitempty"`
```
`Snapshot.details` 的 SELECT 在原有 8 列后追加 3 列（`UNION ALL` 下半部分对应补 `'',0,0`）：
```sql
CASE WHEN t.kind='tool' AND json_valid(t.input) THEN coalesce(json_extract(t.input,'$.id'),'') ELSE '' END,
CASE WHEN c.session IS NOT NULL THEN coalesce((SELECT r.created FROM run r WHERE r.session=c.session ORDER BY r.rowid DESC LIMIT 1),0) ELSE 0 END,
CASE WHEN c.session IS NOT NULL THEN coalesce((SELECT r.finished FROM run r WHERE r.session=c.session ORDER BY r.rowid DESC LIMIT 1),0) ELSE 0 END
```
`rows.Scan` 末尾追加 `&a.CallID, &a.Created, &a.Finished`。注意 SQL 字符串里 `UNION ALL` 两侧列数必须都是 11 列。

- [ ] **Step 4: 运行测试确认通过并跑 durable 回归**

Run: `gofmt -w durable/flow.go durable/task_meta_test.go && go test ./durable -count=1`
Expected: PASS（含现有存储与重启测试）。

---

### Task 2: 子代理纯逻辑映射与格式化（`desktop/subagent.go`）

**Files:**
- Create: `desktop/subagent.go`
- Test: `desktop/subagent_test.go`（新建）

**Interfaces:**
- Consumes: `durable.Task{CallID, Child, Created, Finished, State}`（Task 1）、`durable.Session{ID, Title, Status, Model, Parent}`、`ai.Call`、`durable.Entry`。
- Produces（Task 4、5 调用）：
  - `type subagentState int`；常量 `subStateRunning, subStateWaiting, subStateDone, subStateFailed, subStateStopped`。
  - `type subagentItem struct { ChildID, Title, FullPrompt, StatusLabel, Elapsed string; State subagentState; CanOpen bool }`
  - `subagentPromptTitle(prompt string, maxRunes int) string`：取首个非空行、去首尾空白，超 `maxRunes` 截断加 `…`。
  - `cleanChildSessionTitle(title string) string`：去掉前缀 `"Child · "` 后返回 `subagentPromptTitle(..., 72)`。
  - `formatSubagentElapsed(created, finished int64, now time.Time) string`：与 OpenCode `elapsed` 对齐（`<60s` -> `Ns`；`<1h` -> `Xm YYs`；否则 `Xh YYm`；`created<=0` 返回 `""`；`finished<=created` 且 `finished!=0` 返回 `0s`；运行中用 `now.Unix()-created` 且最小 0）。
  - `(a *app) delegateSubagentItem(call ai.Call, turn turnTrace, now time.Time) subagentItem`：解析 `call.Function.Arguments` 的 `prompt`；用 `a.snap.Tasks` 中 `t.Child != "" && t.CallID == call.ID` 找子会话与起止时间；找不到 CallID 匹配时（旧分页历史）按 `prompt` 非空前缀匹配 `sess.Parent == a.snap.Session.ID` 的子会话标题（`Child · ` + 前 30 rune）；再找不到则从 `turn.Outputs[call.ID]` 推断完成/失败。`CanOpen = childID != ""`，`Elapsed` 用 `formatSubagentElapsed`。
  - `(a *app) runningSubagentItems(now time.Time) []subagentItem`：遍历 `a.sessions` 中 `Parent == a.snap.Session.ID && (Status == "running" || Status == "children")` 的子会话，生成胶囊列表项（`Elapsed` 若无子 run 时间可用空字符串）。
  - `(a *app) subagentSummaryItem(child durable.Session, now time.Time) subagentItem`：供 Summary 区块复用，标题用 `cleanChildSessionTitle(child.Title)`，耗时优先从匹配当前会话的 child task 取 `Created/Finished`，取不到则用 child run 对应 entries（仅当前打开会话）或留空。

- [ ] **Step 1: 写失败测试 `desktop/subagent_test.go`**

包含以下子测试：
1. `subagentPromptTitle("  \n 修复 client 重试抖动\n第二行忽略", 72)` == `"修复 client 重试抖动"`；长字符串按 rune 截断且后缀 `…`（中文不断裂）。
2. `cleanChildSessionTitle("Child · 检查重试逻辑")` == `"检查重试逻辑"`。
3. `formatSubagentElapsed`：`created=1000, finished=1012` -> `"12s"`；`created=1000, finished=1065` -> `"1m 05s"`；`created=0` -> `""`；`finished=0` 且 `now=1000+75` -> `"1m 15s"`。
4. 两个并行 delegate：`a.snap.Tasks` 有 `{CallID:"c1", Child:"ch1", Created:1000, Finished:1012}`、`{CallID:"c2", Child:"ch2", Created:1000, Finished:0}`，`a.sessions` 有 `{ID:"ch1", Parent:"p", Title:"Child · 检查缓存", Status:"completed"}`、`{ID:"ch2", Parent:"p", Title:"Child · 检查重试", Status:"running"}`。断言 `call.ID=="c2"` 的 `delegateSubagentItem` 返回 `ChildID=="ch2"`、`State==subStateRunning`、`Title=="检查重试"`、`Elapsed` 为当前耗时，绝不串到 `ch1`；`call.ID=="c1"` 返回 `subStateDone` 和 `"12s"`。
5. 未加载子会话（`a.sessions` 为空、`Task.Child="ch9"`）：`CanOpen==true`、`ChildID=="ch9"`，不 panic；`turn.Outputs[call.ID]` 内容以 `"error:"` 开头且找不到 child 时 `State==subStateFailed`；找不到任何 child 且 `Task` 也没有时 `CanOpen==false`。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./desktop -run 'TestSubagent' -count=1`
Expected: 编译失败，未定义 `subagentPromptTitle` 等。

- [ ] **Step 3: 实现 `desktop/subagent.go`**

实现上述函数。注意 `desktop/subagent.go` 是非组件页面文件，只写纯逻辑（不调用 `ui.*` 控件，不调用 `style.Radius`），imports 限 `encoding/json`, `strings`, `time`, `github.com/QinYangWang/brus/ai`, `github.com/QinYangWang/brus/durable` 及 i18n 需要的 `translate`（可直接用 `a.tr(...)` 在方法内取状态文案）。状态词映射：
- `subStateRunning` -> `a.tr("statusRunning")`
- `subStateWaiting` -> `a.tr("subagentNeedsYou")`
- `subStateDone` -> `a.tr("statusCompleted")`（注意：中文 `statusCompleted` 是“已完成”，英文是 `Completed`；OpenCode 英文用 `Done`，这里用新 key `subagentDone` = `已完成` / `Done`）
- `subStateFailed` -> `a.tr("statusFailed")`
- `subStateStopped` -> `a.tr("subagentStopped")`

`runningSubagentItems` 的 Elapsed：若匹配到当前会话 child task 有 `Created>0` 则格式化，否则为 `""`。

- [ ] **Step 4: 运行测试确认通过**

Run: `gofmt -w desktop/subagent.go desktop/subagent_test.go && go test ./desktop -run 'TestSubagent' -count=1`
Expected: PASS。

---

### Task 3: OpenCode 风格子代理 UI 组件（`desktop/components/subagent.go`）

**Files:**
- Create: `desktop/components/subagent.go`
- Test: `desktop/components/subagent_test.go`（新建）

**Interfaces:**
- Consumes: `components/action`, `components/display`, `components/feedback`, `components/field`（`SelectPanelStyle`）, `components/layout`, `components/lucide`, `components/theme`, `ui`, `style`。
- Produces（Task 4、5 调用）：
  ```go
  type SubagentRowProps struct {
      Title, FullTitle, StatusLabel, Meta, Output, EmptyOutput string
      StatusColor style.Color // 色条/圆点/状态词颜色；传 style.Palette.* 值
      Dot         bool        // true 时显示 6px 圆点而非 3×10 色条 + 状态词（Summary/胶囊紧凑行）
      HideStatus  bool        // Dot 模式下仍想在异常时显示状态词时传 false；true 时只显示圆点+标题+Meta
      CanOpen     bool
      Open        *ui.Signal[bool] // 非 nil 时显示展开 chevron 并支持展开 Output；nil 时无展开区
      ExpandLabel, CollapseLabel string
      OnOpen      func()
  }
  func SubagentRow(p SubagentRowProps)

  type SubagentCapsuleItem struct{ ChildID, Title, Meta string }
  type SubagentCapsuleProps struct {
      Label    string
      Open     *ui.Signal[bool]
      Items    []SubagentCapsuleItem
      OnSelect func(childID string)
  }
  func SubagentCapsule(p SubagentCapsuleProps)

  type SubagentStatusBarProps struct {
      StatusLabel, Elapsed, Model, BackLabel, EscLabel string
      Running, Danger, Warning, ShowEsc bool
      OnBack func()
  }
  func SubagentStatusBar(p SubagentStatusBarProps)
  ```

- [ ] **Step 1: 写失败组件测试 `desktop/components/subagent_test.go`**

用 `ui.NewTester` 分别渲染三个组件：
1. `TestSubagentRow`：
   - 非 Dot 行显示 `StatusLabel`（如 `"运行中"`）、`Title`、`Meta`（如 `"12s"`）；`OnOpen` 在点击标题按钮后触发 1 次；初始 `HasText(Output)` 为 false（长文本断言片段），点击展开按钮（ExpandLabel）后 `Open.Peek()==true` 且输出可见。
   - `Open=nil` 时不渲染 ExpandLabel 按钮。
2. `TestSubagentCapsule`：初始不显示 popover 内子项标题；点击胶囊 `Label` 按钮后 `Open.Peek()==true` 且显示列表项标题；点击列表项按钮回调收到对应 `ChildID`（由测试闭包记录）且测试传入的 `OnSelect` 中把 `open.Set(false)` 能关闭弹层；按 `v.Key(0, ui.KeyEscape)` 后 `Open.Peek()==false`。
3. `TestSubagentStatusBar`：`ShowEsc=true` 时显示 `BackLabel` 与 `"Esc"`、`StatusLabel`、model；点击 `BackLabel` 触发 `OnBack`；`ShowEsc=false` 时不显示 `"Esc"` 文本。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./desktop/components -run 'TestSubagent' -count=1`
Expected: 编译失败，未定义 `SubagentRow` 等。

- [ ] **Step 3: 实现三个组件**

`desktop/components/subagent.go` 中实现（此目录允许 `ui.*` 与 `s.Radius`）：
- `SubagentRow`：
  - 外层 `ui.Column().Style(s.Width(s.Fill), s.Gap(2))`。
  - 主行 `ui.Row().Style(s.Width(s.Fill), s.MinHeight(28), s.Padding(0, 4), s.Gap(4), s.Align(s.Center), s.Radius(theme.RadiusSM))`：
    - 主按钮用 `action.ButtonSlot(p.Title, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD})`，`Disabled(!p.CanOpen)`，`.Style(s.Height(28), s.Padding(0, 4, 0, 4), s.Gap(8), s.Justify(s.Start), s.Align(s.Center), s.Grow(1), s.MinWidth(0), s.Background(s.Transparent))`（`action.ButtonSlot` 默认可透明，hover 样式与现有 TraceRow 一致加 `s.Hover(s.Background(theme.Colors.Card))`），`Tooltip(p.FullTitle)`（非空时），`OnClick` 调 `p.OnOpen`（仅 `CanOpen` 时设置）。
    - 按钮内：若 `p.Dot` 用 `ui.Box().Style(s.Width(6), s.Height(6), s.Radius(s.Percent(50)), s.Background(p.StatusColor), s.NoShrink(true))`（注意 `s.Radius` 支持 float32，若 `s.Percent` 不行就写 `s.Radius(3)`，用 `s.Radius(3)` 最稳），否则 `3×10` 色条 `s.Width(3), s.Height(10), s.Radius(1.5), s.Background(p.StatusColor), s.NoShrink(true)`。若非 `p.Dot` 或 `!p.HideStatus` 且 `p.StatusLabel != ""`，渲染 `display.Text(p.StatusLabel)` 12.5px Medium `TextColor(p.StatusColor)` `NoShrink(true)`。然后标题 `display.Text(p.Title)` 12.5px `Palette.Text` `Grow(1) MinWidth(0) MaxLines(1) Ellipsis("…")`，以及 `Meta`（非空时 `display.Text(p.Meta)` 11.5px `TextMuted` `NoShrink(true)`）。
    - `p.Open != nil` 时渲染独立展开 `action.IconButton`（图标根据 `p.Open.Get()` 用 `lucide.ChevronDown` / `lucide.ChevronRight`，Size `SizeIconSM`，Style `s.Width(24), s.Height(24)`），label 动态显示 `ExpandLabel`/`CollapseLabel`，点击 `p.Open.Set(!p.Open.Peek())`。
  - `p.Open != nil` 时用 `ui.Show(p.Open.Get, ...)` 渲染凹槽面板：`layout.ScrollAreaMax(160)` + `display.Text`（`Output` 为空则显示 `EmptyOutput` 弱色斜体或普通文本）`FontMono` 11.5px `TextMuted`，样式参考 `traceOutputPanel`（`Background(theme.Colors.Card)`, `Padding(8,12)`, `Margin(2,0,6,20)`, `Radius(theme.RadiusLG)`）。
- `SubagentCapsule`：
  - 触发按钮 `action.ButtonSlot(p.Label, ...)` 高 28、`Padding(0, 10)`、`Gap(8)`、`Radius(theme.RadiusFull)`、`Background(theme.Colors.Card)`、`BorderWidth(1)`、`BorderColor(theme.Colors.BorderDefault)`，内部 `feedback.Spinner(feedback.SpinnerProps{Size: 16})` + `display.Text` 13px `Palette.Text`，点击 `p.Open.Set(!p.Open.Peek())`。
  - `ui.PopoverBase(trigger, p.Open, func(panel ui.Element) { ... }, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6})`：`panel.Style(field.SelectPanelStyle(), s.Width(300), s.MaxWidth(s.Percent(92)), s.Gap(2))`；内容放 `layout.ScrollAreaMax(262)`，内部 Column `Gap(2)` 遍历 `p.Items` 调 `SubagentRow`（`Dot:true, HideStatus:true, Meta:item.Meta, StatusColor:s.Palette.Accent`），`OnOpen` 调 `p.OnSelect(item.ChildID)`。
  - 整个触发器外层包 `ui.Column()` 并返回/布局由调用方放，避免 popover 撑开父布局（参考 `ModelDropdown` 第 130–184 行结构）。
- `SubagentStatusBar`：
  - `ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8, 0, 12), s.Gap(6), s.Align(s.Center))`：
  - 左侧 16×16 槽位：Running 时 `feedback.Spinner(16)`，否则按 Danger/Warning/默认选 `lucide.XCircle`（Danger）/ `lucide.CheckCircle`（其余），颜色分别 `Palette.Danger` / `Palette.Warning` / `Palette.TextMuted`。
  - 中间元数据行（`s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center)`）：`StatusLabel`（12px，颜色按 Danger/Warning/其余分别为 Danger/Warning/TextMuted）、`·` + `Elapsed`（非空时）、`·` + `Model`（12px `TextMuted` `MaxLines(1) Ellipsis("…") MinWidth(0)`），每个文本 `NoWrap` 防挤压。
  - 右侧返回按钮：`action.ButtonSlot(p.BackLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM})` 高 24、`Padding(0,6)`、`Gap(6)`、`Radius(theme.RadiusSM)`，内部 `display.Text(p.BackLabel)` 12.5px `TextMuted`，`ShowEsc` 时用 `ui.Box`（`BorderWidth(1)`, `BorderColor(theme.Colors.BorderDefault)`, `Radius(theme.RadiusXS)`, `Padding(1,4)`）包 `display.Text(p.EscLabel)`（10.5px `TextMuted`）。点击调 `OnBack`。

- [ ] **Step 4: 运行测试与边界测试**

Run: `gofmt -w desktop/components/subagent.go desktop/components/subagent_test.go && go test ./desktop -run 'TestSubagent|TestComponentBoundary|Boundary' -count=1`
Expected: PASS。

---

### Task 4: 接线时间线、运行胶囊、子会话状态栏与 i18n

**Files:**
- Modify: `desktop/i18n.go`（中英文 map）
- Modify: `desktop/app.go`（`summarySubagentsOpen`、`subagentCapsuleOpen` 字段及 `init()`）
- Modify: `desktop/trace.go`（`traceRowView` 字段、`buildTraceRows` 的 `delegate` 分支、`turnView` 循环）
- Modify: `desktop/conversation.go`（`conversation()` dock 闭包接入胶囊、子会话状态栏与受保护的 Esc 快捷键）
- Test: `desktop/subagent_flow_test.go`（新建）；同时给 `desktop/trace_test.go` 补充 delegate 分支断言（局部 edit，先读现有断言避免破坏）。

**Interfaces:**
- Consumes: Task 2 的 `subagentItem` / `delegateSubagentItem` / `runningSubagentItems`；Task 3 的 `SubagentRow` / `SubagentCapsule` / `SubagentStatusBar`。
- Produces:
  - `app` 新字段：`summarySubagentsOpen *ui.Signal[bool]`（默认 true）、`subagentCapsuleOpen *ui.Signal[bool]`（默认 false），在 `app.init()` 初始化（注意 `app.init()` 有 `if a.rev != nil { return }` 早退，字段必须放在 `a.rev = ...` 之后那段初始化里，并考虑非 `init` 场景为空判断）。
  - i18n 新键（zh-Hans / en）：
    - `subagentNeedsYou`: `"需要你"` / `"Needs you"`
    - `subagentDone`: `"已完成"` / `"Done"`
    - `subagentStopped`: `"已停止"` / `"Stopped"`
    - `subagentRunningFmt`: `"%d 个子代理运行中"` / 复数形式（见下）
    - `subagentCapsuleA11y`: `"运行中的子代理"` / `"Running subagents"`
    - `subagentToggleResult`: `"展开子代理结果"` / `"Expand subagent result"`
    - `subagentHideResult`: `"收起子代理结果"` / `"Collapse subagent result"`
    - `subagentRunningPlaceholder`: `"子代理正在运行，完成后可在此查看结果摘要。"` / `"Subagent is running. Its result summary will appear here when done."`
    - `mainSession`: `"返回主会话"` / `"Main session"`
    - `viewAllSubagentsFmt`: `"查看全部 %d 个子代理"` / `"View all %d subagents"`
    - `showFewerSubagents`: `"收起子代理列表"` / `"Show fewer subagents"`
  - 英文单复数用两个 key：`subagentRunningOne` (`"1 subagent running"`) 和 `subagentRunningFmt` (`"%d subagents running"`)，中文 `subagentRunningFmt` 为 `"%d 个子代理运行中"`。

- [ ] **Step 1: 写失败 UI 流程测试 `desktop/subagent_flow_test.go`**

构造 `app`（参考 `redesign_test.go` 的 `seedRedesignShell`，`a.lang` 按测试设 1=中文或英文 map 约定先核对 `tr()` 实现）：
1. 时间线行：在 `a.snap` 中构造父会话 `s1`、含 `delegate` call（`ID:"dc1"`, `Arguments: {"prompt":"排查 SSE 断连"}`）的 assistant entry 和对应 tool output entry，`a.snap.Tasks` 含 `{ID:"tk1", Kind:"tool", Child:"sub1", CallID:"dc1", State:"done", Created:now-65, Finished:now-60}`，`a.sessions` 含 `{ID:"sub1", Parent:"s1", Title:"Child · 排查 SSE 断连", Status:"completed", Workspace:"brus"}`。用 `ui.NewTester(a.conversation, 1000, 800)`：
   - 断言能看到状态词与 `"排查 SSE 断连"`、不出现裸 verb 文本按钮 `delegate`（检查 `v.Texts()` 中没有 `"delegate"`）。
   - 点击包含该任务标题的按钮后 `a.snap.Session.ID` 变为 `"sub1"`（测试需给 `a` 的加载/会话切换打桩或直接用 `a.openSession` 可工作的无后端模式——先读 `a.openSession` / `applyLocation` 是否依赖 client；若 `openSession` 同步触发网络 load，断言改为点击后导航目标/历史或包装回调。为保证测试离线稳定，在组件 props 中通过 `OnOpen` 回调调 `a.openSession(childID)`，测试子会话页直接设置 `a.snap.Session.Parent="s1"` 测 Esc 和按钮回调，或检查 `a.location().session`）。
   - 点击展开按钮后显示 tool output 内容片段。
2. 运行胶囊：父会话 `s1` 下有一个 `running` 子会话 `sub2` 时，dock 区域出现 `1 个子代理运行中`；点击后 popover 打开显示子会话标题；按 `v.Key(0, ui.KeyEscape)` 后弹层关闭且**没有**跳回父会话之外的其他页面（`a.snap.Session.ID` 未变）。
3. 子会话状态栏与 Esc：`a.snap.Session = durable.Session{ID:"sub1", Parent:"s1", Status:"completed", Model:"openai/gpt-4.1", Workspace:"brus"}` 时，能看到 `返回主会话` 和 `Esc`；点击 `返回主会话` 或发送 `v.Key(0, ui.KeyEscape)` 后导航回到 `s1`（同样用可断言的 location 状态）。再设 `a.recording = "someKey"` 时按 Esc 不执行返回。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./desktop -run 'TestSubagentFlow|TestSubagentScreen' -count=1`
Expected: FAIL（新 UI 尚未接入）。

- [ ] **Step 3: 实现 i18n 与接线**

1. `desktop/i18n.go`：中文 map 中把 `"subagents": "子会话"` 改为 `"subagents": "子代理"`（`noSubagents` 保留键但 Summary 不再渲染空态文案，改为 `"暂无子代理"` 以免遗漏），英文保持 `Subagents`。添加上述新 key。
2. `desktop/app.go`：增加 `summarySubagentsOpen`、`subagentCapsuleOpen` 两个 `*ui.Signal[bool]` 字段并在 `init()` 里初始化（`ui.NewSignal(true)`、`ui.NewSignal(false)`）。另外在 `openSession`（`desktop/navigation.go`）开头若 `a.subagentCapsuleOpen != nil` 则 `a.subagentCapsuleOpen.Set(false)`，切换会话时收起弹层。
3. `desktop/trace.go`：
   - `traceRowView` 增加 `callID string`、`isDelegate bool`、`subPrompt string`。
   - `buildTraceRows` 增加 `case "delegate":`：`row.verb = "subagent"`、`row.subPrompt = strArg("prompt")`、`row.detail = subagentPromptTitle(row.subPrompt, 72)`、`row.icon = lucide.Sparkles`；并在循环内给所有行设 `row.callID = call.ID`。
   - `turnView` 中渲染 `rows` 的循环（第 407–424 行）前判断 `if row.isDelegate { ... }`：
     - 在 `turn.Calls` 里找 `c.ID == row.callID` 的 `ai.Call`（找不到则用 `ai.Call{Function: ai.Function{Name:"delegate", Arguments: marshal prompt}}` 兜底或构造 `delegateSubagentItem` 的参数版本）。
     - `item := a.delegateSubagentItem(call, turn, now)`；若 `row.detail != ""` 覆盖 `item.Title = row.detail`。
     - `openSig := stateBool(a, itemKey+":subout", false)`，`out, hasOut := turn.Outputs[row.callID]`，组装 `dcomp.SubagentRowProps{Title: item.Title, FullTitle: item.FullPrompt, StatusLabel: item.StatusLabel, Meta: item.Elapsed, StatusColor: ..., Open: openSig, Output: out.Message.Content, EmptyOutput: a.tr("subagentRunningPlaceholder"), ExpandLabel: a.tr("subagentToggleResult"), CollapseLabel: a.tr("subagentHideResult"), CanOpen: item.CanOpen, OnOpen: func(){ a.openSession(item.ChildID) }}`（`HasOutput` 可由 `Open != nil` 控制——Task 3 中若 `Open != nil` 总会显示 chevron，这里仅当 `item.ChildID != "" || hasOut` 时传非 nil `openSig`，避免完全空行出现无意义展开箭头；无 `childID` 但有 output 也允许展开看输出）。
     - `StatusColor` 按 `item.State` 映射：Running -> `style.Palette.Accent`、Waiting -> `style.Palette.Warning`、Failed -> `style.Palette.Danger`、Done -> `style.Palette.Success`（实现后用截图检查是否过亮，过亮可在非 Dot 时状态词仍用 `StatusColor` 但色条保持清晰）、Stopped -> `style.Palette.TextMuted`。
4. `desktop/conversation.go` `conversation()` dock 闭包（第 71–74 行）改为：
   - `a.trustPromptCard()`
   - `ui.Show(func() bool { a.rev.Get(); return a.snap.Session.Parent == "" && len(a.runningSubagentItems(time.Now())) > 0 }, func() { ui.Dynamic(func() { a.rev.Get(); items := ...; label := ...; dcomp.SubagentCapsule(...) }) })`
     - 外层套一个与 composer 同宽的容器：先读 `dcomp.Conversation` 和 `a.prompt()` 外层容器宽度/margin（读 `desktop/prompt.go` 第 66–100 行与 `desktop/components/conversation.go` 的 `Conversation` dock 实现），确保胶囊和状态栏与输入框左右对齐（不要超出 760 居中列或改变 composer 宽度）。将胶囊包在 `ui.Row().Style(style.Padding(0, 0, 8, 0))`（间距按现有 trustPromptCard 的 8px 间距对齐）。
   - `ui.Show(func() bool { a.rev.Get(); return a.snap.Session.Parent != "" }, func() { ... dcomp.SubagentStatusBar(...) ... })`：
     - `StatusLabel`/`Running`/`Danger`/`Warning` 由 `s.Status` 决定；耗时从 `s.Run` 对应的最新 entries 的 `Created` 和 `Finished` 算（辅助函数 `sessionRunElapsed(snap, now)` 可写在 `desktop/subagent.go` 并加单测：过滤 `RunID == s.Run || RunID == ""` 的 entries 取最小 Created、最大 Finished；运行中 finished=0），`Model` 用 `shortModelName(s.Model)`，`EscLabel: "Esc"`，`ShowEsc` 用窗口宽度（`a.window` 尺寸不易拿时可固定 true 或用 `ui.Current()` 容器宽度 `>= 640`，读 `conversation()` 可用 `ui.Width`? 简化：`ShowEsc: true` 若样式自适应；优先检查现有代码如何获取窗口宽度 `size.Get().Width`，`navigation.go` 用过 `size.Get()`，查它的定义后复用）。
   - Esc 返回快捷键：在 `conversation()` 内通过 `ui.Dynamic` 注册 `ui.Shortcut(0, ui.KeyEscape, func() { ... })`，闭包内守卫：`a.snap.Session.Parent != "" && !a.subagentCapsuleOpen.Peek() && a.recording == "" && a.page == ""`，满足才 `a.openSession(a.snap.Session.Parent)`。（`ui.Shortcut` 回调运行时读取最新状态，无需在外层频繁重注册，放在 `ui.Dynamic` 或 `handleShortcuts` 的 `ui.Dynamic` 中皆可。）

- [ ] **Step 4: 运行测试确认通过**

Run: `gofmt -w desktop/i18n.go desktop/app.go desktop/navigation.go desktop/trace.go desktop/conversation.go desktop/subagent.go desktop/subagent_flow_test.go && go test ./desktop -run 'TestSubagent|TestTrace|Boundary' -count=1`
Expected: PASS。

---

### Task 5: Summary 右侧面板内部重做

**Files:**
- Modify: `desktop/summary.go`（`summaryPanel` 内容区与 Subagents/Tasks/footer 段）
- Modify: `desktop/components/summary.go`（`SummaryNavRow` 行样式微调）
- Test: `desktop/summary_test.go`（局部更新 `TestSummaryAndRightSidebar`）、`desktop/subagent_flow_test.go`（新增 Summary 子代理区块测试）

**Interfaces:**
- Consumes: `summarySubagentsOpen`（Task 4）、`dcomp.SummarySectionToggle`、`dcomp.CountPill`、`dcomp.SummaryNavRow`、`dcomp.SubagentRow`（`Dot:true`）、`a.subagentSummaryItem(child, now)`（Task 2）。

- [ ] **Step 1: 写/更新失败测试**

1. 更新 `desktop/summary_test.go` 的 `TestSummaryAndRightSidebar`（第 48 行）：当前 `Tasks` 只有普通文件任务、无子代理，期望文本列表中把 `"子会话"` 去掉并加入 `"文件"` 已存在——即断言有 `"摘要", "概览", "审查", "文件", "终端", "输出内容", "来源", "任务", ...` 且 `!v.HasText("暂无子会话")`。在该测试后新增断言场景：给 `a.sessions` 放入 `{ID:"sub1", Parent:"s1", Title:"Child · 排查重试", Status:"completed"}` 并在 `a.snap.Tasks` 加 `{ID:"tk-del", Kind:"tool", Child:"sub1", CallID:"c1"}`，`a.rev.Set(a.rev.Peek()+1)`（或 `a.bump()`）+ `v.Frame()` 后：
   - 出现 `"子代理"` 区块与 `"排查重试"`；
   - Tasks 区不再出现 delegate 的占位标签（检查 delegate task 未以 `taskKindName` 重复渲染，或给 delegate task 的 `Path` 设空字符串时 Tasks 数量只显示非 child 任务）。
2. 新增测试 `TestSummarySubagentsOverflowAndEmpty`：
   - 0 子代理时 `!v.HasText("暂无子代理")` 且 `!v.HasText("子代理")`。
   - 8 个子代理时默认只渲染 6 个标题，且出现 `"查看全部 8 个子代理"` 按钮；点击后 8 个全部出现，按钮变为 `"收起子代理列表"`。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./desktop -run 'TestSummary' -count=1`
Expected: FAIL（新结构与区块显隐逻辑未实现）。

- [ ] **Step 3: 实现 Summary 内部改造**

修改 `desktop/summary.go` `summaryPanel`（保留第 395–409 行 Panel、Toolbar 不变）：
- `layout.ScrollArea().Style(style.Padding(8, 12, 16))` 内 Column `Gap(14)`（从 12 微调，去掉 Section 之间的 `layout.Divider()` 硬分割线，改用留白分组，与 OpenCode 简洁分组一致）：
  - **概览**：外层 `ui.Column().Style(style.Width(style.Fill), style.Gap(4))`，标题行保留现有 `概览` + `⋮` 菜单（`pl 10`），下面 4 个 `SummaryNavRow` 包在一个圆角浅表面容器（`layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Width(style.Fill), style.Padding(2), style.Gap(1))`——先核对 `CardProps` 字段名与现有 `summary.go` 第 422 行用法一致，`CardSubtle` 已在那里用过）中。`SummaryNavRow` 的 trailing：
    - Review：保留 `+N −M` 与审批橙色点，末尾补 `display.IconMuted(lucide.ChevronRight, 12)`（或仅 trailing 统计，保持点击反馈一致）。
    - Files：保留计数 + chevron。
    - Terminal：chevron。
    - Outputs：chevron。
    并在 `dcomp.SummaryNavRow` 中把图标改为 16px（`display.IconMuted(icon, 16)`），Row `Padding(0, 10)`、`Gap(10)`。
  - **子代理**（`if len(subagents) > 0` 才渲染区块）：
    - 标题行用 `dcomp.SummarySectionToggle(a.tr("subagents"), len(subagents), a.summarySubagentsOpen)`（已有组件直接支持 title+count pill+chevron），保留右侧展开状态。
    - `ui.Show(a.summarySubagentsOpen.Get, ...)` 内：限制 `limit := min(len(subagents), 6)`，若用户点过“查看全部”（用 `stateBool(a, "summary:subagents:showAll:"+s.ID, false)` 或本地 signal map）则全部显示。每行调用 `dcomp.SubagentRow(dcomp.SubagentRowProps{Title: item.Title, FullTitle: childTitle, StatusLabel: "", Meta: metaText, Dot: true, HideStatus: item.State == subStateRunning || item.State == subStateDone, StatusColor: colorForState(item.State), CanOpen: true, OnOpen: func(){ a.openSession(child.ID) }})`，其中等待/失败时 `Meta` 显示状态词（`需要你`/`失败`）或 `Meta` 用 `item.Elapsed`（完成/运行时显示耗时，无耗时则空），等待/失败在 `Meta` 显示状态标签更醒目：设置 `Meta` 为 `item.StatusLabel`（等待/失败）或 `item.Elapsed`（运行/完成）。
    - `len(subagents) > 6` 时底部放 `action.Button` Transparent SizeSM 文本 `"查看全部 N 个子代理"` / `"收起子代理列表"` 切换 showAll。
  - **来源**：有来源才渲染，去掉前后 `layout.Divider()`，样式沿用紧凑行。
  - **任务**：保留 `SummarySectionToggle`；过滤任务列表：预先构造 `visibleTasks`（只含 `task.Child == ""` 的 task），计数用 `len(visibleTasks)`，空态用 `len(visibleTasks)==0`；行点击逻辑不变（原 `if task.Child != ""` 分支保留防御代码无妨）。
  - **底部元数据**：去掉前面的 `layout.Divider()`，改成紧凑弱色块（`layout.Card` Flat Subtle 或纯 Column `Padding(4, 10)`，`Gap(4)`）：
    - 第一行：`状态` 12px muted + 右侧 `a.conversationStatusPill(s.Status)`。
    - 第二行：工作区 · 短模型名（如 `brus · gpt-4.1`，12px muted，单行省略）+ 右侧总 token（`formatCompactTokens(totalTokens)`，保证 `"14.2k"` 仍在文本中）。
    - 第三行（有 token/成本时）：`inOutShortFmt`（含 `输入 100 · 输出 20` 与 `$0.0010` 成本，保留 `TestSummaryShowsOverviewUsageAndParentEntry` 断言的 `"120"`？注意该测试断言了 `"120"`！当前 UI 哪里产生 `"120"`？第 640 行 `formatCompactTokens(120)` 或别的组件。实现前先跑 `go test ./desktop -run TestSummaryShowsOverviewUsageAndParentEntry` 确认现状，并检查 `"120"` 来源，保留该文本不要破坏断言）。
    - `s.Parent != ""` 时保留 `返回父会话` 按钮（`backToParent` 键，不变）。

- [ ] **Step 4: 运行 Summary 相关测试**

Run: `gofmt -w desktop/summary.go desktop/components/summary.go desktop/summary_test.go desktop/subagent_flow_test.go && go test ./desktop -run 'TestSummary|TestPaneTop|Boundary' -count=1`
Expected: PASS（包括顶栏互斥、全高分割线与 Summary 高度断言）。

---

### Task 6: 文档同步、预览截图与全量验证

**Files:**
- Modify: `docs/architecture/desktop.md`（局部 edit 第 13、19 行附近描述，不整文件覆盖）
- Modify: `docs/architecture/durable.md`（在 child/Task 描述句后补派生字段说明）
- Modify: `desktop/redesign_test.go`（可选：给 `screen-3-summary` 预览种子补充子代理 child task 或新增 `screen-5-subagents` 预览，保留原有截图测试断言）
- Test: 全仓回归

- [ ] **Step 1: 更新架构文档**

- `docs/architecture/desktop.md`：
  - 第 13 行 Summary 描述更新为：概览紧凑卡片（Review `+N −M` + 告警点、Files、Terminal、Outputs）、有子代理时才显示的 **Subagents**（`子代理` 标题 + 计数 + 折叠 chevron + 状态圆点行，默认最多 6 个可展开全部，点击进子会话，Tasks 不再重复列出 delegate 子任务）、可选 Sources、可折叠非子任务 Tasks、弱色紧凑会话元数据页脚（状态、工作区/模型、token 用量及返回父会话）。
  - 第 19 行对话布局描述补：`delegate` 调用渲染为独立子代理事件行（`3×10` 状态色条 + 状态词 + prompt 首行标题 + 等宽耗时，点击进子会话，行尾 chevron 展开结果摘要）；有运行中子会话时 composer 上方显示 `N 个子代理运行中` 胶囊并向上弹出列表；打开子会话（`Parent != ""`）时 composer 上方显示 32px 状态条（状态 · 耗时 · 模型 · `返回主会话` + `Esc` 键帽），按 `Esc`（弹层关闭且非快捷键录制时）返回父会话。
- `docs/architecture/durable.md`：在 Child sessions 相关句后补充 `Snapshot.Tasks` 对 delegate 任务额外透出只读派生字段 `CallID`（来自 `task.input` JSON 的工具调用 ID）和子会话最新 run 的 `Created`/`Finished` 时间戳（纯查询派生，无 schema 或存储版本变更）。

- [ ] **Step 2: 生成亮/暗色预览图并人工查看**

新增或扩展预览测试，让 Summary 测试种子带 2 个子代理（一个完成一个运行中）、时间线带一条 `delegate` 事件行且 `subagentCapsuleOpen` 不强制常开（分别导出普通 Summary 预览和带 delegate 行 + 胶囊的预览）。运行：
`$env:BRUS_PREVIEW_DIR="C:\Users\oukinyou\AppData\Local\Temp\opencode\brus-previews-new"; go test ./desktop -run 'TestWorkingReviewScreenRedesign' -count=1`
（若新增独立预览测试函数名含 `SubagentPreview`，一并运行。）
用 `read` 工具查看生成的 PNG（浅色与深色），检查：Summary 无拥挤分割线、子代理状态行对齐、胶囊位置不遮输入框或 trust 卡片、子会话底部状态栏不换行溢出、时间线 delegate 行色条和耗时对齐。发现视觉问题就微调后重新截图确认。

- [ ] **Step 3: 全量验证**

Run（PowerShell）：
```powershell
gofmt -l durable desktop
go test ./durable ./desktop ./client ./server
go test ./...
go vet ./...
```
以及 `CGO_ENABLED=0` 构建检查：
```powershell
$env:CGO_ENABLED="0"; go build -o (Join-Path $env:TEMP "brus-build-check") ./cmd/...; Remove-Item Env:CGO_ENABLED
```
（避免写仓库 `bin/` 目录留下未跟踪二进制；如 `bin/` 已被 gitignore 也可直接用 Makefile 等价输出目录后清理临时产物。）
如果本机有 C 编译器且时间允许，再跑 `go test -race ./durable ./desktop`；若 `-race` 因 CGO/gcc 不可用失败，如实记录工具链原因，不声称 race 已通过。
Expected: `gofmt -l` 无输出，`go test` 与 `go vet` 全部 PASS，build 成功。

## Self-Review 记录

- Spec 覆盖：Task 1 数据派生、Task 2 纯映射、Task 3 三组件、Task 4 时间线+胶囊+状态栏+Esc+i18n、Task 5 Summary 内部重做、Task 6 文档+预览+全量验证，覆盖设计稿全部章节。
- 类型一致性：`SubagentRow` / `SubagentCapsule` / `SubagentStatusBar` 的 Props 字段名在 Task 3 定义与 Task 4/5 调用处一致；`durable.Task` 新增字段 `CallID`/`Created`/`Finished` 在 Task 1 定义、Task 2 消费一致。
- 已知需执行者现场确认的小点（已写明查法）：`durable` 测试构造 helper 名称（读 `flow_test.go` 顶部）、`openSession` 在 headless 测试中的副作用（用 `location()` 或可注入回调断言）、`CardProps` 字段与 `"120"` 文本来源（实现时保留现有通过断言的文本）。
