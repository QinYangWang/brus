package desktop

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
)

const (
	localeEN     = "en"
	localeZhHans = "zh-Hans"
)

var (
	supportedLocales    = []string{localeEN, localeZhHans}
	preferenceLanguages = [...]string{"system", localeEN, localeZhHans}
)

func matchSupportedLocale(tag string) string {
	norm := i18n.Normalize(tag)
	if norm == "" {
		return localeEN
	}
	if m := i18n.Match([]string{norm}, supportedLocales); m != "" {
		return m
	}
	return localeEN
}

func (a *app) locale() string {
	switch a.lang {
	case 1:
		return localeEN
	case 2:
		return localeZhHans
	}
	if c := ui.Current(); c != nil {
		if loc := c.Locale(); loc != "" {
			return matchSupportedLocale(loc)
		}
	}
	if a.window != nil {
		if loc := mygo.App.Locale(); loc != "" {
			return matchSupportedLocale(loc)
		}
	}
	// Default headless ui.Tester instances without an explicit locale to zh-Hans
	// so existing Chinese UI assertions stay valid.
	return localeZhHans
}

func (a *app) isEN() bool { return a.locale() == localeEN }

func (a *app) setLanguage(idx int) {
	if idx < 0 || idx >= len(preferenceLanguages) {
		idx = 0
	}
	a.lang = idx
	setSig(a.langSig, idx)
	a.savePreferences()
	if a.window != nil {
		if idx == 0 {
			mygo.App.SetLocale("")
		} else {
			mygo.App.SetLocale(preferenceLanguages[idx])
		}
	}
	a.bump()
}

func (a *app) tr(key string) string {
	return translate(a.locale(), key)
}

func (a *app) trf(key string, args ...any) string {
	return fmt.Sprintf(translate(a.locale(), key), args...)
}

func translate(locale, key string) string {
	if locale == localeEN {
		if v, ok := messagesEN[key]; ok {
			return v
		}
	}
	if v, ok := messagesZH[key]; ok {
		return v
	}
	if v, ok := messagesEN[key]; ok {
		return v
	}
	return key
}

// canonicalPage maps both canonical IDs and legacy Chinese page names.
func canonicalPage(p string) string {
	switch p {
	case "projects", "项目":
		return "projects"
	case "devices", "设备":
		return "devices"
	case "providers", "提供商":
		return "providers"
	case "security", "安全与配置":
		return "security"
	case "plugins", "插件":
		return "plugins"
	case "appearance", "外观":
		return "appearance"
	case "general", "通用":
		return "general"
	case "shortcuts", "快捷指令":
		return "shortcuts"
	default:
		return p
	}
}

// canonicalDialog maps both canonical IDs and legacy Chinese dialog titles.
func canonicalDialog(d string) string {
	switch d {
	case "model", "选择模型":
		return "model"
	case "search", "搜索":
		return "search"
	case "add-project", "添加项目":
		return "add-project"
	case "new-project", "新建项目":
		return "new-project"
	case "choose-project", "选择项目":
		return "choose-project"
	default:
		return d
	}
}

// canonicalSideTab maps both canonical IDs and legacy Chinese tab names.
func canonicalSideTab(tab string) string {
	switch tab {
	case "", "new", "新标签页":
		return "new"
	case "changes", "变更", "files", "文件", "files-changes", "文件与变更":
		return "files"
	case "terminal", "终端":
		return "terminal"
	case "output", "输出":
		return "output"
	}
	if rest, ok := strings.CutPrefix(tab, "新标签页 "); ok {
		return "new:" + rest
	}
	if rest, ok := strings.CutPrefix(tab, "终端 "); ok {
		return "terminal:" + rest
	}
	if rest, ok := strings.CutPrefix(tab, "文件:"); ok {
		return "file:" + rest
	}
	return tab
}

func (a *app) sideTabLabel(tab string) string {
	id := canonicalSideTab(tab)
	switch id {
	case "new":
		return a.tr("tabNew")
	case "files":
		return a.tr("tabFilesChanges")
	case "terminal":
		return a.tr("tabTerminal")
	case "output":
		return a.tr("tabOutput")
	}
	if n, ok := strings.CutPrefix(id, "new:"); ok {
		return a.tr("tabNew") + " " + n
	}
	if n, ok := strings.CutPrefix(id, "terminal:"); ok {
		return a.tr("tabTerminal") + " " + n
	}
	if p, ok := strings.CutPrefix(id, "file:"); ok {
		return a.tr("tabFiles") + ":" + p
	}
	return tab
}

func (a *app) pageLabel(page string) string {
	switch canonicalPage(page) {
	case "projects":
		return a.tr("pageProjects")
	case "devices":
		return a.tr("pageDevices")
	case "providers":
		return a.tr("pageProviders")
	case "security":
		return a.tr("pageSecurity")
	case "plugins":
		return a.tr("pagePlugins")
	case "appearance":
		return a.tr("pageAppearance")
	case "general":
		return a.tr("pageGeneral")
	case "shortcuts":
		return a.tr("pageShortcuts")
	default:
		return page
	}
}

func (a *app) dialogLabel(d string) string {
	switch canonicalDialog(d) {
	case "model":
		return a.tr("dlgModel")
	case "search":
		return a.tr("dlgSearch")
	case "add-project", "new-project":
		return a.tr("dlgNewProject")
	case "choose-project":
		return a.tr("dlgChooseProject")
	default:
		return d
	}
}

