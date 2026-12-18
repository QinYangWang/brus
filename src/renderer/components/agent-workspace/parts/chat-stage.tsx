"use client";

import * as React from "react"

import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CopyIcon,
  FolderIcon,
  GitBranchIcon,
  LinkIcon,
  ListIcon,
  MonitorIcon,
  MoreHorizontalIcon,
  PanelRightIcon,
  PlugIcon,
  PlusIcon,
  SidebarIcon,
  UploadIcon,
  XIcon,
} from "lucide-react"
import { cn } from "@/lib/utils"
import { useI18n, type MessageKey } from "@/i18n"
import { AgentComposer } from "@/components/agent-composer"
import { BrandIcon, type BrandIconSource } from "@/components/ui/brand-icon"
import { Button } from "@/components/ui/button"
import { Menu, MenuContent, MenuGroup, MenuItem, MenuLabel, MenuSeparator, MenuTrigger } from "@/components/ui/menu"
import { MessageScroller } from "@/components/ui/message-scroller"
import { ThinkingModelPicker } from "@/components/ui/model-picker"
import { Tooltip, TooltipContent, TooltipKbd, TooltipTrigger } from "@/components/ui/tooltip"

import { FloatingPreviews, WorkspaceSummaryCard } from "./floating-previews"
import { WorkspaceEntityMenu } from "./entity-menu"
import { ProviderIcon } from "./provider-icon"
import { TimelineView } from "./timeline-view"
import type { PiModelInfo } from "../../../../shared/ipc"
import type { McpEntry, SkillEntry } from "./workspace-settings"
import {
  EFFORT_LEVELS,
  RUNTIMES,
  SLASH_COMMANDS,
  type AgentPreviewTab,
  type EditedFile,
  type PreviewKind,
  type RuntimeMode,
  type SubagentTask,
  type WorkspaceOutput,
  type WorkspaceProject,
  type WorkspaceSource,
  type WorkspaceThread,
} from "./workspace-store"

function TitleRenameTrigger({
  activeTitle,
  ...props
}: React.ComponentProps<"button"> & { activeTitle: string }) {
  return (
    <button
      type="button"
      data-slot="stage-title-trigger"
      className="min-w-0 cursor-pointer truncate rounded-lg px-2 py-1 text-start text-ui font-medium text-foreground transition-colors duration-150 outline-none hover:bg-fill-hover focus-visible:bg-fill-hover focus-visible:ring-2 focus-visible:ring-ring"
      {...props}
    >
      {activeTitle}
    </button>
  )
}

function PluginMenuGlyph({
  title,
  brandIcon,
}: {
  title: string
  brandIcon?: BrandIconSource
}) {
  if (brandIcon) return <BrandIcon icon={brandIcon} size={14} title={title} />
  return <PlugIcon />
}

function PluginsFooterButton({
  brandItems,
  totalConnected,
  overflowCount,
  ...props
}: React.ComponentProps<"button"> & {
  brandItems: { id: string; title: string; brandIcon: BrandIconSource }[]
  totalConnected: number
  overflowCount: number
}) {
  const { t } = useI18n()
  return (
    <button
      type="button"
      data-slot="composer-plugins-trigger"
      aria-label={`Connected Plugins and MCPs (${totalConnected})`}
      className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-2 py-0.5 text-ui-xs text-muted-foreground transition-colors duration-150 outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring data-[popup-open]:bg-fill-active data-[popup-open]:text-foreground"
      {...props}
    >
      <span className="hidden sm:inline">{t("Plugins & MCPs")}</span>
      {totalConnected === 0 ? (
        <PlugIcon className="size-3.5 shrink-0" />
      ) : (
        <span className="inline-flex items-center gap-1">
          {brandItems.map((item) => (
            <span key={item.id} className="inline-flex shrink-0 items-center justify-center">
              <BrandIcon icon={item.brandIcon} size={14} title={item.title} />
            </span>
          ))}
          {overflowCount > 0 && (
            <span className="font-mono text-ui-2xs text-muted-foreground/80 tabular-nums">
              +{overflowCount}
            </span>
          )}
        </span>
      )}
    </button>
  )
}

