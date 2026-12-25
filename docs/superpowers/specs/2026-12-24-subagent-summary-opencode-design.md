# 参考 OpenCode 桌面端重做子代理与摘要显示（设计稿）

> **第二轮需求修订（2026-12-24，覆盖下文冲突项）**：
> 1. **左侧 sidebar 不再显示子代理**：`sessionsForProject` 直接排除 `Parent != ""` 的会话，不再显示 `↳` 子会话行；子代理通过 Summary 子代理账本区、时间线 delegate 事件行、运行中提示条进入。顶部标题页签仍会去掉内部 `Child · ` 前缀。
> 2. **运行中提示去胶囊化，圆角与输入框统一**：改用全宽 `SubagentRunningBar`（非胶囊药丸），与下方 composer 使用完全相同的 `theme.Radius4XL`（20px）圆角、`Surface` 背景与 `BorderDefault` 细边框，左侧 spinner + 文本、右侧旋转 chevron；点击在其上方弹出宽度跟随该条的列表（触发按钮和 `ui.PopoverBase` 只挂载一次，不放在 `ui.Dynamic` 内整体重建）。
> 3. **摘要参考 OpenCode 的 Context 界面**：改为 `desktop/components/ledger.go` 的 Context 组件——顶部用量英雄区（总 token 16px 大字 + Download 导出与 `⋮` 菜单）、全宽 4px 蓝/绿输入输出占比轨、图例/成本/状态微行，下面是用量 mini-bar 账本（含占比 %）与 Overview / Subagents / Sources / Tasks 细分割线账本卡（6px 圆角细边框、28px 行、右侧纯弱色计数提示，不用 CountPill 胶囊徽标）。
> 4. **终端、文件与变更同步参考 OpenCode**：文件与变更列表采用 Context 细线账本行 + OpenCode 的 `M` 变更字母徽标 + 右侧 `+N −M` / 类型弱提示；Diff/Proposal 审查页改为 OpenCode Review 48px 工具栏（文件列表图标按钮 + `Changes` + `+N −M` + Diff/Proposal 分段控件）、下方独立文件路径条（避免窄栏挤压）与紧凑审批页脚；终端保持无重复内层页头的全宽终端面，增加统一工具栏底部分隔线，退出与不可用状态采用 Context 式细边框状态卡。
> 5. **会话动效参考 OpenCode**：参考 `session-view` 的 `ROW_GROWTH`（0.32s 无回弹弹簧）和 `ACTIONS_TAIL`（0.34s 弹簧），新到达的用户消息/助手回答/子代理事件行使用 MyGo `Enter` 淡入上浮（首次整页加载自动原地落定）；trace 折叠面板、工具输出抽屉、子代理结果抽屉与子代理摘要折叠均用 `style.Collapse` + 透明度过渡实现渐进高度展开（顶部保持）；chevron 统一用弹簧旋转；弹层用 180ms 进 / 120ms 出的 `Flip` 过渡。
> 6. **并入首轮评审仍适用的修复**：子代理失败/取消输出（`child failed` / `child cancelled`）在回退分支正确映射为失败/已停止（不依赖不存在的 `error:` 前缀），delegate 被拒绝且父 turn 失败无输出时不卡在“运行中”；运行中耗时由共享 1 Hz `subagentClock` 驱动且只更新耗时文本绑定；durable 测试用哨兵时间戳证明读取的是子会话 run。



日期：2026-12-24
参考源码：`https://github.com/anomalyco/opencode`（`packages/desktop` 下的 `session-view/src/activity/event_row.rs`、`features/subagents/`、`plugins/details/`）。

## 目标与背景

Brus 目前的子代理与摘要体验有三处明显落差：

1. 对话时间线中的 `delegate` 调用落入 `buildTraceRows` 的 `default` 分支：显示原始英文 `delegate`，`prompt` 参数未被解析导致摘要为空，也丢失了对应子会话的链接，点击只能展开原始输出文本。
2. 子会话打开后仍是普通会话布局：“返回父会话”藏在摘要页脚和 `⋮` 菜单里，缺少子代理身份、运行状态、耗时与快捷返回提示；有子代理在后台运行时主会话缺少醒目的运行中提示。
3. 摘要面板是 336px 右侧停靠面板，区块、分割线、空态文案和底部元数据页脚堆叠较重，子代理行只有简单圆点/对勾，信息密度与层次不如 OpenCode。

