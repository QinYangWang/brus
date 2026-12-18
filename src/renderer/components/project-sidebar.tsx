"use client";

import * as React from "react"

import { ChevronDownIcon, FolderIcon, FolderOpenIcon, PinIcon } from "lucide-react"
import { cn } from "@/lib/utils"
import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card"
import { Loader } from "@/components/ui/loader"
import { Button } from "@/components/ui/button"

const RAIL_CORNER = 6
const RAIL_ELBOW_PATH = "M0.5 0a6 6 0 0 0 6 6H14"

const useIsomorphicLayoutEffect =
  typeof window !== "undefined" ? React.useLayoutEffect : React.useEffect

type TreeRailProps = {
  from?: number
  y: number | null
  visible: boolean
  animate: boolean
  roleName: "active" | "hover"
  className?: string
}

/** Overlaid continuous highlight trunk + curved elbow pointing to a target branch row midline. */
function TreeRail({
  from = 0,
  y,
  visible,
  animate,
  roleName,
  className,
}: TreeRailProps) {
  const isShown = visible && y !== null
  const stemHeight = y !== null ? Math.max(0, y - RAIL_CORNER - from) : 0
  const elbowTop = y !== null ? Math.max(0, y - RAIL_CORNER) : 0

  return (
    <span
      aria-hidden="true"
      data-slot="project-sidebar-rail"
      data-rail={roleName}
      data-visible={isShown ? "true" : "false"}
      style={{ opacity: isShown ? 1 : 0 }}
      className={cn(
        "pointer-events-none absolute inset-0",
        animate && "transition-opacity duration-200 motion-reduce:transition-none",
        className,
      )}
    >
      <span
        data-slot="project-sidebar-rail-stem"
        style={{ top: from, height: stemHeight }}
        className={cn(
          "absolute start-0 w-px bg-current",
          animate && "transition-[top,height] duration-200 ease-out motion-reduce:transition-none",
        )}
      />
      <svg
        width="14"
        height="7"
        viewBox="0 0 14 7"
        fill="none"
        style={{ top: elbowTop }}
        className={cn(
          "absolute start-0 rtl:-scale-x-100",
          animate && "transition-[top] duration-200 ease-out motion-reduce:transition-none",
        )}
      >
        <path d={RAIL_ELBOW_PATH} stroke="currentColor" />
      </svg>
    </span>
  )
}

type TreeBranchContextValue = {
  register: (id: string, itemEl: HTMLDivElement, rowEl: HTMLDivElement) => () => void
  setActive: (id: string, active: boolean) => void
  setHoverTarget: (id: string) => void
}

const TreeBranchContext = React.createContext<TreeBranchContextValue | null>(null)

type TreeBranchListProps = {
  className?: string
  onActiveStateChange?: (active: boolean) => void
  onHoverStateChange?: (hovered: boolean) => void
  children: React.ReactNode
}

