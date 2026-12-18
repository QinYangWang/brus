"use client";

import * as React from "react"

import {
  FolderIcon,
  MessageSquareIcon,
  MoonIcon,
  PanelRightIcon,
  PlusIcon,
  SettingsIcon,
  SquareTerminalIcon,
  XIcon,
} from "lucide-react"
import { CommandPalette, type CommandPaletteItem } from "@/components/command-palette"
import { BottomSheet, BottomSheetContent, BottomSheetTitle } from "@/components/ui/bottom-sheet"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Drawer, DrawerContent, DrawerTitle } from "@/components/ui/drawer"
import { FileDiff } from "@/components/ui/file-diff"
import { MigrationDialog } from "@/components/migration-dialog"
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  type ResizablePanelGroupHandle,
} from "@/components/ui/resizable"
import { useThemeToggle } from "@/components/ui/theme-toggle"
import { TooltipProvider } from "@/components/ui/tooltip"
import { useI18n } from "@/i18n"
import type { MigrationState, PiModelInfo, WorkspaceImport } from "../../../shared/ipc"

import { ChatStage } from "./parts/chat-stage"
import { PreviewExpandedDialog } from "./parts/floating-previews"
import { modelProvider } from "./parts/provider-icon"
import { WorkspaceDock, type DockTab } from "./parts/workspace-dock"
import {
  SettingsSidebar,
  SettingsStage,
  type McpEntry,
  type SettingsSectionId,
  type SkillEntry,
} from "./parts/workspace-settings"
import { WorkspaceSidebar } from "./parts/workspace-sidebar"
import { SessionTabBar, type SessionTab } from "./parts/session-tab-bar"
import {
  HOSTS,
  type AgentPreviewTab,
  type TerminalTab,
  type EditedFile,
  type RuntimeMode,
  type WorkspaceOutput,
  type WorkspaceProject,
  type WorkspaceSource,
  type WorkspaceThread,
} from "./parts/workspace-store"

const OUTPUT_TEMPLATES: Omit<WorkspaceOutput, "id">[] = [
  { title: "Contrast audit report.md", kind: "report", updatedLabel: "now" },
  { title: "Token patch notes.md", kind: "patch", updatedLabel: "now" },
  { title: "Staging verification.md", kind: "note", updatedLabel: "now" },
]

const SOURCE_TEMPLATES: Omit<WorkspaceSource, "id">[] = [
  { label: "docs.paneui.dev/tokens", kind: "web", url: "https://portal.staging.local/releases" },
  { label: "github.com/paneui/paneui/issues/422", kind: "github", url: "https://directory.staging.local/billing" },
  { label: "src/components/workspace-sidebar.tsx", kind: "file", filePath: "src/components/workspace-sidebar.tsx" },
]

const MOBILE_QUERY = "(max-width: 767.98px)"
const DRAFT_TAB = "__draft__"

function useIsMobile() {
  return React.useSyncExternalStore(
    (onChange) => {
      const mq = window.matchMedia(MOBILE_QUERY)
      mq.addEventListener("change", onChange)
      return () => mq.removeEventListener("change", onChange)
    },
    () => window.matchMedia(MOBILE_QUERY).matches,
    () => false,
  )
}

function sessionThreads(projectId: string, sessions: WorkspaceImport["sessions"]): WorkspaceThread[] {
  return sessions.map((session) => ({
    id: `session:${session.id}`,
    projectId,
    title: session.title,
    updatedLabel: new Date(session.modified).toLocaleDateString(),
    updatedAtLabel: `Updated ${new Date(session.modified).toLocaleString()}`,
    sessionPath: session.path,
    historyLoaded: false,
    entries: [],
  }))
}

/**
 * Frontend-first chat workspace with a unified sidebar (New chat, project folders
 * with sub-chats, and standalone chats), quiet timeline with subagent tasks,
 * toggleable floating preview cards, and a resizable Terminal / Files / Browser dock.
 */