function BranchPickerButton({
  branch,
  ...props
}: React.ComponentProps<"button"> & { branch: string }) {
  return (
    <button
      type="button"
      data-slot="composer-branch-trigger"
      aria-label={`Git branch ${branch}`}
      className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-full px-2 py-0.5 text-ui-xs text-muted-foreground transition-colors duration-150 outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring data-[popup-open]:bg-fill-active data-[popup-open]:text-foreground"
      {...props}
    >
      <GitBranchIcon className="size-3.5 shrink-0" />
      <span className="font-mono">{branch}</span>
      <ChevronDownIcon className="size-3 shrink-0 opacity-70" />
    </button>
  )
}

function ChromeIconButton({
  dataSlot,
  label,
  shortcut,
  disabled,
  pressed,
  onClick,
  children,
}: {
  dataSlot?: string
  label: string
  shortcut?: string
  disabled?: boolean
  pressed?: boolean
  onClick?: () => void
  children: React.ReactNode
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={label}
            aria-pressed={pressed}
            disabled={disabled}
            onClick={onClick}
            className={cn(pressed ? "text-foreground" : "text-muted-foreground")}
            {...(dataSlot ? { "data-slot": dataSlot } : {})}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent side="bottom">
        {label}
        {shortcut && <TooltipKbd>{shortcut}</TooltipKbd>}
      </TooltipContent>
    </Tooltip>
  )
}