func formatMonthDay(locale string, month, day int) string {
	if locale == localeEN {
		months := [...]string{"", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
		if month >= 1 && month <= 12 {
			return months[month] + " " + strconv.Itoa(day)
		}
	}
	return strconv.Itoa(month) + "月" + strconv.Itoa(day) + "日"
}

var messagesZH = map[string]string{
	// App / roles / errors
	"roleUser":          "你",
	"roleTool":          "工具",
	"err429":            "模型限流或额度已用尽（429）。请稍后重试，或切换其他模型。",
	"err401":            "模型认证失败（401），请检查密钥。",
	"connError":         "连接异常",
	"connNone":          "未连接",
	"connConnected":     "已连接",
	"connConnecting":    "连接中…",
	"connReconnecting":  "正在重连…",
	"reachedStart":      "已到会话开头",
	"none":              "暂无",
	"listSep":           "、",
	"hostLocal":         "本地",
	"hostRemote":        "远程",
	"newConversation":   "新对话",
	"newChat":           "新建对话",
	"search":            "搜索",
	"collapseSidebar":   "收起侧边栏",
	"expandSidebar":     "展开侧边栏",
	"settings":          "设置",
	"closeSettings":     "关闭设置",
	"summary":           "摘要",
	"rightSidebar":      "右侧边栏",
	"projects":          "项目",
	"allSessions":       "全部会话",
	"noSessions":        "暂无会话",
	"noProjectSessions": "该项目暂无会话",
	"recentChats":       "最近对话",
	"emptyHomeTitle":    "添加项目以开始使用",
	"emptyHomeSub":      "项目是你的一台设备上的文件夹。",
	"emptyProjTitle":    "暂无项目",
	"emptyProjSub":      "在设备上添加一个已授权的工作区，即可在其中开始会话。",
	"addProject":        "添加项目",

	// Status / task / policy
	"statusCompleted": "已完成",
	"statusRunning":   "运行中",
	"statusWaiting":   "等待审批",
	"statusChildren":  "等待子会话",
	"statusFailed":    "失败",
	"statusCancelled": "已取消",
	"statusUnknown":   "待核实",
	"taskTool":        "工具",
	"taskModel":       "模型",
	"taskSubmission":  "排队消息",
	"taskDefault":     "任务",
	"taskPending":     "待处理",
	"taskPreparing":   "准备中",
	"taskRunning":     "执行中",
	"taskWaiting":     "等待审批",
	"taskChildren":    "等待子会话",
	"taskDone":        "已完成",
	"taskFailed":      "失败",
	"taskUnknown":     "待核实",
	"taskCancelled":   "已取消",
	"policySafe":      "自动执行",
	"policyVerify":    "审批后写入",
	"policyNever":     "逐次审批",

	// Settings nav & pages
	"backToChat":             "返回对话",
	"groupPersonal":          "个人",
	"groupDevice":            "设备",
	"pageGeneral":            "通用",
	"pageAppearance":         "外观",
	"pageShortcuts":          "快捷指令",
	"pageDevices":            "设备",
	"pageProviders":          "提供商",
	"pageSecurity":           "安全与配置",
	"secIntro":               "管理 Beagle 本地安全守护与运行参数，保存后写入配置文件（不含密钥）：",
	"secUnsupported":         "当前连接不支持远程修改运行配置。",
	"secBeagleSection":       "Beagle 安全守护",
	"beagleStatusModel":      "BERT 模型已加载",
	"beagleStatusRules":      "内置规则守护中",
	"beagleStatusError":      "模型加载失败",
	"beagleStatusDisabled":   "已关闭",
	"beagleEnabled":          "启用 Beagle 检查",
	"beagleEnabledDesc":      "默认启用，在工具执行前检查危险命令与高风险操作（纯只读调用直接放行）。",
	"beagleBlock":            "拒绝危险操作",
	"beagleBlockDesc":        "拦截 sudo、curl、git push、递归删除根目录/当前目录等危险命令（trust 模式下同样生效）。",
	"beagleModelPath":        "Beagle 模型路径",
	"beagleModelPathDesc":    "可选，留空自动加载配置目录下的 models/beagle.brusm。",
	"protectedPaths":         "额外受保护路径",
	"protectedPathsDesc":     "逗号分隔的 glob 模式，写入或编辑时要求确认。",
	"secGuardSection":        "外部裁判模型（可选）",
	"guardURL":               "裁判接口地址",
	"guardURLDesc":           "留空不启用；仅允许 HTTPS 或本机回环 HTTP。密钥仍通过环境变量 BRUS_GUARD_API_KEY 提供。",
	"guardKind":              "裁判协议",
	"guardModel":             "裁判模型名",
	"guardModelDesc":         "OpenAI / Ollama 兼容模式默认 qwen2.5-coder:1.5b。",
	"secRuntimeSection":      "运行与扩展",
	"defaultMode":            "默认权限模式",
	"defaultModeDesc":        "CLI / 服务端新建会话的默认模式。",
	"secEffortDesc":          "CLI 新建会话的默认推理强度。",
	"maxTurns":               "最大轮数",
	"maxTurnsDesc":           "单次运行主会话的最大模型轮数（1–200）。",
	"compactTokens":          "压缩阈值（Tokens）",
	"compactTokensDesc":      "活跃分支超过此估算 Token 数时触发 SQLite 分段压缩。",
	"workers":                "并发 Worker 数",
	"workersDesc":            "后台任务池并发数（修改需重启生效）。",
	"titleModel":             "自动标题模型",
	"titleModelDesc":         "留空复用当前会话模型。",
	"skillsDirs":             "Skills 目录",
	"mcpEndpoint":            "MCP 接口地址",
	"pagePlugins":            "插件",
	"groupConfig":            "配置",
	"tabSkills":              "技能",
	"tabMCP":                 "MCP",
	"searchSkills":           "搜索技能",
	"searchMCP":              "搜索 MCP",
	"pluginAdd":              "添加",
	"pluginManage":           "管理",
	"pluginSave":             "保存",
	"pluginClear":            "清除",
	"skillsGlobal":           "全局",
	"skillsProject":          "项目",
	"skillsBuiltin":          "内置",
	"skillsEmptyBuiltin":     "内置技能未启用",
	"shipMode":               "发货",
	"chatMode":               "对话",
	"autonomyLocal":          "本地提交",
	"autonomyPR":             "创建 PR",
	"autonomyAutopilot":      "自动看护",
	"planSection":            "计划",
	"deliverySection":        "交付",
	"deliveryBranch":         "分支",
	"deliveryVerdict":        "验证裁决",
	"deliveryStatus":         "状态",
	"deliveryCommit":         "提交",
	"deliveryPR":             "PR",
	"deliveryLand":           "合入主分支",
	"deliveryDiscard":        "丢弃分支",
	"verdictPass":            "通过",
	"verdictFail":            "未通过",
	"verdictPending":         "待验证",
	"deliveryUnsupported":    "当前连接不支持操作交付分支",
	"skillsEmptyGlobal":      "未发现全局技能",
	"skillsEmptyProject":     "当前项目下暂无技能（可在 .brus/skills 或 .agents/skills 中添加）",
	"mcpEmpty":               "尚未配置或未发现 MCP 工具",
	"mcpToolsSection":        "已连接工具",
	"autoTitle":              "自动生成会话标题",
	"delegateEnabled":        "启用子代理工具（delegate）",
	"delegateEnabledDesc":    "修改需重启生效。",
	"askUserEnabled":         "启用提问工具（ask_user）",
	"askUserEnabledDesc":     "修改需重启生效。",
	"computerUseEnabled":     "启用桌面控制工具",
	"computerUseEnabledDesc": "修改需重启生效。",
	"secSave":                "保存配置",
	"secResetDefaults":       "恢复默认",
	"secSaved":               "配置已保存并立即生效。",
	"secSavedRestart":        "配置已保存；部分启动项需重启后生效。",
	"pageProjects":           "项目",
	"projectsDesc":           "你的会话所在的文件夹，按设备列出。",
	"projectChatCountFmt":    "%d 个会话",
	"projectChatCountOne":    "1 个会话",
	"switchDeviceSection":    "切换设备",
	"showLess":               "收起",
	"scrollUp":               "向上滚动",
	"scrollDown":             "向下滚动",
	"findProject":            "查找项目",
	"noProjectFound":         "未找到项目",
	"unselected":             "未选择",
	"refresh":                "刷新",
	"connStatus":             "连接状态",
	"workspace":              "工作区",
	"model":                  "模型",
	"yes":                    "是",
	"no":                     "否",
	"switchDeviceHint":       "切换设备会关闭当前对话并清空草稿。",
	"defaultModel":           "默认模型",
	"configureProviders":     "配置提供商",
	"noModels":               "当前设备暂无可用模型。",
	"availableModels":        "可用模型：",
	"defaultModelHint":       "默认模型仅用于新对话，不会保存到本机。",
	"newChatEffort":          "新对话的推理强度",
	"effortLabel":            "推理强度",
	"effortDefault":          "默认",
	"effortLow":              "低",
	"effortMedium":           "中",
	"effortHigh":             "高",
	"effortHint":             "推理强度会保存在本机，仅用于新对话。",
	"newChatMode":            "新对话的文件权限",
	"modeLabel":              "文件权限",
	"modeAsk":                "询问",
	"modeRead":               "只读",
	"modeWrite":              "写入",
	"modeTrust":              "信任",
	"trustSession":           "本会话信任",
	"trustSessionTip":        "信任本会话：立即批准当前操作，后续非禁止工具在本会话内不再逐次询问。",
	"modeHint":               "写入预先授权工作区文件修改；信任（类似 Pi）直接运行所有未被安全策略禁止的工具，不再逐次询问。只读会话仍只读。",
	"language":               "语言",
	"langSystem":             "自动",
	"langHint":               "语言设置会保存在本机，切换后立即生效。",
	"dlgModel":               "选择模型",
	"dlgSearch":              "搜索",
	"dlgNewProject":          "新建项目",
	"dlgChooseProject":       "选择项目",
	"grpModels":              "当前设备的模型",
	"phModels":               "搜索模型或提供方…",
	"current":                "当前",
	"grpSessions":            "会话",
	"phSessions":             "搜索会话或项目…",
	"grpDevices":             "设备",
	"phDevices":              "搜索设备…",
	"grpWorkspaces":          "已授权的工作区",
	"phWorkspaces":           "查找项目…",
	"loading":                "正在加载…",
	"noWorkspacesHint":       "暂无可用工作区，请检查设备的工作区配置。",
	"noMatches":              "没有匹配结果",
	"confirmOpen":            "打开",
	"dismissClose":           "关闭",

	// Appearance
	"appearanceDesc": "自定义对话内容的显示方式和界面主题。",
	"secChat":        "聊天",
	"chatSteps":      "对话步骤",
	"chatStepsDesc":  "选择是否默认展开工具调用详情。",
	"optDefault":     "默认",
	"optVerbose":     "详细",
	"secAppearance":  "外观",
	"theme":          "主题",
	"themeSystem":    "跟随系统",
	"themeLight":     "浅色",
	"themeDark":      "深色",
	"font":           "字体",
	"fontSystem":     "系统默认",
	"fontSize":       "对话字号",

	// Shortcuts
	"shortcutsDesc":       "使用键盘快捷指令快速切换对话和控制窗口。",
	"searchShortcuts":     "搜索快捷指令…",
	"searchShortcutsLbl":  "搜索快捷指令",
	"secNavigation":       "导航",
	"secChatInput":        "对话输入",
	"actSearch":           "搜索对话",
	"actNew":              "新建对话",
	"actBack":             "后退",
	"actForward":          "前进",
	"actSidebar":          "切换侧边栏",
	"actSettings":         "打开设置",
	"recordHint":          "按下 %s + 字母或数字，可加 Shift。Esc 取消。",
	"shortcutReserved":    "此组合键用于系统或文本编辑，请换一个。",
	"shortcutConflict":    "此组合键已用于「%s」。",
	"deleteShortcut":      "删除",
	"cancelRecord":        "取消录制",
	"addShortcutPrefix":   "添加",
	"addShortcutSuffix":   "快捷键",
	"send":                "发送",
	"newline":             "换行",
	"noMatchingShortcuts": "没有匹配的快捷指令",
	"resetShortcuts":      "恢复默认快捷键",

	// Conversation / inspector
	"earlierMessages":  "更早消息",
	"scrollToBottom":   "回到底部",
	"liveOutput":       "实时输出",
	"thoughtTitle":     "思考过程",
	"thinkingLive":     "正在思考…",
	"receivingReply":   "正在接收 Brus 的回复…",
	"runningTool":      "正在执行工具…",
	"generatingReply":  "正在生成回复…",
	"awaitingVerify":   "等待核实",
	"verifyDetail":     "写入可能已生效，请先核实磁盘结果。",
	"approvalDetail":   "检查参数与差异后再批准或拒绝。",
	"childrenDetail":   "子会话完成后会自动继续。",
	"runFailed":        "运行失败",
	"runFailedDetail":  "本次运行未完成，请检查后重试。",
	"cancelledDetail":  "本次运行已取消，可继续发送消息。",
	"syncing":          "同步中",
	"loadingSession":   "正在读取会话…",
	"emptyConvTitle":   "今天想做什么？",
	"emptyConvNoMsg":   "这个会话还没有消息。",
	"emptyConvSub":     "点击一个建议填入草稿，或直接描述你的任务。",
	"sug1":             "梳理项目结构与入口",
	"sug2":             "检查当前实现的问题",
	"sug3":             "为关键逻辑补充测试",
	"expandToolOut":    "展开工具输出",
	"collapseToolOut":  "折叠工具输出",
	"toolOutputLines":  "工具输出 · %d 行",
	"approveOnce":      "仅批准一次",
	"approveVerified":  "我已核实执行结果",
	"reject":           "拒绝",
	"runDetails":       "运行详情",
	"status":           "状态",
	"run":              "运行",
	"eventsFmt":        "事件  %d",
	"parentSession":    "父会话  ",
	"backToParent":     "返回父会话",
	"usage":            "用量",
	"totalTokensFmt":   "合计 %d tokens",
	"pageTokensFmt":    "本页 %d tokens",
	"inOutTokensFmt":   "输入 %d · 输出 %d",
	"forkSession":      "分叉会话",
	"tasks":            "任务",
	"doneCountFmt":     "%d/%d 完成",
	"noTasks":          "暂无任务",
	"permissionPrefix": "权限 ",
	"attemptPrefix":    "尝试 ",
	"childPrefix":      "子会话  ",
	"openChild":        "打开子会话",

	// Prompt
	"msgLabel":            "消息",
	"msgPlaceholder":      "随心输入…",
	"stop":                "停止",
	"attach":              "添加附件",
	"chooseProject":       "选择项目",
	"chooseProjectTip":    "选择项目：",
	"removePrefix":        "移除 ",
	"pickerOtherGroup":    "其他模型",
	"pickerModelFallback": "模型",
	"pickerTriggerLabel":  "选择模型与思考等级",
	"pickerSearchPh":      "搜索模型或提供商…",
	"pickerSearchLabel":   "搜索模型",
	"pickerListLabel":     "模型列表",
	"pickerEmpty":         "没有匹配的模型",
	"pickerEffortTitle":   "思考等级",
	"pickerEffortSlider":  "思考等级滑动条",
	"ddSelectModels":      "选择模型",
	"ddSelectedCountFmt":  "已选 %d 个模型",
	"ddSearchPlaceholder": "搜索模型…",
	"ddSearchSuffix":      "搜索",
	"ddSelectAllLabel":    "全选模型",
	"ddSelectAll":         "全选",
	"ddClearLabel":        "清空模型选择",
	"ddClear":             "清空",
	"ddEmpty":             "没有匹配的模型",

	// Trace
	"thinking":      "思考中",
	"thinkingDots":  "思考中…",
	"runningSecFmt": "正在运行 %d 秒",
	"elapsedSecFmt": "耗时 %d秒",
	"toolOutput":    "工具输出",
	"searched":      "已搜索",
	"searchedFmt":   "已搜索 %s",
	"editToInput":   "编辑到输入框",
	"editMsgKey":    "编辑消息:",
	"copyMessage":   "复制消息内容",
	"copyMsgKey":    "复制消息:",
	"copyReply":     "复制回复",
	"copyFailed":    "复制失败：",
	"preparingCtx":  "正在准备模型上下文…",

	// Summary & side panel
	"tabNew":              "新标签页",
	"tabFilesChanges":     "文件与变更",
	"tabTerminal":         "终端",
	"tabOutput":           "输出",
	"tabFiles":            "文件",
	"terminalExited":      "已退出",
	"terminalRestart":     "重启终端",
	"terminalUnavailable": "无法启动终端。",
	"fileList":            "文件列表",
	"pendingApproval":     "待审批",
	"tokensLabel":         "Token 用量",
	"inOutShortFmt":       "输入 %s · 输出 %s",
	"closeSummary":        "关闭摘要",
	"changes":             "更改",
	"viewChanges":         "查看文件变更",
	"changeSuffix":        " · 变更",
	"noChanges":           "暂无文件更改",
	"outputs":             "输出内容",
	"exportMD":            "导出会话 Markdown",
	"createOutput":        "创建输出内容",
	"lastReply":           "最近一次回复",
	"sources":             "来源",
	"addSource":           "添加来源附件",
	"noSources":           "暂无来源",
	"viewAll":             "查看全部",
	"sessionInfo":         "会话信息",
	"usageSummaryFmt":     "用量  %d tokens（输入 %d · 输出 %d）",
	"closeTabPrefix":      "关闭标签 ",
	"closeTabKey":         "关闭标签:",
	"newTab":              "新建标签",
	"collapseRight":       "收起右侧边栏",
	"searchFileOrURL":     "搜索文件或输入 URL",
	"link":                "链接",
	"linkNoFetch":         "当前运行时仅连接已配置的模型与 MCP 服务，不支持直接抓取网页。可复制链接后用模型或 MCP 工具读取。",
	"copyLink":            "复制链接",
	"linkCopied":          "链接已复制到剪贴板",
	"open":                "打开",
	"sideChat":            "侧边聊天",
	"noFileChanges":       "暂无文件变更",
	"noFileChangeSub":     "Agent 修改工作区文件后，变更与审批会显示在这里。",
	"changeView":          "变更视图",
	"diff":                "差异",
	"proposal":            "提案",
	"exportMDBtn":         "导出 Markdown",
	"noAssistantReply":    "暂无助手回复",
	"searchFiles":         "搜索文件",
	"kindChange":          "变更",
	"kindTaskFile":        "任务文件",
	"kindAttachment":      "附件",
	"fileBodyMissing":     "（当前快照未包含该文件正文）",
	"noFiles":             "暂无可显示的文件。附件、变更与任务涉及的文件会列在这里。",
	"backToFiles":         "返回文件列表",
	"exportFailed":        "导出失败：",
	"exportedTo":          "已导出到 ",

	// Attachments
	"attRegularOnly": "只能添加可读取的普通文件",
	"attReadFailed":  "无法读取 %s",
	"attTooLarge":    "附件总大小超过 128 KiB",
	"attNotUTF8":     "%s 不是 UTF-8 文本文件",
	"attTotalLarge":  "消息与附件合计不能超过 128 KiB",
	"attDialogTitle": "添加文本附件",
	"attDialogMsg":   "发送时，文件名和文本内容会随消息提交到当前设备和模型。请勿添加密钥或敏感信息。",
	"attOpenFailed":  "无法打开文件选择器",

	// Providers
	"providersDesc":      "在 Brus 中配置 API 密钥或订阅账号。密钥在运行时所在设备上加密保存，保存后模型立即生效。",
	"noProviders":        "尚未配置提供商",
	"loadingProviders":   "正在加载提供商…",
	"modelServices":      "模型服务",
	"provIntro":          "管理 API 密钥和订阅账号。凭据在当前设备上加密保存。",
	"modelsListPrefix":   "模型列表 ",
	"keepOneModel":       "至少保留一个模型，或删除该提供商",
	"updatedModelsFmt":   "已更新 %s 的模型列表（%d 个）",
	"providerMenuPrefix": "提供商操作 ",
	"moreActions":        "更多操作",
	"viewModels":         "查看模型列表",
	"noRegModels":        " 暂无已注册的模型",
	"modelsSuffix":       " 模型：",
	"deleteProvider":     "删除提供商",
	"deletedProvider":    "已删除提供商 ",
	"add":                "添加",
	"addProvider":        "添加提供商",
	"searchProvider":     "搜索提供商",
	"subscription":       "订阅",
	"apiKeySection":      "API 密钥",
	"providerHelp":       "提供商帮助",
	"providerHelp1":      "提供商由 Brus 独立管理，Magpie 只是 API 密钥预设之一。",
	"providerHelp2":      "密钥与订阅令牌由运行时加密保存。保存后其模型会出现在会话输入框的模型选择器中。",
	"addAPIProvider":     "添加 API 密钥提供商",
	"addSubPrefix":       "添加订阅： ",
	"closeForm":          "关闭表单",
	"providerPreset":     "服务商预设",
	"selectPreset":       "选择服务商预设",
	"endpointURL":        "接口地址",
	"apiProtocol":        "接口协议",
	"apiKey":             "API 密钥",
	"modelsFormLabel":    "模型",
	"selectModelsEnable": "选择要启用的模型",
	"leaveEmptyFetch":    "留空则保存时自动拉取全部模型",
	"saveProvider":       "保存提供商",
	"addedProviderFmt":   "已添加提供商 %s，模型可在输入框切换",
	"fetchModels":        "拉取模型列表",
	"fetchedModelsFmt":   "已获取 %d 个模型，可在下拉框中勾选",
	"subLoginOK":         "订阅登录成功，模型已可用",
	"waitingLogin":       "正在等待登录完成…",
	"deviceCodePrefix":   "设备码：",
	"copyDeviceCode":     "复制设备码",
	"openBrowserLogin":   "打开浏览器登录",
	"autoCompleteHint":   "登录中会自动完成",
	"pasteAuthURL":       "粘贴授权链接或授权码",
	"pasteAuthURLPh":     "粘贴浏览器地址栏完整链接…",
	"completeLogin":      "完成登录",
	"subFormDesc":        "登录订阅账号，或从本机已登录的工具凭证导入。",
	"browserDeviceLogin": "浏览器 / 设备登录",
	"importLocalSub":     "从本机已登录账号导入",
	"importedSubPrefix":  "已从本机导入 ",
	"orPasteSubToken":    "或粘贴订阅令牌",
	"subTokenPh":         "粘贴订阅访问令牌或 API 密钥…",
	"subTokenLabel":      "订阅令牌",
	"addSubscription":    "添加订阅",
	"addedSubPrefix":     "已添加订阅 ",
	"presetOllama":       "Ollama（本地）",
	"presetOllamaHint":   "本地免密钥",
	"presetMagpie":       "magpie（本机）",
	"presetMagpieHint":   "例如 magpie",
	"presetCustom":       "自定义 OpenAI 兼容",
	"presetGLM":          "智谱 GLM",
	"presetSilicon":      "硅基流动 SiliconFlow",

	// Projects & session menu
	"createProject":              "创建项目",
	"projectName":                "项目名称",
	"projectNamePh":              "输入项目名称",
	"sourceFolder":               "源文件夹",
	"server":                     "服务器",
	"chooseFolder":               "选择文件夹",
	"folderPath":                 "文件夹路径",
	"folderPathPh":               "/path/to/project",
	"createProjectHint":          "项目将保存会话关联的工作区文件夹，重启后仍然保留。",
	"cancel":                     "取消",
	"save":                       "保存",
	"archive":                    "归档",
	"rename":                     "重命名",
	"renameSession":              "重命名会话",
	"pin":                        "置顶",
	"unpin":                      "取消置顶",
	"pinProject":                 "置顶项目",
	"unpinProject":               "取消置顶项目",
	"archiveProjectChats":        "归档该项目聊天",
	"sortChats":                  "聊天排序方式",
	"sortRecent":                 "最近更新",
	"sortName":                   "名称",
	"filterChats":                "筛选条件",
	"filterAll":                  "全部",
	"filterRunning":              "运行中",
	"filterWaiting":              "等待审批",
	"collapseAllProjects":        "折叠所有项目",
	"expandAllProjects":          "展开所有项目",
	"overview":                   "概览",
	"review":                     "审查",
	"subagents":                  "子代理",
	"noSubagents":                "暂无子代理",
	"subagentNeedsYou":           "需要你",
	"subagentDone":               "已完成",
	"subagentStopped":            "已停止",
	"subagentRunningOne":         "1 个子代理运行中",
	"subagentRunningFmt":         "%d 个子代理运行中",
	"subagentCapsuleA11y":        "运行中的子代理",
	"subagentToggleResult":       "展开子代理结果",
	"subagentHideResult":         "收起子代理结果",
	"subagentRunningPlaceholder": "子代理正在运行，完成后可在此查看结果摘要。",
	"mainSession":                "返回主会话",
	"viewAllSubagentsFmt":        "查看全部 %d 个子代理",
	"showFewerSubagents":         "收起子代理列表",
	"tokensUnit":                 "Tokens",
	"inputShort":                 "输入",
	"outputShort":                "输出",
	"noBackgroundTasks":          "暂无任务",
	"moreOptions":                "更多选项",
	"copy":                       "复制",
	"copyConvName":               "会话名称",
	"copyConvID":                 "会话 ID",
	"copyProjectName":            "项目名称",
	"delete":                     "删除",
	"questionTitle":              "需要你的确认",
	"questionCustomPh":           "输入自定义回复…",
	"questionSubmit":             "提交回答",
	"askVerb":                    "询问",
	"removeProject":              "移除项目",
	"removeProjectConfirmFmt":    "确定要从 Brus 中移除项目「%s」吗？这将清除该项目在 Brus 中的聊天记录，但不会删除本地文件夹和文件。",
	"removeProjectLocalSafe":     "本地文件不会被删除。",
	"addWorkspaceUnsupported":    "当前连接不支持在线创建项目",
	"removeWorkspaceUnsupported": "当前连接不支持移除项目",

	// Paw Squad
	"squad":             "汪汪队",
	"newSquadMember":    "新建成员",
	"editSquadMember":   "编辑成员",
	"createSquadMember": "加入汪汪队",
	"newSquadMemberSub": "为你管理一组会话",
	"squadNamePh":       "成员名称",
	"squadOptions":      "汪汪队选项",
	"projectOptions":    "项目选项",
	"customizeAvatar":   "自定义头像",
	"edit":              "编辑",

	// Bot Avatar Studio
	"avatarTitle":            "狗狗头像",
	"avatarRandomize":        "随机生成",
	"avatarTabBreeds":        "品种",
	"avatarTabAccessories":   "配饰",
	"avatarTabPresets":       "预设",
	"avatarHat":              "帽子",
	"avatarGlasses":          "眼镜",
	"avatarAudio":            "耳机",
	"avatarHeadphones":       "头戴耳机",
	"avatarTrinket":          "饰品",
	"avatarReset":            "重置",
	"avatarDone":             "完成",
	"avatarNone":             "无",
	"avatarBreed_shiba":      "柴犬",
	"avatarBreed_corgi":      "柯基",
	"avatarBreed_frenchie":   "法斗",
	"avatarBreed_poodle":     "贵宾",
	"avatarBreed_husky":      "哈士奇",
	"avatarBreed_dachshund":  "腊肠",
	"avatarBreed_dahuang":    "大黄",
	"avatarBreed_tusong":     "土松",
	"avatarBreed_tiebaojin":  "铁包金",
	"avatarBreed_huagou":     "花狗",
	"avatarHat_none":         "无",
	"avatarHat_cap":          "鸭舌帽",
	"avatarHat_beanie":       "毛线帽",
	"avatarHat_detective":    "侦探帽",
	"avatarHat_crown":        "皇冠",
	"avatarHat_sailor":       "水手帽",
	"avatarEye_none":         "无",
	"avatarEye_round":        "圆框",
	"avatarEye_shades":       "墨镜",
	"avatarEye_monocle":      "单片镜",
	"avatarTrinket_none":     "无",
	"avatarTrinket_bowtie":   "领结",
	"avatarTrinket_scarf":    "围巾",
	"avatarTrinket_sparkle":  "星光",
	"avatarTrinket_collar":   "项圈",
	"avatarSwatch_neutral":   "纯白",
	"avatarSwatch_blue":      "天蓝",
	"avatarSwatch_violet":    "鸢尾紫",
	"avatarSwatch_rose":      "玫瑰粉",
	"avatarSwatch_coral":     "珊瑚橙",
	"avatarSwatch_amber":     "琥珀黄",
	"avatarSwatch_sage":      "鼠尾草绿",
	"avatarSwatch_teal":      "薄荷绿",
	"avatarSwatch_slate":     "岩灰",
	"avatarPreset_Detective": "侦探",
	"avatarPreset_Studio":    "工作室",
	"avatarPreset_Cozy":      "暖冬",
	"avatarPreset_Sailor":    "水手",
	"avatarPreset_Royal":     "皇家",
	"avatarPreset_Classic":   "经典",
}

var messagesEN = map[string]string{
	// App / roles / errors
	"roleUser":          "You",
	"roleTool":          "Tool",
	"err429":            "Model rate limit or quota reached (429). Retry later or switch models.",
	"err401":            "Model authentication failed (401). Check your API key.",
	"connError":         "Connection error",
	"connNone":          "Disconnected",
	"connConnected":     "Connected",
	"connConnecting":    "Connecting…",
	"connReconnecting":  "Reconnecting…",
	"reachedStart":      "Reached the start of this conversation",
	"none":              "None",
	"listSep":           ", ",
	"hostLocal":         "Local",
	"hostRemote":        "Remote",
	"newConversation":   "New conversation",
	"newChat":           "New chat",
	"search":            "Search",
	"collapseSidebar":   "Collapse sidebar",
	"expandSidebar":     "Expand sidebar",
	"settings":          "Settings",
	"closeSettings":     "Close settings",
	"summary":           "Summary",
	"rightSidebar":      "Right sidebar",
	"projects":          "Projects",
	"allSessions":       "All chats",
	"noSessions":        "No chats yet",
	"noProjectSessions": "No chats in this project",
	"recentChats":       "Recent chats",
	"emptyHomeTitle":    "Add a project to get started",
	"emptyHomeSub":      "A project is a folder on one of your devices.",
	"emptyProjTitle":    "No projects yet",
	"emptyProjSub":      "Add an authorized workspace on a device to start a chat in it.",
	"addProject":        "Add project",

	// Status / task / policy
	"statusCompleted": "Completed",
	"statusRunning":   "Running",
	"statusWaiting":   "Needs approval",
	"statusChildren":  "Waiting on child",
	"statusFailed":    "Failed",
	"statusCancelled": "Cancelled",
	"statusUnknown":   "Needs verification",
	"taskTool":        "Tool",
	"taskModel":       "Model",
	"taskSubmission":  "Queued message",
	"taskDefault":     "Task",
	"taskPending":     "Pending",
	"taskPreparing":   "Preparing",
	"taskRunning":     "Running",
	"taskWaiting":     "Needs approval",
	"taskChildren":    "Waiting on child",
	"taskDone":        "Done",
	"taskFailed":      "Failed",
	"taskUnknown":     "Needs verification",
	"taskCancelled":   "Cancelled",
	"policySafe":      "Automatic",
	"policyVerify":    "Approve write",
	"policyNever":     "Approve each time",

	// Settings nav & pages
	"backToChat":             "Back to chat",
	"groupPersonal":          "Personal",
	"groupDevice":            "Device",
	"pageGeneral":            "General",
	"pageAppearance":         "Appearance",
	"pageShortcuts":          "Shortcuts",
	"pageDevices":            "Devices",
	"pageProviders":          "Providers",
	"pageSecurity":           "Security & Config",
	"secIntro":               "Manage Beagle local safety checks and runtime settings saved to config.json (no secrets stored):",
	"secUnsupported":         "This connection does not support editing runtime settings.",
	"secBeagleSection":       "Beagle Guard",
	"beagleStatusModel":      "BERT model loaded",
	"beagleStatusRules":      "Built-in rules active",
	"beagleStatusError":      "Model failed to load",
	"beagleStatusDisabled":   "Disabled",
	"beagleEnabled":          "Enable Beagle checks",
	"beagleEnabledDesc":      "Enabled by default; evaluates risky tool calls before execution (read-only calls bypass).",
	"beagleBlock":            "Block dangerous operations",
	"beagleBlockDesc":        "Blocks sudo, curl, git push, and destructive recursive deletes even in trust mode.",
	"beagleModelPath":        "Beagle model path",
	"beagleModelPathDesc":    "Optional; leave blank to auto-load models/beagle.brusm next to the database.",
	"protectedPaths":         "Extra protected paths",
	"protectedPathsDesc":     "Comma-separated glob patterns requiring confirmation on write/edit.",
	"secGuardSection":        "External Judge (Optional)",
	"guardURL":               "Judge endpoint URL",
	"guardURLDesc":           "Optional HTTPS or loopback HTTP endpoint. API key stays in BRUS_GUARD_API_KEY.",
	"guardKind":              "Judge protocol",
	"guardModel":             "Judge model",
	"guardModelDesc":         "Defaults to qwen2.5-coder:1.5b for OpenAI/Ollama endpoints.",
	"secRuntimeSection":      "Runtime & Extensions",
	"defaultMode":            "Default permission mode",
	"defaultModeDesc":        "Default mode for CLI / server new sessions.",
	"secEffortDesc":          "Default reasoning effort for CLI new sessions.",
	"maxTurns":               "Max turns",
	"maxTurnsDesc":           "Maximum model turns per main run (1–200).",
	"compactTokens":          "Compact threshold (tokens)",
	"compactTokensDesc":      "Triggers SQLite epoch compaction when active branch exceeds this estimate.",
	"workers":                "Worker concurrency",
	"workersDesc":            "Background task pool size (restart required).",
	"titleModel":             "Auto-title model",
	"titleModelDesc":         "Leave blank to reuse the session model.",
	"skillsDirs":             "Skills directories",
	"mcpEndpoint":            "MCP endpoint URL",
	"pagePlugins":            "Plugins",
	"groupConfig":            "Configuration",
	"tabSkills":              "Skills",
	"tabMCP":                 "MCP",
	"searchSkills":           "Search skills",
	"searchMCP":              "Search MCP",
	"pluginAdd":              "Add",
	"pluginManage":           "Manage",
	"pluginSave":             "Save",
	"pluginClear":            "Clear",
	"skillsGlobal":           "Global",
	"skillsProject":          "Project",
	"skillsBuiltin":          "Built-in",
	"skillsEmptyBuiltin":     "Built-in skills are disabled",
	"shipMode":               "Ship",
	"chatMode":               "Chat",
	"autonomyLocal":          "Local",
	"autonomyPR":             "PR",
	"autonomyAutopilot":      "Autopilot",
	"planSection":            "Plan",
	"deliverySection":        "Delivery",
	"deliveryBranch":         "Branch",
	"deliveryVerdict":        "Verdict",
	"deliveryStatus":         "Status",
	"deliveryCommit":         "Commit",
	"deliveryPR":             "PR",
	"deliveryLand":           "Land",
	"deliveryDiscard":        "Discard",
	"verdictPass":            "PASS",
	"verdictFail":            "FAIL",
	"verdictPending":         "Pending",
	"deliveryUnsupported":    "This connection does not support landing or discarding deliveries",
	"skillsEmptyGlobal":      "No global skills found",
	"skillsEmptyProject":     "No project skills found (add SKILL.md under .brus/skills or .agents/skills)",
	"mcpEmpty":               "No MCP tools configured or discovered",
	"mcpToolsSection":        "Connected tools",
	"autoTitle":              "Auto-generate session titles",
	"delegateEnabled":        "Enable delegate subagent",
	"delegateEnabledDesc":    "Restart required to take effect.",
	"askUserEnabled":         "Enable ask_user tool",
	"askUserEnabledDesc":     "Restart required to take effect.",
	"computerUseEnabled":     "Enable computer use tools",
	"computerUseEnabledDesc": "Restart required to take effect.",
	"secSave":                "Save config",
	"secResetDefaults":       "Reset defaults",
	"secSaved":               "Settings saved and applied.",
	"secSavedRestart":        "Settings saved; some startup options require a restart.",
	"pageProjects":           "Projects",
	"projectsDesc":           "Folders where your chats run, grouped by device.",
	"projectChatCountFmt":    "%d chats",
	"projectChatCountOne":    "1 chat",
	"switchDeviceSection":    "Switch device",
	"showLess":               "Show less",
	"scrollUp":               "Scroll up",
	"scrollDown":             "Scroll down",
	"findProject":            "Find projects",
	"noProjectFound":         "No projects found",
	"unselected":             "Unselected",
	"refresh":                "Refresh",
	"connStatus":             "Status",
	"workspace":              "Workspaces",
	"model":                  "Models",
	"yes":                    "Yes",
	"no":                     "No",
	"switchDeviceHint":       "Switching devices closes the current chat and clears the draft.",
	"defaultModel":           "Default model",
	"configureProviders":     "Configure providers",
	"noModels":               "No models available on this device.",
	"availableModels":        "Available models: ",
	"defaultModelHint":       "Default model applies only to new chats and is not saved locally.",
	"newChatEffort":          "Reasoning effort for new chats",
	"effortLabel":            "Effort",
	"effortDefault":          "Default",
	"effortLow":              "Low",
	"effortMedium":           "Medium",
	"effortHigh":             "High",
	"effortHint":             "Effort is saved locally and applies only to new chats.",
	"newChatMode":            "File permissions for new chats",
	"modeLabel":              "File permissions",
	"modeAsk":                "Ask",
	"modeRead":               "Read-only",
	"modeWrite":              "Write",
	"modeTrust":              "Trust",
	"trustSession":           "Trust this session",
	"trustSessionTip":        "Trust this session: approve now and run subsequent non-blocked tools without asking again.",
	"modeHint":               "Write pre-authorizes file edits. Trust (like Pi) runs all tools directly without per-call prompts, except policy-blocked calls and read-only sessions.",
	"language":               "Language",
	"langSystem":             "System",
	"langHint":               "Language is saved locally and updates immediately.",
	"dlgModel":               "Select model",
	"dlgSearch":              "Search",
	"dlgNewProject":          "New project",
	"dlgChooseProject":       "Choose project",
	"grpModels":              "Models on this device",
	"phModels":               "Search models or providers…",
	"current":                "Current",
	"grpSessions":            "Chats",
	"phSessions":             "Search chats or projects…",
	"grpDevices":             "Devices",
	"phDevices":              "Search devices…",
	"grpWorkspaces":          "Authorized workspaces",
	"phWorkspaces":           "Find project…",
	"loading":                "Loading…",
	"noWorkspacesHint":       "No workspaces available. Check the device configuration.",
	"noMatches":              "No matching results",
	"confirmOpen":            "Open",
	"dismissClose":           "Close",

	// Appearance
	"appearanceDesc": "Customize how conversations and the interface theme look.",
	"secChat":        "Chat",
	"chatSteps":      "Conversation steps",
	"chatStepsDesc":  "Choose whether tool call details start expanded.",
	"optDefault":     "Default",
	"optVerbose":     "Verbose",
	"secAppearance":  "Appearance",
	"theme":          "Theme",
	"themeSystem":    "System",
	"themeLight":     "Light",
	"themeDark":      "Dark",
	"font":           "Font",
	"fontSystem":     "System default",
	"fontSize":       "Message size",

	// Shortcuts
	"shortcutsDesc":       "Use keyboard shortcuts to switch chats and control the window.",
	"searchShortcuts":     "Search shortcuts…",
	"searchShortcutsLbl":  "Search shortcuts",
	"secNavigation":       "Navigation",
	"secChatInput":        "Chat input",
	"actSearch":           "Search chats",
	"actNew":              "New chat",
	"actBack":             "Back",
	"actForward":          "Forward",
	"actSidebar":          "Toggle sidebar",
	"actSettings":         "Open settings",
	"recordHint":          "Press %s + a letter or number, optionally with Shift. Esc cancels.",
	"shortcutReserved":    "This shortcut is reserved by the system or text editing.",
	"shortcutConflict":    "This shortcut is already assigned to \"%s\".",
	"deleteShortcut":      "Remove ",
	"cancelRecord":        "Cancel recording",
	"addShortcutPrefix":   "Add ",
	"addShortcutSuffix":   " shortcut",
	"send":                "Send",
	"newline":             "New line",
	"noMatchingShortcuts": "No matching shortcuts",
	"resetShortcuts":      "Reset shortcuts",

	// Conversation / inspector
	"earlierMessages":  "Earlier messages",
	"scrollToBottom":   "Scroll to bottom",
	"liveOutput":       "Live output",
	"thoughtTitle":     "Thought",
	"thinkingLive":     "Thinking…",
	"receivingReply":   "Receiving reply from Brus…",
	"runningTool":      "Running tool…",
	"generatingReply":  "Generating reply…",
	"awaitingVerify":   "Needs verification",
	"verifyDetail":     "A write or action may have already run. Verify the result first.",
	"approvalDetail":   "Review the arguments and diff before approving or rejecting.",
	"childrenDetail":   "Resumes automatically once child chats complete.",
	"runFailed":        "Run failed",
	"runFailedDetail":  "This run did not complete. Check the details and retry.",
	"cancelledDetail":  "This run was cancelled. You can send another message.",
	"syncing":          "Syncing",
	"loadingSession":   "Loading chat…",
	"emptyConvTitle":   "What would you like to do?",
	"emptyConvNoMsg":   "This chat has no messages yet.",
	"emptyConvSub":     "Pick a suggestion to fill the draft, or describe your task.",
	"sug1":             "Map project structure and entrypoints",
	"sug2":             "Inspect the current implementation for issues",
	"sug3":             "Add tests for critical logic",
	"expandToolOut":    "Expand tool output",
	"collapseToolOut":  "Collapse tool output",
	"toolOutputLines":  "Tool output · %d lines",
	"approveOnce":      "Approve once",
	"approveVerified":  "I verified the result",
	"reject":           "Reject",
	"runDetails":       "Run details",
	"status":           "Status",
	"run":              "Run",
	"eventsFmt":        "Events  %d",
	"parentSession":    "Parent  ",
	"backToParent":     "Back to parent",
	"usage":            "Usage",
	"totalTokensFmt":   "Total %d tokens",
	"pageTokensFmt":    "This page %d tokens",
	"inOutTokensFmt":   "Input %d · Output %d",
	"forkSession":      "Fork chat",
	"tasks":            "Tasks",
	"doneCountFmt":     "%d/%d done",
	"noTasks":          "No tasks yet",
	"permissionPrefix": "Policy ",
	"attemptPrefix":    "Attempt ",
	"childPrefix":      "Child  ",
	"openChild":        "Open child chat",

	// Prompt
	"msgLabel":            "Message",
	"msgPlaceholder":      "Ask anything…",
	"stop":                "Stop",
	"attach":              "Attach file",
	"chooseProject":       "Choose project",
	"chooseProjectTip":    "Choose project: ",
	"removePrefix":        "Remove ",
	"pickerOtherGroup":    "Other models",
	"pickerModelFallback": "Model",
	"pickerTriggerLabel":  "Select model and reasoning effort",
	"pickerSearchPh":      "Search models or providers…",
	"pickerSearchLabel":   "Search models",
	"pickerListLabel":     "Models",
	"pickerEmpty":         "No matching models",
	"pickerEffortTitle":   "Reasoning effort",
	"pickerEffortSlider":  "Reasoning effort slider",
	"ddSelectModels":      "Select models",
	"ddSelectedCountFmt":  "%d models selected",
	"ddSearchPlaceholder": "Search models…",
	"ddSearchSuffix":      " search",
	"ddSelectAllLabel":    "Select all models",
	"ddSelectAll":         "Select all",
	"ddClearLabel":        "Clear model selection",
	"ddClear":             "Clear",
	"ddEmpty":             "No matching models",

	// Trace
	"thinking":      "Thinking",
	"thinkingDots":  "Thinking…",
	"runningSecFmt": "Running for %ds",
	"elapsedSecFmt": "Took %ds",
	"toolOutput":    "Tool output",
	"searched":      "Searched",
	"searchedFmt":   "Searched %s",
	"editToInput":   "Edit in composer",
	"editMsgKey":    "Edit message:",
	"copyMessage":   "Copy message",
	"copyMsgKey":    "Copy message:",
	"copyReply":     "Copy reply",
	"copyFailed":    "Copy failed: ",
	"preparingCtx":  "Preparing model context…",

	// Summary & side panel
	"tabNew":              "New tab",
	"tabFilesChanges":     "Files & Changes",
	"tabTerminal":         "Terminal",
	"tabOutput":           "Output",
	"tabFiles":            "Files",
	"terminalExited":      "Exited",
	"terminalRestart":     "Restart terminal",
	"terminalUnavailable": "Terminal could not be started.",
	"fileList":            "All files",
	"pendingApproval":     "Needs approval",
	"tokensLabel":         "Tokens",
	"inOutShortFmt":       "In %s · Out %s",
	"closeSummary":        "Close summary",
	"changes":             "Changes",
	"viewChanges":         "View file changes",
	"changeSuffix":        " · Changes",
	"noChanges":           "No file changes yet",
	"outputs":             "Outputs",
	"exportMD":            "Export transcript as Markdown",
	"createOutput":        "Create an output",
	"lastReply":           "Latest reply",
	"sources":             "Sources",
	"addSource":           "Add source attachment",
	"noSources":           "No sources yet",
	"viewAll":             "View all",
	"sessionInfo":         "Chat info",
	"usageSummaryFmt":     "Usage  %d tokens (in %d · out %d)",
	"closeTabPrefix":      "Close tab ",
	"closeTabKey":         "Close tab:",
	"newTab":              "New tab",
	"collapseRight":       "Collapse right sidebar",
	"searchFileOrURL":     "Search files or enter URL",
	"link":                "Link",
	"linkNoFetch":         "The runtime connects only to configured models and MCP servers and does not fetch web pages directly. Copy the link to read it with a model or MCP tool.",
	"copyLink":            "Copy link",
	"linkCopied":          "Link copied to clipboard",
	"open":                "Open",
	"sideChat":            "Side chat",
	"noFileChanges":       "No file changes",
	"noFileChangeSub":     "Changes and approvals appear here when the agent edits workspace files.",
	"changeView":          "Change view",
	"diff":                "Diff",
	"proposal":            "Proposal",
	"exportMDBtn":         "Export Markdown",
	"noAssistantReply":    "No assistant reply yet",
	"searchFiles":         "Search files",
	"kindChange":          "Change",
	"kindTaskFile":        "Task file",
	"kindAttachment":      "Attachment",
	"fileBodyMissing":     "(File contents are not included in this snapshot)",
	"noFiles":             "No files to display. Attachments, changes, and task files appear here.",
	"backToFiles":         "Back to files",
	"exportFailed":        "Export failed: ",
	"exportedTo":          "Exported to ",

	// Attachments
	"attRegularOnly": "Only readable regular files can be attached",
	"attReadFailed":  "Unable to read %s",
	"attTooLarge":    "Attachments exceed 128 KiB total",
	"attNotUTF8":     "%s is not a UTF-8 text file",
	"attTotalLarge":  "Message and attachments cannot exceed 128 KiB total",
	"attDialogTitle": "Attach text files",
	"attDialogMsg":   "File names and contents are sent to the current device and model when submitted. Do not attach secrets or keys.",
	"attOpenFailed":  "Unable to open file picker",

	// Providers
	"providersDesc":      "Configure API keys or subscriptions in Brus. Keys are encrypted on the runtime device and take effect immediately.",
	"noProviders":        "No providers configured",
	"loadingProviders":   "Loading providers…",
	"modelServices":      "Model services",
	"provIntro":          "Manage API keys and subscriptions. Credentials are encrypted on this device.",
	"modelsListPrefix":   "Models ",
	"keepOneModel":       "Keep at least one model, or remove the provider",
	"updatedModelsFmt":   "Updated %s models (%d)",
	"providerMenuPrefix": "Provider actions ",
	"moreActions":        "More actions",
	"viewModels":         "View models",
	"noRegModels":        " has no registered models",
	"modelsSuffix":       " models: ",
	"deleteProvider":     "Remove provider",
	"deletedProvider":    "Removed provider ",
	"add":                "Add",
	"addProvider":        "Add provider",
	"searchProvider":     "Search providers",
	"subscription":       "Subscriptions",
	"apiKeySection":      "API keys",
	"providerHelp":       "Provider help",
	"providerHelp1":      "Providers are managed directly by Brus; Magpie is just one API key preset.",
	"providerHelp2":      "Keys and subscription tokens are encrypted by the runtime. Saved models appear in the composer picker.",
	"addAPIProvider":     "Add API key provider",
	"addSubPrefix":       "Add subscription: ",
	"closeForm":          "Close form",
	"providerPreset":     "Provider preset",
	"selectPreset":       "Select provider preset",
	"endpointURL":        "Endpoint URL",
	"apiProtocol":        "API protocol",
	"apiKey":             "API key",
	"modelsFormLabel":    "Models",
	"selectModelsEnable": "Select models to enable",
	"leaveEmptyFetch":    "Leave empty to fetch all models on save",
	"saveProvider":       "Save provider",
	"addedProviderFmt":   "Added provider %s. Select its models in the composer.",
	"fetchModels":        "Fetch models",
	"fetchedModelsFmt":   "Fetched %d models. Choose which to enable.",
	"subLoginOK":         "Subscription connected. Models are ready.",
	"waitingLogin":       "Waiting for login…",
	"deviceCodePrefix":   "Device code: ",
	"copyDeviceCode":     "Copy code",
	"openBrowserLogin":   "Open browser login",
	"autoCompleteHint":   "Completes automatically once authorized",
	"pasteAuthURL":       "Paste authorization URL or code",
	"pasteAuthURLPh":     "Paste the full URL from your browser address bar…",
	"completeLogin":      "Complete login",
	"subFormDesc":        "Sign in with your subscription or import credentials from a local login.",
	"browserDeviceLogin": "Browser / device login",
	"importLocalSub":     "Import from local login",
	"importedSubPrefix":  "Imported local account: ",
	"orPasteSubToken":    "Or paste a subscription token",
	"subTokenPh":         "Paste subscription access token or API key…",
	"subTokenLabel":      "Subscription token",
	"addSubscription":    "Add subscription",
	"addedSubPrefix":     "Added subscription: ",
	"presetOllama":       "Ollama (local)",
	"presetOllamaHint":   "No key required locally",
	"presetMagpie":       "magpie (local)",
	"presetMagpieHint":   "e.g. magpie",
	"presetCustom":       "Custom OpenAI-compatible",
	"presetGLM":          "Zhipu GLM",
	"presetSilicon":      "SiliconFlow",

	// Projects & session menu
	"createProject":              "Create project",
	"projectName":                "Project name",
	"projectNamePh":              "Enter a project name",
	"sourceFolder":               "Source folder",
	"server":                     "Server",
	"chooseFolder":               "Choose folder",
	"folderPath":                 "Folder path",
	"folderPathPh":               "/path/to/project",
	"createProjectHint":          "A project tracks a workspace folder for your chats and persists across restarts.",
	"cancel":                     "Cancel",
	"save":                       "Save",
	"archive":                    "Archive",
	"rename":                     "Rename",
	"renameSession":              "Rename chat",
	"pin":                        "Pin",
	"unpin":                      "Unpin",
	"pinProject":                 "Pin project",
	"unpinProject":               "Unpin project",
	"archiveProjectChats":        "Archive project chats",
	"sortChats":                  "Sort chats",
	"sortRecent":                 "Recent",
	"sortName":                   "Name",
	"filterChats":                "Filter",
	"filterAll":                  "All",
	"filterRunning":              "Running",
	"filterWaiting":              "Needs approval",
	"collapseAllProjects":        "Collapse all projects",
	"expandAllProjects":          "Expand all projects",
	"overview":                   "Overview",
	"review":                     "Review",
	"subagents":                  "Subagents",
	"noSubagents":                "No subagents",
	"subagentNeedsYou":           "Needs you",
	"subagentDone":               "Done",
	"subagentStopped":            "Stopped",
	"subagentRunningOne":         "1 subagent running",
	"subagentRunningFmt":         "%d subagents running",
	"subagentCapsuleA11y":        "Running subagents",
	"subagentToggleResult":       "Expand subagent result",
	"subagentHideResult":         "Collapse subagent result",
	"subagentRunningPlaceholder": "Subagent is running. Its result summary will appear here when done.",
	"mainSession":                "Main session",
	"viewAllSubagentsFmt":        "View all %d subagents",
	"showFewerSubagents":         "Show fewer subagents",
	"tokensUnit":                 "Tokens",
	"inputShort":                 "Input",
	"outputShort":                "Output",
	"noBackgroundTasks":          "No tasks yet",
	"moreOptions":                "More options",
	"copy":                       "Copy",
	"copyConvName":               "Conversation Name",
	"copyConvID":                 "Conversation ID",
	"copyProjectName":            "Project Name",
	"delete":                     "Delete",
	"questionTitle":              "Clarification needed",
	"questionCustomPh":           "Type a custom answer…",
	"questionSubmit":             "Submit",
	"askVerb":                    "Asked",
	"removeProject":              "Remove project",
	"removeProjectConfirmFmt":    "Remove project \"%s\" from Brus? Its Brus chat history will be cleared, while local folders and files will not be deleted.",
	"removeProjectLocalSafe":     "Local files on disk will not be deleted.",
	"addWorkspaceUnsupported":    "This connection does not support creating projects",
	"removeWorkspaceUnsupported": "This connection does not support removing projects",

	// Paw Squad
	"squad":             "Paw Squad",
	"newSquadMember":    "New Pup",
	"editSquadMember":   "Edit Pup",
	"createSquadMember": "Add to Squad",
	"newSquadMemberSub": "Runs a crew of threads for you",
	"squadNamePh":       "Pup name",
	"squadOptions":      "Paw Squad options",
	"projectOptions":    "Project options",
	"customizeAvatar":   "Customize avatar",
	"edit":              "Edit",

	// Bot Avatar Studio
	"avatarTitle":            "Bot Avatar",
	"avatarRandomize":        "Randomize",
	"avatarTabBreeds":        "Breeds",
	"avatarTabAccessories":   "Accessories",
	"avatarTabPresets":       "Presets",
	"avatarHat":              "Hat",
	"avatarGlasses":          "Glasses",
	"avatarAudio":            "Audio",
	"avatarHeadphones":       "Headphones",
	"avatarTrinket":          "Trinket",
	"avatarReset":            "Reset",
	"avatarDone":             "Done",
	"avatarNone":             "None",
	"avatarBreed_shiba":      "Shiba",
	"avatarBreed_corgi":      "Corgi",
	"avatarBreed_frenchie":   "Frenchie",
	"avatarBreed_poodle":     "Poodle",
	"avatarBreed_husky":      "Husky",
	"avatarBreed_dachshund":  "Dachshund",
	"avatarBreed_dahuang":    "Dahuang",
	"avatarBreed_tusong":     "Tusong",
	"avatarBreed_tiebaojin":  "Tiebaojin",
	"avatarBreed_huagou":     "Huagou",
	"avatarHat_none":         "None",
	"avatarHat_cap":          "Cap",
	"avatarHat_beanie":       "Beanie",
	"avatarHat_detective":    "Detective",
	"avatarHat_crown":        "Crown",
	"avatarHat_sailor":       "Sailor",
	"avatarEye_none":         "None",
	"avatarEye_round":        "Round",
	"avatarEye_shades":       "Shades",
	"avatarEye_monocle":      "Monocle",
	"avatarTrinket_none":     "None",
	"avatarTrinket_bowtie":   "Bowtie",
	"avatarTrinket_scarf":    "Scarf",
	"avatarTrinket_sparkle":  "Sparkles",
	"avatarTrinket_collar":   "Collar",
	"avatarSwatch_neutral":   "White",
	"avatarSwatch_blue":      "Sky",
	"avatarSwatch_violet":    "Iris",
	"avatarSwatch_rose":      "Rose",
	"avatarSwatch_coral":     "Coral",
	"avatarSwatch_amber":     "Amber",
	"avatarSwatch_sage":      "Sage",
	"avatarSwatch_teal":      "Mint",
	"avatarSwatch_slate":     "Slate",
	"avatarPreset_Detective": "Detective",
	"avatarPreset_Studio":    "Studio",
	"avatarPreset_Cozy":      "Cozy",
	"avatarPreset_Sailor":    "Sailor",
	"avatarPreset_Royal":     "Royal",
	"avatarPreset_Classic":   "Classic",
}
