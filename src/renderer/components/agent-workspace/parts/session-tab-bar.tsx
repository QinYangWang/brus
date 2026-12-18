import * as React from "react"
import { ChevronLeftIcon, ChevronRightIcon, PlusIcon, SidebarIcon } from "lucide-react"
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

function SessionTabButton({ tab, onSelect }: { tab: SessionTab; onSelect: (id: string) => void }) {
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
    <button
      type="button"
      data-slot="session-tab"
      data-active={tab.active || undefined}
      aria-current={tab.active ? "page" : undefined}
      title={tab.title}
      onClick={() => onSelect(tab.id)}
      className={cn(
        "relative flex h-8 max-w-48 shrink-0 items-center rounded-lg border px-2.5 text-ui transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring",
        tab.active
          ? "border-border bg-background text-foreground shadow-raised"
          : "border-transparent text-muted-foreground hover:bg-fill-hover hover:text-foreground",
      )}
    >
      <span ref={viewportRef} className="block min-w-0 overflow-hidden whitespace-nowrap">
        <span
          ref={textRef}
          className={cn("inline-block whitespace-nowrap", distance > 0 && "session-tab-scroll")}
          style={{ "--session-tab-distance": `-${distance}px` } as React.CSSProperties}
        >
          {tab.title}
        </span>
      </span>
    </button>
  )
}

export function SessionTabBar({
  sidebarOpen,
  onShowSidebar,
  tabs,
  onSelectTab,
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
        "desktop-window-drag desktop-window-controls-right flex h-11 shrink-0 items-center gap-1 border-b border-border bg-shell px-1.5",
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

      <div className="scrollbar-none flex min-w-0 flex-1 items-center overflow-x-auto">
        <div className="flex w-max items-center gap-1">
          {tabs.map((tab) => (
            <SessionTabButton key={tab.id} tab={tab} onSelect={onSelectTab} />
          ))}
          <TabBarButton label={t("New chat")} onClick={onNewTab}>
            <PlusIcon />
          </TabBarButton>
        </div>
      </div>
    </header>
  )
}
