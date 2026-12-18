"use client";

import * as React from "react"
import { Collapsible as CollapsiblePrimitive } from "@base-ui/react/collapsible"
import { mergeProps } from "@base-ui/react/merge-props"
import { useRender } from "@base-ui/react/use-render"
import { motion, useReducedMotion } from "motion/react"

import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  ChevronsUpDownIcon,
  MenuIcon,
  SearchIcon,
  SidebarIcon,
  XIcon,
} from "lucide-react"
import { cn } from "@/lib/utils"
import { Drawer, DrawerContent, DrawerTitle } from "@/components/ui/drawer"
import { Kbd } from "@/components/ui/kbd"
import { useLocale } from "@/components/ui/locale-provider"
import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from "@/components/ui/menu"
import { Separator } from "@/components/ui/separator"
import { Tooltip, TooltipContent, TooltipKbd, TooltipTrigger } from "@/components/ui/tooltip"

/*
 * Desktop-grade application shell combining two shell layouts (`inset`, `split`),
 * two framing variants (`window`, `page`), an animated collapsible sidebar with adaptive icon-rail
 * cards, quick tabs, search, a narrow activity rail, and mobile drawer handoff below lg.
 */

const WIDTH_SPRING = { type: "spring", stiffness: 400, damping: 38, mass: 0.7 } as const
const MOBILE_QUERY = "(width < 64rem)"

function subscribeMobile(onChange: () => void) {
  const mql = window.matchMedia(MOBILE_QUERY)
  mql.addEventListener("change", onChange)
  return () => mql.removeEventListener("change", onChange)
}

/** True below the lg breakpoint, where a page shell's sidebar becomes a drawer. False on the server. */
function useIsMobileShell() {
  return React.useSyncExternalStore(
    subscribeMobile,
    () => window.matchMedia(MOBILE_QUERY).matches,
    () => false
  )
}

/* ───────────────────────── Shortcut registry ───────────────────────── */

type HotkeyEntry = { key: string; run: () => void }
const hotkeyStack: HotkeyEntry[] = []

function onShellHotkey(e: KeyboardEvent) {
  if (!(e.metaKey || e.ctrlKey) || e.altKey || e.defaultPrevented) return
  const key = e.key.toLowerCase()
  for (let i = hotkeyStack.length - 1; i >= 0; i--) {
    if (hotkeyStack[i].key !== key) continue
    e.preventDefault()
    hotkeyStack[i].run()
    return
  }
}

function useShellHotkey(key: string | null | undefined, run: () => void) {
  const runRef = React.useRef(run)
  React.useLayoutEffect(() => {
    runRef.current = run
  })
  const entryRef = React.useRef<HotkeyEntry | null>(null)

  React.useEffect(() => {
    if (!key) return
    const entry: HotkeyEntry = { key: key.toLowerCase(), run: () => runRef.current() }
    entryRef.current = entry
    hotkeyStack.push(entry)
    if (hotkeyStack.length === 1) window.addEventListener("keydown", onShellHotkey)
    return () => {
      const at = hotkeyStack.indexOf(entry)
      if (at >= 0) hotkeyStack.splice(at, 1)
      if (hotkeyStack.length === 0) window.removeEventListener("keydown", onShellHotkey)
      if (entryRef.current === entry) entryRef.current = null
    }
  }, [key])

  return React.useCallback(() => {
    const entry = entryRef.current
    const at = entry ? hotkeyStack.indexOf(entry) : -1
    if (entry && at >= 0 && at !== hotkeyStack.length - 1) {
      hotkeyStack.splice(at, 1)
      hotkeyStack.push(entry)
    }
  }, [])
}

/* ───────────────────────── Contexts ───────────────────────── */

type AppShellLayout = "inset" | "split"
type AppShellVariant = "window" | "page"
type AppShellCollapsible = "icon" | "offcanvas" | "none"
type StatusTone = "success" | "warning" | "destructive" | "info" | "primary"

const STATUS_DOT_CLASSES: Record<StatusTone, string> = {
  success: "bg-success",
  warning: "bg-warning",
  destructive: "bg-destructive",
  info: "bg-info",
  primary: "bg-primary",
}

type AppShellContextValue = {
  open: boolean
  setOpen: (open: boolean) => void
  toggle: () => void
  state: "expanded" | "collapsed"
  layout: AppShellLayout
  variant: AppShellVariant
  isMobile: boolean
  mobileOpen: boolean
  setMobileOpen: (open: boolean) => void
  reduce: boolean
}

const AppShellContext = React.createContext<AppShellContextValue | null>(null)

/** Access the surrounding AppShell state, layout, variant, and mobile drawer controls. */
function useAppShell() {
  const ctx = React.useContext(AppShellContext)
  if (!ctx) throw new Error("AppShell parts must be used inside <AppShell>")
  return ctx
}

type SidebarPanelContextValue = {
  collapsed: boolean
  collapsible: AppShellCollapsible
  side: "left" | "right"
  surface: "card" | "shell"
}

const SidebarPanelContext = React.createContext<SidebarPanelContextValue>({
  collapsed: false,
  collapsible: "icon",
  side: "left",
  surface: "shell",
})

function useSidebarPanel() {
  return React.useContext(SidebarPanelContext)
}

/* ───────────────────────── Shell Root ───────────────────────── */

type AppShellProps = React.ComponentProps<"div"> & {
  /**
   * `inset`: sidebar sits on the shell surface; main content sits inside an elevated inset panel.
   * `split`: flush two-column split separated by a hairline rule.
   */
  layout?: AppShellLayout
  /**
   * `page`: fills the viewport cleanly; header and sidebar stick while the page scrolls.
   * `window`: bounded, rounded desktop application frame with internal scroll areas.
   */
  variant?: AppShellVariant
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  /** ⌘/Ctrl key that toggles the sidebar. Pass `null` to disable the shortcut. */
  shortcut?: string | null
}

/**
 * Top-level layout frame for desktop-class workspaces, SaaS consoles, mail apps, and AI interfaces.
 */