export function AgentWorkspace() {
  const { t } = useI18n()
  const { theme, setTheme, toggle: toggleTheme } = useThemeToggle()
  const mobile = useIsMobile()

  React.useEffect(() => {
    if (theme) void window.piDesktop?.setWindowTheme?.(theme)
  }, [theme])

  const [hostId, setHostId] = React.useState(HOSTS[0].id)
  const [skills, setSkills] = React.useState<SkillEntry[]>([])
  const [mcps, setMcps] = React.useState<McpEntry[]>([])
  const [projects, setProjects] = React.useState<WorkspaceProject[]>([])
  const [expandedProjects, setExpandedProjects] = React.useState<Record<string, boolean>>({})
  const [threads, setThreads] = React.useState<WorkspaceThread[]>([])
  const [activeThreadId, setActiveThreadId] = React.useState<string | null>(null)
  const [openTabIds, setOpenTabIds] = React.useState<string[]>([DRAFT_TAB])
  const tabHistoryRef = React.useRef<string[]>([DRAFT_TAB])
  const tabHistoryIndexRef = React.useRef(0)
  const [tabHistoryVersion, setTabHistoryVersion] = React.useState(0)
  const [draftProjectId, setDraftProjectId] = React.useState<string | null>(null)
  const [draftTitle, setDraftTitle] = React.useState(t("New Chat"))
  const [editingTitle, setEditingTitle] = React.useState(false)
  const [showArchived, setShowArchived] = React.useState(false)
  const [splitPane, setSplitPane] = React.useState<{
    direction: "horizontal" | "vertical"
    id: string
  } | null>(null)

  const [agentTabs, setAgentTabs] = React.useState<AgentPreviewTab[]>([])
  const [focusedTabId, setFocusedTabId] = React.useState<string | null>(null)
  const [expandedTab, setExpandedTab] = React.useState<AgentPreviewTab | null>(null)
  const [railPreference, setRailPreference] = React.useState<"auto" | "open" | "closed">("auto")

  const [sidebarOpen, setSidebarOpen] = React.useState(true)
  const [updateAvailable, setUpdateAvailable] = React.useState(false)
  const [dockOpen, setDockOpen] = React.useState(false)
  const [dockTab, setDockTab] = React.useState<DockTab>("terminal")
  const [dockTabs, setDockTabs] = React.useState<DockTab[]>(["terminal", "explorer", "browser"])
  const [selectedFile, setSelectedFile] = React.useState<string | null>(null)
  const [browserUrl, setBrowserUrl] = React.useState("https://paneui.dev")
  const [workspaceFiles, setWorkspaceFiles] = React.useState<string[]>([])
  const [fileContents, setFileContents] = React.useState<Record<string, string>>({})
  const [appError, setAppError] = React.useState<string | null>(null)
  const [migration, setMigration] = React.useState<MigrationState>({ required: false, categories: [] })
  const [migrationDismissed, setMigrationDismissed] = React.useState(false)

  const [terminals, setTerminals] = React.useState<TerminalTab[]>([
    { id: "term-1", title: "Terminal 1" },
  ])

  const [runtime, setRuntime] = React.useState<RuntimeMode>("local")
  const [model, setModel] = React.useState("")
  const [models, setModels] = React.useState<PiModelInfo[]>([])
  const [effort, setEffort] = React.useState("high")

  const [paletteOpen, setPaletteOpen] = React.useState(false)
  const [settingsOpen, setSettingsOpen] = React.useState(false)
  const [settingsSection, setSettingsSection] = React.useState<SettingsSectionId>("general")
  const [navDrawerOpen, setNavDrawerOpen] = React.useState(false)
  const [dockSheetOpen, setDockSheetOpen] = React.useState(false)
  const [reviewFiles, setReviewFiles] = React.useState<EditedFile[] | null>(null)

  const outerGroupRef = React.useRef<ResizablePanelGroupHandle>(null)
  const innerGroupRef = React.useRef<ResizablePanelGroupHandle>(null)
  const composerRef = React.useRef<HTMLTextAreaElement>(null)
  const splitComposerRef = React.useRef<HTMLTextAreaElement>(null)
  const assistantIdsRef = React.useRef(new Map<string, string>())
  const loadingSessionsRef = React.useRef(new Set<string>())

  const applyWorkspaceImport = React.useCallback((value: WorkspaceImport, activateLatest = false) => {
    const projectId = `project:${value.workspace.path}`
    const project: WorkspaceProject = { id: projectId, ...value.workspace, defaultExpanded: true }
    setProjects((previous) => [...previous.filter((item) => item.id !== projectId), project])
    setExpandedProjects((previous) => ({ ...previous, [projectId]: true }))
    setDraftProjectId(projectId)
    const imported = sessionThreads(projectId, value.sessions)
    setThreads((previous) => {
      const paths = new Set(previous.map((thread) => thread.sessionPath).filter(Boolean))
      return [...imported.filter((thread) => !paths.has(thread.sessionPath)), ...previous]
    })
    if (activateLatest && imported[0]) setActiveThreadId(imported[0].id)
  }, [])

  React.useEffect(() => {
    const api = window.piDesktop
    if (!api) {
      setAppError("Pi Desktop IPC is unavailable. Start this UI with pnpm dev inside Electron.")
      return
    }
    let disposed = false
    void api.bootstrap().then(async ({ workspace, sessions, models: availableModels, migration: migrationState }) => {
      if (disposed) return
      setMigration(migrationState)
      applyWorkspaceImport({ workspace, sessions })
      setModels(availableModels)
      setModel((current) => current || availableModels[0]?.id || "")
      const files = await api.listFiles(workspace.path)
      if (!disposed) setWorkspaceFiles(files)
    }).catch((error) => {
      if (!disposed) setAppError(error instanceof Error ? error.message : String(error))
    })

    const unsubscribeImport = api.onWorkspaceImport((value) => {
      setSettingsOpen(false)
      applyWorkspaceImport(value, true)
    })

    const unsubscribe = api.onEvent((event) => {
      if (event.type === "run_start") {
        assistantIdsRef.current.set(event.threadId, `assistant:${crypto.randomUUID()}`)
      }
      setThreads((previous) => previous.map((thread) => {
        if (thread.id !== event.threadId) return thread
        if (event.type === "run_start") return { ...thread, running: true }
        if (event.type === "run_end") return { ...thread, running: false }
        if (event.type === "text_delta") {
          const assistantId = assistantIdsRef.current.get(event.threadId) ?? `assistant:${event.threadId}`
          assistantIdsRef.current.set(event.threadId, assistantId)
          const exists = thread.entries.some((entry) => entry.id === assistantId)
          return {
            ...thread,
            entries: exists
              ? thread.entries.map((entry) => entry.id === assistantId && entry.kind === "assistant"
                ? { ...entry, text: entry.text + event.delta }
                : entry)
              : [...thread.entries, { id: assistantId, kind: "assistant", text: event.delta, at: Date.now() }],
          }
        }
        if (event.type === "tool_start") {
          return {
            ...thread,
            entries: [...thread.entries, {
              id: `tool:${event.callId}`,
              kind: "step",
              icon: "terminal",
              text: `Running ${event.toolName}…`,
              toolName: event.toolName,
              target: event.target,
              status: "active",
            }],
          }
        }
        if (event.type === "tool_end") {
          return {
            ...thread,
            entries: thread.entries.map((entry) => entry.id === `tool:${event.callId}` && entry.kind === "step"
              ? { ...entry, text: `${event.toolName} ${event.isError ? "failed" : "completed"}`, status: event.isError ? "error" : "complete" }
              : entry),
          }
        }
        if (event.type === "emphasis") {
          return {
            ...thread,
            entries: [...thread.entries, { id: `emphasis:${crypto.randomUUID()}`, kind: "emphasis", text: event.text, at: Date.now() }],
          }
        }
        if (event.type === "notice") {
          return {
            ...thread,
            entries: [...thread.entries, {
              id: `notice:${crypto.randomUUID()}`,
              kind: "step",
              icon: "flag",
              text: event.message,
            }],
          }
        }
        return {
          ...thread,
          running: false,
          entries: [...thread.entries, {
            id: `error:${crypto.randomUUID()}`,
            kind: "assistant",
            text: `**Pi error:** ${event.message}`,
            at: Date.now(),
          }],
        }
      }))
      if (event.type === "error") setAppError(event.message)
    })
    api.workspaceReady()
    return () => {
      disposed = true
      unsubscribe()
      unsubscribeImport()
    }
  }, [applyWorkspaceImport])

  const activeHost = HOSTS.find((h) => h.id === hostId) ?? HOSTS[0]
  const activeThread = threads.find((t) => t.id === activeThreadId) ?? null
  const activeProjectId = activeThread ? activeThread.projectId : draftProjectId
  const activeProject = projects.find((p) => p.id === activeProjectId) ?? null
  const activeTabId = activeThreadId ?? DRAFT_TAB
  const sessionTabs = React.useMemo<SessionTab[]>(() => {
    return openTabIds.flatMap((tabId) => {
      if (tabId === DRAFT_TAB) {
        return [{ id: tabId, title: draftTitle || t("New Chat"), active: activeTabId === DRAFT_TAB }]
      }
      const thread = threads.find((item) => item.id === tabId)
      if (!thread) return []
      return [{ id: tabId, title: thread.title || t("New Chat"), active: activeTabId === tabId }]
    })
  }, [openTabIds, threads, draftTitle, activeTabId, t])
  const archivedCount = React.useMemo(() => threads.filter((t) => t.archived).length, [threads])

  const threadPreviewTabs = React.useMemo(() => {
    if (!activeThread?.previewTabIds?.length) return []
    const allowed = new Set(activeThread.previewTabIds)
    return agentTabs.filter((tab) => allowed.has(tab.id))
  }, [activeThread, agentTabs])
  const isBrowsingPages = threadPreviewTabs.some((t) => t.status === "checking")
  const summaryOpen =
    railPreference === "open"
      ? true
      : railPreference === "closed"
        ? false
        : !mobile && isBrowsingPages
  const summaryRailVisible = !mobile && !dockOpen && summaryOpen

  React.useEffect(() => {
    const cwd = activeProject?.path
    if (!cwd || !window.piDesktop) return
    setFileContents({})
    setSelectedFile(null)
    void window.piDesktop.listFiles(cwd).then((files) => {
      setWorkspaceFiles(files)
      setSelectedFile(files[0] ?? null)
    }).catch((error) => setAppError(error instanceof Error ? error.message : String(error)))
  }, [activeProject?.path])

  React.useEffect(() => {
    const api = window.piDesktop
    if (!api || !activeThread?.sessionPath || activeThread.historyLoaded || loadingSessionsRef.current.has(activeThread.id)) return
    const threadId = activeThread.id
    const sessionPath = activeThread.sessionPath
    loadingSessionsRef.current.add(threadId)
    void api.openSession(threadId, sessionPath).then((snapshot) => {
      setThreads((previous) => previous.map((thread) => thread.id === threadId
        ? { ...thread, historyLoaded: true, entries: snapshot.entries }
        : thread))
    }).catch((error) => setAppError(error instanceof Error ? error.message : String(error)))
      .finally(() => loadingSessionsRef.current.delete(threadId))
  }, [activeThread])

  const activateTab = React.useCallback((tabId: string, record = true) => {
    if (tabId === DRAFT_TAB) {
      setActiveThreadId(null)
      setEditingTitle(false)
      setRailPreference("auto")
      setNavDrawerOpen(false)
    } else {
      setActiveThreadId(tabId)
      setEditingTitle(false)
      setRailPreference("auto")
      setThreads((prev) =>
        prev.map((thread) => {
          if (thread.id !== tabId) return thread
          setDraftProjectId(thread.projectId)
          if (thread.projectId) {
            setExpandedProjects((exp) => (exp[thread.projectId!] ? exp : { ...exp, [thread.projectId!]: true }))
          }
          return { ...thread, unread: false }
        }),
      )
      setNavDrawerOpen(false)
    }

    if (!record) return
    setOpenTabIds((prev) => (prev.includes(tabId) ? prev : [...prev, tabId]))
    const history = tabHistoryRef.current.slice(0, tabHistoryIndexRef.current + 1)
    if (history[history.length - 1] !== tabId) {
      history.push(tabId)
      tabHistoryRef.current = history
      tabHistoryIndexRef.current = history.length - 1
      setTabHistoryVersion((value) => value + 1)
    }
  }, [])

  const navigateTabHistory = React.useCallback((delta: -1 | 1) => {
    const nextIndex = tabHistoryIndexRef.current + delta
    const tabId = tabHistoryRef.current[nextIndex]
    if (!tabId) return
    tabHistoryIndexRef.current = nextIndex
    setTabHistoryVersion((value) => value + 1)
    activateTab(tabId, false)
  }, [activateTab])
  const canGoBack = tabHistoryVersion >= 0 && tabHistoryIndexRef.current > 0
  const canGoForward = tabHistoryVersion >= 0 && tabHistoryIndexRef.current < tabHistoryRef.current.length - 1

  React.useEffect(() => {
    const tabId = activeThreadId ?? DRAFT_TAB
    setOpenTabIds((prev) => (prev.includes(tabId) ? prev : [...prev, tabId]))
    if (tabHistoryRef.current[tabHistoryIndexRef.current] !== tabId && !tabHistoryRef.current.includes(tabId)) {
      const history = tabHistoryRef.current.slice(0, tabHistoryIndexRef.current + 1)
      history.push(tabId)
      tabHistoryRef.current = history
      tabHistoryIndexRef.current = history.length - 1
      setTabHistoryVersion((value) => value + 1)
    }
  }, [activeThreadId])

  const selectThread = React.useCallback((threadId: string) => {
    activateTab(threadId, true)
  }, [activateTab])

  const handleRenameThread = React.useCallback((threadId: string, title: string) => {
    setThreads((prev) => prev.map((t) => (t.id === threadId ? { ...t, title } : t)))
  }, [])

  const handleTogglePinThread = React.useCallback((threadId: string) => {
    setThreads((prev) => prev.map((t) => (t.id === threadId ? { ...t, pinned: !t.pinned } : t)))
  }, [])

  const handleArchiveThread = React.useCallback(
    (threadId: string) => {
      const target = threads.find((t) => t.id === threadId)
      const nextArchived = !target?.archived
      setThreads((prev) =>
        prev.map((t) => (t.id === threadId ? { ...t, archived: nextArchived } : t)),
      )
      if (threadId === activeThreadId && nextArchived) {
        const fallback = threads.find((t) => t.id !== threadId && !t.archived) ?? null
        setActiveThreadId(fallback?.id ?? null)
        setDraftProjectId(fallback?.projectId ?? null)
        setEditingTitle(false)
      }
      if (nextArchived) {
        setSplitPane((curr) => (curr?.id === threadId ? null : curr))
      }
    },
    [threads, activeThreadId],
  )

  const handleChangeProjectBranch = React.useCallback((projectId: string, branch: string) => {
    setProjects((prev) => prev.map((p) => (p.id === projectId ? { ...p, branch } : p)))
  }, [])

  const handleToggleSkill = React.useCallback((id: string, checked: boolean) => {
    setSkills((prev) => prev.map((s) => (s.id === id ? { ...s, enabled: checked } : s)))
  }, [])

  const handleToggleMcp = React.useCallback((id: string, checked: boolean) => {
    setMcps((prev) => prev.map((m) => (m.id === id ? { ...m, enabled: checked } : m)))
  }, [])

  const handleDeleteArchivedThread = React.useCallback((threadId: string) => {
    const target = threads.find((thread) => thread.id === threadId && thread.archived)
    const api = window.piDesktop
    if (!target || !api) return
    if (!window.confirm(t("Delete confirmation", { title: target.title }))) return
    void api.deleteSession(threadId, target.sessionPath).then(() => {
      setThreads((previous) => previous.filter((thread) => thread.id !== threadId))
      setOpenTabIds((previous) => previous.filter((id) => id !== threadId))
      tabHistoryRef.current = tabHistoryRef.current.filter((id) => id !== threadId)
      if (tabHistoryRef.current.length === 0) tabHistoryRef.current = [DRAFT_TAB]
      if (tabHistoryIndexRef.current >= tabHistoryRef.current.length) {
        tabHistoryIndexRef.current = Math.max(0, tabHistoryRef.current.length - 1)
      }
      setTabHistoryVersion((value) => value + 1)
      setSplitPane((current) => current?.id === threadId ? null : current)
      if (activeThreadId === threadId) setActiveThreadId(null)
    }).catch((error) => setAppError(error instanceof Error ? error.message : String(error)))
  }, [threads, activeThreadId, t])
  const startNewChat = React.useCallback((projectId: string | null = null) => {
    setDraftProjectId(projectId)
    setDraftTitle(t("New Chat"))
    if (projectId) {
      setExpandedProjects((prev) => ({ ...prev, [projectId]: true }))
    }
    activateTab(DRAFT_TAB, true)
    requestAnimationFrame(() => composerRef.current?.focus())
  }, [activateTab, t])

  const handleSelectProject = React.useCallback((projectId: string) => {
    if (projectId !== activeProjectId) startNewChat(projectId)
  }, [activeProjectId, startNewChat])

  const handleSplit = React.useCallback(
    (direction: "horizontal" | "vertical", targetThreadId?: string) => {
      const source = threads.find((thread) => thread.id === (targetThreadId ?? activeThreadId))
      const id = `thread:${crypto.randomUUID()}`
      const created: WorkspaceThread = {
        id,
        projectId: source?.projectId ?? activeProjectId,
        title: t("New Chat"),
        updatedLabel: "now",
        updatedAtLabel: "Updated just now",
        entries: [],
      }
      setThreads((previous) => [created, ...previous])
      setSplitPane({ direction, id })
    },
    [activeThreadId, activeProjectId, threads, t],
  )

  const handleReplaceWithNew = React.useCallback(
    (targetThreadId?: string) => {
      if (targetThreadId) {
        const match = threads.find((t) => t.id === targetThreadId)
        startNewChat(match?.projectId ?? null)
        return
      }
      startNewChat(activeProjectId)
    },
    [activeProjectId, threads, startNewChat],
  )

  const handleCopyEntity = React.useCallback(
    (threadId: string, mode: "title" | "link" | "summary") => {
      if (typeof window === "undefined") return
      const thread = threads.find((t) => t.id === threadId)
      if (!thread) return
      const text =
        mode === "link"
          ? `${window.location.origin}/templates/agent-workspace/?thread=${encodeURIComponent(thread.id)}`
          : mode === "summary"
            ? `# ${thread.title}\n\n- Entries: ${thread.entries.length}\n- Sources: ${thread.sources?.length ?? 0}`
            : thread.title
      void navigator.clipboard?.writeText(text)?.catch(() => {})
    },
    [threads],
  )

  const handleToggleProject = React.useCallback((projectId: string) => {
    setExpandedProjects((prev) => ({ ...prev, [projectId]: !prev[projectId] }))
  }, [])

  const handleSetAllProjectsExpanded = React.useCallback(
    (expanded: boolean) => {
      setExpandedProjects(Object.fromEntries(projects.map((p) => [p.id, expanded])))
    },
    [projects],
  )

  const handleAddProject = React.useCallback(() => {
    const api = window.piDesktop
    if (!api) return
    void api.selectWorkspace().then(async (imported) => {
      if (!imported) return
      applyWorkspaceImport(imported)
      setActiveThreadId(null)
      setWorkspaceFiles(await api.listFiles(imported.workspace.path))
    }).catch((error) => setAppError(error instanceof Error ? error.message : String(error)))
  }, [applyWorkspaceImport])

  const handleOpenMigration = React.useCallback(() => {
    const api = window.piDesktop
    if (!api) return
    void api.getMigrationOptions().then((state) => {
      if (state.categories.length === 0) {
        setAppError(t("No Pi data available"))
        return
      }
      setMigration({ ...state, required: true })
      setMigrationDismissed(false)
    }).catch((error) => setAppError(error instanceof Error ? error.message : String(error)))
  }, [t])

  const revealTab = React.useCallback((tabId: string) => {
    setFocusedTabId(tabId)
    setRailPreference("open")
    setDockOpen(false)
  }, [])

  const handleCloseTab = React.useCallback(
    (tabId: string) => {
      setAgentTabs((prev) => prev.filter((t) => t.id !== tabId))
      if (focusedTabId === tabId) setFocusedTabId(null)
      if (expandedTab?.id === tabId) setExpandedTab(null)
    },
    [focusedTabId, expandedTab],
  )

  const handleOpenDock = React.useCallback(
    (tab: DockTab) => {
      setDockTab(tab)
      if (!dockTabs.includes(tab)) {
        setDockTabs((prev) => [...prev, tab])
      }
      if (mobile) {
        setDockSheetOpen(true)
        return
      }
      setDockOpen(true)
    },
    [dockTabs, mobile],
  )

  const handleToggleSummary = React.useCallback(() => {
    if (!mobile && dockOpen) {
      setDockOpen(false)
      setRailPreference("open")
      return
    }
    setRailPreference(summaryOpen ? "closed" : "open")
  }, [mobile, dockOpen, summaryOpen])

  const handleRevealFile = React.useCallback(
    (path: string) => {
      setSelectedFile(path)
      handleOpenDock("explorer")
      const cwd = activeProject?.path
      if (cwd && window.piDesktop && !fileContents[path]) {
        void window.piDesktop.readFile(cwd, path).then((contents) => {
          setFileContents((previous) => ({ ...previous, [path]: contents }))
        }).catch((error) => setAppError(error instanceof Error ? error.message : String(error)))
      }
    },
    [handleOpenDock, activeProject?.path, fileContents],
  )

  const handleCreateOutput = React.useCallback(() => {
    if (!activeThreadId) return
    setThreads((prev) =>
      prev.map((t) => {
        if (t.id !== activeThreadId) return t
        const existing = t.outputs ?? []
        const template = OUTPUT_TEMPLATES[existing.length % OUTPUT_TEMPLATES.length]
        const created: WorkspaceOutput = { id: `out-${Date.now().toString(36)}`, ...template }
        return { ...t, outputs: [created, ...existing] }
      }),
    )
  }, [activeThreadId])

  const handleRemoveOutput = React.useCallback(
    (outputId: string) => {
      if (!activeThreadId) return
      setThreads((prev) =>
        prev.map((t) =>
          t.id === activeThreadId
            ? { ...t, outputs: (t.outputs ?? []).filter((o) => o.id !== outputId) }
            : t,
        ),
      )
    },
    [activeThreadId],
  )

  const handleOpenOutput = React.useCallback(() => {
    handleOpenDock("explorer")
  }, [handleOpenDock])

  const handleAddSource = React.useCallback(() => {
    if (!activeThreadId) return
    setThreads((prev) =>
      prev.map((t) => {
        if (t.id !== activeThreadId) return t
        const existing = t.sources ?? []
        const template = SOURCE_TEMPLATES[existing.length % SOURCE_TEMPLATES.length]
        const created: WorkspaceSource = { id: `src-${Date.now().toString(36)}`, ...template }
        return { ...t, sources: [...existing, created] }
      }),
    )
  }, [activeThreadId])

  const handleOpenSource = React.useCallback(
    (source: WorkspaceSource) => {
      if (source.filePath) {
        handleRevealFile(source.filePath)
        return
      }
      if (source.url) {
        setBrowserUrl(source.url)
        handleOpenDock("browser")
      }
    },
    [handleRevealFile, handleOpenDock],
  )

  const handleSubmitPromptToThread = React.useCallback(
    (requestedThreadId: string | null, text: string) => {
      const api = window.piDesktop
      const existingThread = requestedThreadId ? threads.find((thread) => thread.id === requestedThreadId) : null
      const targetId = existingThread?.id ?? `thread:${crypto.randomUUID()}`
      const projectId = existingThread ? existingThread.projectId : draftProjectId
      const cwd = projects.find((project) => project.id === projectId)?.path
      const userEntryId = `user:${crypto.randomUUID()}`

      if (!existingThread) {
        const created: WorkspaceThread = {
          id: targetId,
          projectId: draftProjectId,
          title: draftTitle !== t("New Chat") ? draftTitle : text.slice(0, 48),
          updatedLabel: "now",
          updatedAtLabel: "Updated just now",
          running: true,
          entries: [{ id: userEntryId, kind: "user", text }],
        }
        setThreads((previous) => [created, ...previous])
        setOpenTabIds((previous) => {
          const next = previous.map((id) => (id === DRAFT_TAB ? targetId : id))
          return next.includes(targetId) ? next : [...next, targetId]
        })
        tabHistoryRef.current = tabHistoryRef.current.map((id) => (id === DRAFT_TAB ? targetId : id))
        setTabHistoryVersion((value) => value + 1)
        selectThread(targetId)
      } else {
        setThreads((previous) => previous.map((thread) => thread.id === targetId
          ? { ...thread, running: true, entries: [...thread.entries, { id: userEntryId, kind: "user", text }] }
          : thread))
      }

      if (!api || !cwd) {
        const message = !api ? "Electron IPC is unavailable." : "Open a project folder before prompting Pi."
        setAppError(message)
        setThreads((previous) => previous.map((thread) => thread.id === targetId ? { ...thread, running: false } : thread))
        return
      }

      void api.prompt({
        threadId: targetId,
        text,
        cwd,
        modelId: model || undefined,
        thinkingLevel: effort === "low" || effort === "high" ? effort : "medium",
        sessionPath: existingThread?.sessionPath,
      }).catch(() => {
        // The main process sends the detailed error through the event stream.
      }).finally(() => {
        setThreads((previous) => previous.map((thread) => thread.id === targetId ? { ...thread, running: false } : thread))
      })
    },
    [threads, draftProjectId, draftTitle, projects, model, effort, selectThread, t],
  )

  const handleStopThread = React.useCallback((threadId: string) => {
    void window.piDesktop?.abort(threadId)
    setThreads((previous) => previous.map((thread) => thread.id === threadId ? { ...thread, running: false } : thread))
  }, [])

  const handleStopStream = React.useCallback(() => {
    if (activeThreadId) handleStopThread(activeThreadId)
  }, [activeThreadId, handleStopThread])

  const handleUndoEdits = React.useCallback(
    (entryId: string) => {
      if (!activeThreadId) return
      setThreads((prev) =>
        prev.map((t) =>
          t.id === activeThreadId
            ? {
                ...t,
                entries: t.entries.map((e) => (e.id === entryId && e.kind === "edits" ? { ...e, undone: true } : e)),
              }
            : t,
        ),
      )
    },
    [activeThreadId],
  )

  const handleForkThread = React.useCallback(
    (entryId: string, summary: string) => {
      const id = `thread-fork-${Date.now().toString(36)}`
      const cleanSummary = summary.replace(/[*`_#]+/g, "").trim()
      const sourceEntries = activeThread?.entries ?? []
      const cutIdx = sourceEntries.findIndex((e) => e.id === entryId)
      const slice = cutIdx >= 0 ? sourceEntries.slice(0, cutIdx + 1) : sourceEntries
      const clonedEntries = slice.map((entry, idx) => {
        if (entry.kind === "subagents") {
          return { ...entry, id: `${id}-e-${idx}`, tasks: entry.tasks.map((task) => ({ ...task })) }
        }
        if (entry.kind === "edits") {
          return { ...entry, id: `${id}-e-${idx}`, files: entry.files.map((file) => ({ ...file })) }
        }
        return { ...entry, id: `${id}-e-${idx}` }
      })
      const forked: WorkspaceThread = {
        id,
        projectId: activeThread?.projectId ?? draftProjectId,
        parentId: activeThread ? (activeThread.parentId ?? activeThread.id) : undefined,
        title: `Follow-up: ${cleanSummary.slice(0, 32)}`,
        updatedLabel: "now",
        updatedAtLabel: "Updated just now",
        ...(activeThread?.previewTabIds ? { previewTabIds: [...activeThread.previewTabIds] } : {}),
        ...(activeThread?.outputs ? { outputs: activeThread.outputs.map((o) => ({ ...o })) } : {}),
        ...(activeThread?.sources ? { sources: activeThread.sources.map((s) => ({ ...s })) } : {}),
        entries: clonedEntries,
      }
      setThreads((prev) => [forked, ...prev])
      selectThread(id)
    },
    [activeThread, draftProjectId, selectThread],
  )

  const openSettings = React.useCallback(
    (section?: SettingsSectionId) => {
      if (section) setSettingsSection(section)
      setSettingsOpen(true)
      setNavDrawerOpen(false)
      if (!mobile) {
        outerGroupRef.current?.expand("sidebar")
      }
    },
    [mobile],
  )

  // Keyboard shortcuts: Cmd+K palette, Cmd+, settings, Cmd+N new chat, Cmd+B sidebar, Cmd+J dock, Esc exits settings
  React.useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && settingsOpen && !paletteOpen && !expandedTab && reviewFiles === null) {
        e.preventDefault()
        setSettingsOpen(false)
        return
      }
      if (!(e.metaKey || e.ctrlKey) || e.altKey) return
      const key = e.key.toLowerCase()
      if (key === "k") {
        e.preventDefault()
        setPaletteOpen((v) => !v)
      } else if (key === ",") {
        e.preventDefault()
        if (settingsOpen) setSettingsOpen(false)
        else openSettings()
      } else if (key === "n") {
        e.preventDefault()
        setSettingsOpen(false)
        startNewChat(activeProjectId)
      } else if (key === "b") {
        e.preventDefault()
        if (mobile) setNavDrawerOpen((v) => !v)
        else if (settingsOpen) return
        else if (sidebarOpen) outerGroupRef.current?.collapse("sidebar")
        else outerGroupRef.current?.expand("sidebar")
      } else if (key === "j") {
        e.preventDefault()
        if (mobile) setDockSheetOpen((v) => !v)
        else if (dockOpen) setDockOpen(false)
        else handleOpenDock(dockTab)
      } else if (e.ctrlKey && !e.metaKey && key === "d") {
        e.preventDefault()
        handleSplit(e.shiftKey ? "vertical" : "horizontal")
      }
    }
    window.addEventListener("keydown", onKeyDown)
    return () => window.removeEventListener("keydown", onKeyDown)
  }, [
    mobile,
    sidebarOpen,
    dockOpen,
    dockTab,
    activeProjectId,
    settingsOpen,
    paletteOpen,
    expandedTab,
    reviewFiles,
    openSettings,
    startNewChat,
    handleOpenDock,
    handleSplit,
  ])

  const paletteItems = React.useMemo<CommandPaletteItem[]>(
    () => [
      {
        id: "new-project-chat",
        label: t("New Project Chat"),
        group: t("Actions"),
        shortcut: ["⌘", "N"],
        icon: PlusIcon,
        onSelect: () => {
          setSettingsOpen(false)
          startNewChat(activeProjectId ?? projects[0]?.id ?? null)
        },
      },
      {
        id: "open-settings",
        label: settingsOpen ? t("Back to workspace") : t("Open Settings"),
        group: t("Panels"),
        shortcut: ["⌘", ","],
        icon: SettingsIcon,
        onSelect: () => {
          if (settingsOpen) setSettingsOpen(false)
          else openSettings()
        },
      },
      {
        id: "toggle-previews",
        label: summaryOpen ? t("Hide summary and previews") : t("Show summary and previews"),
        group: t("Panels"),
        icon: PanelRightIcon,
        onSelect: handleToggleSummary,
      },
      {
        id: "open-terminal",
        label: t("Open Terminal Dock"),
        group: t("Panels"),
        shortcut: ["⌘", "J"],
        icon: SquareTerminalIcon,
        onSelect: () => {
          setSettingsOpen(false)
          handleOpenDock("terminal")
        },
      },
      {
        id: "open-files",
        label: t("Open Workspace Files"),
        group: t("Panels"),
        icon: FolderIcon,
        onSelect: () => {
          setSettingsOpen(false)
          handleOpenDock("explorer")
        },
      },
      {
        id: "toggle-theme",
        label: t("Toggle dark mode"),
        group: t("Appearance"),
        icon: MoonIcon,
        onSelect: () => toggleTheme(),
      },
      ...threads
        .filter((thread) => !thread.archived)
        .map((thread) => ({
        id: `thread:${thread.id}`,
        label: thread.title,
        group: thread.projectId ? t("Projects") : t("Chats"),
        icon: MessageSquareIcon,
        onSelect: () => {
          setSettingsOpen(false)
          selectThread(thread.id)
        },
      })),
    ],
    [
      threads,
      projects,
      activeProjectId,
      summaryOpen,
      settingsOpen,
      openSettings,
      startNewChat,
      handleToggleSummary,
      handleOpenDock,
      toggleTheme,
      selectThread,
      t,
    ],
  )

  const sidebarNode = settingsOpen ? (
    <SettingsSidebar
      activeSection={settingsSection}
      onSelectSection={(sec) => {
        setSettingsSection(sec)
        if (mobile) setNavDrawerOpen(false)
      }}
      onBack={() => setSettingsOpen(false)}
    />
  ) : (
    <WorkspaceSidebar
      sidebarOpen={sidebarOpen}
      hosts={HOSTS}
      activeHost={activeHost}
      onSelectHost={setHostId}
      projects={projects}
      expandedProjects={expandedProjects}
      activeProjectId={activeProjectId}
      onToggleProject={handleToggleProject}
      onSetAllProjectsExpanded={handleSetAllProjectsExpanded}
      onAddProject={handleAddProject}
      onOpenProjectFiles={() => handleOpenDock("explorer")}
      threads={threads}
      activeThreadId={activeThreadId}
      showArchived={showArchived}
      archivedCount={archivedCount}
      onToggleShowArchived={() => setShowArchived((v) => !v)}
      onSelectThread={(id) => selectThread(id)}
      onRenameThread={(threadId) => {
        selectThread(threadId)
        setEditingTitle(true)
      }}
      onTogglePinThread={handleTogglePinThread}
      onArchiveThread={handleArchiveThread}
      onSplitRight={(threadId) => handleSplit("horizontal", threadId)}
      onSplitDown={(threadId) => handleSplit("vertical", threadId)}
      onReplaceWithNew={(threadId) => handleReplaceWithNew(threadId)}
      onCopyEntity={handleCopyEntity}
      onNewChat={startNewChat}
      updateAvailable={updateAvailable}
      onToggleUpdateAvailable={() => setUpdateAvailable((v) => !v)}
      onOpenSettings={() => openSettings()}
      onHideSidebar={mobile ? undefined : () => outerGroupRef.current?.collapse("sidebar")}
      onOpenPalette={() => setPaletteOpen(true)}
      onToggleTheme={() => toggleTheme()}
    />
  )

  const dockNode = (compact = false) => (
    <WorkspaceDock
      tab={dockTab}
      onTabChange={setDockTab}
      tabs={dockTabs}
      onTabsChange={setDockTabs}
      onCollapse={() => {
        if (compact) {
          setDockSheetOpen(false)
        } else {
          setDockOpen(false)
        }
      }}
      terminals={terminals}
      onAddTerminal={() => {
        const nextIdx = terminals.length + 1
        setTerminals((prev) => [
          ...prev,
          { id: `term-${Date.now().toString(36)}`, title: `Terminal ${nextIdx}` },
        ])
      }}
      onCloseTerminal={(tabId) => {
        setTerminals((prev) => (prev.length > 1 ? prev.filter((t) => t.id !== tabId) : prev))
      }}
      files={workspaceFiles}
      fileContents={fileContents}
      selectedFile={selectedFile}
      onSelectFile={handleRevealFile}
      browserUrl={browserUrl}
      cwd={activeProject?.path ?? ""}
      compact={compact}
    />
  )

  const renderStage = (threadId: string | null, secondary = false) => {
    const thread = threadId ? threads.find((item) => item.id === threadId) ?? null : null
    const projectId = thread ? thread.projectId : draftProjectId
    const project = projects.find((item) => item.id === projectId) ?? null
    const previewTabs = thread?.previewTabIds
      ? agentTabs.filter((tab) => thread.previewTabIds?.includes(tab.id))
      : []
    return (
      <ChatStage
        key={`${secondary ? "split" : "main"}:${threadId ?? "draft"}`}
        onOpenMobileNav={!secondary && mobile ? () => setNavDrawerOpen(true) : undefined}
        activeProject={project}
        projects={projects}
        onSelectProject={handleSelectProject}
        onAddProject={handleAddProject}
        thread={thread}
        draftTitle={draftTitle}
        editingTitle={editingTitle}
        onEditingTitleChange={setEditingTitle}
        onRenameThread={handleRenameThread}
        onRenameDraft={secondary ? (title) => threadId && handleRenameThread(threadId, title) : setDraftTitle}
        onTogglePinThread={handleTogglePinThread}
        onArchiveThread={handleArchiveThread}
        onChangeProjectBranch={handleChangeProjectBranch}
        onSplitRight={() => handleSplit("horizontal", threadId ?? undefined)}
        onSplitDown={() => handleSplit("vertical", threadId ?? undefined)}
        onReplaceWithNew={() => handleReplaceWithNew(threadId ?? undefined)}
        skills={skills}
        mcps={mcps}
        onToggleSkill={handleToggleSkill}
        onToggleMcp={handleToggleMcp}
        onOpenPluginsSettings={() => openSettings("resources")}
        agentTabs={previewTabs}
        focusedTabId={focusedTabId}
        outputs={thread?.outputs ?? []}
        subagents={thread?.entries.flatMap((entry) => entry.kind === "subagents" ? entry.tasks : []) ?? []}
        sources={thread?.sources ?? []}
        summaryOpen={summaryOpen}
        summaryRailVisible={summaryRailVisible}
        dockOpen={dockOpen}
        onToggleSummary={handleToggleSummary}
        onCloseCard={secondary ? () => setSplitPane(null) : undefined}
        onToggleDock={() => {
          if (mobile) setDockSheetOpen((value) => !value)
          else setDockOpen((value) => !value)
        }}
        onFocusTab={revealTab}
        onExpandTab={(tab) => setExpandedTab(tab)}
        onCloseTab={handleCloseTab}
        onExpandSnapshot={(snap) =>
          setExpandedTab({
            id: snap.id,
            title: snap.title,
            url: snap.url,
            kind: snap.kind,
            provider: modelProvider(model) ?? "custom",
            modelLabel: models.find((item) => item.id === model)?.name ?? "Pi",
            status: "ready",
          })
        }
        onCreateOutput={handleCreateOutput}
        onRemoveOutput={handleRemoveOutput}
        onOpenOutput={handleOpenOutput}
        onAddSource={handleAddSource}
        onOpenSource={handleOpenSource}
        onUndoEdits={handleUndoEdits}
        onReviewEdits={(files) => setReviewFiles(files)}
        onRevealFile={handleRevealFile}
        onForkThread={handleForkThread}
        runtime={runtime}
        onRuntimeChange={setRuntime}
        model={model}
        models={models}
        files={workspaceFiles}
        onModelChange={setModel}
        effort={effort}
        onEffortChange={setEffort}
        onSubmitPrompt={(text) => handleSubmitPromptToThread(threadId, text)}
        onStop={threadId ? () => handleStopThread(threadId) : handleStopStream}
        composerRef={secondary ? splitComposerRef : composerRef}
      />
    )
  }

  const stageNode = renderStage(activeThreadId)

  const settingsStageNode = (
    <SettingsStage
      section={settingsSection}
      onOpenMobileNav={mobile ? () => setNavDrawerOpen(true) : undefined}
      models={models}
      archivedThreads={threads.filter((thread) => thread.archived)}
      onDeleteArchivedThread={handleDeleteArchivedThread}
      onOpenMigration={handleOpenMigration}
      theme={theme ?? "light"}
      onSelectTheme={(next) => setTheme(next)}
    />
  )

  const splitPaneNode = splitPane ? renderStage(splitPane.id, true) : null
  const cardClass = "h-full min-h-0 overflow-hidden bg-background"

  return (
    <TooltipProvider>
      <h1 className="sr-only">{settingsOpen ? "Workspace Settings" : activeThread?.title ?? "Chat Workspace"}</h1>
      {mobile ? (
        <div className="flex h-dvh w-full flex-col overflow-hidden bg-shell text-foreground">
          <div className="min-h-0 flex-1 overflow-hidden">
            {settingsOpen ? settingsStageNode : <div className="h-full"><div className={cardClass}>{stageNode}</div></div>}
          </div>
          <Drawer side="left" open={navDrawerOpen} onOpenChange={setNavDrawerOpen}>
            <DrawerContent showClose={false} className="w-76 p-0">
              <DrawerTitle className="sr-only">{settingsOpen ? "Settings navigation" : "Workspace navigation"}</DrawerTitle>
              {sidebarNode}
            </DrawerContent>
          </Drawer>
          <BottomSheet open={dockSheetOpen} onOpenChange={setDockSheetOpen} snapPoints={[0.62, 0.92]}>
            <BottomSheetContent className="max-w-none">
              <BottomSheetTitle className="sr-only">Workspace tools</BottomSheetTitle>
              <div className="min-h-0 flex-1">{dockNode(true)}</div>
            </BottomSheetContent>
          </BottomSheet>
        </div>
      ) : (
        <div className="flex h-dvh w-full overflow-hidden bg-shell text-foreground">
          <ResizablePanelGroup
            direction="horizontal"
            autoSaveId="agent-workspace-v3-shell"
            handleRef={outerGroupRef}
            className="min-w-0 flex-1"
          >
            <ResizablePanel
              id="sidebar"
              defaultSize="252px"
              minSize="220px"
              maxSize="340px"
              collapsible={!settingsOpen}
              onCollapsedChange={(c) => setSidebarOpen(!c)}
            >
              {sidebarNode}
            </ResizablePanel>
            <ResizableHandle variant="hidden" />
            <ResizablePanel id="stage-shell" minSize={50}>
              {settingsOpen ? (
                <div className="flex h-full min-h-0 overflow-hidden bg-background">{settingsStageNode}</div>
              ) : (
                <div className="flex h-full min-h-0 flex-col overflow-hidden bg-shell">
                  <SessionTabBar
                    sidebarOpen={sidebarOpen}
                    onShowSidebar={() => outerGroupRef.current?.expand("sidebar")}
                    tabs={sessionTabs}
                    onSelectTab={(tabId) => activateTab(tabId, true)}
                    onNewTab={() => startNewChat(activeProjectId ?? projects[0]?.id ?? null)}
                    onBack={() => navigateTabHistory(-1)}
                    onForward={() => navigateTabHistory(1)}
                    canGoBack={canGoBack}
                    canGoForward={canGoForward}
                  />
                  <div className="flex min-h-0 flex-1 overflow-hidden bg-background">
                    <ResizablePanelGroup
                      direction="horizontal"
                      autoSaveId="agent-workspace-v3-content"
                      handleRef={innerGroupRef}
                    >
                      <ResizablePanel id="chat-stage" minSize="380px">
                        {splitPane && splitPaneNode ? (
                          <ResizablePanelGroup direction={splitPane.direction} className="min-h-0 flex-1 bg-background">
                            <ResizablePanel id="primary-stage" minSize={30}>
                              <div className={cardClass}>{stageNode}</div>
                            </ResizablePanel>
                            <ResizableHandle variant="hidden" />
                            <ResizablePanel id="split-stage" defaultSize={45} minSize={25}>
                              <div className={cardClass}>{splitPaneNode}</div>
                            </ResizablePanel>
                          </ResizablePanelGroup>
                        ) : (
                          <div className="h-full bg-background"><div className={cardClass}>{stageNode}</div></div>
                        )}
                      </ResizablePanel>
                      {dockOpen && <ResizableHandle />}
                      {dockOpen && (
                        <ResizablePanel
                          id="dock"
                          defaultSize={40}
                          minSize="300px"
                          collapsible
                          onCollapsedChange={(c) => {
                            if (c) setDockOpen(false)
                          }}
                        >
                          {dockNode(false)}
                        </ResizablePanel>
                      )}
                    </ResizablePanelGroup>
                  </div>
                </div>
              )}
            </ResizablePanel>
          </ResizablePanelGroup>
        </div>
      )}

      <CommandPalette
        items={paletteItems}
        open={paletteOpen}
        onOpenChange={setPaletteOpen}
        placeholder={t("Search placeholder")}
      />

      {migration.required && !migrationDismissed && (
        <MigrationDialog state={migration} onDismiss={() => setMigrationDismissed(true)} />
      )}

      <PreviewExpandedDialog
        tab={expandedTab}
        onClose={() => setExpandedTab(null)}
        onOpenInDockBrowser={(tab) => {
          setBrowserUrl(tab.url)
          handleOpenDock("browser")
        }}
      />

      <Dialog open={reviewFiles !== null} onOpenChange={(open) => !open && setReviewFiles(null)}>
        <DialogContent className="max-w-4xl">
          <DialogHeader>
            <DialogTitle>Review changes</DialogTitle>
            <DialogDescription>
              {reviewFiles?.length ?? 0} {reviewFiles?.length === 1 ? "file" : "files"} edited in this turn.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            {reviewFiles?.map((f) => (
              <FileDiff
                key={f.path}
                filename={f.path}
                oldFile={f.oldText}
                newFile={f.newText}
                diffStyleToggle
                defaultOpen
                maxHeight={380}
              />
            ))}
          </div>
        </DialogContent>
      </Dialog>

      {appError && (
        <div role="alert" className="fixed top-14 right-4 z-50 flex max-w-lg items-start gap-3 rounded-xl bg-card p-3 text-ui text-foreground shadow-xl">
          <span className="min-w-0 flex-1 text-pretty">{appError}</span>
          <Button variant="ghost" size="icon-xs" aria-label={t("Dismiss error")} onClick={() => setAppError(null)}>
            <XIcon />
          </Button>
        </div>
      )}
    </TooltipProvider>
  )
}