/** Measures direct child session midlines and draws active + non-overlapping hover rails over the static tree. */
function TreeBranchList({
  className,
  onActiveStateChange,
  onHoverStateChange,
  children,
}: TreeBranchListProps) {
  const listRef = React.useRef<HTMLDivElement>(null)
  const entriesRef = React.useRef(new Map<string, { itemEl: HTMLDivElement; rowEl: HTMLDivElement }>())
  const activeIdsRef = React.useRef(new Set<string>())
  const observerRef = React.useRef<ResizeObserver | null>(null)
  const mountedRef = React.useRef(false)
  const onActiveStateChangeRef = React.useRef(onActiveStateChange)
  onActiveStateChangeRef.current = onActiveStateChange
  const onHoverStateChangeRef = React.useRef(onHoverStateChange)
  onHoverStateChangeRef.current = onHoverStateChange

  const [centers, setCenters] = React.useState<Record<string, number>>({})
  const [activeId, setActiveId] = React.useState<string | null>(null)
  const [renderedActiveY, setRenderedActiveY] = React.useState<number | null>(null)
  const [hoverId, setHoverId] = React.useState<string | null>(null)
  const [pointerInside, setPointerInside] = React.useState(false)
  const [focusInside, setFocusInside] = React.useState(false)
  const [animate, setAnimate] = React.useState(false)

  const measure = React.useCallback(() => {
    const next: Record<string, number> = {}
    for (const [id, { itemEl, rowEl }] of entriesRef.current) {
      next[id] = itemEl.offsetTop + rowEl.offsetTop + rowEl.offsetHeight / 2
    }
    setCenters((prev) => {
      const prevKeys = Object.keys(prev)
      const nextKeys = Object.keys(next)
      if (prevKeys.length === nextKeys.length && nextKeys.every((key) => prev[key] === next[key])) {
        return prev
      }
      return next
    })
  }, [])

  const syncActive = React.useCallback(() => {
    const next = activeIdsRef.current.values().next().value ?? null
    setActiveId((prev) => (prev === next ? prev : next))
    onActiveStateChangeRef.current?.(activeIdsRef.current.size > 0)
  }, [])

  const hovering = pointerInside || focusInside
  useIsomorphicLayoutEffect(() => {
    onHoverStateChangeRef.current?.(hovering)
  }, [hovering])

  useIsomorphicLayoutEffect(() => {
    const list = listRef.current
    if (!list) return
    mountedRef.current = true

    const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null
    observerRef.current = observer
    if (observer) {
      observer.observe(list)
      for (const { itemEl } of entriesRef.current.values()) {
        observer.observe(itemEl)
      }
    }
    measure()
    const rafId = window.requestAnimationFrame(() => setAnimate(true))

    return () => {
      mountedRef.current = false
      window.cancelAnimationFrame(rafId)
      observer?.disconnect()
      observerRef.current = null
      onActiveStateChangeRef.current?.(false)
      onHoverStateChangeRef.current?.(false)
    }
  }, [measure])

  const contextValue = React.useMemo<TreeBranchContextValue>(
    () => ({
      register: (id, itemEl, rowEl) => {
        entriesRef.current.set(id, { itemEl, rowEl })
        if (mountedRef.current) {
          observerRef.current?.observe(itemEl)
          measure()
        }
        return () => {
          entriesRef.current.delete(id)
          activeIdsRef.current.delete(id)
          observerRef.current?.unobserve(itemEl)
          if (mountedRef.current) {
            syncActive()
            measure()
          }
        }
      },
      setActive: (id, active) => {
        const had = activeIdsRef.current.has(id)
        if (active && !had) {
          activeIdsRef.current.add(id)
        } else if (!active && had) {
          activeIdsRef.current.delete(id)
        } else {
          return
        }
        syncActive()
      },
      setHoverTarget: (id) => {
        setHoverId((prev) => (prev === id ? prev : id))
      },
    }),
    [measure, syncActive],
  )

  const activeY = activeId !== null ? (centers[activeId] ?? null) : null
  const hoverY = hoverId !== null ? (centers[hoverId] ?? null) : null

  useIsomorphicLayoutEffect(() => {
    if (activeY !== null) {
      setRenderedActiveY((prev) => (prev === activeY ? prev : activeY))
    }
  }, [activeY])

  // Start hover stem from the active curve's tangent when below so the neutral rail forks cleanly without overlapping primary.
  const hoverFrom =
    activeY === null
      ? 0
      : hoverY !== null && hoverY > activeY
        ? Math.max(0, activeY - RAIL_CORNER)
        : Math.max(0, (hoverY ?? 0) - RAIL_CORNER)

  return (
    <TreeBranchContext.Provider value={contextValue}>
      <div
        ref={listRef}
        data-slot="project-sidebar-branch"
        onMouseEnter={() => setPointerInside(true)}
        onMouseLeave={() => setPointerInside(false)}
        onFocusCapture={() => setFocusInside(true)}
        onBlurCapture={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget)) {
            setFocusInside(false)
          }
        }}
        className={cn("relative flex flex-col", className)}
      >
        {children}
        <TreeRail
          roleName="hover"
          from={hoverFrom}
          y={hoverY}
          visible={hovering && hoverId !== activeId}
          animate={animate}
          className="text-foreground/35"
        />
        <TreeRail
          roleName="active"
          from={0}
          y={renderedActiveY}
          visible={activeY !== null}
          animate={animate}
          className="text-primary"
        />
      </div>
    </TreeBranchContext.Provider>
  )
}

function useControllable(value: boolean | undefined, defaultValue: boolean, onChange?: (open: boolean) => void) {
  const [internal, setInternal] = React.useState(defaultValue)
  const open = value !== undefined ? value : internal
  const setOpen = React.useCallback(
    (next: boolean) => {
      if (value === undefined) setInternal(next)
      onChange?.(next)
    },
    [value, onChange],
  )
  return [open, setOpen] as const
}

type ProjectSidebarProps = React.ComponentProps<"nav">

/** Navigation container for collapsible project folders and tree-connected session rows. */
function ProjectSidebar({ className, ...props }: ProjectSidebarProps) {
  return (
    <nav
      data-slot="project-sidebar"
      aria-label="Projects"
      className={cn("flex flex-col gap-1.5 select-none", className)}
      {...props}
    />
  )
}

type ProjectSidebarGroupProps = Omit<React.ComponentProps<"div">, "title"> & {
  projectId?: string
  title: React.ReactNode
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  active?: boolean
  actions?: React.ReactNode
}