function AppShell({
  layout = "inset",
  variant = "page",
  open: openProp,
  defaultOpen = true,
  onOpenChange,
  shortcut = "b",
  className,
  style,
  onFocusCapture,
  onPointerDownCapture,
  ...props
}: AppShellProps) {
  const [internalOpen, setInternalOpen] = React.useState(defaultOpen)
  const [mobileOpen, setMobileOpen] = React.useState(false)
  const isMobile = useIsMobileShell()
  const reduce = useReducedMotion() ?? false

  const open = openProp ?? internalOpen
  const setOpen = React.useCallback(
    (next: boolean) => {
      if (openProp === undefined) setInternalOpen(next)
      onOpenChange?.(next)
    },
    [onOpenChange, openProp]
  )
  const toggle = React.useCallback(() => setOpen(!open), [open, setOpen])
  const claimShortcut = useShellHotkey(shortcut, toggle)

  React.useEffect(() => {
    if (!isMobile) setMobileOpen(false)
  }, [isMobile])

  // Compact window frames collapse their sidebar on narrow phones so the main pane stays readable.
  React.useEffect(() => {
    if (variant !== "window" || openProp !== undefined) return
    const mq = window.matchMedia("(max-width: 639px)")
    const sync = () => {
      if (mq.matches) setInternalOpen(false)
    }
    sync()
    mq.addEventListener("change", sync)
    return () => mq.removeEventListener("change", sync)
  }, [variant, openProp])

  const state: "expanded" | "collapsed" = open ? "expanded" : "collapsed"

  const ctx = React.useMemo<AppShellContextValue>(
    () => ({ open, setOpen, toggle, state, layout, variant, isMobile, mobileOpen, setMobileOpen, reduce }),
    [open, setOpen, toggle, state, layout, variant, isMobile, mobileOpen, reduce]
  )

  return (
    <AppShellContext.Provider value={ctx}>
      <div
        data-slot="app-shell"
        data-state={state}
        data-layout={layout}
        data-variant={variant}
        onFocusCapture={(e) => {
          claimShortcut()
          onFocusCapture?.(e)
        }}
        onPointerDownCapture={(e) => {
          claimShortcut()
          onPointerDownCapture?.(e)
        }}
        style={
          {
            "--app-shell-header-height": variant === "window" ? "2.75rem" : "3rem",
            "--app-shell-sidebar-width": "15rem",
            "--app-shell-sidebar-icon-width": "3.25rem",
            "--app-shell-rail-width": "3rem",
            ...style,
          } as React.CSSProperties
        }
        className={cn(
          "group/app-shell grid grid-cols-[auto_minmax(0,1fr)] bg-shell text-foreground",
          "[--app-shell-top:0px] [--app-shell-band-top:0.5rem]",
          layout === "inset" && variant === "page" && "[--app-shell-gap:0.1875rem]",
          layout !== "inset" && "[--app-shell-gap:0px]",
          // When a direct header spans row 1, sidebar & main shift to row 2 and drop top outer gap.
          "[&:has(>[data-slot=app-shell-header])]:[--app-shell-top:var(--app-shell-header-height)]",
          "[&:has(>[data-slot=app-shell-header])]:[--app-shell-band-top:0px]",
          "[&:has(>[data-slot=app-shell-header])]:[--app-shell-gap:0px]",
          "[&:has(>[data-slot=app-shell-header])>[data-slot=sidebar]]:row-span-1 [&:has(>[data-slot=app-shell-header])>[data-slot=sidebar]]:row-start-2",
          "[&:has(>[data-slot=app-shell-header])>[data-slot=app-shell-main]]:row-span-1 [&:has(>[data-slot=app-shell-header])>[data-slot=app-shell-main]]:row-start-2",
          // Without a sidebar (or when a left offcanvas sidebar collapses to zero), give inset/floating panels symmetric leading gutter.
          layout !== "split" && "[&:not(:has(>[data-slot=sidebar]))>[data-slot=app-shell-main]]:ms-2",
          layout === "inset" &&
            (variant === "window"
              ? "[&:has(>[data-slot=sidebar][data-side=left][data-collapsible=offcanvas])>[data-slot=app-shell-main]]:ms-2"
              : "[&:has(>[data-slot=sidebar][data-side=left][data-collapsible=offcanvas])>[data-slot=app-shell-main]]:ms-1.5"),
          variant === "page"
            ? "min-h-svh grid-rows-[auto_1fr]"
            : cn(
                "relative grid-rows-[auto_minmax(0,1fr)] overflow-hidden after:pointer-events-none after:absolute after:inset-0 after:z-40 after:rounded-[inherit] after:shadow-border",
                layout === "split"
                  ? "frame-3xl frame-inset-2 bg-background"
                  : "frame-3xl frame-inset-2 bg-shell"
              ),
          className
        )}
        {...props}
      />
    </AppShellContext.Provider>
  )
}

/* ───────────────────────── Header & Window Controls ───────────────────────── */

type AppShellWindowControlsProps = React.ComponentProps<"span"> & {
  /** `neutral` uses subtle foreground dots; `color` uses semantic red/amber/green tones. */
  tone?: "neutral" | "color"
}

/** Decorative three-dot window controls for desktop preview frames. */
function AppShellWindowControls({ tone = "neutral", className, ...props }: AppShellWindowControlsProps) {
  return (
    <span
      data-slot="app-shell-window-controls"
      aria-hidden="true"
      className={cn("inline-flex shrink-0 items-center gap-1.5", className)}
      {...props}
    >
      <span className={cn("size-2.5 rounded-full", tone === "color" ? "bg-destructive/85" : "bg-foreground/15")} />
      <span className={cn("size-2.5 rounded-full", tone === "color" ? "bg-warning/85" : "bg-foreground/15")} />
      <span className={cn("size-2.5 rounded-full", tone === "color" ? "bg-success/85" : "bg-foreground/15")} />
    </span>
  )
}

type AppShellHeaderProps = React.ComponentProps<"header"> & {
  /** Content in the leading cluster (defaults to `<AppShellTrigger />`; pass `null` to omit). */
  leading?: React.ReactNode
}

/**
 * Full-width top bar spanning above both sidebar and main panels.
 */
function AppShellHeader({ leading = <AppShellTrigger />, className, children, ...props }: AppShellHeaderProps) {
  const { variant, layout } = useAppShell()
  return (
    <header
      data-slot="app-shell-header"
      className={cn(
        "col-span-full row-start-1 flex h-(--app-shell-header-height) min-w-0 items-center gap-2 bg-shell pe-3",
        variant === "page" && "sticky top-0 z-40",
        layout === "split" && "border-b border-border",
        className
      )}
      {...props}
    >
      {leading !== null && leading !== false && (
        <div
          data-slot="app-shell-header-leading"
          className={cn(
            "flex h-full shrink-0 items-center gap-2",
            variant === "page" ? "min-w-(--app-shell-sidebar-icon-width) justify-center px-2" : "ps-3.5"
          )}
        >
          {leading}
        </div>
      )}
      <div
        data-slot="app-shell-header-content"
        className={cn("flex h-full min-w-0 flex-1 items-center gap-2", (leading === null || leading === false) && "ps-3")}
      >
        {children}
      </div>
    </header>
  )
}

/** Toggles the sidebar on desktop, or opens the mobile navigation drawer on narrow viewports. */
function AppShellTrigger({ className, onClick, ...props }: React.ComponentProps<"button">) {
  const l10n = useLocale().labels
  const { open, toggle, variant, isMobile, mobileOpen, setMobileOpen } = useAppShell()
  const usesDrawer = variant === "page" && isMobile
  const label = usesDrawer ? l10n.openNavigation : open ? l10n.collapseSidebar : l10n.expandSidebar

  return (
    <button
      type="button"
      data-slot="app-shell-trigger"
      data-state={open ? "expanded" : "collapsed"}
      aria-expanded={usesDrawer ? mobileOpen : open}
      onClick={(e) => {
        onClick?.(e)
        if (e.defaultPrevented) return
        if (variant === "page" && window.matchMedia(MOBILE_QUERY).matches) setMobileOpen(true)
        else toggle()
      }}
      className={cn(
        "inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-control-md text-muted-foreground transition-colors duration-150 outline-none group-data-[state=collapsed]/sidebar:size-8 group-data-[state=collapsed]/sidebar:rounded-control",
        "hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-4",
        className
      )}
      {...props}
      aria-label={props["aria-label"] ?? label}
    >
      <SidebarIcon className={cn(variant === "page" && "max-lg:hidden")} />
      {variant === "page" && <MenuIcon className="lg:hidden" />}
    </button>
  )
}

/* ───────────────────────── Sidebar Container ───────────────────────── */

type AppShellSidebarProps = Omit<React.ComponentProps<typeof motion.aside>, "children"> & {
  side?: "left" | "right"
  /** `icon` collapses down to a compact icon rail; `offcanvas` collapses to zero; `none` stays expanded. */
  collapsible?: AppShellCollapsible
  /** Heading for the `<Drawer>` shown below `lg` on `variant="page"` shells. */
  mobileTitle?: React.ReactNode
  /** Whether viewports below `lg` hand off to a slide-over drawer. Defaults to `variant === "page"`. */
  mobileDrawer?: boolean
  /** Optional narrow fixed `<AppShellRail>` column beside the collapsible sidebar body. */
  rail?: React.ReactNode
  panelClassName?: string
  children?: React.ReactNode
}

/**
 * Collapsible workspace sidebar. Adapts automatically to `inset` or `split` shell layouts.
 */