OpenCode 桌面端的核心做法：
- 子代理是独立“事件行”而非普通工具行：`3×10` 圆角色条 + 状态词 + 可选代理徽标 + 单行截断任务标题 + 右侧等宽数字耗时，点击进入子会话。
- 运行中的子代理由输入框上方的 28pt 胶囊（spinner + `N 个子代理`）汇总，点击打开紧凑浮层列表（每行 28px，状态/图标 + 任务 + 右侧耗时，点击跳子会话）。
- 子会话底部有 32px 安静状态栏：状态图标 + `状态 · 耗时 · 模型`（12px 浅灰、`·` 分隔）+ 右侧 `返回主会话` 与 `Esc` 键帽。
- 中文名为“摘要”的 `details` 插件视觉语言：极简单行标题、28px 行（16px 弱色图标 + 13px 标签 + 右侧 12px 计数/告警点 + chevron）、紧凑分组卡片、无冗余装饰。

## 已确认的决策（Approaches）

### 摘要形态
- 方案 A：改为顶栏锚定的 280px 弹出卡片（最贴近 OpenCode `details` 弹层）——**未选**，用户希望保留右侧停靠。
- **方案 B（已选）**：保留 336px 右侧停靠 Summary 面板与顶栏互斥开关逻辑，重做内部布局、行组件与信息层级。
- 方案 C：弹出卡片 + 可固定到右侧双模式——未选，成本过高。

### 子代理范围
- **方案 A（已选）：全套三处联动**——时间线 `delegate` 事件行 + 输入框上方运行胶囊（含浮层列表）+ 子会话底部状态栏（返回主会话 / Esc），并同步升级摘要内的子代理行。
- 方案 B（仅时间线 + 摘要行）与方案 C（时间线 + 胶囊）——未选。

## 非目标

- 不改 `delegate` 的执行协议、权限策略、子会话深度限制或并发调度逻辑。
- 不改数据库 schema、不提升存储版本、不新增表或列。
- 不做子代理的“停止单个子代理”按钮（避免引入新的取消路由/权限分支；点击行跳转子会话后用现有停止按钮即可）。
- 不改左侧项目树中 `↳` 子会话缩进结构（仅优化子代理标题显示时剥离冗余前缀，不强制改树行为）。
- 不把 Summary 改成弹出层，也不动 Summary / Right sidebar 顶栏开关的互斥行为。

## 约束

- 遵守 `AGENTS.md`：桌面只依赖 `client` 接口，不直接访问数据库或运行时内部状态；外部 IO 在事务外；不记录令牌/凭据。
- 工作区存在用户未提交改动（含 `desktop/summary.go`、`desktop/i18n.go`、`desktop/navigation.go`、`desktop/redesign_test.go`、`docs/architecture/desktop.md` 等），全部使用局部精确编辑，绝不整文件覆盖或回退无关改动；不擅自 git commit。
- `desktop/components_boundary_test.go` 禁止 `desktop/*.go` 直接调用 `ui.PopoverBase`、`ui.Icon`、`ui.Text`、`ui.Button` 等底层控件；胶囊弹层、子代理事件行、底部状态条的可视组件放在 `desktop/components/`，页面文件只传 props 与回调。
- 支持中英文 i18n（`zh-Hans` / `en`），沿用 `components/theme` 调色板（`Palette.Text`、`TextMuted`、`Accent`、`Warning`、`Danger`、`Success`）与 Lucide 图标。

## 详细设计

### 1. 数据透传（`durable` 只读派生字段，无迁移）

现状：`task.input` 对工具任务存的是 `json.Marshal(ai.Call)`（含调用 ID `id` 和 `arguments`）；子会话关联在 `child(task, session)` 表；子会话每次运行的起止时间在 `run(created, finished)` 表，且 `Snapshot.Tasks` 只查询当前 `run` 的任务。

改动 `durable.Task`（`durable/flow.go`）新增三个带 `omitempty` JSON 标签的派生字段，并扩展 `Snapshot.details` 的 SELECT（`durable/flow.go` 第 316 行 SQL）：
- `CallID string`：`coalesce(json_extract(t.input,'$.id'),'')`——把 `delegate` 工具调用精确映射到 `Task.Child`。对非工具任务为空串。
- `Created int64`、`Finished int64`：仅当 `c.session`（子会话）非空时，取该子会话最近一次 run 的 `created` 与 `coalesce(finished,0)`（标量子查询按 `rowid DESC LIMIT 1` 取该子会话最新 run），否则为 0。

原因：不改表结构、无需迁移；历史数据库里已完成的 delegate 也能立刻获得 `CallID` 和真实运行耗时。补充 `durable` 单元测试验证字段解析，并跑现有存储/重启测试确认无回归。桌面端继续使用 `a.c.Snapshot` 等现有 `client` 接口字段，不改 `client` 包签名。

### 2. 时间线 `delegate` 子代理事件行