/** Expandable project folder row whose open/closed folder icon aligns over the child tree trunk. */
function ProjectSidebarGroup({
  projectId,
  title,
  open: openProp,
  defaultOpen = true,
  onOpenChange,
  active = false,
  actions,
  className,
  children,
  ...props
}: ProjectSidebarGroupProps) {
  const [open, setOpen] = useControllable(openProp, defaultOpen, onOpenChange)
  const hasChildren = React.Children.count(children) > 0

  return (
    <div
      data-slot="project-row"
      data-project-id={projectId}
      data-folder-state={open ? "open" : "closed"}
      className={cn("flex flex-col", className)}
      {...props}
    >
      <div
        data-active={active || undefined}
        className="group/proj flex h-8.5 items-center gap-1 rounded-control ps-2.5 pe-1 transition-colors duration-150 hover:bg-fill-hover"
      >
        <Button
          type="button"
          variant="ghost"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className="h-auto min-w-0 flex-1 justify-start gap-2 px-0 text-start text-ui font-medium text-foreground/90 hover:bg-transparent aria-expanded:bg-transparent"
        >
          {open ? (
            <FolderOpenIcon className="size-4 shrink-0 text-muted-foreground" />
          ) : (
            <FolderIcon className="size-4 shrink-0 text-muted-foreground" />
          )}
          <span className="min-w-0 flex-1 truncate">{title}</span>
        </Button>
        {actions && <div className="flex shrink-0 items-center gap-0.5">{actions}</div>}
      </div>

      {open && hasChildren && (
        <TreeBranchList className="ms-4.5">{children}</TreeBranchList>
      )}
    </div>
  )
}

type ProjectSidebarItemProps = Omit<React.ComponentProps<"div">, "title"> & {
  itemId?: string
  title: React.ReactNode
  timestamp?: string
  active?: boolean
  pinned?: boolean
  running?: boolean
  unread?: boolean
  leading?: React.ReactNode
  actions?: React.ReactNode
  preview?: React.ReactNode
  isLast?: boolean
  isSubItem?: boolean
  subCount?: number
  subOpen?: boolean
  onToggleSub?: () => void
  subLabel?: (count: number) => string
  onSelect?: () => void
}