function AppShellSidebar({
  side = "left",
  collapsible = "icon",
  mobileTitle,
  mobileDrawer,
  rail,
  panelClassName,
  className,
  children,
  "aria-label": ariaLabel,
  ...props
}: AppShellSidebarProps) {
  const l10n = useLocale().labels
  if (ariaLabel === undefined) ariaLabel = l10n.sidebar

  const { open, layout, variant, isMobile, mobileOpen, setMobileOpen, reduce } = useAppShell()
  const hasRail = rail != null
  const collapsed = collapsible !== "none" && !open
  const drawerEnabled = mobileDrawer ?? variant === "page"

  const desktopWidth = hasRail
    ? collapsed
      ? "var(--app-shell-rail-width)"
      : "calc(var(--app-shell-rail-width) + var(--app-shell-sidebar-width))"
    : collapsed
      ? collapsible === "offcanvas"
        ? "0px"
        : "var(--app-shell-sidebar-icon-width)"
      : "var(--app-shell-sidebar-width)"

  const panelSurface: "card" | "shell" = "shell"

  return (
    <>
      <motion.aside
        data-slot="sidebar"
        data-state={collapsed ? "collapsed" : "expanded"}
        data-collapsible={collapsed ? collapsible : undefined}
        data-layout={layout}
        data-side={side}
        data-rail={hasRail || undefined}
        aria-label={ariaLabel}
        initial={false}
        animate={{ width: desktopWidth }}
        transition={reduce ? { duration: 0 } : WIDTH_SPRING}
        className={cn(
          "group/sidebar peer relative row-span-2 row-start-1 shrink-0 self-stretch",
          side === "right" ? "col-start-3 order-last" : "col-start-1",
          drawerEnabled && "max-lg:hidden",
          collapsed && collapsible === "offcanvas" && "overflow-hidden",
          variant === "page" &&
            "sticky top-(--app-shell-top) h-[calc(100svh-var(--app-shell-top))] self-start",
          className
        )}
        {...props}
      >
        <div
          data-slot="app-shell-sidebar-panel"
          inert={collapsed && collapsible === "offcanvas" ? true : undefined}
          className={cn(
            "flex h-full w-full overflow-hidden text-foreground",
            hasRail ? (side === "right" ? "flex-row-reverse" : "flex-row") : "flex-col",
            hasRail ? "gap-0 bg-shell p-0" : "gap-2 bg-shell p-2",
            layout === "split" &&
              !(collapsed && collapsible === "offcanvas") &&
              (side === "left" ? "border-e border-border" : "border-s border-border"),
            panelClassName
          )}
        >
          {hasRail ? (
            <>
              <div data-slot="app-shell-rail-column" className="flex h-full w-(--app-shell-rail-width) shrink-0 flex-col">
                {rail}
              </div>
              <div
                data-slot="app-shell-sidebar-secondary"
                inert={collapsed || undefined}
                className={cn(
                  "flex min-w-0 flex-1 flex-col overflow-hidden transition-opacity duration-200",
                  collapsed
                    ? "pointer-events-none border-transparent px-0 opacity-0"
                    : side === "left"
                      ? "border-s border-border/70 ps-1.5"
                      : "border-e border-border/70 pe-1.5"
                )}
              >
                <SidebarPanelContext.Provider value={{ collapsed: false, collapsible, side, surface: panelSurface }}>
                  {children}
                </SidebarPanelContext.Provider>
              </div>
            </>
          ) : (
            <SidebarPanelContext.Provider value={{ collapsed, collapsible, side, surface: panelSurface }}>
              {children}
            </SidebarPanelContext.Provider>
          )}
        </div>
      </motion.aside>

      {drawerEnabled && isMobile && (
        <Drawer side={side} open={mobileOpen} onOpenChange={setMobileOpen}>
          <DrawerContent className="w-[min(20rem,calc(100vw-1rem))]">
            <div
              className="flex min-h-0 flex-1 flex-col"
              onClickCapture={(e) => {
                if ((e.target as HTMLElement).closest("a[href]")) setMobileOpen(false)
              }}
            >
              <div className="flex h-14 shrink-0 items-center px-4 pe-12">
                <DrawerTitle className="flex min-w-0 items-center gap-2 text-ui-lg font-semibold icon-bold">
                  {mobileTitle ?? l10n.navigation}
                </DrawerTitle>
              </div>
              <div className="flex min-h-0 flex-1 overflow-hidden">
                {hasRail && (
                  <div className="flex h-full w-12 shrink-0 flex-col border-e border-border/70">
                    {rail}
                  </div>
                )}
                <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-1.5 px-2.5 pb-3">
                  <SidebarPanelContext.Provider value={{ collapsed: false, collapsible: "none", side, surface: "shell" }}>
                    {children}
                  </SidebarPanelContext.Provider>
                </div>
              </div>
            </div>
          </DrawerContent>
        </Drawer>
      )}
    </>
  )
}

/* ───────────────────────── Main Surface & Headers ───────────────────────── */

type AppShellMainProps = React.ComponentProps<"main"> & {
  /** Surface tone for the main panel (`inset` / `split` layouts). */
  surface?: "background" | "recessed" | "shell"
}

/**
 * Primary workspace surface beside the sidebar.
 */
function AppShellMain({ surface = "background", className, children, ...props }: AppShellMainProps) {
  const { variant, layout } = useAppShell()
  const surfaceClass = surface === "recessed" ? "bg-surface-recessed" : surface === "shell" ? "bg-shell" : undefined

  if (variant === "window") {
    return (
      <main
        data-slot="app-shell-main"
        className={cn(
          "relative col-start-2 row-span-2 row-start-1 flex min-h-0 min-w-0 flex-col overflow-y-auto overscroll-contain",
          layout === "inset" &&
            cn("frame-inner frame-border mt-(--app-shell-band-top) me-2 mb-2 border border-border bg-background", surfaceClass),
          layout === "split" && cn("bg-background", surfaceClass),
          className
        )}
        {...props}
      >
        {children}
      </main>
    )
  }

  const insetPage = layout === "inset"
  return (
    <main
      data-slot="app-shell-main"
      className={cn(
        "relative col-start-2 row-span-2 row-start-1 flex min-w-0 flex-col bg-background",
        surfaceClass,
        insetPage &&
          "mt-(--app-shell-gap) me-1.5 mb-1.5 rounded-shell shadow-border max-lg:ms-1.5",
        "[&:has(>[data-slot=app-shell-inset-header])>[data-slot=app-shell-cap]]:hidden",
        className
      )}
      {...props}
    >
      {insetPage && (
        <div aria-hidden data-slot="app-shell-cap" className="pointer-events-none sticky top-[calc(var(--app-shell-top)+var(--app-shell-gap))] z-30 h-0">
          <div className="absolute inset-x-0 -top-(--app-shell-gap) h-[calc(1rem+var(--app-shell-gap))] overflow-hidden bg-shell">
            <div className={cn("mt-(--app-shell-gap) h-8 rounded-t-shell bg-background shadow-border", surfaceClass)} />
          </div>
        </div>
      )}
      {children}
    </main>
  )
}

type AppShellMainHeaderProps = React.ComponentProps<"header"> & {
  /** Include a leading `<AppShellTrigger />` and divider. Default false for explicit chrome; pass true for sidebar-first panels. */
  trigger?: boolean
}

/**
 * Header anchored to the top of `AppShellMain` (for mail toolbars, view titles, or sidebar-first triggers).
 */
function AppShellMainHeader({ trigger = false, className, children, ...props }: AppShellMainHeaderProps) {
  const { variant, layout } = useAppShell()
  const insetPage = variant === "page" && layout === "inset"

  const inner = (
    <div className={cn("flex min-w-0 items-center gap-2", variant === "window" ? "h-11 px-3" : "h-12 px-3", className)}>
      {trigger && (
        <>
          <AppShellTrigger />
          <Separator orientation="vertical" className="me-1 data-[orientation=vertical]:h-4 data-[orientation=vertical]:self-center" />
        </>
      )}
      {children}
    </div>
  )

  if (insetPage) {
    return (
      <header
        data-slot="app-shell-inset-header"
        className="sticky top-[calc(var(--app-shell-top)+var(--app-shell-gap))] z-30 shrink-0 bg-shell"
        {...props}
      >
        <div aria-hidden className="absolute inset-x-0 bottom-full h-(--app-shell-gap) bg-shell" />
        <div className="h-12 overflow-hidden">
          <div className="h-16 rounded-t-shell bg-background shadow-border">{inner}</div>
        </div>
      </header>
    )
  }

  return (
    <header
      data-slot="app-shell-inset-header"
      className={cn(
        "sticky top-0 z-30 shrink-0 border-b border-border/70 bg-background/95 backdrop-blur-sm",
        variant === "window" && layout === "inset" && "rounded-t-inner"
      )}
      {...props}
    >
      {inner}
    </header>
  )
}

