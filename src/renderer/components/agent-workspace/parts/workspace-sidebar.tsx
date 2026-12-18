"use client";

import * as React from "react"

import {
  CheckIcon,
  ChevronDownIcon,
  DownloadIcon,
  SquarePenIcon,
  CircleHelpIcon,
  InboxIcon,
  MenuIcon,
  MoonIcon,
  MoreHorizontalIcon,
  MoreVerticalIcon,
  PinIcon,
  PlusIcon,
  SearchIcon,
  ServerIcon,
  SettingsIcon,
  SidebarIcon,
  SlidersIcon,
} from "lucide-react"
import { cn } from "@/lib/utils"
import { useI18n } from "@/i18n"
import {
  ProjectSidebar,
  ProjectSidebarGroup,
  ProjectSidebarItem,
} from "@/components/project-sidebar"
import {
  AppShellSidebarContent,
  AppShellSidebarFooter,
  AppShellSidebarGroup,
  AppShellSidebarHeader,
} from "@/components/ui/app-shell"
import { ActionSwapBlurIcon } from "@/components/ui/action-swap-blur"
import { Button } from "@/components/ui/button"
import {
  Menu,
  MenuContent,
  MenuGroup,
  MenuItem,
  MenuLabel,
  MenuSeparator,
  MenuShortcut,
  MenuTrigger,
} from "@/components/ui/menu"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Tooltip, TooltipContent, TooltipKbd, TooltipTrigger } from "@/components/ui/tooltip"

import { WorkspaceEntityMenu } from "./entity-menu"
import type { HostProfile, WorkspaceProject, WorkspaceThread } from "./workspace-store"

const HOVER_GROUPS = {
  projects: "opacity-0 group-hover/projects:opacity-100 group-focus-within/projects:opacity-100 group-has-[[data-popup-open]]/projects:opacity-100",
  proj: "opacity-0 group-hover/proj:opacity-100 group-focus-within/proj:opacity-100 group-has-[[data-popup-open]]/proj:opacity-100",
  chats: "opacity-0 group-hover/chats:opacity-100 group-focus-within/chats:opacity-100 group-has-[[data-popup-open]]/chats:opacity-100",
} as const

/** Hover-revealed 24px icon action inside section or row headers. */
function HeaderHoverAction({
  hoverGroup,
  activeTone = false,
  className,
  ...props
}: React.ComponentProps<"button"> & {
  hoverGroup?: keyof typeof HOVER_GROUPS
  activeTone?: boolean
}) {
  return (
    <button
      type="button"
      className={cn(
        "relative inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted-foreground transition-[opacity,background-color,color] duration-150 outline-none after:absolute after:-inset-1 hover:bg-fill-hover hover:text-foreground focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring data-[popup-open]:bg-fill-active data-[popup-open]:text-foreground data-[popup-open]:opacity-100 pointer-coarse:after:-inset-2.5",
        activeTone && "text-primary-text",
        hoverGroup && HOVER_GROUPS[hoverGroup],
        className,
      )}
      {...props}
    />
  )
}

/** Footer icon button for Help & Support, adopting an info wash when an update is ready. */
function SidebarHelpButton({
  updateAvailable,
  className,
  ...props
}: React.ComponentProps<"button"> & {
  updateAvailable: boolean
}) {
  return (
    <button
      type="button"
      data-slot="sidebar-help-btn"
      data-update-available={updateAvailable ? "true" : "false"}
      className={cn(
        "inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-control-md text-ui font-medium transition-[box-shadow,background-color,color,opacity] duration-150 ease-out outline-none select-none focus-visible:ring-2 focus-visible:ring-ring [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4 [&_svg:not([class*='opacity-'])]:opacity-80",
        updateAvailable
          ? "bg-info-subtle text-info-text hover:bg-info/15 hover:text-info-text"
          : "text-muted-foreground hover:bg-secondary hover:text-foreground aria-expanded:bg-secondary",
        className,
      )}
      {...props}
    />
  )
}

function PinGlyphSwap({ pinned }: { pinned: boolean }) {
  return (
    <ActionSwapBlurIcon value={pinned ? "pinned" : "unpinned"}>
      {pinned ? <PinIcon className="fill-current" /> : <PinIcon />}
    </ActionSwapBlurIcon>
  )
}

