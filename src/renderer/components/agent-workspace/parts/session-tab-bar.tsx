import * as React from "react"
import { ChevronLeftIcon, ChevronRightIcon, PlusIcon, SidebarIcon, XIcon } from "lucide-react"
import { cn } from "@/lib/utils"
import { useI18n } from "@/i18n"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipKbd, TooltipTrigger } from "@/components/ui/tooltip"

export type SessionTab = {
  id: string
  title: string
  active: boolean
}

function TabBarButton({
  label,
  shortcut,
  disabled,
  onClick,
  children,
}: {
  label: string
  shortcut?: string
  disabled?: boolean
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
            disabled={disabled}
            onClick={onClick}
            className="shrink-0 text-muted-foreground"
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

function SessionTabButton({
  tab,
  onSelect,
  onClose,
}: {
  tab: SessionTab
  onSelect: (id: string) => void
  onClose: (id: string) => void
}) {
  const { t } = useI18n()
  const viewportRef = React.useRef<HTMLSpanElement>(null)
  const textRef = React.useRef<HTMLSpanElement>(null)
  const [distance, setDistance] = React.useState(0)

  const measure = React.useCallback(() => {
    const viewport = viewportRef.current
    const text = textRef.current
    if (!viewport || !text) return
    setDistance(Math.max(0, Math.ceil(text.scrollWidth - viewport.clientWidth)))
  }, [])

  React.useLayoutEffect(() => {
    measure()
    const observer = new ResizeObserver(measure)
    if (viewportRef.current) observer.observe(viewportRef.current)
    if (textRef.current) observer.observe(textRef.current)
    return () => observer.disconnect()
  }, [measure, tab.title])

  return (
    <div
      data-slot="session-tab"
      data-active={tab.active || undefined}
      role="tab"
      aria-selected={tab.active}
      aria-label={tab.title}
      tabIndex={tab.active ? 0 : -1}
      title={tab.title}
      onClick={() => onSelect(tab.id)}
      onKeyDown={(event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault()
          onSelect(tab.id)
        }
      }}
      className={cn(
        "group/session-tab relative flex h-full w-48 shrink-0 items-stretch text-ui transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset",
        tab.active
          ? "bg-background text-foreground shadow-raised"
          : "text-muted-foreground hover:bg-fill-hover hover:text-foreground",
      )}
    >
      <button
        type="button"
        tabIndex={-1}
        aria-hidden="true"
        className="flex h-full w-full min-w-0 items-center px-2.5 text-start outline-none"
      >
        <span ref={viewportRef} className="block min-w-0 flex-1 overflow-hidden whitespace-nowrap">
          <span
            ref={textRef}
            className={cn("inline-block whitespace-nowrap leading-none", distance > 0 && "session-tab-scroll")}
            style={{ "--session-tab-distance": `-${distance}px` } as React.CSSProperties}
          >
            {tab.title}
          </span>
        </span>
      </button>
      <button
        type="button"
        tabIndex={-1}
        aria-label={t("Close tab")}
        title={t("Close tab")}
        onClick={(event) => {
          event.stopPropagation()
          onClose(tab.id)
        }}
        className="group/close absolute inset-y-0 end-0 flex w-7 cursor-pointer items-center justify-center bg-transparent text-muted-foreground opacity-0 pointer-events-none transition-[opacity,background-color,color] duration-150 outline-none hover:bg-background hover:text-foreground group-hover/session-tab:pointer-events-auto group-hover/session-tab:opacity-100 focus-visible:pointer-events-auto focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
      >
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 -start-6 w-6 bg-gradient-to-r from-transparent to-background opacity-0 transition-opacity duration-150 group-hover/close:opacity-100"
        />
        <XIcon className="relative size-3.5" />
      </button>
    </div>
  )
}

export function SessionTabBar({
  sidebarOpen,
  onShowSidebar,
  tabs,
  onSelectTab,
  onCloseTab,
  onNewTab,
  onBack,
  onForward,
  canGoBack,
  canGoForward,
}: {
  sidebarOpen: boolean
  onShowSidebar: () => void
  tabs: SessionTab[]
  onSelectTab: (id: string) => void
  onCloseTab: (id: string) => void
  onNewTab: () => void
  onBack: () => void
  onForward: () => void
  canGoBack: boolean
  canGoForward: boolean
}) {
  const { t } = useI18n()

  return (
    <header
      data-slot="session-tab-bar"
      className={cn(
        "desktop-window-drag desktop-window-titlebar desktop-window-controls-right flex h-[var(--titlebar-height)] shrink-0 items-center bg-shell px-1.5",
        !sidebarOpen && "desktop-stage-needs-mac-controls",
      )}
    >
      {!sidebarOpen && (
        <TabBarButton label={t("Show sidebar")} shortcut="⌘B" onClick={onShowSidebar}>
          <SidebarIcon />
        </TabBarButton>
      )}

      <div className="flex shrink-0 items-center gap-0.5">
        <TabBarButton label={t("Navigate back")} disabled={!canGoBack} onClick={onBack}>
          <ChevronLeftIcon className="rtl:-scale-x-100" />
        </TabBarButton>
        <TabBarButton label={t("Navigate forward")} disabled={!canGoForward} onClick={onForward}>
          <ChevronRightIcon className="rtl:-scale-x-100" />
        </TabBarButton>
      </div>

      <div className="scrollbar-none flex h-full min-w-0 flex-1 items-stretch overflow-x-auto">
        <div className="flex h-full w-max items-stretch">
          {tabs.map((tab) => (
            <SessionTabButton key={tab.id} tab={tab} onSelect={onSelectTab} onClose={onCloseTab} />
          ))}
          <span className="flex h-full shrink-0 items-center px-1">
            <TabBarButton label={t("New chat")} onClick={onNewTab}>
              <PlusIcon />
            </TabBarButton>
          </span>
        </div>
      </div>
    </header>
  )
}