const AppShellInsetHeader = AppShellMainHeader

/* ───────────────────────── Sidebar Building Blocks ───────────────────────── */

function AppShellSidebarHeader({ className, ...props }: React.ComponentProps<"div">) {
  const { collapsed } = useSidebarPanel()
  return (
    <div
      data-slot="app-shell-sidebar-header"
      className={cn("flex shrink-0 flex-col gap-2", collapsed && "items-center", className)}
      {...props}
    />
  )
}

type AppShellSidebarContentProps = React.ComponentProps<"div"> & {
  /** Set `false` when nesting inside an outer `ScrollArea`. */
  scrollable?: boolean
}

function AppShellSidebarContent({ scrollable = true, className, ...props }: AppShellSidebarContentProps) {
  const { collapsed } = useSidebarPanel()
  return (
    <div
      data-slot="app-shell-sidebar-content"
      className={cn(
        "flex flex-col",
        collapsed ? "items-center gap-1" : "gap-3.5",
        scrollable && "scrollbar-none min-h-0 flex-1 overflow-x-hidden overflow-y-auto overscroll-contain",
        className
      )}
      {...props}
    />
  )
}

type AppShellSidebarFooterProps = React.ComponentProps<"div"> & {
  /** Draw a subtle top hairline divider when expanded. Default true. */
  bordered?: boolean
}

function AppShellSidebarFooter({ bordered = true, className, ...props }: AppShellSidebarFooterProps) {
  const { collapsed } = useSidebarPanel()
  return (
    <div
      data-slot="app-shell-sidebar-footer"
      className={cn(
        "mt-auto flex shrink-0 flex-col gap-1.5",
        !collapsed && bordered && "border-t border-border/60 pt-2",
        collapsed && "items-center",
        className
      )}
      {...props}
    />
  )
}

/** Auxiliary block (such as sprint progress or quota readout) that hides cleanly in icon-rail mode. */
function AppShellSidebarWidget({ className, ...props }: React.ComponentProps<"div">) {
  const { collapsed } = useSidebarPanel()
  if (collapsed) return null
  return <div data-slot="app-shell-sidebar-widget" className={cn("flex w-full min-w-0 flex-col gap-2", className)} {...props} />
}

type AppShellSidebarSearchProps = Omit<React.ComponentProps<"button">, "onChange"> & {
  placeholder?: string
  shortcut?: string
  value?: string
  onValueChange?: (value: string) => void
  inputRef?: React.Ref<HTMLInputElement>
  /** Action invoked when the search button (or collapsed search icon) is clicked. */
  onSearchClick?: () => void
}

/**
 * Adaptive search control inside `AppShellSidebar`: renders an inline input or palette trigger when expanded,
 * and folds cleanly into a centered icon tile when collapsed.
 */
function AppShellSidebarSearch({
  placeholder,
  shortcut,
  value,
  onValueChange,
  inputRef,
  onSearchClick,
  onClick,
  className,
  ...props
}: AppShellSidebarSearchProps) {
  const { labels } = useLocale()
  const { collapsed, side, surface } = useSidebarPanel()
  const text = placeholder ?? labels.searchPlaceholder
  const itemRadius = surface === "card" ? "rounded-inner-or-sm" : "rounded-control"
  const searchSurface =
    surface === "card"
      ? "bg-secondary/75 shadow-border hover:bg-fill-hover"
      : "bg-card shadow-border hover:shadow-raised-hover"
  const kbdSize = surface === "card" ? "default" : "sm"

  if (collapsed) {
    const tooltipSide = side === "left" ? "right" : "left"
    return (
      <Tooltip>
        <TooltipTrigger
          render={
            <button
              type="button"
              data-slot="app-shell-sidebar-search"
              aria-label={text}
              onClick={(e) => {
                onClick?.(e)
                onSearchClick?.()
              }}
              className={cn(
                "mx-auto flex size-8 shrink-0 cursor-pointer items-center justify-center transition-[box-shadow,background-color,color] duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-4 [&_svg]:shrink-0",
                itemRadius,
                surface === "card"
                  ? "text-muted-foreground hover:bg-fill-hover hover:text-foreground"
                  : "bg-card text-muted-foreground shadow-border hover:text-foreground hover:shadow-raised-hover",
                className
              )}
              {...props}
            />
          }
        >
          <SearchIcon />
        </TooltipTrigger>
        <TooltipContent side={tooltipSide} sideOffset={8}>
          {text}
          {shortcut && <TooltipKbd>{shortcut}</TooltipKbd>}
        </TooltipContent>
      </Tooltip>
    )
  }

  if (onValueChange !== undefined || value !== undefined) {
    return (
      <div
        data-slot="app-shell-sidebar-search"
        className={cn(
          "flex h-8 w-full items-center gap-2 px-2.5 text-ui transition-[box-shadow,background-color] duration-150 focus-within:ring-2 focus-within:ring-ring",
          itemRadius,
          searchSurface,
          className
        )}
      >
        <SearchIcon className="size-3.5 shrink-0 text-muted-foreground" />
        <input
          ref={inputRef}
          type="text"
          value={value ?? ""}
          onChange={(e) => onValueChange?.(e.target.value)}
          onKeyDown={(e) => e.key === "Escape" && value && onValueChange?.("")}
          placeholder={text}
          aria-label={text}
          className="h-full min-w-0 flex-1 bg-transparent text-ui text-foreground outline-none placeholder:text-muted-foreground"
        />
        {value ? (
          <button
            type="button"
            aria-label={labels.clearSearch}
            onClick={() => onValueChange?.("")}
            className="relative grid size-6 shrink-0 cursor-pointer place-items-center rounded-control-sm text-muted-foreground outline-none after:absolute after:-inset-1 hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:after:-inset-2.5"
          >
            <XIcon className="size-3" />
          </button>
        ) : shortcut ? (
          <Kbd size={kbdSize} className="ms-auto shrink-0">{shortcut}</Kbd>
        ) : null}
      </div>
    )
  }

  return (
    <button
      type="button"
      data-slot="app-shell-sidebar-search"
      onClick={(e) => {
        onClick?.(e)
        onSearchClick?.()
      }}
      className={cn(
        "flex h-8 w-full cursor-pointer items-center gap-2 px-2.5 text-start text-ui text-muted-foreground transition-[box-shadow,background-color,color] duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring",
        itemRadius,
        searchSurface,
        className
      )}
      {...props}
    >
      <SearchIcon className="size-3.5 shrink-0" />
      <span className="min-w-0 flex-1 truncate">{text}</span>
      {shortcut && <Kbd size={kbdSize} className="ms-auto shrink-0">{shortcut}</Kbd>}
    </button>
  )
}

function AppShellSidebarSeparator({ className, ...props }: React.ComponentProps<"div">) {
  const { collapsed } = useSidebarPanel()
  return (
    <div
      data-slot="app-shell-sidebar-separator"
      role="separator"
      className={cn(collapsed ? "mx-auto my-0.5 h-px w-5 shrink-0 bg-border/60" : "mx-1 h-px bg-border/60", className)}
      {...props}
    />
  )
}

type AppShellSidebarGroupProps = React.ComponentProps<"section"> & {
  /** Omit this entire section (label and rows) in collapsed icon-rail mode. */
  hideWhenCollapsed?: boolean
}

function AppShellSidebarGroup({ hideWhenCollapsed = false, className, ...props }: AppShellSidebarGroupProps) {
  const { collapsed } = useSidebarPanel()
  if (collapsed && hideWhenCollapsed) return null
  return (
    <section
      data-slot="app-shell-sidebar-group"
      className={cn("flex w-full min-w-0 flex-col gap-0.5", collapsed && "items-center", className)}
      {...props}
    />
  )
}

type AppShellSidebarGroupLabelProps = React.ComponentProps<"div"> & {
  /** Optional trailing button (e.g. a `+` add action). Hidden when collapsed. */
  action?: React.ReactNode
  collapsible?: boolean
  open?: boolean
  onToggle?: () => void
}