function ThreadHoverPreview({
  title,
  projectName,
  updatedAtLabel,
}: {
  title: string
  projectName?: string
  updatedAtLabel?: string
}) {
  return (
    <div data-slot="thread-hover-preview" className="flex flex-col gap-1">
      <div className="text-ui font-medium text-pretty text-foreground">{title}</div>
      {(projectName || updatedAtLabel) && (
        <div className="text-ui-xs text-muted-foreground">
          {[projectName, updatedAtLabel ?? "Updated just now"].filter(Boolean).join(" · ")}
        </div>
      )}
    </div>
  )
}

function ThreadRowActions({
  thread,
  onRename,
  onTogglePin,
  onArchive,
  onSplitRight,
  onSplitDown,
  onReplaceWithNew,
  onCopyTitle,
  onCopyLink,
  onCopySummary,
}: {
  thread: WorkspaceThread
  onRename: () => void
  onTogglePin: () => void
  onArchive: () => void
  onSplitRight: () => void
  onSplitDown: () => void
  onReplaceWithNew: () => void
  onCopyTitle: () => void
  onCopyLink: () => void
  onCopySummary: () => void
}) {
  const stop = (fn: () => void) => (e: React.MouseEvent) => {
    e.stopPropagation()
    fn()
  }

  return (
    <>
      <Tooltip>
        <TooltipTrigger
          render={
            <HeaderHoverAction
              data-slot="thread-archive-btn"
              aria-label={thread.archived ? `Unarchive ${thread.title}` : `Archive ${thread.title}`}
              onClick={stop(onArchive)}
            />
          }
        >
          <InboxIcon className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent side="top">{thread.archived ? "Unarchive" : "Archive"}</TooltipContent>
      </Tooltip>

      <Tooltip>
        <TooltipTrigger
          render={
            <HeaderHoverAction
              data-slot="thread-pin-btn"
              activeTone={!!thread.pinned}
              aria-label={thread.pinned ? `Unpin ${thread.title}` : `Pin ${thread.title}`}
              aria-pressed={!!thread.pinned}
              onClick={stop(onTogglePin)}
            />
          }
        >
          <PinGlyphSwap pinned={!!thread.pinned} />
        </TooltipTrigger>
        <TooltipContent side="top">{thread.pinned ? "Unpin" : "Pin"}</TooltipContent>
      </Tooltip>

      <WorkspaceEntityMenu
        pinned={!!thread.pinned}
        align="end"
        onRename={onRename}
        onTogglePin={onTogglePin}
        onArchive={onArchive}
        onSplitRight={onSplitRight}
        onSplitDown={onSplitDown}
        onReplaceWithNew={onReplaceWithNew}
        onCopyTitle={onCopyTitle}
        onCopyLink={onCopyLink}
        onCopySummary={onCopySummary}
        trigger={
          <HeaderHoverAction
            data-slot="thread-more-btn"
            aria-label={`Actions for ${thread.title}`}
            onClick={(e) => e.stopPropagation()}
            className="rounded-full"
          >
            <MoreVerticalIcon className="size-3.5" />
          </HeaderHoverAction>
        }
      />
    </>
  )
}