在 `buildTraceRows` / `turnView` 中为 `delegate` 单独建模，不再落入普通 `TraceRow`：
- 解析 `call.Function.Arguments` 的 `prompt`，取去空白后的首个非空行作为任务标题（超长截断约 72 个 rune，完整内容放 Tooltip）；去掉子会话标题的 `Child · ` 前缀后再回退使用。
- 关联子会话：优先用 `Task.CallID == call.ID` 找到 `Task.Child`，再从 `a.sessionByID(childID)` 读取实时 `Status`、`Model`、`Title`；找不到 `CallID`（例如旧分页历史条目）时回退用 `prompt` 前缀匹配当前父会话的子会话，再回退用工具输出状态推断完成/失败。
- 视觉（组件放 `desktop/components/subagent.go` 的 `SubagentEventRow`）：
  - 行高 28px，左侧 4px 内边距，gap 8：
    - `3×10` 圆角色条：运行中 `Accent`（或复用小型 spinner 16px 替代色条以强化动态感——默认用色条保持 OpenCode classic 风格，胶囊里用 spinner）、等待审批/提问 `Warning`、失败 `Danger`、完成 `Success`（低饱和或 muted，默认用 muted 避免满屏绿）、已停止/其他 `TextMuted`。
    - 状态词（12.5px Medium，状态色）：运行中 `运行中`、等待中 `需要你`、失败 `失败`、完成 `已完成`、取消/停止 `已停止`。
    - 任务标题（12.5px，`Palette.Text`，单行省略，占剩余宽度）。子代理没有独立 agent 类型字段，不显示默认代理名徽标（对应 OpenCode 省略 `general` 的规则）。
    - 右侧元数据（11.5px，`TextMuted`，等宽数字特性）：耗时 `12s` / `1m 05s`（由 `Task.Created`/`Finished` 或当前时间计算；完成且 <10s 时可显示一位小数，如 `2.4s`）+ 状态图标/展开 chevron。
  - 交互：点击行主体执行 `a.openSession(child.ID)` 打开子会话；行尾独立的展开 chevron 按钮切换展开内联结果摘要（`turn.Outputs[call.ID]` 的正文预览，复用 `traceOutputPanel` 的浅色/暗色凹槽卡片，最大高 160px 滚动）。若尚未解析到 `child.ID` 且没有输出，则点击行展开输出占位（`正在运行子代理…` / `未找到子会话` 提示不报错）。

### 3. 输入框上方“运行中子代理”胶囊与浮层

- 数据源：`a.sessions` 中 `Parent == a.snap.Session.ID` 且状态为 `running` 或 `children` 的子会话（外加 `waiting` 但单独计数提示，OpenCode 胶囊主数字只算活跃运行数；若只有 waiting 的子会话则胶囊显示 `N 个子代理等待处理` 弱提示，点击仍可查看）。为简单清晰：胶囊在存在 `running`/`children` 子会话时出现，标题为 `N 个子代理运行中`（中文）/ `N subagents running`（英文），左侧 16px `feedback.Spinner`，28px 高、10px 横向内边距、细边框、与 composer 同表面色、轻微圆角胶囊（radius full）。
- 挂载位置：`conversation()` 底部 dock 闭包里，`trustPromptCard()` 之后、`prompt()` 之前（与输入框同宽居中列，左对齐或左缩进 4px）。
- 弹层：组件放 `desktop/components/subagent.go` 的 `SubagentCapsule`，内部用 `ui.PopoverBase`（与 `model_dropdown.go` 相同模式）在胶囊上方弹出 300px 宽、最大高 270px 的卡片（6–8px 圆角、4px 内边距、2px 行距、细边框/浮层阴影 token）：
  - 每行 28px：16px 状态点/spinner + 任务短标题（muted 13px）+ 右侧 11.5px 等宽耗时列；点击行关闭弹层并 `a.openSession(child.ID)`。
  - Esc 或再次点击胶囊关闭弹层（在组件 `KeyDown` 里处理 Esc 并消费事件，避免触发全局返回父会话快捷键）。

### 4. 子会话底部状态栏与 `Esc` 返回