/** Section caption; collapses down to a quiet horizontal rule in icon-rail mode. */
function AppShellSidebarGroupLabel({
  action,
  collapsible = false,
  open = true,
  onToggle,
  className,
  children,
  ...props
}: AppShellSidebarGroupLabelProps) {
  const { collapsed } = useSidebarPanel()
  if (collapsed) {
    return <div data-slot="app-shell-sidebar-group-divider" aria-hidden className="mx-auto my-0.5 h-px w-5 shrink-0 bg-border/60" />
  }

  return (
    <div
      data-slot="app-shell-sidebar-group-label"
      className={cn("group/label flex h-7 items-center justify-between gap-1 px-2 text-ui-xs font-medium text-muted-foreground", className)}
      {...props}
    >
      {collapsible ? (
        <button
          type="button"
          aria-expanded={open}
          onClick={onToggle}
          className="flex min-w-0 cursor-pointer items-center gap-1 rounded-control-sm py-0.5 text-start outline-none transition-colors duration-150 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        >
          <span className="truncate">{children}</span>
          <ChevronDownIcon
            className={cn(
              "size-3 shrink-0 transition-transform duration-150",
              !open && "-rotate-90 rtl:rotate-90"
            )}
          />
        </button>
      ) : (
        <span className="min-w-0 truncate">{children}</span>
      )}
      {action && <div className="flex shrink-0 items-center gap-0.5">{action}</div>}
    </div>
  )
}

function AppShellSidebarMenu({ className, ...props }: React.ComponentProps<"div">) {
  const { collapsed } = useSidebarPanel()
  return (
    <div
      data-slot="app-shell-sidebar-menu"
      role="list"
      className={cn("flex w-full min-w-0 flex-col gap-0.5", collapsed && "items-center", className)}
      {...props}
    />
  )
}

function AppShellSidebarSub({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="app-shell-sidebar-sub"
      className={cn("ms-3.5 mt-0.5 flex flex-col gap-0.5 border-s border-border/70 ps-2", className)}
      {...props}
    />
  )
}

type AppShellSidebarItemProps = Omit<React.ComponentProps<"button">, "children"> & {
  icon?: React.ReactNode
  label: React.ReactNode
  tooltip?: React.ReactNode
  shortcut?: string
  /** Muted trailing metadata (e.g. `16.6 GB`, `:5173`, timestamps). */
  meta?: React.ReactNode
  badge?: number | React.ReactNode
  /** Small semantic status dot rendered inside `meta` when expanded and on the icon corner when collapsed. */
  statusDot?: StatusTone
  variant?: "default" | "outline"
  active?: boolean
  /** Hover/focus actions placed beside the row button (without nesting buttons). */
  actions?: React.ReactNode
  /** Render another element (e.g. a router link) while inheriting all sidebar row styling. */
  render?: React.ReactElement<Record<string, unknown>>
  /** Nested sub-items rendered inside a disclosure panel when expanded. */
  children?: React.ReactNode
  defaultOpen?: boolean
  itemOpen?: boolean
  onItemOpenChange?: (open: boolean) => void
}

function AppShellRenderedTrigger({
  render,
  triggerProps,
}: {
  render: React.ReactElement<Record<string, unknown>>
  triggerProps: Record<string, unknown>
}) {
  return useRender({
    render,
    props: mergeProps<"a">(render.props as React.ComponentProps<"a">, triggerProps as React.ComponentProps<"a">),
  })
}

/**
 * Interactive navigation or resource item. Renders full label + metadata when expanded, or a centered
 * icon button with optional status dot + tooltip in collapsed icon-rail mode.
 */
function AppShellSidebarItem({
  icon,
  label,
  tooltip,
  shortcut,
  meta,
  badge,
  statusDot,
  variant = "default",
  active = false,
  actions,
  render,
  children,
  defaultOpen = false,
  itemOpen: itemOpenProp,
  onItemOpenChange,
  className,
  ...props
}: AppShellSidebarItemProps) {
  const { collapsed, side, surface } = useSidebarPanel()
  const hasChildren = children !== undefined && children !== null && React.Children.count(children) > 0
  const [internalSubOpen, setInternalSubOpen] = React.useState(defaultOpen)
  const subOpen = itemOpenProp ?? internalSubOpen
  const toggleSub = (next: boolean) => {
    if (itemOpenProp === undefined) setInternalSubOpen(next)
    onItemOpenChange?.(next)
  }

  const tooltipSide = side === "left" ? "right" : "left"

  const itemRadius = surface === "card" ? "rounded-inner-or-sm" : "rounded-control"
  const activeFill =
    variant === "outline"
      ? "bg-fill-active font-medium text-foreground shadow-[inset_0_0_0_1px_var(--border-strong)]"
      : "bg-fill-active font-medium text-foreground"
  const inactiveFill =
    variant === "outline"
      ? "bg-secondary/80 font-medium text-foreground shadow-[inset_0_0_0_1px_var(--border)] hover:bg-fill-hover"
      : "text-foreground/80 hover:bg-fill-hover hover:text-foreground active:bg-fill-active"
  const rowClasses = cn(
    "relative flex cursor-pointer items-center text-ui transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-4 [&_svg]:shrink-0",
    itemRadius,
    collapsed ? "mx-auto size-8 shrink-0 justify-center px-0" : "h-8 min-w-0 flex-1 gap-2.5 px-2 text-start",
    active ? activeFill : inactiveFill,
    className
  )

  const collapsedGlyph =
    icon ??
    (collapsed ? (
      typeof label === "string" && label.trim() ? (
        <span className="text-ui-xs leading-none font-medium">{label.trim().charAt(0).toUpperCase()}</span>
      ) : (
        <span aria-hidden className="size-1.5 rounded-full bg-muted-foreground/50" />
      )
    ) : null)

  const iconSlot = collapsedGlyph ? (
    <span className="relative grid size-4 shrink-0 place-items-center text-muted-foreground group-data-[active=true]/row:text-foreground">
      {collapsedGlyph}
      {collapsed && statusDot && (
        <span
          aria-hidden
          className={cn("absolute -top-1 -end-1.5 size-1.5 rounded-full ring-2", surface === "card" ? "ring-card" : "ring-shell", STATUS_DOT_CLASSES[statusDot])}
        />
      )}
    </span>
  ) : null

  const trailingMeta = !collapsed && (
    <>
      {(statusDot || meta !== undefined || badge !== undefined || shortcut) && (
        <span className="ms-auto flex shrink-0 items-center gap-1.5">
          {badge !== undefined && badge !== false && (
            <span className="text-ui-xs font-medium text-muted-foreground tabular-nums">{badge}</span>
          )}
          {meta !== undefined && (
            <span
              className={cn(
                "text-ui-xs tabular-nums",
                statusDot === "success" ? "font-medium text-success-text" : "text-muted-foreground"
              )}
            >
              {meta}
            </span>
          )}
          {statusDot && meta === undefined && badge === undefined && (
            <span aria-hidden className={cn("size-1.5 rounded-full", STATUS_DOT_CLASSES[statusDot])} />
          )}
          {shortcut && <Kbd size="sm">{shortcut}</Kbd>}
        </span>
      )}
      {hasChildren && (
        <ChevronRightIcon
          className={cn(
            "ms-auto size-3.5 shrink-0 text-muted-foreground transition-transform duration-150 rtl:-scale-x-100",
            subOpen && "rotate-90 rtl:-rotate-90"
          )}
        />
      )}
    </>
  )

  const buttonContent = (
    <>
      {iconSlot}
      {!collapsed && <span className="min-w-0 flex-1 truncate">{label}</span>}
      {trailingMeta}
    </>
  )

  const triggerEl = render ? (
    <AppShellRenderedTrigger
      render={render}
      triggerProps={{
        "data-slot": "app-shell-sidebar-item",
        "data-active": active || undefined,
        "aria-current": active ? "page" : undefined,
        className: rowClasses,
        children: buttonContent,
      }}
    />
  ) : hasChildren && !collapsed ? (
          <CollapsiblePrimitive.Trigger
            render={
              <button
                type="button"
                data-slot="app-shell-sidebar-item"
                data-active={active || undefined}
                className={rowClasses}
                {...props}
              />
            }
          >
            {buttonContent}
          </CollapsiblePrimitive.Trigger>
        )
      : (
          <button
            type="button"
            data-slot="app-shell-sidebar-item"
            data-active={active || undefined}
            aria-current={active ? "page" : undefined}
            aria-label={collapsed && typeof label === "string" ? label : props["aria-label"]}
            className={rowClasses}
            {...props}
          >
          {buttonContent}
        </button>
      )

  const wrappedTrigger = collapsed ? (
    <Tooltip>
      <TooltipTrigger render={triggerEl as React.ReactElement<Record<string, unknown>>} />
      <TooltipContent side={tooltipSide} sideOffset={8}>
        <span>{tooltip ?? label}</span>
        {meta !== undefined && <span className="ms-1.5 text-muted-foreground tabular-nums">{meta}</span>}
        {shortcut && <TooltipKbd>{shortcut}</TooltipKbd>}
      </TooltipContent>
    </Tooltip>
  ) : (
    triggerEl
  )

  const row = (
    <div
      role="listitem"
      data-slot="app-shell-sidebar-row"
      data-active={active || undefined}
      className={cn("group/row flex w-full min-w-0 items-center gap-0.5", collapsed && "justify-center")}
    >
      {wrappedTrigger}
      {!collapsed && actions && (
        <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity duration-150 group-hover/row:opacity-100 group-focus-within/row:opacity-100">
          {actions}
        </div>
      )}
    </div>
  )

  if (hasChildren && !collapsed) {
    return (
      <CollapsiblePrimitive.Root open={subOpen} onOpenChange={toggleSub}>
        {row}
        <CollapsiblePrimitive.Panel className="overflow-hidden transition-[height,opacity] duration-150 ease-out data-ending-style:h-0 data-ending-style:opacity-0 data-starting-style:h-0 data-starting-style:opacity-0">
          <AppShellSidebarSub>{children}</AppShellSidebarSub>
        </CollapsiblePrimitive.Panel>
      </CollapsiblePrimitive.Root>
    )
  }

  return row
}