export function WorkspaceSidebar({
  sidebarOpen = true,
  hosts,
  activeHost,
  onSelectHost,
  projects,
  expandedProjects,
  activeProjectId,
  onToggleProject,
  onSetAllProjectsExpanded,
  onAddProject,
  onOpenProjectFiles,
  threads,
  activeThreadId,
  showArchived,
  archivedCount,
  onToggleShowArchived,
  onSelectThread,
  onRenameThread,
  onTogglePinThread,
  onArchiveThread,
  onSplitRight,
  onSplitDown,
  onReplaceWithNew,
  onCopyEntity,
  onNewChat,
  updateAvailable = false,
  onToggleUpdateAvailable,
  onOpenSettings,
  onHideSidebar,
  onOpenPalette,
  onToggleTheme,
}: {
  sidebarOpen?: boolean
  hosts: HostProfile[]
  activeHost: HostProfile
  onSelectHost: (id: string) => void
  projects: WorkspaceProject[]
  expandedProjects: Record<string, boolean>
  activeProjectId: string | null
  onToggleProject: (projectId: string) => void
  onSetAllProjectsExpanded: (expanded: boolean) => void
  onAddProject: () => void
  onOpenProjectFiles: (projectId: string) => void
  threads: WorkspaceThread[]
  activeThreadId: string | null
  showArchived: boolean
  archivedCount: number
  onToggleShowArchived: () => void
  onSelectThread: (threadId: string) => void
  onRenameThread: (threadId: string) => void
  onTogglePinThread: (threadId: string) => void
  onArchiveThread: (threadId: string) => void
  onSplitRight: (threadId: string) => void
  onSplitDown: (threadId: string) => void
  onReplaceWithNew: (threadId: string) => void
  onCopyEntity: (threadId: string, mode: "title" | "link" | "summary") => void
  onNewChat: (projectId: string | null) => void
  updateAvailable?: boolean
  onToggleUpdateAvailable?: () => void
  onOpenSettings: () => void
  onHideSidebar?: () => void
  onOpenPalette: () => void
  onToggleTheme: () => void
}) {
  const { t } = useI18n()
  const [projectsOpen, setProjectsOpen] = React.useState(true)
  const [showSubChats, setShowSubChats] = React.useState(true)
  const [collapsedParents, setCollapsedParents] = React.useState<Record<string, boolean>>({})

  const visibleThreads = React.useMemo(() => {
    const filtered = showArchived ? threads : threads.filter((t) => !t.archived)
    return [...filtered].sort((a, b) => Number(!!b.pinned) - Number(!!a.pinned))
  }, [threads, showArchived])

  const projectNames = React.useMemo(
    () => new Map(projects.map((p) => [p.id, p.name])),
    [projects],
  )

  const childrenByParent = React.useMemo(() => {
    const map = new Map<string, WorkspaceThread[]>()
    for (const thread of visibleThreads) {
      if (!thread.parentId) continue
      const list = map.get(thread.parentId) ?? []
      list.push(thread)
      map.set(thread.parentId, list)
    }
    return map
  }, [visibleThreads])

  const threadActionsFor = (thread: WorkspaceThread) => (
    <ThreadRowActions
      thread={thread}
      onRename={() => onRenameThread(thread.id)}
      onTogglePin={() => onTogglePinThread(thread.id)}
      onArchive={() => onArchiveThread(thread.id)}
      onSplitRight={() => onSplitRight(thread.id)}
      onSplitDown={() => onSplitDown(thread.id)}
      onReplaceWithNew={() => onReplaceWithNew(thread.id)}
      onCopyTitle={() => onCopyEntity(thread.id, "title")}
      onCopyLink={() => onCopyEntity(thread.id, "link")}
      onCopySummary={() => onCopyEntity(thread.id, "summary")}
    />
  )

  const renderProjectThreadTree = (parent: WorkspaceThread, isLast: boolean) => {
    const children = showSubChats ? (childrenByParent.get(parent.id) ?? []) : []
    const subExpanded = !collapsedParents[parent.id]
    const parentProjectName = parent.projectId ? projectNames.get(parent.projectId) : undefined
    return (
      <ProjectSidebarItem
        key={parent.id}
        itemId={parent.id}
        title={parent.title}
        timestamp={parent.updatedLabel}
        active={parent.id === activeThreadId}
        pinned={parent.pinned}
        running={parent.running}
        unread={parent.unread}
        isLast={isLast}
        subCount={children.length}
        subOpen={subExpanded}
        onToggleSub={() =>
          setCollapsedParents((prev) => ({ ...prev, [parent.id]: !prev[parent.id] }))
        }
        onSelect={() => onSelectThread(parent.id)}
        actions={threadActionsFor(parent)}
        preview={
          <ThreadHoverPreview
            title={parent.title}
            projectName={parentProjectName}
            updatedAtLabel={parent.updatedAtLabel}
          />
        }
      >
        {children.map((child, childIdx) => {
          const childProjectName = child.projectId ? projectNames.get(child.projectId) : undefined
          return (
            <ProjectSidebarItem
              key={child.id}
              itemId={child.id}
              title={child.title}
              timestamp={child.updatedLabel}
              active={child.id === activeThreadId}
              pinned={child.pinned}
              running={child.running}
              unread={child.unread}
              isSubItem
              isLast={childIdx === children.length - 1}
              leading={
                !child.running ? (
                  <span className="inline-flex size-3.5 shrink-0 items-center justify-center rounded-full bg-primary/15 text-primary-text">
                    <CheckIcon className="size-2.5" />
                  </span>
                ) : undefined
              }
              onSelect={() => onSelectThread(child.id)}
              actions={threadActionsFor(child)}
              preview={
                <ThreadHoverPreview
                  title={child.title}
                  projectName={childProjectName}
                  updatedAtLabel={child.updatedAtLabel}
                />
              }
            />
          )
        })}
      </ProjectSidebarItem>
    )
  }

  return (
    <div className="flex h-full min-h-0 flex-col bg-shell select-none">
      {/* Top workspace row aligned on the exact centerline of ChatStage top bar */}
      <AppShellSidebarHeader data-slot="sidebar-top-bar">
        <div className="flex flex-col">
        <div className="desktop-window-drag desktop-sidebar-window-row flex h-11 shrink-0 items-center justify-between gap-2 border-b border-border pe-1.5 ps-1">
          <div className="flex min-w-0 items-center gap-0.5">
            {onHideSidebar && sidebarOpen && (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t("Hide sidebar")}
                      onClick={onHideSidebar}
                      className="shrink-0 text-muted-foreground"
                    />
                  }
                >
                  <SidebarIcon />
                </TooltipTrigger>
                <TooltipContent side="bottom">
                  {t("Hide sidebar")}
                  <TooltipKbd>⌘B</TooltipKbd>
                </TooltipContent>
              </Tooltip>
            )}
            {(window.piDesktop?.platform === "win32" || window.piDesktop?.platform === "linux") && (
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label="Open application menu"
                className="shrink-0 text-muted-foreground"
                onClick={(event) => {
                  const bounds = event.currentTarget.getBoundingClientRect()
                  void window.piDesktop?.showAppMenu({ x: bounds.left, y: bounds.bottom + 4 })
                }}
              >
                <MenuIcon />
              </Button>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-0.5">
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    data-slot="sidebar-inbox-btn"
                    aria-label={t("Inbox")}
                    onClick={onToggleShowArchived}
                    className={cn("shrink-0 text-muted-foreground", showArchived && "bg-fill-active text-foreground")}
                  />
                }
              >
                <InboxIcon />
              </TooltipTrigger>
              <TooltipContent side="bottom">{t("Inbox")}</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    data-slot="sidebar-compose-btn"
                    aria-label={t("New chat")}
                    onClick={() => onNewChat(activeProjectId ?? projects[0]?.id ?? null)}
                    className="shrink-0 text-muted-foreground"
                  />
                }
              >
                <SquarePenIcon className="size-4" />
              </TooltipTrigger>
              <TooltipContent side="bottom">{t("New chat")}</TooltipContent>
            </Tooltip>
          </div>
        </div>

        {/* New chat action row */}
        <div className="flex items-center gap-1.5 px-3 pt-1.5 pb-2.5">
          <button
            type="button"
            data-slot="sidebar-new-chat-btn"
            onClick={() => onNewChat(activeProjectId ?? projects[0]?.id ?? null)}
            className="flex h-8 min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-control bg-card px-2.5 text-ui font-medium text-foreground shadow-raised transition-colors duration-150 outline-none hover:bg-fill-hover focus-visible:ring-2 focus-visible:ring-ring"
          >
            <SquarePenIcon className="size-3.5 shrink-0 text-muted-foreground" />
            <span className="truncate">{t("New chat")}</span>
          </button>
        </div>
        </div>
      </AppShellSidebarHeader>

      {/* Scrollable nav sections: Projects and Chats */}
      <ScrollArea className="min-h-0 flex-1" viewportClassName="px-3 pb-4">
        <AppShellSidebarContent scrollable={false}>
          <div className="flex flex-col gap-4">
          {/* Projects with folder states + hover-only header actions */}
          <AppShellSidebarGroup aria-label="Projects">
            <div
              data-slot="projects-header"
              className="group/projects flex h-7 items-center justify-between gap-1 rounded-lg ps-2 pe-1"
            >
              <button
                type="button"
                aria-expanded={projectsOpen}
                onClick={() => setProjectsOpen((v) => !v)}
                className="flex min-w-0 cursor-pointer items-center gap-1 rounded-md py-0.5 text-ui-xs font-medium text-muted-foreground transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
              >
                <span>{t("Projects")}</span>
                <ChevronDownIcon
                  data-slot="projects-collapse-icon"
                  className={cn(
                    "size-3.5 shrink-0 text-muted-foreground opacity-0 transition-[opacity,transform] duration-150 group-hover/projects:opacity-100 group-focus-within/projects:opacity-100",
                    !projectsOpen && "-rotate-90 rtl:rotate-90",
                  )}
                />
              </button>

              <div className="flex shrink-0 items-center gap-0.5">
                <Menu>
                  <Tooltip>
                    <TooltipTrigger
                      render={
                        <MenuTrigger
                          render={
                            <HeaderHoverAction
                              hoverGroup="projects"
                              aria-label={t("Project settings")}
                              data-slot="projects-settings-btn"
                            />
                          }
                        />
                      }
                    >
                      <SlidersIcon className="size-3.5" />
                    </TooltipTrigger>
                    <TooltipContent side="bottom">{t("Project settings")}</TooltipContent>
                  </Tooltip>
                  <MenuContent align="end" className="w-48">
                    <MenuGroup>
                      <MenuLabel>{t("Projects")}</MenuLabel>
                      <MenuItem onClick={() => setShowSubChats((v) => !v)}>
                        <span>{t("Show sub-chats")}</span>
                        {showSubChats && <CheckIcon className="ms-auto text-foreground" />}
                      </MenuItem>
                      {(archivedCount > 0 || showArchived) && (
                        <MenuItem onClick={onToggleShowArchived}>
                          <span className="tabular-nums">{t("Show archived")} ({archivedCount})</span>
                          {showArchived && <CheckIcon className="ms-auto text-foreground" />}
                        </MenuItem>
                      )}
                      <MenuItem onClick={() => onSetAllProjectsExpanded(true)}>{t("Expand all folders")}</MenuItem>
                      <MenuItem onClick={() => onSetAllProjectsExpanded(false)}>{t("Collapse all folders")}</MenuItem>
                      <MenuItem onClick={onAddProject}>{t("Open project folder")}</MenuItem>
                    </MenuGroup>
                  </MenuContent>
                </Menu>

                <Tooltip>
                  <TooltipTrigger
                    render={
                      <HeaderHoverAction
                        hoverGroup="projects"
                        aria-label={t("Add project")}
                        data-slot="projects-new-chat-btn"
                        onClick={onAddProject}
                      />
                    }
                  >
                    <PlusIcon className="size-3.5" />
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t("Add project")}</TooltipContent>
                </Tooltip>
              </div>
            </div>

            {projectsOpen && (
              <ProjectSidebar>
                {projects.map((project) => {
                  const expanded = !!expandedProjects[project.id]
                  const projectParents = visibleThreads.filter(
                    (t) => t.projectId === project.id && !t.parentId,
                  )
                  const hasActiveSession = visibleThreads.some((t) => t.projectId === project.id && t.id === activeThreadId)
                  return (
                    <ProjectSidebarGroup
                      key={project.id}
                      projectId={project.id}
                      title={project.name}
                      open={expanded}
                      onOpenChange={() => onToggleProject(project.id)}
                      active={hasActiveSession}
                      actions={
                        <>
                          <Menu>
                            <MenuTrigger
                              render={
                                <HeaderHoverAction
                                  hoverGroup="proj"
                                  aria-label={`${project.name} options`}
                                />
                              }
                            >
                              <MoreHorizontalIcon className="size-3.5" />
                            </MenuTrigger>
                            <MenuContent align="end" className="w-44">
                              <MenuGroup>
                                <MenuLabel>{project.name}</MenuLabel>
                                <MenuItem onClick={() => onNewChat(project.id)}>{t("New chat")}</MenuItem>
                                <MenuItem onClick={() => onOpenProjectFiles(project.id)}>{t("Open in Files")}</MenuItem>
                                <MenuItem onClick={() => onToggleProject(project.id)}>
                                  {expanded ? t("Collapse folder") : t("Expand folder")}
                                </MenuItem>
                              </MenuGroup>
                            </MenuContent>
                          </Menu>

                          <HeaderHoverAction
                            hoverGroup="proj"
                            aria-label={`New chat in ${project.name}`}
                            onClick={() => onNewChat(project.id)}
                          >
                            <SquarePenIcon className="size-3.5" />
                          </HeaderHoverAction>
                        </>
                      }
                    >
                      {projectParents.map((parent, idx) =>
                        renderProjectThreadTree(parent, idx === projectParents.length - 1),
                      )}
                    </ProjectSidebarGroup>
                  )
                })}
              </ProjectSidebar>
            )}
          </AppShellSidebarGroup>

          </div>
        </AppShellSidebarContent>
      </ScrollArea>

      {/* Pinned bottom controls: Hosts on far-left; Help & support / Update + Settings on far-right */}
      <AppShellSidebarFooter bordered={false} className="pt-0">
        <div data-slot="sidebar-footer-bar" className="flex h-11 items-center justify-between gap-1 px-3">
          <Menu>
            <Tooltip>
              <TooltipTrigger
                render={
                  <MenuTrigger
                    render={
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        data-slot="sidebar-hosts-btn"
                        aria-label={`Hosts (${activeHost.name})`}
                        className="text-muted-foreground hover:text-foreground"
                      />
                    }
                  />
                }
              >
                <ServerIcon />
              </TooltipTrigger>
              <TooltipContent side="top" align="start">
                Hosts · {activeHost.name}
              </TooltipContent>
            </Tooltip>
            <MenuContent className="w-60" side="top" align="start">
              <MenuGroup>
                <MenuLabel>Hosts</MenuLabel>
                {hosts.map((host) => (
                  <MenuItem key={host.id} onClick={() => onSelectHost(host.id)}>
                    <ServerIcon className="size-4 shrink-0 text-muted-foreground" />
                    <div className="min-w-0 flex-1">
                      <div className="truncate font-medium">{host.name}</div>
                      <div className="truncate text-ui-xs text-muted-foreground">{host.role}</div>
                    </div>
                    {host.id === activeHost.id && <CheckIcon className="text-foreground" />}
                  </MenuItem>
                ))}
              </MenuGroup>
            </MenuContent>
          </Menu>

          <div className="flex items-center gap-0.5">
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("Command palette")}
                    onClick={onOpenPalette}
                    className="text-muted-foreground hover:text-foreground"
                  />
                }
              >
                <SearchIcon />
              </TooltipTrigger>
              <TooltipContent side="top">
                {t("Command palette")}
                <TooltipKbd>⌘K</TooltipKbd>
              </TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("Toggle dark mode")}
                    onClick={onToggleTheme}
                    className="text-muted-foreground hover:text-foreground"
                  />
                }
              >
                <MoonIcon />
              </TooltipTrigger>
              <TooltipContent side="top">{t("Toggle dark mode")}</TooltipContent>
            </Tooltip>

            <Menu>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <MenuTrigger
                      render={
                        <SidebarHelpButton
                          updateAvailable={updateAvailable}
                          aria-label={updateAvailable ? "Update available" : "Help and support"}
                        />
                      }
                    />
                  }
                >
                  {updateAvailable ? <DownloadIcon /> : <CircleHelpIcon />}
                </TooltipTrigger>
                <TooltipContent side="top" align="end">
                  {updateAvailable ? "Update available (v2.9.0)" : "Help & support"}
                </TooltipContent>
              </Tooltip>
              <MenuContent className="w-56" side="top" align="end">
                {updateAvailable && (
                  <>
                    <MenuGroup>
                      <MenuLabel>Update ready</MenuLabel>
                      <MenuItem onClick={onToggleUpdateAvailable}>
                        <DownloadIcon className="text-info-text" />
                        <span>Install update v2.9.0</span>
                      </MenuItem>
                    </MenuGroup>
                    <MenuSeparator />
                  </>
                )}
                <MenuGroup>
                  <MenuLabel>Help &amp; support</MenuLabel>
                  <MenuItem onClick={onOpenPalette}>
                    <SearchIcon />
                    <span>Keyboard shortcuts</span>
                    <MenuShortcut>⌘K</MenuShortcut>
                  </MenuItem>
                  <MenuItem onClick={onToggleUpdateAvailable}>
                    <DownloadIcon />
                    <span>{updateAvailable ? "Dismiss update" : "Check for updates"}</span>
                  </MenuItem>
                  <MenuItem onClick={onOpenSettings}>
                    <CircleHelpIcon />
                    <span>About Brus · v0.1.0</span>
                  </MenuItem>
                </MenuGroup>
              </MenuContent>
            </Menu>

            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    data-slot="sidebar-settings-btn"
                    aria-label={t("Open Settings")}
                    onClick={onOpenSettings}
                    className="text-muted-foreground hover:text-foreground"
                  />
                }
              >
                <SettingsIcon />
              </TooltipTrigger>
              <TooltipContent side="top" align="end">
                {t("Settings")}
                <TooltipKbd>⌘,</TooltipKbd>
              </TooltipContent>
            </Tooltip>
          </div>
        </div>
      </AppShellSidebarFooter>
    </div>
  )
}