export function ChatStage({
  onOpenMobileNav,
  activeProject,
  projects,
  onSelectProject,
  onAddProject,
  thread,
  draftTitle,
  editingTitle,
  onEditingTitleChange,
  onRenameThread,
  onRenameDraft,
  onTogglePinThread,
  onArchiveThread,
  onChangeProjectBranch,
  onSplitRight,
  onSplitDown,
  onReplaceWithNew,
  skills,
  mcps,
  onToggleSkill,
  onToggleMcp,
  onOpenPluginsSettings,
  agentTabs,
  focusedTabId,
  outputs,
  subagents,
  sources,
  summaryOpen,
  summaryRailVisible,
  dockOpen,
  onToggleSummary,
  onCloseCard,
  className,
  onToggleDock,
  onFocusTab,
  onExpandTab,
  onCloseTab,
  onExpandSnapshot,
  onCreateOutput,
  onRemoveOutput,
  onOpenOutput,
  onAddSource,
  onOpenSource,
  onUndoEdits,
  onReviewEdits,
  onRevealFile,
  onForkThread,
  runtime,
  onRuntimeChange,
  model,
  models,
  files,
  onModelChange,
  effort,
  onEffortChange,
  onSubmitPrompt,
  onStop,
  composerRef,
}: {
  onOpenMobileNav?: () => void
  activeProject: WorkspaceProject | null
  projects: WorkspaceProject[]
  onSelectProject: (projectId: string) => void
  onAddProject: () => void
  thread: WorkspaceThread | null
  draftTitle: string
  editingTitle: boolean
  onEditingTitleChange: (editing: boolean) => void
  onRenameThread: (threadId: string, title: string) => void
  onRenameDraft: (title: string) => void
  onTogglePinThread: (threadId: string) => void
  onArchiveThread: (threadId: string) => void
  onChangeProjectBranch: (projectId: string, branch: string) => void
  onSplitRight: () => void
  onSplitDown: () => void
  onReplaceWithNew: () => void
  skills: SkillEntry[]
  mcps: McpEntry[]
  onToggleSkill: (id: string, checked: boolean) => void
  onToggleMcp: (id: string, checked: boolean) => void
  onOpenPluginsSettings: () => void
  agentTabs: AgentPreviewTab[]
  focusedTabId: string | null
  outputs: WorkspaceOutput[]
  subagents: SubagentTask[]
  sources: WorkspaceSource[]
  summaryOpen: boolean
  summaryRailVisible: boolean
  dockOpen: boolean
  onToggleSummary: () => void
  onCloseCard?: () => void
  className?: string
  onToggleDock: () => void
  onFocusTab: (tabId: string) => void
  onExpandTab: (tab: AgentPreviewTab) => void
  onCloseTab: (tabId: string) => void
  onExpandSnapshot: (snap: { id: string; title: string; url: string; kind: PreviewKind }) => void
  onCreateOutput: () => void
  onRemoveOutput: (outputId: string) => void
  onOpenOutput: (output: WorkspaceOutput) => void
  onAddSource: () => void
  onOpenSource: (source: WorkspaceSource) => void
  onUndoEdits: (entryId: string) => void
  onReviewEdits: (files: EditedFile[]) => void
  onRevealFile: (path: string) => void
  onForkThread: (entryId: string, summary: string) => void
  runtime: RuntimeMode
  onRuntimeChange: (mode: RuntimeMode) => void
  model: string
  models: PiModelInfo[]
  files: string[]
  onModelChange: (modelId: string) => void
  effort: string
  onEffortChange: (effort: string) => void
  onSubmitPrompt: (text: string) => void
  onStop: () => void
  composerRef: React.RefObject<HTMLTextAreaElement | null>
}) {
  const { t } = useI18n()
  const [draft, setDraft] = React.useState("")
  const [titleDraft, setTitleDraft] = React.useState("")
  const [shareCopied, setShareCopied] = React.useState(false)
  const shareTimerRef = React.useRef<number | undefined>(undefined)
  const titleInputRef = React.useRef<HTMLInputElement>(null)
  React.useEffect(() => () => window.clearTimeout(shareTimerRef.current), [])

  const activeTitle = thread ? thread.title : draftTitle

  React.useEffect(() => {
    if (editingTitle) {
      setTitleDraft(activeTitle)
      requestAnimationFrame(() => {
        titleInputRef.current?.focus()
        titleInputRef.current?.select()
      })
    }
  }, [editingTitle, activeTitle])

  const commitTitleRename = React.useCallback(() => {
    const trimmed = titleDraft.trim()
    if (trimmed) {
      if (thread) {
        onRenameThread(thread.id, trimmed)
      } else {
        onRenameDraft(trimmed)
      }
    }
    onEditingTitleChange(false)
  }, [
    titleDraft,
    thread,
    onRenameThread,
    onRenameDraft,
    onEditingTitleChange,
  ])

  const copyShareText = React.useCallback((text: string) => {
    void navigator.clipboard?.writeText(text)?.catch(() => {})
    setShareCopied(true)
    window.clearTimeout(shareTimerRef.current)
    shareTimerRef.current = window.setTimeout(() => setShareCopied(false), 1600)
  }, [])

  const shareSummaryText = React.useMemo(() => {
    const lines = [
      `# ${activeTitle}`,
      "",
      `- Outputs: ${outputs.length > 0 ? outputs.map((o) => o.title).join(", ") : "None"}`,
      `- Subagents: ${subagents.length}`,
      `- Sources: ${sources.length > 0 ? sources.map((s) => s.label).join(", ") : "None"}`,
    ]
    return lines.join("\n")
  }, [activeTitle, outputs, subagents.length, sources])

  const shareUrl =
    typeof window !== "undefined"
      ? `${window.location.origin}/templates/agent-workspace/?thread=${encodeURIComponent(thread?.id ?? "new")}`
      : ""

  const runtimeLabel = t((RUNTIMES.find((r) => r.id === runtime)?.label ?? "Local") as MessageKey)
  const summaryToggleActive = onOpenMobileNav ? summaryOpen : summaryRailVisible
  const renameTooltip = t("Edit conversation title")

  const enabledMcps = React.useMemo(() => mcps.filter((m) => m.enabled), [mcps])
  const enabledSkills = React.useMemo(() => skills.filter((s) => s.enabled), [skills])
  const totalConnected = enabledMcps.length + enabledSkills.length
  const connectedBrandItems = React.useMemo(() => {
    const out: { id: string; title: string; brandIcon: BrandIconSource }[] = []
    for (const m of enabledMcps) {
      if (m.brandIcon) out.push({ id: m.id, title: m.title, brandIcon: m.brandIcon })
    }
    for (const s of enabledSkills) {
      if (s.brandIcon) out.push({ id: s.id, title: s.title, brandIcon: s.brandIcon })
    }
    return out
  }, [enabledMcps, enabledSkills])
  const shownBrandItems = connectedBrandItems.slice(0, 4)
  const overflowCount = Math.max(0, totalConnected - shownBrandItems.length)
  const pluginQuickList = React.useMemo(
    () => skills.filter((s) => s.brandIcon).slice(0, 6),
    [skills],
  )

  const composerFooter = activeProject ? (
      <>
        <div className="flex min-w-0 items-center gap-1.5">
          <Menu>
            <MenuTrigger
              render={
                <button
                  type="button"
                  title={`Select project · ${activeProject.path}`}
                  aria-label={`Select project. Current project: ${activeProject.name}`}
                  data-slot="composer-project-badge"
                  className="inline-flex min-w-0 cursor-pointer items-center gap-1.5 rounded-full px-2 py-0.5 text-ui-xs font-medium text-foreground/85 transition-colors duration-150 outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <FolderIcon className="size-3.5 shrink-0 text-info-text" />
                  <span className="truncate">{activeProject.name}</span>
                  <ChevronDownIcon className="size-3 shrink-0 opacity-70" />
                </button>
              }
            />
            <MenuContent side="top" align="start" className="w-64">
              <MenuGroup>
                <MenuLabel>{t("Select project")}</MenuLabel>
                {projects.map((project) => (
                  <MenuItem key={project.id} onClick={() => onSelectProject(project.id)}>
                    <FolderIcon />
                    <span className="min-w-0 flex-1 truncate" title={project.path}>{project.name}</span>
                    {project.id === activeProject.id && <CheckIcon className="text-foreground" />}
                  </MenuItem>
                ))}
              </MenuGroup>
              <MenuSeparator />
              <MenuItem onClick={onAddProject}>
                <PlusIcon />
                <span>{t("Open project folder")}</span>
              </MenuItem>
            </MenuContent>
          </Menu>

          <Menu>
            <MenuTrigger
              render={<BranchPickerButton branch={activeProject.branch} />}
            />
            <MenuContent side="top" align="start" className="w-48">
              <MenuGroup>
                <MenuLabel>Switch branch</MenuLabel>
                {activeProject.branches.map((branchName) => (
                  <MenuItem
                    key={branchName}
                    onClick={() => onChangeProjectBranch(activeProject.id, branchName)}
                  >
                    <GitBranchIcon />
                    <span className="min-w-0 flex-1 truncate font-mono">{branchName}</span>
                    {branchName === activeProject.branch && <CheckIcon className="text-foreground" />}
                  </MenuItem>
                ))}
              </MenuGroup>
            </MenuContent>
          </Menu>
        </div>

        <Menu>
          <MenuTrigger
            render={
              <PluginsFooterButton
                brandItems={shownBrandItems}
                totalConnected={totalConnected}
                overflowCount={overflowCount}
              />
            }
          />
          <MenuContent side="top" align="end" className="w-64">
            <MenuGroup>
              <MenuLabel>MCPs</MenuLabel>
              {mcps.map((server) => (
                <MenuItem
                  key={server.id}
                  onClick={() => onToggleMcp(server.id, !server.enabled)}
                >
                  <PluginMenuGlyph title={server.title} brandIcon={server.brandIcon} />
                  <span className="min-w-0 flex-1 truncate">{server.title}</span>
                  {server.enabled && <CheckIcon className="text-foreground" />}
                </MenuItem>
              ))}
            </MenuGroup>
            <MenuSeparator />
            <MenuGroup>
              <MenuLabel>Plugins</MenuLabel>
              {pluginQuickList.map((plugin) => (
                <MenuItem
                  key={plugin.id}
                  onClick={() => onToggleSkill(plugin.id, !plugin.enabled)}
                >
                  <PluginMenuGlyph title={plugin.title} brandIcon={plugin.brandIcon} />
                  <span className="min-w-0 flex-1 truncate">{plugin.title}</span>
                  {plugin.enabled && <CheckIcon className="text-foreground" />}
                </MenuItem>
              ))}
            </MenuGroup>
            <MenuSeparator />
            <MenuItem onClick={onOpenPluginsSettings}>
              <PlugIcon />
              <span>{t("Manage Plugins & MCPs")}</span>
            </MenuItem>
          </MenuContent>
        </Menu>
      </>
    ) : undefined

  const modelOptions = React.useMemo(
    () =>
      models.map((m) => ({
        id: m.id,
        name: m.name,
        provider: m.provider,
        icon: <ProviderIcon provider={m.provider} model={`${m.name} ${m.modelId}`} />,
      })),
    [models],
  )

  return (
    <div className={cn("flex h-full min-h-0 min-w-0 flex-col bg-background", className)}>
      {/* Top chrome bar */}
      <header
        data-slot="stage-top-bar"
        className="flex h-11 shrink-0 items-center gap-1 border-b border-border px-2.5"
      >
        {onOpenMobileNav ? (
          <ChromeIconButton label={t("Open sidebar")} shortcut="⌘B" onClick={onOpenMobileNav}>
            <SidebarIcon />
          </ChromeIconButton>
        ) : null}

        {/* Center breadcrumb: project / title in Project mode, pure title in Chat mode */}
        <div className="flex min-w-0 flex-1 items-center gap-1.5 px-2">
          {activeProject ? (
            <>
              <span
                title={activeProject.path}
                className="hidden shrink-0 items-center text-ui text-muted-foreground sm:inline-flex"
              >
                {activeProject.name}
              </span>
              <ChevronRightIcon className="hidden size-3.5 shrink-0 text-muted-foreground sm:block rtl:-scale-x-100" />
            </>
          ) : null}

          <div
            data-slot="stage-title-cluster"
            className="group/title flex min-w-0 items-center gap-1"
          >
            {editingTitle ? (
              <input
                ref={titleInputRef}
                type="text"
                data-slot="stage-title-input"
                aria-label={renameTooltip}
                value={titleDraft}
                onChange={(e) => setTitleDraft(e.target.value)}
                onBlur={commitTitleRename}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault()
                    commitTitleRename()
                  } else if (e.key === "Escape") {
                    e.preventDefault()
                    onEditingTitleChange(false)
                  }
                }}
                className="min-w-40 rounded-lg bg-fill-hover px-2 py-1 text-ui font-medium text-foreground ring-2 ring-ring outline-none"
              />
            ) : (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <TitleRenameTrigger
                      activeTitle={activeTitle}
                      onClick={() => onEditingTitleChange(true)}
                    />
                  }
                />
                <TooltipContent side="bottom">{renameTooltip}</TooltipContent>
              </Tooltip>
            )}

            <WorkspaceEntityMenu
              pinned={!!thread?.pinned}
              align="start"
              onRename={() => onEditingTitleChange(true)}
              onTogglePin={() => {
                if (thread) onTogglePinThread(thread.id)
              }}
              onArchive={thread ? () => onArchiveThread(thread.id) : undefined}
              onSplitRight={onSplitRight}
              onSplitDown={onSplitDown}
              onReplaceWithNew={onReplaceWithNew}
              onCopyTitle={() => copyShareText(activeTitle)}
              onCopyLink={() => copyShareText(shareUrl)}
              onCopySummary={() => copyShareText(shareSummaryText)}
              trigger={
                <button
                  type="button"
                  data-slot="stage-title-menu-btn"
                  aria-label={t("Conversation actions")}
                  className="relative grid size-6 shrink-0 cursor-pointer place-items-center rounded-md text-muted-foreground opacity-0 transition-[opacity,background-color,color] duration-150 outline-none after:absolute after:-inset-1 group-hover/title:opacity-100 group-focus-within/title:opacity-100 hover:bg-fill-hover hover:text-foreground focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring data-[popup-open]:bg-fill-active data-[popup-open]:text-foreground data-[popup-open]:opacity-100 pointer-coarse:after:-inset-2.5"
                >
                  <MoreHorizontalIcon className="size-4" />
                </button>
              }
            />
          </div>
        </div>

        {/* Share, Summary toggle, and right-drawer toggle */}
        <div className="flex shrink-0 items-center gap-1">
          <Menu>
            <MenuTrigger
              render={
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label="Share thread"
                  data-slot="share-thread-btn"
                  className="text-muted-foreground"
                />
              }
            >
              <UploadIcon data-icon="inline-start" />
              <span className="leading-none">{shareCopied ? t("Copied") : t("Share")}</span>
            </MenuTrigger>
            <MenuContent align="end" className="w-56">
              <MenuGroup>
                <MenuLabel>{t("Share session")}</MenuLabel>
                <MenuItem
                  onClick={() => {
                    const url =
                      typeof window !== "undefined"
                        ? `${window.location.origin}/templates/agent-workspace/?thread=${encodeURIComponent(thread?.id ?? "new")}`
                        : ""
                    copyShareText(url)
                  }}
                >
                  <LinkIcon />
                  <span>{t("Copy share link")}</span>
                </MenuItem>
                <MenuItem
                  onClick={() => {
                    const lines = [
                      `# ${thread?.title ?? "New Chat"}`,
                      "",
                      `- Outputs: ${outputs.length > 0 ? outputs.map((o) => o.title).join(", ") : "None"}`,
                      `- Subagents: ${subagents.length}`,
                      `- Sources: ${sources.length > 0 ? sources.map((s) => s.label).join(", ") : "None"}`,
                    ]
                    copyShareText(lines.join("\n"))
                  }}
                >
                  <CopyIcon />
                  <span>{t("Copy summary markdown")}</span>
                </MenuItem>
              </MenuGroup>
            </MenuContent>
          </Menu>

          <ChromeIconButton
            dataSlot="summary-toggle-btn"
            label={summaryToggleActive ? t("Hide summary and previews") : t("Show summary and previews")}
            pressed={summaryToggleActive}
            onClick={onToggleSummary}
          >
            <ListIcon />
          </ChromeIconButton>

          {(!dockOpen || onOpenMobileNav) && (
            <ChromeIconButton label={t("Open right sidebar")} shortcut="⌘J" pressed={dockOpen} onClick={onToggleDock}>
              <PanelRightIcon />
            </ChromeIconButton>
          )}
          {onCloseCard && (
            <ChromeIconButton label={t("Close card")} onClick={onCloseCard}>
              <XIcon />
            </ChromeIconButton>
          )}
        </div>
      </header>

      {/* Center reading stage + anchored summary & floating previews rail */}
      <div
        data-slot="chat-stage-body"
        data-rail-open={summaryRailVisible ? "true" : "false"}
        className="relative flex min-h-0 flex-1 flex-col"
      >
        <MessageScroller
          key={thread?.id ?? "draft"}
          className="min-h-0 flex-1"
          viewportClassName="scrollbar-thin"
          contentClassName={cn(
            "mx-auto flex min-h-full w-full max-w-2xl flex-col px-5 pt-4 pb-8 transition-[padding] duration-200 motion-reduce:transition-none",
            summaryRailVisible && "lg:mx-0 lg:max-w-none lg:ps-8 lg:pe-88",
          )}
          jumpButton="icon"
          jumpLabel="Scroll to bottom"
        >
          {onOpenMobileNav && summaryOpen && (
            <div className="pb-4">
              <WorkspaceSummaryCard
                outputs={outputs}
                subagents={subagents}
                sources={sources}
                onCreateOutput={onCreateOutput}
                onRemoveOutput={onRemoveOutput}
                onOpenOutput={onOpenOutput}
                onSelectSubagentTab={onFocusTab}
                onAddSource={onAddSource}
                onOpenSource={onOpenSource}
              />
            </div>
          )}

          {thread && (
            <TimelineView
              thread={thread}
              focusedTabId={focusedTabId}
              onSelectSubagentTab={onFocusTab}
              onExpandSnapshot={onExpandSnapshot}
              onUndoEdits={onUndoEdits}
              onReviewEdits={onReviewEdits}
              onRevealFile={onRevealFile}
              onForkThread={onForkThread}
            />
          )}
        </MessageScroller>

        {/* Bottom composer aligned with chat stream */}
        <div
          className={cn(
            "shrink-0 px-5 pb-3 transition-[padding] duration-200 motion-reduce:transition-none",
            summaryRailVisible && "lg:ps-8 lg:pe-88",
          )}
        >
          <div
            data-slot="composer-container"
            className={cn("w-full", summaryRailVisible ? "mx-0" : "mx-auto max-w-2xl")}
          >
            <AgentComposer
              ref={composerRef}
              value={draft}
              onValueChange={setDraft}
              busy={!!thread?.running}
              placeholder={t("Reply placeholder")}
              mentions={files.map((value) => ({ value }))}
              commands={SLASH_COMMANDS}
              onAttach={() => {
                setDraft((prev) => `${prev ? `${prev} ` : ""}@src/tokens/surface-roles.ts `)
                composerRef.current?.focus()
              }}
              onSubmit={(text) => {
                setDraft("")
                onSubmitPrompt(text)
              }}
              onStop={onStop}
              footer={composerFooter}
              toolbarStart={
                <div className="flex items-center gap-0.5">
                  <Menu>
                    <MenuTrigger
                      render={
                        <Button variant="ghost" size="xs" className="text-muted-foreground" aria-label={`Runtime ${runtimeLabel}`} />
                      }
                    >
                      <MonitorIcon data-icon="inline-start" className="size-3.5" />
                      <span>{runtimeLabel}</span>
                      <ChevronDownIcon data-icon="inline-end" className="size-3 opacity-64" />
                    </MenuTrigger>
                    <MenuContent side="top" align="start" className="w-52">
                      <MenuGroup>
                        <MenuLabel>{t("Runtime")}</MenuLabel>
                        {RUNTIMES.map((r) => (
                          <MenuItem key={r.id} onClick={() => onRuntimeChange(r.id)}>
                            <div className="min-w-0 flex-1">
                              <div className="font-medium">{t(r.label as MessageKey)}</div>
                              <div className="text-ui-xs text-muted-foreground">{t(r.description as MessageKey)}</div>
                            </div>
                            {r.id === runtime && <CheckIcon className="text-foreground" />}
                          </MenuItem>
                        ))}
                      </MenuGroup>
                    </MenuContent>
                  </Menu>

                </div>
              }
              toolbarEnd={
                <ThinkingModelPicker
                  value={model}
                  onValueChange={onModelChange}
                  models={modelOptions}
                  levels={EFFORT_LEVELS.map((level) => ({ ...level, label: t(level.label as MessageKey) }))}
                  effort={effort}
                  onEffortChange={onEffortChange}
                  align="end"
                />
              }
            />
          </div>
        </div>

        {/* Summary card + floating agent web preview cards */}
        {summaryRailVisible && (
          <FloatingPreviews
            outputs={outputs}
            subagents={subagents}
            sources={sources}
            onCreateOutput={onCreateOutput}
            onRemoveOutput={onRemoveOutput}
            onOpenOutput={onOpenOutput}
            onAddSource={onAddSource}
            onOpenSource={onOpenSource}
            tabs={agentTabs}
            focusedTabId={focusedTabId}
            onFocusTab={onFocusTab}
            onExpandTab={onExpandTab}
            onCloseTab={onCloseTab}
          />
        )}
      </div>
    </div>
  )
}