/* ───────────────────────── Pinned Shortcut Tiles ───────────────────────── */

type AppShellSidebarTilesProps = React.ComponentProps<"div"> & {
  /** Column count when expanded (defaults to 3). Automatically collapses to 1 column in icon-rail mode. */
  columns?: 2 | 3
}

/** Grid of pinned quick-access tiles that flows seamlessly between a multi-column card row and a vertical icon column. */
function AppShellSidebarTiles({ columns = 3, className, ...props }: AppShellSidebarTilesProps) {
  const { collapsed } = useSidebarPanel()
  return (
    <div
      role="group"
      data-slot="app-shell-sidebar-tiles"
      data-columns={collapsed ? 1 : columns}
      className={cn(
        "grid w-full",
        collapsed ? "grid-cols-1 justify-items-center gap-1" : columns === 2 ? "grid-cols-2 gap-1.5" : "grid-cols-3 gap-1.5",
        className
      )}
      {...props}
    />
  )
}

type AppShellSidebarTileProps = Omit<React.ComponentProps<"button">, "children"> & {
  label: string
  description?: string
  icon: React.ReactNode
  active?: boolean
  status?: StatusTone
}

/** Pinned workspace/bot shortcut tile with optional live status dot and tooltip. */
function AppShellSidebarTile({ label, description, icon, active = false, status, className, ...props }: AppShellSidebarTileProps) {
  const { collapsed, side, surface } = useSidebarPanel()
  const tooltipSide = collapsed ? (side === "left" ? "right" : "left") : "bottom"

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            type="button"
            data-slot="app-shell-sidebar-tile"
            data-active={active || undefined}
            aria-label={description ? `${label} — ${description}` : label}
            aria-pressed={active}
            className={cn(
              "relative flex shrink-0 cursor-pointer items-center justify-center transition-[background-color,box-shadow] duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring",
              surface === "card" ? "rounded-inner-or-sm" : "rounded-control",
              collapsed ? "size-8" : "h-10 w-full",
              surface === "card"
                ? active
                  ? "bg-fill-active shadow-[inset_0_0_0_1px_var(--border-strong)]"
                  : "bg-secondary/75 shadow-[inset_0_0_0_1px_var(--border)] hover:bg-fill-active"
                : active
                  ? // eslint-disable-next-line shadcn/no-arbitrary-values -- inset ring avoids clipping inside collapsed overflow-hidden rail
                    "bg-card shadow-[var(--shadow-raised),inset_0_0_0_1.5px_color-mix(in_oklab,var(--primary)_45%,transparent)]"
                  : "bg-card/85 shadow-raised hover:bg-card hover:shadow-raised-hover",
              className
            )}
            {...props}
          />
        }
      >
        <span className={cn("grid place-items-center [&_svg]:size-4", collapsed ? "size-5" : "size-6")}>{icon}</span>
        {status && (
          <span
            aria-hidden
            className={cn(
              "absolute size-1.5 rounded-full ring-2",
              collapsed ? "top-1 end-1" : "top-1.5 end-1.5",
              surface === "card" ? "ring-card" : "ring-background",
              STATUS_DOT_CLASSES[status]
            )}
          />
        )}
      </TooltipTrigger>
      <TooltipContent side={tooltipSide} sideOffset={8}>
        <span className="font-medium">{label}</span>
        {description && <span className="ms-1 text-muted-foreground">· {description}</span>}
      </TooltipContent>
    </Tooltip>
  )
}

/* ───────────────────────── Inline Quick Tabs ───────────────────────── */

/** Horizontal compact icon bar where the active tab expands to show its label beside the glyph. */
function AppShellSidebarQuickTabs({ className, ...props }: React.ComponentProps<"div">) {
  const { collapsed } = useSidebarPanel()
  return (
    <div
      role="tablist"
      data-slot="app-shell-sidebar-quick-tabs"
      className={cn("flex items-center gap-1", collapsed && "w-full flex-col", className)}
      {...props}
    />
  )
}

type AppShellSidebarQuickTabProps = Omit<React.ComponentProps<"button">, "children"> & {
  icon: React.ReactNode
  label: string
  active?: boolean
}

function AppShellSidebarQuickTab({ icon, label, active = false, className, ...props }: AppShellSidebarQuickTabProps) {
  const { collapsed, side, surface } = useSidebarPanel()
  const showLabel = active && !collapsed
  const activeBg = surface === "card" ? "bg-fill-active text-foreground" : "bg-card text-foreground shadow-raised"

  const buttonEl = (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      aria-label={label}
      data-slot="app-shell-sidebar-quick-tab"
      data-active={active || undefined}
      className={cn(
        "flex shrink-0 cursor-pointer items-center justify-center rounded-tab text-ui font-medium transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-4 [&_svg]:shrink-0",
        showLabel ? "h-8 gap-1.5 px-2.5" : "size-8",
        active ? activeBg : "text-muted-foreground hover:bg-fill-hover hover:text-foreground",
        className
      )}
      {...props}
    >
      {icon}
      {showLabel && <span className="truncate">{label}</span>}
    </button>
  )

  if (showLabel) return buttonEl

  return (
    <Tooltip>
      <TooltipTrigger render={buttonEl} />
      <TooltipContent side={collapsed ? (side === "left" ? "right" : "left") : "bottom"} sideOffset={6}>
        {label}
      </TooltipContent>
    </Tooltip>
  )
}

/* ───────────────────────── Workspace Switcher & User Menu ───────────────────────── */

type AppShellSwitcherProps = Omit<React.ComponentProps<"button">, "children"> & {
  name: React.ReactNode
  description?: React.ReactNode
  avatar: React.ReactNode
  /** Trailing action in the expanded header row (for example `<AppShellTrigger />`). */
  trailing?: React.ReactNode
  /** Clicking the collapsed avatar expands the sidebar instead of opening the menu. Defaults to true when `trailing` is set. */
  expandOnCollapsedClick?: boolean
  side?: "top" | "bottom" | "left" | "right"
  align?: "start" | "center" | "end"
  children?: React.ReactNode
}