当 `a.snap.Session.Parent != ""` 时，在 `conversation()` 底部 dock 的 `prompt()` 上方渲染 32px 安静状态栏（组件 `dcomp.SubagentStatusBar`，居中最大宽度与 composer 对齐）：
- 左侧 16px 状态图标：运行中 spinner，完成 `lucide.CheckCircle`（弱色），失败 `lucide.XCircle`（`Danger`），等待 `Warning`。
- 中间 `·` 分隔的 12px 浅灰单行元数据（溢出省略）：`状态词` · `耗时`（来自当前 session 对应 run 或 Entries 中 run 的起止时间；子会话打开时 `a.snap.Entries` 的 `Created`/`Finished` 可直接算出当前 run 耗时）· 短模型名（`shortModelName`）。
- 右侧 `返回主会话` 按钮（13px，`TextMuted`，hover 提亮，圆角 4px）+ `Esc` 键帽（12px 弱色小方框，窗口窄于 640 时隐藏键帽）。
- 快捷键：在 `a.prompt()` 所在会话页且 `s.Parent != ""` 时注册 `ui.Shortcut(0, ui.KeyEscape, ...)`，前置守卫：胶囊弹层未打开、设置录制未开启、无打开的对话框（复用现有 Esc 关闭逻辑的条件或确保弹层先消费事件），满足时调用 `a.openSession(s.Parent)`。
- 保留 `prompt()`：Brus 子会话是只读权限（`Mode: "read"`）但支持继续追问/引导，状态栏作为其上方信息条而不替换输入能力。

### 5. Summary 右侧面板内部重做（保留停靠）

保持 `summaryPanel()` 的宽度（336）、高度、40px 顶栏（`摘要` + 右侧 Summary/Right sidebar 切换图标）、以及和右侧 sidebar 的互斥逻辑不变；重做滚动区内容（`desktop/summary.go` + 可复用行组件放 `desktop/components/summary.go`）：

整体结构改为“紧凑分组卡片 + 少分割线 + 空区块隐藏”：
1. **概览卡片**（`layout.Card` 或带细边框/浅填充的圆角容器，内边距 2，行高 32，替代裸行+硬分割线）：
   - 分组小标题行（12px `TextMuted`，如 `概览`）+ 右侧 `⋮` 菜单（保留导出 Markdown、添加来源）。
   - 概览行采用 OpenCode 行规：16px 弱色图标（`pl 10, pr 10`）、13px 标签、右侧 12px 等宽数字计数/统计、chevron：
     - `变更 / Review`：右侧 `+N −M`（保留现有绿/红统计，有待审批时加 6px 橙色告警点），点击进入右侧 `files`（Diff）标签并关闭/切换侧边（保持现有 `openSideTab` 逻辑）。
     - `文件`：右侧文件计数 `fileCount`，点击进 Files 列表。
     - `终端`：右侧 chevron，点击进 Terminal。
     - `输出`：右侧 chevron，点击进 Output。
2. **子代理区块（仅在有子代理时显示；空态不再显示空提示，标题统一叫“子代理”）**：
   - 将中文 `subagents` 文案由 `子会话` 改为 `子代理`（与 OpenCode 中文术语一致；英文仍为 `Subagents`），并同步更新引用 `子会话` 的测试断言。
   - 标题行：`子代理`（12.5px Medium `TextMuted`）+ `CountPill` 计数 + 展开/收起 chevron（新增 `summarySubagentsOpen` 信号，默认展开）。
   - 行高 32px，视觉与 OpenCode 子代理事件行统一：状态色条（或 15px 状态图标）+ 去掉 `Child · ` 前缀的任务标题（13px）+ 右侧状态/耗时元数据（运行中显示 spinner/耗时，等待显示橙色 `需要你` 小字，失败显示红色 `失败`，完成显示 `12s` 或弱化对勾）+ 点击整行 `openSession(child.ID)`。
   - 超过 6 个时底部显示 `查看全部 N 个` 行内展开开关（避免长列表淹没 Tasks）。
3. **来源（有来源时才显示）**：保留紧凑行，统一成 32px 行高与 16px 弱色图标 + chevron 风格，去掉多余分割线，超过 6 个保留现有查看全部逻辑。
4. **任务**：保留可折叠 `SummarySectionToggle`，但**过滤掉属于 `delegate` 的子代理任务**（`task.Child != ""` 的任务已在子代理区块展示，避免同一子代理在 Subagents 和 Tasks 里重复出现）；非子代理工具/模型任务保留现有打开文件/预览行为。
5. **会话元数据页脚**：去掉硬分割线与四行大间距表格式对齐，改为一张弱色小卡片（或 12px 字号的两列紧凑网格）：
   - 第一行：`状态` 标签 + 现有 `conversationStatusPill`（右对齐）。
   - 第二行：`工作区` 值（右对齐截断）、`模型` 短名与 `用量` 合并为 1–2 行弱色 `·` 分隔文本（如 `brus · gpt-4.1` 与 `20.6k tokens · In 18.4k · Out 2.1k`），保留 `inOutShortFmt` 和成本信息。
   - 底部保留 `返回父会话` 按钮（当 `s.Parent != ""` 时，兼容 `TestSummaryShowsOverviewUsageAndParentEntry`），并保留总 token 紧凑值（如 `14.2k`）和 `In/Out` 明细文本，兼容现有断言。`TestSummaryAndRightSidebar` 目前断言 0 个子代理时也出现 `子会话` 标题，实现时更新该断言为“空时不显示子代理区块、有子代理时显示 `子代理`”。

