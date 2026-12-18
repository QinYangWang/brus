import * as React from "react"
import { LocaleProvider } from "@/components/ui/locale-provider"

export type LocalePreference = "system" | "en" | "zh-CN"

const en = {
  "Settings": "Settings",
  "Pi Agent": "Pi Agent",
  "General": "General",
  "Models": "Models",
  "Tools": "Tools",
  "Sessions": "Sessions",
  "Resources": "Resources",
  "Workspace": "Workspace",
  "Archived": "Archived",
  "Back": "Back",
  "Desktop": "Desktop",
  "Brus application preferences.": "Brus application preferences.",
  "Theme": "Theme",
  "Controls the desktop interface and native window controls.": "Controls the desktop interface and native window controls.",
  "Light": "Light",
  "Dark": "Dark",
  "Language": "Language",
  "Choose the language used by the Brus interface.": "Choose the language used by the Brus interface.",
  "System": "Follow system",
  "Interaction": "Interaction",
  "Pi queue and transcript behavior.": "Pi queue and transcript behavior.",
  "Steering messages": "Steering messages",
  "Delivery mode for messages that steer an active run.": "Delivery mode for messages that steer an active run.",
  "One at a time": "One at a time",
  "All": "All",
  "Follow-up messages": "Follow-up messages",
  "Delivery mode for queued follow-up messages.": "Delivery mode for queued follow-up messages.",
  "Hide thinking blocks": "Hide thinking blocks",
  "Hide reasoning content from Pi transcripts.": "Hide reasoning content from Pi transcripts.",
  "Privacy": "Privacy",
  "Analytics": "Analytics",
  "Pi analytics are disabled by default and only enabled explicitly here.": "Pi analytics are disabled by default and only enabled explicitly here.",
  "Model defaults": "Model defaults",
  "Used when Pi creates a new session.": "Used when Pi creates a new session.",
  "Default model": "Default model",
  "Automatic follows Pi's normal startup selection.": "Automatic follows Pi's normal startup selection.",
  "Automatic": "Automatic",
  "Default thinking level": "Default thinking level",
  "Cache warming": "Cache warming",
  "Idle warming can make provider requests between runs and may incur charges.": "Idle warming can make provider requests between runs and may incur charges.",
  "Off": "Off",
  "Streaming only": "Streaming only",
  "Streaming and idle": "Streaming and idle",
  "Provider transport": "Provider transport",
  "Used by providers that support multiple transports.": "Used by providers that support multiple transports.",
  "Default tools": "Default tools",
  "Changes apply to new Pi sessions.": "Changes apply to new Pi sessions.",
  "Shell": "Shell",
  "Shell executable": "Shell executable",
  "Leave empty to use the platform default.": "Leave empty to use the platform default.",
  "Command prefix": "Command prefix",
  "Prepended to every Pi shell command.": "Prepended to every Pi shell command.",
  "Optional": "Optional",
  "Compaction": "Compaction",
  "Automatic context compaction for Pi sessions.": "Automatic context compaction for Pi sessions.",
  "Automatic compaction": "Automatic compaction",
  "Reserve tokens": "Reserve tokens",
  "Free context threshold that starts compaction.": "Free context threshold that starts compaction.",
  "Keep recent tokens": "Keep recent tokens",
  "Recent context retained without summarization.": "Recent context retained without summarization.",
  "Retries": "Retries",
  "Automatic retries": "Automatic retries",
  "Retry transient agent-level failures.": "Retry transient agent-level failures.",
  "Maximum retries": "Maximum retries",
  "Storage and sharing": "Storage and sharing",
  "Session directory": "Session directory",
  "Configured through Pi settings or environment overrides.": "Configured through Pi settings or environment overrides.",
  "Share destination": "Share destination",
  "GitHub Gist": "GitHub Gist",
  "Radius": "Radius",
  "Resource discovery": "Resource discovery",
  "Paths are stored in Pi user settings and loaded for new sessions.": "Paths are stored in Pi user settings and loaded for new sessions.",
  "Skill commands": "Skill commands",
  "Register skills as /skill:name commands.": "Register skills as /skill:name commands.",
  "Extensions": "Extensions",
  "Skills": "Skills",
  "Prompt templates": "Prompt templates",
  "Themes": "Themes",
  "One path per line": "One path per line",
  "Archived description": "Archived conversations are hidden from projects. Deletion permanently removes the local Pi session file.",
  "No archived conversations": "No archived conversations.",
  "Loading Pi settings": "Loading Pi settings…",
  "Delete confirmation": "Permanently delete \"{{title}}\"? This removes the local Pi session file.",
  "Entries": "{{count}} entries",
  "New chat": "New chat",
  "New Chat": "New Chat",
  "Projects": "Projects",
  "Add project": "Add project",
  "Project settings": "Project settings",
  "Show sub-chats": "Show sub-chats",
  "Show archived": "Show archived",
  "Expand all folders": "Expand all folders",
  "Collapse all folders": "Collapse all folders",
  "Open project folder": "Open project folder…",
  "Open in Files": "Open in Files",
  "Collapse folder": "Collapse folder",
  "Expand folder": "Expand folder",
  "Select project": "Select project",
  "Plugins & MCPs": "Plugins & MCPs",
  "Manage Plugins & MCPs": "Manage Plugins & MCPs",
  "Runtime": "Runtime",
  "Local": "Local",
  "Local description": "Run Pi tools in the selected workspace",
  "Share": "Share",
  "Terminal": "Terminal",
  "Files": "Files",
  "Browser": "Browser",
  "New terminal": "New terminal",
  "Split right": "Split right",
  "Split down": "Split down",
  "Clear terminal": "Clear terminal",
  "Hide panel": "Hide panel",
  "Close drawer": "Close drawer",
  "Copy": "Copy",
  "Copied": "Copied",
  "Duplicate thread": "Duplicate thread",
  "Open Settings": "Open Settings",
  "Back to workspace": "Back to workspace",
  "New Project Chat": "New Project Chat",
  "Open Terminal Dock": "Open Terminal Dock",
  "Open Workspace Files": "Open Workspace Files",
  "Toggle dark mode": "Toggle dark mode",
  "Search placeholder": "Search chats, previews and panels…",
  "Actions": "Actions",
  "Panels": "Panels",
  "Appearance": "Appearance",
  "Chats": "Chats",
  "Dismiss error": "Dismiss error",
  "Reply placeholder": "Reply, @ for context",
  "Show sidebar": "Show sidebar",
  "Hide sidebar": "Hide sidebar",
  "Open sidebar": "Open sidebar",
  "Copy share link": "Copy share link",
  "Copy summary markdown": "Copy summary markdown",
  "Share session": "Share session",
  "Show summary and previews": "Show summary and previews",
  "Hide summary and previews": "Hide summary and previews",
  "Open right sidebar": "Open right sidebar",
  "Edit conversation title": "Edit conversation title",
  "Conversation actions": "Conversation actions",
  "Low": "Low",
  "Medium": "Medium",
  "High": "High",
  "Open": "Open",
  "Close card": "Close card",
  "Migration": "Migration",
  "Command palette": "Command palette",
  "Inbox": "Inbox",
  "Navigate back": "Back",
  "Navigate forward": "Forward",
  "Close tab": "Close tab",
  "Split view": "Split view",
  "Migration settings description": "Copy selected data from ~/.pi/agent at any time.",
  "Continue migration": "Continue migration",
  "No Pi data available": "No Pi data is available to migrate.",
} as const