/** Workspace/account switcher menu trigger pinned to the sidebar header. */
function AppShellSwitcher({
  name,
  description,
  avatar,
  trailing,
  expandOnCollapsedClick = trailing != null,
  side: menuSide = "bottom",
  align = "start",
  children,
  className,
  ...props
}: AppShellSwitcherProps) {
  const { labels } = useLocale()
  const { setOpen } = useAppShell()
  const { collapsed, side, surface } = useSidebarPanel()
  const itemRadius = surface === "card" ? "rounded-inner-or-sm" : "rounded-control"

  if (collapsed && expandOnCollapsedClick) {
    return (
      <Tooltip>
        <TooltipTrigger
          render={
            <button
              type="button"
              data-slot="app-shell-switcher"
              onClick={() => setOpen(true)}
              aria-label={props["aria-label"] ?? labels.expandSidebar}
              className={cn(
                "group/expand relative mx-auto flex size-8 shrink-0 cursor-pointer items-center justify-center transition-colors duration-150 outline-none hover:bg-fill-hover active:bg-fill-active focus-visible:ring-2 focus-visible:ring-ring",
                itemRadius,
                className
              )}
              {...props}
            >
              <span className="flex shrink-0 items-center transition-[opacity,scale] duration-150 group-hover/expand:opacity-0 group-hover/expand:motion-safe:scale-75 group-focus-visible/expand:opacity-0 group-focus-visible/expand:motion-safe:scale-75">
                {avatar}
              </span>
              <SidebarIcon
                aria-hidden
                className="pointer-events-none absolute size-4 text-foreground opacity-0 transition-[opacity,scale] duration-150 motion-safe:scale-75 group-hover/expand:opacity-100 group-hover/expand:scale-100 group-focus-visible/expand:opacity-100 group-focus-visible/expand:scale-100"
              />
            </button>
          }
        />
        <TooltipContent side={side === "left" ? "right" : "left"} sideOffset={8}>
          {labels.expandSidebar}
        </TooltipContent>
      </Tooltip>
    )
  }

  const trigger = (
    <MenuTrigger
      data-slot="app-shell-switcher"
      aria-label={collapsed && typeof name === "string" ? name : props["aria-label"]}
      className={cn(
        "flex cursor-pointer items-center text-start text-ui transition-colors duration-150 outline-none",
        itemRadius,
        collapsed
          ? "mx-auto size-8 shrink-0 justify-center px-0"
          : description
            ? "h-9 w-full min-w-0 gap-2 px-1.5"
            : trailing
              ? "inline-flex h-8 max-w-full min-w-0 gap-1.5 px-1.5"
              : "h-8 w-full min-w-0 gap-1.5 px-1.5",
        "hover:bg-fill-hover active:bg-fill-active focus-visible:ring-2 focus-visible:ring-ring data-popup-open:bg-fill-active",
        className
      )}
      {...props}
    >
      <span className="flex shrink-0 items-center">{avatar}</span>
      {!collapsed &&
        (description ? (
          <>
            <span className="flex min-w-0 flex-1 flex-col leading-tight">
              <span className="truncate font-semibold icon-bold">{name}</span>
              <span className="truncate text-ui-xs text-muted-foreground">{description}</span>
            </span>
            <ChevronsUpDownIcon aria-hidden className="size-3.5 shrink-0 icon-regular text-muted-foreground" />
          </>
        ) : (
          <>
            <span className="truncate font-semibold icon-bold">{name}</span>
            <ChevronDownIcon aria-hidden className="size-3.5 shrink-0 icon-regular text-muted-foreground" />
          </>
        ))}
    </MenuTrigger>
  )

  return (
    <Menu>
      {collapsed ? (
        <Tooltip>
          <TooltipTrigger render={trigger} />
          <TooltipContent side={side === "left" ? "right" : "left"} sideOffset={8}>
            {name}
          </TooltipContent>
        </Tooltip>
      ) : trailing ? (
        <div data-slot="app-shell-switcher-row" className="flex w-full min-w-0 items-center justify-between gap-1">
          {trigger}
          {trailing}
        </div>
      ) : (
        trigger
      )}
      <MenuContent side={menuSide} align={align} className="w-60">
        {children}
      </MenuContent>
    </Menu>
  )
}

type AppShellSwitcherItemProps = Omit<React.ComponentProps<typeof MenuItem>, "children"> & {
  name: React.ReactNode
  description?: React.ReactNode
  avatar?: React.ReactNode
  selected?: boolean
}

/** Two-line workspace option row inside an `AppShellSwitcher` menu with active checkmark. */
function AppShellSwitcherItem({ name, description, avatar, selected = false, className, ...props }: AppShellSwitcherItemProps) {
  return (
    <MenuItem
      data-slot="app-shell-switcher-item"
      data-selected={selected || undefined}
      className={cn("min-h-10 gap-2.5 px-2 py-1.5", className)}
      {...props}
    >
      {avatar && <span className="flex shrink-0 items-center">{avatar}</span>}
      <span className="flex min-w-0 flex-1 flex-col leading-tight">
        <span className="truncate font-medium text-foreground">{name}</span>
        {description && <span className="truncate text-ui-xs text-muted-foreground">{description}</span>}
      </span>
      {selected && <CheckIcon aria-hidden className="ms-auto size-3.5 shrink-0 text-foreground!" />}
    </MenuItem>
  )
}

type AppShellSidebarUserProps = Omit<React.ComponentProps<"button">, "children"> & {
  name: React.ReactNode
  email?: React.ReactNode
  avatar: React.ReactNode
  side?: "top" | "bottom" | "left" | "right"
  align?: "start" | "center" | "end"
  /** Render the profile summary header above menu actions. Default true. */
  showMenuHeader?: boolean
  children?: React.ReactNode
}

/** Account profile menu trigger anchored at the sidebar foot, collapsing cleanly to an avatar button. */
function AppShellSidebarUser({
  name,
  email,
  avatar,
  side: menuSide,
  align,
  showMenuHeader = true,
  children,
  className,
  ...props
}: AppShellSidebarUserProps) {
  const { collapsed, side, surface } = useSidebarPanel()
  const itemRadius = surface === "card" ? "rounded-inner-or-sm" : "rounded-control"
  const fallbackLabel = typeof name === "string" ? name : undefined

  const trigger = (
    <MenuTrigger
      data-slot="app-shell-sidebar-user"
      aria-label={props["aria-label"] ?? (collapsed ? fallbackLabel : undefined)}
      className={cn(
        "flex cursor-pointer items-center text-start text-ui outline-none",
        itemRadius,
        collapsed
          ? "mx-auto size-8 shrink-0 justify-center px-0 transition-shadow duration-150 hover:ring-2 hover:ring-border-strong focus-visible:ring-2 focus-visible:ring-ring data-popup-open:ring-2 data-popup-open:ring-ring"
          : "h-11 w-full min-w-0 gap-2.5 px-1.5 transition-colors duration-150 hover:bg-fill-hover active:bg-fill-active focus-visible:ring-2 focus-visible:ring-ring data-popup-open:bg-fill-active",
        className
      )}
      {...props}
    >
      <span className="flex shrink-0 items-center">{avatar}</span>
      {!collapsed && (
        <>
          <span className="flex min-w-0 flex-1 flex-col leading-tight">
            <span className="truncate font-medium text-foreground">{name}</span>
            {email && <span className="truncate text-ui-xs text-muted-foreground">{email}</span>}
          </span>
          <ChevronsUpDownIcon aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
        </>
      )}
    </MenuTrigger>
  )

  return (
    <Menu>
      {collapsed ? (
        <Tooltip>
          <TooltipTrigger render={trigger} />
          <TooltipContent side={side === "left" ? "right" : "left"} sideOffset={8}>
            <span>{name}</span>
            {email && <span className="ms-1.5 text-muted-foreground">{email}</span>}
          </TooltipContent>
        </Tooltip>
      ) : (
        trigger
      )}
      <MenuContent
        side={menuSide ?? (collapsed ? (side === "left" ? "right" : "left") : "top")}
        align={align ?? (collapsed ? "end" : "start")}
        className="w-56"
      >
        {showMenuHeader && (
          <>
            <div data-slot="app-shell-sidebar-user-header" className="flex items-center gap-2.5 px-2 py-2">
              <span className="flex shrink-0 items-center">{avatar}</span>
              <span className="flex min-w-0 flex-1 flex-col leading-tight">
                <span className="truncate font-medium text-foreground">{name}</span>
                {email && <span className="truncate text-ui-xs text-muted-foreground">{email}</span>}
              </span>
            </div>
            {children && <MenuSeparator />}
          </>
        )}
        {children}
      </MenuContent>
    </Menu>
  )
}