/** Session row connected to its parent project folder or parent session by a continuous curved trunk line. */
function ProjectSidebarItem({
  itemId,
  title,
  timestamp,
  active = false,
  pinned = false,
  running = false,
  unread = false,
  leading,
  actions,
  preview,
  isLast = false,
  isSubItem = false,
  subCount,
  subOpen = true,
  onToggleSub,
  subLabel = (count) => `${count} sub-sessions`,
  onSelect,
  className,
  children,
  ...props
}: ProjectSidebarItemProps) {
  const branch = React.useContext(TreeBranchContext)
  const branchId = React.useId()
  const itemRef = React.useRef<HTMLDivElement>(null)
  const rowRef = React.useRef<HTMLDivElement>(null)
  const [childActive, setChildActive] = React.useState(false)
  const [childHovered, setChildHovered] = React.useState(false)

  useIsomorphicLayoutEffect(() => {
    if (!branch) return
    const itemEl = itemRef.current
    const rowEl = rowRef.current
    if (!itemEl || !rowEl) return
    return branch.register(branchId, itemEl, rowEl)
  }, [branch, branchId])

  const isBranchActive = active || childActive
  useIsomorphicLayoutEffect(() => {
    branch?.setActive(branchId, isBranchActive)
  }, [branch, branchId, isBranchActive])

  useIsomorphicLayoutEffect(() => {
    if (childHovered) {
      branch?.setHoverTarget(branchId)
    }
  }, [branch, branchId, childHovered])

  const count = subCount ?? React.Children.count(children)
  const hasChildren = count > 0 && React.Children.count(children) > 0

  const rowButton = (
    <Button
      type="button"
      variant="ghost"
      aria-current={active ? "page" : undefined}
      onClick={onSelect}
      className={cn(
        "h-auto min-h-8 min-w-0 flex-1 justify-start gap-2 px-2 text-start text-ui font-normal hover:bg-transparent",
        active ? "font-medium text-foreground" : "text-foreground/85 group-hover/thread:text-foreground",
      )}
    >
      {running ? (
        <Loader variant="ring" size="sm" label="Running" className="size-3.5 shrink-0 text-success-text" />
      ) : leading ? (
        <span className="flex shrink-0 items-center">{leading}</span>
      ) : null}
      <span className="min-w-0 flex-1 truncate">{title}</span>
      {pinned && !running && (
        <PinIcon
          aria-label="Pinned"
          className={cn(
            "size-3 shrink-0 fill-current text-primary-text",
            actions && "group-hover/thread:hidden group-focus-within/thread:hidden group-has-[[data-popup-open]]/thread:hidden",
          )}
        />
      )}
      {unread && !running && (
        <span
          aria-label="Unread"
          className={cn(
            "size-2 shrink-0 rounded-full bg-info",
            actions && "group-hover/thread:hidden group-focus-within/thread:hidden group-has-[[data-popup-open]]/thread:hidden",
          )}
        />
      )}
      {timestamp && (
        <span
          className={cn(
            "shrink-0 rounded-control-md px-1.5 py-0.5 font-mono text-ui-2xs leading-none tabular-nums",
            active ? "bg-secondary text-foreground/80" : "bg-muted text-muted-foreground",
            actions && "group-hover/thread:hidden group-focus-within/thread:hidden group-has-[[data-popup-open]]/thread:hidden",
          )}
        >
          {timestamp}
        </span>
      )}
    </Button>
  )

  const elbowMaskId = `${branchId}-elbow`

  return (
    <div ref={itemRef} className={cn("relative ps-4.5", className)} {...props}>
      <span
        aria-hidden="true"
        className="pointer-events-none absolute start-0 top-0 h-3 w-px bg-border"
      />
      <svg
        aria-hidden="true"
        width="14"
        height="7"
        viewBox="0 0 14 7"
        fill="none"
        className="pointer-events-none absolute start-0 top-3 text-border rtl:-scale-x-100"
      >
        {isLast ? (
          <path d={RAIL_ELBOW_PATH} stroke="currentColor" />
        ) : (
          <>
            <defs>
              {/* Combine trunk and elbow in a single alpha mask so translucent borders do not double-darken at the tangent. */}
              <mask
                id={elbowMaskId}
                maskUnits="userSpaceOnUse"
                x="0"
                y="0"
                width="14"
                height="7"
                className="text-foreground"
                style={{ maskType: "alpha" }}
              >
                <line x1="0.5" y1="0" x2="0.5" y2="7" stroke="currentColor" strokeWidth="1" />
                <path d={RAIL_ELBOW_PATH} stroke="currentColor" strokeWidth="1" fill="none" />
              </mask>
            </defs>
            <rect width="14" height="7" fill="currentColor" mask={`url(#${elbowMaskId})`} />
          </>
        )}
      </svg>
      {!isLast && (
        <span
          aria-hidden="true"
          style={{ top: 19 }}
          className="pointer-events-none absolute start-0 bottom-0 w-px bg-border"
        />
      )}

      <div
        ref={rowRef}
        onMouseEnter={() => branch?.setHoverTarget(branchId)}
        onFocusCapture={() => branch?.setHoverTarget(branchId)}
        className="py-0.5"
      >
        <div
          data-slot={isSubItem ? "sidebar-subchat" : "sidebar-chat"}
          data-thread-id={itemId}
          data-active={active || undefined}
          className={cn(
            "group/thread relative flex min-h-8 w-full items-center rounded-control transition-[background-color,color] duration-150",
            active ? "bg-fill-active" : "hover:bg-fill-hover has-[[data-popup-open]]:bg-fill-hover",
          )}
        >
          {preview ? (
            <HoverCard>
              <HoverCardTrigger variant="plain" delay={320} closeDelay={80} render={rowButton} />
              <HoverCardContent side="right" sideOffset={14} align="start" anchor={rowRef} className="w-60 pointer-events-none">
                {preview}
              </HoverCardContent>
            </HoverCard>
          ) : (
            rowButton
          )}
          {actions && (
            <div
              data-slot="sidebar-chat-actions"
              className="hidden shrink-0 items-center gap-0.5 pe-1 group-hover/thread:flex group-focus-within/thread:flex group-has-[[data-popup-open]]/thread:flex"
            >
              {actions}
            </div>
          )}
        </div>
      </div>

      {hasChildren && (
        <div className="flex flex-col pb-0.5">
          {onToggleSub && (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              aria-expanded={subOpen}
              aria-label={`Toggle ${count} sub-sessions`}
              onClick={onToggleSub}
              className="w-fit gap-1 px-2 text-muted-foreground aria-expanded:bg-transparent"
            >
              <ChevronDownIcon
                className={cn(
                  "size-3 shrink-0 transition-transform duration-150",
                  !subOpen && "-rotate-90 rtl:rotate-90",
                )}
              />
              <span className="tabular-nums">{subLabel(count)}</span>
            </Button>
          )}
          {subOpen && (
            <TreeBranchList
              className="ms-3.5"
              onActiveStateChange={setChildActive}
              onHoverStateChange={setChildHovered}
            >
              {children}
            </TreeBranchList>
          )}
        </div>
      )}
    </div>
  )
}

export {
  ProjectSidebar,
  ProjectSidebarGroup,
  ProjectSidebarItem,
  type ProjectSidebarProps,
  type ProjectSidebarGroupProps,
  type ProjectSidebarItemProps,
}