export type MessageKey = keyof typeof en
type Params = Record<string, string | number>

const zhCN: Record<MessageKey, string> = {
  "Settings": "设置",
  "Pi Agent": "Pi Agent",
  "General": "常规",
  "Models": "模型",
  "Tools": "工具",
  "Sessions": "会话",
  "Resources": "资源",
  "Workspace": "工作区",
  "Archived": "已归档",
  "Back": "返回",
  "Desktop": "桌面",
  "Brus application preferences.": "Brus 应用偏好设置。",
  "Theme": "主题",
  "Controls the desktop interface and native window controls.": "控制桌面界面和原生窗口控件。",
  "Light": "浅色",
  "Dark": "深色",
  "Language": "语言",
  "Choose the language used by the Brus interface.": "选择 Brus 界面使用的语言。",
  "System": "跟随系统",
  "Interaction": "交互",
  "Pi queue and transcript behavior.": "Pi 队列和消息记录行为。",
  "Steering messages": "引导消息",
  "Delivery mode for messages that steer an active run.": "控制运行中引导消息的传递方式。",
  "One at a time": "逐条",
  "All": "全部",
  "Follow-up messages": "后续消息",
  "Delivery mode for queued follow-up messages.": "控制排队后续消息的传递方式。",
  "Hide thinking blocks": "隐藏思考内容",
  "Hide reasoning content from Pi transcripts.": "在 Pi 消息记录中隐藏推理内容。",
  "Privacy": "隐私",
  "Analytics": "分析数据",
  "Pi analytics are disabled by default and only enabled explicitly here.": "Pi 分析默认关闭，只有在这里明确启用后才会开启。",
  "Model defaults": "默认模型",
  "Used when Pi creates a new session.": "用于 Pi 创建新会话时。",
  "Default model": "默认模型",
  "Automatic follows Pi's normal startup selection.": "自动模式遵循 Pi 的正常启动选择。",
  "Automatic": "自动",
  "Default thinking level": "默认思考级别",
  "Cache warming": "缓存预热",
  "Idle warming can make provider requests between runs and may incur charges.": "空闲预热可能在两次运行之间发起提供商请求，并可能产生费用。",
  "Off": "关闭",
  "Streaming only": "仅流式运行时",
  "Streaming and idle": "运行和空闲时",
  "Provider transport": "提供商传输",
  "Used by providers that support multiple transports.": "用于支持多种传输方式的提供商。",
  "Default tools": "默认工具",
  "Changes apply to new Pi sessions.": "更改应用于新的 Pi 会话。",
  "Shell": "Shell",
  "Shell executable": "Shell 可执行文件",
  "Leave empty to use the platform default.": "留空则使用平台默认值。",
  "Command prefix": "命令前缀",
  "Prepended to every Pi shell command.": "添加到每个 Pi Shell 命令之前。",
  "Optional": "可选",
  "Compaction": "上下文压缩",
  "Automatic context compaction for Pi sessions.": "Pi 会话的自动上下文压缩。",
  "Automatic compaction": "自动压缩",
  "Reserve tokens": "预留 Token",
  "Free context threshold that starts compaction.": "触发压缩的空闲上下文阈值。",
  "Keep recent tokens": "保留最近 Token",
  "Recent context retained without summarization.": "保留最近上下文，不进行摘要。",
  "Retries": "重试",
  "Automatic retries": "自动重试",
  "Retry transient agent-level failures.": "重试暂时性的 Agent 级故障。",
  "Maximum retries": "最大重试次数",
  "Storage and sharing": "存储与分享",
  "Session directory": "会话目录",
  "Configured through Pi settings or environment overrides.": "通过 Pi 设置或环境变量覆盖。",
  "Share destination": "分享目标",
  "GitHub Gist": "GitHub Gist",
  "Radius": "Radius",
  "Resource discovery": "资源发现",
  "Paths are stored in Pi user settings and loaded for new sessions.": "路径保存在 Pi 用户设置中，并为新会话加载。",
  "Skill commands": "技能命令",
  "Register skills as /skill:name commands.": "将技能注册为 /skill:name 命令。",
  "Extensions": "扩展",
  "Skills": "技能",
  "Prompt templates": "提示词模板",
  "Themes": "主题",
  "One path per line": "每行一个路径",
  "Archived description": "归档会话不会显示在项目中。删除会永久移除本地 Pi 会话文件。",
  "No archived conversations": "没有已归档的会话。",
  "Loading Pi settings": "正在加载 Pi 设置…",
  "Delete confirmation": "永久删除“{{title}}”吗？这会移除本地 Pi 会话文件。",
  "Entries": "{{count}} 个条目",
  "New chat": "新聊天",
  "New Chat": "新聊天",
  "Projects": "项目",
  "Add project": "添加项目",
  "Project settings": "项目设置",
  "Show sub-chats": "显示子会话",
  "Show archived": "显示已归档",
  "Expand all folders": "展开所有文件夹",
  "Collapse all folders": "折叠所有文件夹",
  "Open project folder": "打开项目文件夹…",
  "Open in Files": "在文件中打开",
  "Collapse folder": "折叠文件夹",
  "Expand folder": "展开文件夹",
  "Select project": "选择项目",
  "Plugins & MCPs": "插件和 MCP",
  "Manage Plugins & MCPs": "管理插件和 MCP",
  "Runtime": "运行环境",
  "Local": "本地",
  "Local description": "在所选工作区运行 Pi 工具",
  "Share": "分享",
  "Terminal": "终端",
  "Files": "文件",
  "Browser": "浏览器",
  "New terminal": "新建终端",
  "Split right": "向右分屏",
  "Split down": "向下分屏",
  "Clear terminal": "清空终端",
  "Hide panel": "隐藏面板",
  "Close drawer": "关闭抽屉",
  "Copy": "复制",
  "Copied": "已复制",
  "Duplicate thread": "复制会话",
  "Open Settings": "打开设置",
  "Back to workspace": "返回工作区",
  "New Project Chat": "新建项目聊天",
  "Open Terminal Dock": "打开终端面板",
  "Open Workspace Files": "打开工作区文件",
  "Toggle dark mode": "切换深色模式",
  "Search placeholder": "搜索会话、预览和面板…",
  "Actions": "操作",
  "Panels": "面板",
  "Appearance": "外观",
  "Chats": "聊天",
  "Dismiss error": "关闭错误提示",
  "Reply placeholder": "回复，@ 引用上下文",
  "Show sidebar": "显示侧边栏",
  "Hide sidebar": "收起侧边栏",
  "Open sidebar": "打开侧边栏",
  "Copy share link": "复制分享链接",
  "Copy summary markdown": "复制 Markdown 摘要",
  "Share session": "分享会话",
  "Show summary and previews": "显示摘要和预览",
  "Hide summary and previews": "隐藏摘要和预览",
  "Open right sidebar": "打开右侧栏",
  "Edit conversation title": "编辑会话标题",
  "Conversation actions": "会话操作",
  "Low": "低",
  "Medium": "中",
  "High": "高",
  "Open": "打开",
  "Close card": "关闭卡片",
  "Migration": "数据迁移",
  "Command palette": "命令面板",
  "Inbox": "收件箱",
  "Navigate back": "后退",
  "Navigate forward": "前进",
  "Close tab": "关闭标签页",
  "Split view": "分屏显示",
  "Migration settings description": "随时从 ~/.pi/agent 复制所选数据。",
  "Continue migration": "继续迁移",
  "No Pi data available": "没有可迁移的 Pi 数据。",
}