/* ───────────────────────── Narrow Activity Rail ───────────────────────── */

type RailOrientation = "vertical" | "horizontal"
type RailSide = "right" | "left" | "top" | "bottom"

type AppShellRailProps = React.ComponentProps<"nav"> & {
  orientation?: RailOrientation
  tooltipSide?: RailSide
}

const RailContext = React.createContext<{ side: RailSide; orientation: RailOrientation }>({
  side: "right",
  orientation: "vertical",
})

/**
 * Narrow fixed icon strip (for multi-pane workspaces and editors).
 */
function AppShellRail({ orientation = "vertical", tooltipSide, className, ...props }: AppShellRailProps) {
  const side = tooltipSide ?? (orientation === "horizontal" ? "top" : "right")
  const ctx = React.useMemo(() => ({ side, orientation }), [side, orientation])
  return (
    <RailContext.Provider value={ctx}>
      <nav
        data-slot="app-shell-rail"
        data-orientation={orientation}
        className={cn(
          "flex shrink-0 items-center gap-1",
          orientation === "horizontal"
            ? "h-12 w-full min-w-0 flex-row overflow-x-auto overscroll-x-contain px-2 scrollbar-none"
            : "h-full w-12 flex-col py-2.5",
          className
        )}
        {...props}
      />
    </RailContext.Provider>
  )
}

type AppShellRailItemProps = Omit<React.ComponentProps<"button">, "children"> & {
  label: string
  icon: React.ReactNode
  shortcut?: string
  active?: boolean
  badge?: number | boolean
  render?: React.ReactElement<Record<string, unknown>>
}

function AppShellRailItem({ label, icon, shortcut, active = false, badge, render, className, ...props }: AppShellRailItemProps) {
  const { labels } = useLocale()
  const { side } = React.useContext(RailContext)
  const classes = cn(
    "relative flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-control text-muted-foreground outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring data-active:bg-foreground/6 data-active:text-foreground [&_svg]:size-4 [&_svg]:shrink-0",
    className
  )
  const content = (
    <>
      {icon}
      {badge !== undefined && badge !== false && (
        <span
          data-slot="app-shell-rail-badge"
          className={cn(
            "absolute top-0.5 end-0.5 flex items-center justify-center rounded-full bg-primary text-primary-foreground ring-2 ring-shell",
            badge === true ? "size-2" : "h-3.5 min-w-3.5 px-1 text-ui-2xs font-semibold tabular-nums"
          )}
        >
          {badge === true ? <span className="sr-only">{labels.newActivity}</span> : badge > 99 ? "99+" : badge}
        </span>
      )}
    </>
  )
  const element = render ? (
    React.cloneElement(render, {
      "data-slot": "app-shell-rail-item",
      "data-active": active || undefined,
      "aria-current": active ? "page" : undefined,
      "aria-label": label,
      className: cn(classes, render.props.className as string | undefined),
      children: content,
    })
  ) : (
    <button
      type="button"
      data-slot="app-shell-rail-item"
      data-active={active || undefined}
      aria-current={active ? "page" : undefined}
      className={classes}
      {...props}
      aria-label={props["aria-label"] ?? label}
    >
      {content}
    </button>
  )
  return (
    <Tooltip>
      <TooltipTrigger render={element} />
      <TooltipContent side={side} sideOffset={6}>
        {label}
        {shortcut && <TooltipKbd>{shortcut}</TooltipKbd>}
      </TooltipContent>
    </Tooltip>
  )
}

type AppShellRailAvatarProps = Omit<React.ComponentProps<"button">, "children"> & {
  label: string
  children: React.ReactNode
  status?: "online" | "busy" | "error" | "offline"
  hint?: string
}

function AppShellRailAvatar({ label, status = "offline", hint, className, children, ...props }: AppShellRailAvatarProps) {
  const { side } = React.useContext(RailContext)
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            type="button"
            data-slot="app-shell-rail-avatar"
            data-status={status}
            className={cn(
              "flex size-7 shrink-0 cursor-pointer items-center justify-center overflow-hidden rounded-full bg-card shadow-raised transition-shadow duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring data-[status=busy]:ring-2 data-[status=busy]:ring-warning/70 data-[status=error]:ring-2 data-[status=error]:ring-destructive/60 data-[status=online]:ring-2 data-[status=online]:ring-success/70 [&_svg]:size-3.5",
              className
            )}
            {...props}
            aria-label={props["aria-label"] ?? (hint ? `${label}, ${hint}` : label)}
          >
            {children}
          </button>
        }
      />
      <TooltipContent side={side} sideOffset={6}>
        {label}
        {hint && <span className="ms-1 text-muted-foreground">{hint}</span>}
      </TooltipContent>
    </Tooltip>
  )
}

function AppShellRailGroup({ className, ...props }: React.ComponentProps<"div">) {
  const { orientation } = React.useContext(RailContext)
  return (
    <div
      data-slot="app-shell-rail-group"
      role="group"
      className={cn("flex shrink-0 items-center gap-1", orientation === "horizontal" ? "flex-row" : "flex-col", className)}
      {...props}
    />
  )
}

function AppShellRailSeparator({ className, ...props }: React.ComponentProps<"div">) {
  const { orientation } = React.useContext(RailContext)
  return (
    <div
      data-slot="app-shell-rail-separator"
      role="separator"
      aria-orientation={orientation === "horizontal" ? "vertical" : "horizontal"}
      className={cn("shrink-0 bg-border", orientation === "horizontal" ? "mx-1 h-5 w-px" : "my-1 h-px w-5", className)}
      {...props}
    />
  )
}

function AppShellRailSpacer({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="app-shell-rail-spacer" aria-hidden className={cn("min-w-2 flex-1", className)} {...props} />
}

export {
  AppShell,
  AppShellHeader,
  AppShellInsetHeader,
  AppShellMain,
  AppShellMainHeader,
  AppShellRail,
  AppShellRailAvatar,
  AppShellRailGroup,
  AppShellRailItem,
  AppShellRailSeparator,
  AppShellRailSpacer,
  AppShellSidebar,
  AppShellSidebarContent,
  AppShellSidebarFooter,
  AppShellSidebarGroup,
  AppShellSidebarGroupLabel,
  AppShellSidebarHeader,
  AppShellSidebarItem,
  AppShellSidebarMenu,
  AppShellSidebarQuickTab,
  AppShellSidebarQuickTabs,
  AppShellSidebarSearch,
  AppShellSidebarSeparator,
  AppShellSidebarSub,
  AppShellSidebarTile,
  AppShellSidebarTiles,
  AppShellSidebarUser,
  AppShellSidebarWidget,
  AppShellSwitcher,
  AppShellSwitcherItem,
  AppShellTrigger,
  AppShellWindowControls,
  useAppShell,
}

export type {
  AppShellCollapsible,
  AppShellHeaderProps,
  AppShellLayout,
  AppShellMainHeaderProps,
  AppShellMainProps,
  AppShellProps,
  AppShellRailAvatarProps,
  AppShellRailItemProps,
  AppShellRailProps,
  AppShellSidebarFooterProps,
  AppShellSidebarGroupLabelProps,
  AppShellSidebarGroupProps,
  AppShellSidebarItemProps,
  AppShellSidebarProps,
  AppShellSidebarQuickTabProps,
  AppShellSidebarSearchProps,
  AppShellSidebarTileProps,
  AppShellSidebarTilesProps,
  AppShellSidebarUserProps,
  AppShellSwitcherItemProps,
  AppShellSwitcherProps,
  AppShellVariant,
  AppShellWindowControlsProps,
}