### 6. 中英文 i18n（`desktop/i18n.go`）

新增 key（zh-Hans / en 成对）：
- `subagentRunning`：`运行中` / `Running`
- `subagentDone`：`已完成` / `Done`
- `subagentFailed`：复用/新增 `失败` / `Failed`（检查现有 `failed` 键避免重复）
- `subagentNeedsYou`：`需要你` / `Needs you`
- `subagentStopped`：`已停止` / `Stopped`
- `subagentCapsuleFmt`：`%d 个子代理运行中` / `%d subagents running`（英文单复数：`1 subagent running` / `%d subagents running`）
- `subagentCapsuleTitle`：无障碍标签 `运行中的子代理` / `Running subagents`
- `subagentViewChild`：`打开子代理会话` / `Open subagent session`
- `subagentToggleResult`：`展开结果` / `Expand result`、`subagentCollapseResult`：`收起结果` / `Collapse result`
- `subagentRunningPlaceholder`：`子代理正在运行…` / `Subagent is running…`
- `mainSession`：`返回主会话` / `Main session`（保留 `backToParent` 以兼容现有测试）
- `subagentsWaitingHint`：`%d 个等待你处理` / `%d need your attention`
- `viewAllCountFmt`：`查看全部 %d 个` / `View all %d`（若已有同义键则复用）

### 7. 文档更新

按 `AGENTS.md` 要求同步更新：
- `docs/architecture/desktop.md`：更新 Summary 内部结构说明、时间线 `delegate` 子代理事件行、运行胶囊与子会话状态栏 / `Esc` 返回、Task 派生字段说明。
- `docs/architecture/durable.md`：在涉及 Task/child 的段落补一句 `Snapshot.Tasks` 透出只读 `CallID` 与子会话最新 run 起止时间（无 schema 变更）。

## 测试与验证

1. **纯函数单测（先行）**：
   - `durable`：`Snapshot.details` 为 delegate task 填充 `CallID` 与 `Created/Finished`（用临时 SQLite 库测试，含子会话运行完成后 `Finished > 0`）；不破坏现有存储迁移/重启测试。
   - `desktop/trace_test.go`：`delegate` 生成子代理事件数据（`prompt` 首行提取、参数转义、无 prompt 回退、时长格式化 `formatSubagentElapsed`、状态映射、通过 `CallID` 匹配子会话）。
2. **UI Tester 测试**：
   - 时间线渲染子代理事件行：能看到中文/英文状态词与任务标题，点击主行调用 `openSession` 进入子会话；点击展开按钮显示结果预览而不触发跳转。
   - 运行胶囊：有 running 子会话时出现 `N 个子代理运行中`，点击打开弹层显示子代理行，点击行跳转；Esc 关闭弹层且不触发返回父会话。
   - 子会话底部状态栏：显示 `返回主会话` 与模型/状态文本；按 `Esc` 返回父会话（确保录制快捷键/弹层打开时不误触）。
   - Summary：空子代理时不显示 `暂无子会话`/`No subagents`，有子代理时显示升级行；Tasks 不重复列出 `Child != ""` 的任务；现有 `TestSummaryAndRightSidebar`、`TestSummaryShowsOverviewUsageAndParentEntry`、`TestSummaryToggleMutualExclusion`、中英文 i18n 测试按新设计同步调整并全部通过。
3. **预览图**：扩展 `redesign_test.go`（或新增测试辅助）在 `BRUS_PREVIEW_DIR` 下导出带 delegate 时间线行 + 运行胶囊 + 子会话状态栏 + 新版 Summary 的亮/暗色截图并人工查看。
4. **提交前检查（不 commit，仅验证）**：`gofmt -l` 检查改动文件、`go test ./desktop ./durable` 及项目 Makefile 中不依赖外部 C 编译器的测试/vet/build 项；`make race` 依赖 CGO 工具链，如本机不支持则说明原因。

## 交给实现者自行决定的小细节

- 胶囊阴影/边框具体复用 `components/theme` 哪个 elevation token（以现有 `ModelDropdown` 弹层一致为准）。
- 完成态色条用 `Success` 还是 `TextMuted`：默认用低干扰方案，以亮暗色截图对比可读性为准。