type I18nValue = {
  preference: LocalePreference
  locale: "en" | "zh-CN"
  setPreference: (preference: LocalePreference) => void
  t: (key: MessageKey, params?: Params) => string
}

const I18nContext = React.createContext<I18nValue | null>(null)

function readPreference(): LocalePreference {
  try {
    const value = localStorage.getItem("brus.locale")
    if (value === "en" || value === "zh-CN" || value === "system") return value
  } catch {
    // Storage can be unavailable in restricted contexts.
  }
  return "system"
}

export function I18nProvider({ children }: { children: React.ReactNode }) {
  const [preference, setPreferenceState] = React.useState<LocalePreference>(readPreference)
  const [systemLocale, setSystemLocale] = React.useState<"en" | "zh-CN">(() =>
    navigator.language.toLowerCase().startsWith("zh") ? "zh-CN" : "en",
  )
  const locale = preference === "system" ? systemLocale : preference

  React.useEffect(() => {
    const update = () => setSystemLocale(navigator.language.toLowerCase().startsWith("zh") ? "zh-CN" : "en")
    window.addEventListener("languagechange", update)
    return () => window.removeEventListener("languagechange", update)
  }, [])

  React.useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  const setPreference = React.useCallback((next: LocalePreference) => {
    setPreferenceState(next)
    try {
      localStorage.setItem("brus.locale", next)
    } catch {
      // Keep the in-memory preference when storage is unavailable.
    }
  }, [])

  const t = React.useCallback((key: MessageKey, params?: Params) => {
    let text = (locale === "zh-CN" ? zhCN[key] : en[key]) ?? key
    if (params) {
      for (const [name, value] of Object.entries(params)) text = text.replaceAll(`{{${name}}}`, String(value))
    }
    return text
  }, [locale])

  const value = React.useMemo(() => ({ preference, locale, setPreference, t }), [preference, locale, setPreference, t])
  return (
    <I18nContext.Provider value={value}>
      <LocaleProvider locale={locale}>{children}</LocaleProvider>
    </I18nContext.Provider>
  )
}

export function useI18n() {
  const value = React.useContext(I18nContext)
  if (!value) throw new Error("useI18n must be used inside I18nProvider")
  return value
}
