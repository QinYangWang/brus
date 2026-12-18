"use client";

import * as React from "react"

import {
  ArrowLeftIcon,
  ArrowRightIcon,
  Columns2Icon,
  ExternalLinkIcon,
  FolderIcon,
  GlobeIcon,
  PanelRightIcon,
  PlusIcon,
  RotateCwIcon,
  RowsIcon,
  SquareTerminalIcon,
  TrashIcon,
  XIcon,
} from "lucide-react"
import { AgentCodeBlock } from "@/components/ui/agent-code-block"
import { Button } from "@/components/ui/button"
import { FileTree, type FileTreeNode } from "@/components/ui/file-tree"
import { Input } from "@/components/ui/input"
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@/components/ui/resizable"
import { ScrollArea } from "@/components/ui/scroll-area"
import { TabStrip, TabStripItem } from "@/components/ui/tab-strip"
import { TerminalPane } from "@/components/terminal-pane"
import { useI18n, type MessageKey } from "@/i18n"
import { Tooltip, TooltipContent, TooltipKbd, TooltipTrigger } from "@/components/ui/tooltip"

import { type TerminalTab } from "./workspace-store"

export type DockTab = "terminal" | "explorer" | "browser"

const TAB_META: Record<DockTab, { label: MessageKey; icon: React.ReactNode }> = {
  terminal: { label: "Terminal", icon: <SquareTerminalIcon /> },
  explorer: { label: "Files", icon: <FolderIcon /> },
  browser: { label: "Browser", icon: <GlobeIcon /> },
}

function DockIconButton({
  label,
  shortcut,
  pressed,
  onClick,
  children,
}: {
  label: string
  shortcut?: string
  pressed?: boolean
  onClick?: () => void
  children: React.ReactNode
}) {
  const { t } = useI18n()
  const translatedLabel = t(label as MessageKey)
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={translatedLabel}
            aria-pressed={pressed}
            onClick={onClick}
            className="text-muted-foreground"
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent side="bottom">
        {translatedLabel}
        {shortcut && <TooltipKbd>{shortcut}</TooltipKbd>}
      </TooltipContent>
    </Tooltip>
  )
}

function TerminalDock({
  terminals,
  onAddTerminal,
  onCloseTerminal,
  cwd,
  compact = false,
}: {
  terminals: TerminalTab[]
  onAddTerminal: () => void
  onCloseTerminal: (tabId: string) => void
  cwd: string
  compact?: boolean
}) {
  const [clearVersions, setClearVersions] = React.useState<Record<string, number>>({})
  const [activeId, setActiveId] = React.useState(terminals[0]?.id ?? "term-1")
  const [split, setSplit] = React.useState<"none" | "horizontal" | "vertical">("none")
  const order = terminals.map((t) => t.id)
  const current = terminals.find((t) => t.id === activeId) ?? terminals[0]
  const secondary = terminals.find((t) => t.id !== current?.id)

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex h-9 shrink-0 items-center gap-1 px-2">
        <TabStrip
          variant="pill"
          value={current?.id ?? null}
          onValueChange={setActiveId}
          onClose={onCloseTerminal}
          order={order}
          aria-label="Terminals"
          className="min-w-0 flex-1"
          actions={
            <DockIconButton label="New terminal" onClick={onAddTerminal}>
              <PlusIcon />
            </DockIconButton>
          }
        >
          {terminals.map((term) => (
            <TabStripItem key={term.id} value={term.id} icon={<SquareTerminalIcon />} closable={terminals.length > 1}>
              {term.title}
            </TabStripItem>
          ))}
        </TabStrip>
        {!compact && (
          <>
            <DockIconButton
              label="Split right"
              pressed={split === "horizontal"}
              onClick={() => setSplit((s) => (s === "horizontal" ? "none" : "horizontal"))}
            >
              <Columns2Icon />
            </DockIconButton>
            <DockIconButton
              label="Split down"
              pressed={split === "vertical"}
              onClick={() => setSplit((s) => (s === "vertical" ? "none" : "vertical"))}
            >
              <RowsIcon />
            </DockIconButton>
          </>
        )}
        {current && (
          <DockIconButton label="Clear terminal" onClick={() => setClearVersions((previous) => ({ ...previous, [current.id]: (previous[current.id] ?? 0) + 1 }))}>
            <TrashIcon />
          </DockIconButton>
        )}
      </div>

      <div className="min-h-0 flex-1">
        {split !== "none" && current && secondary && !compact ? (
          <ResizablePanelGroup direction={split} autoSaveId={`agent-workspace-term-${split}`}>
            <ResizablePanel id="term-a" minSize={20}>
              <TerminalPane id={current.id} cwd={cwd} clearVersion={clearVersions[current.id] ?? 0} />
            </ResizablePanel>
            <ResizableHandle />
            <ResizablePanel id="term-b" minSize={20}>
              <TerminalPane id={secondary.id} cwd={cwd} clearVersion={clearVersions[secondary.id] ?? 0} />
            </ResizablePanel>
          </ResizablePanelGroup>
        ) : current ? (
          <TerminalPane id={current.id} cwd={cwd} clearVersion={clearVersions[current.id] ?? 0} />
        ) : null}
      </div>
    </div>
  )
}

function buildFileTree(paths: string[]): FileTreeNode[] {
  const root: FileTreeNode[] = []
  for (const p of [...paths].sort()) {
    const parts = p.split("/")
    let level = root
    parts.forEach((name, i) => {
      const value = parts.slice(0, i + 1).join("/")
      const isFile = i === parts.length - 1
      let node = level.find((n) => n.value === value)
      if (!node) {
        node = { value, name, type: isFile ? "file" : "folder", children: isFile ? undefined : [] }
        level.push(node)
      }
      level = node.children ?? []
    })
  }
  const sort = (nodes: FileTreeNode[]): FileTreeNode[] =>
    nodes
      .sort((a, b) => (a.type === b.type ? a.name.localeCompare(b.name) : a.type === "folder" ? -1 : 1))
      .map((n) => (n.children ? { ...n, children: sort(n.children) } : n))
  return sort(root)
}

function FilesDock({
  files,
  fileContents,
  selectedFile,
  onSelectFile,
}: {
  files: string[]
  fileContents: Record<string, string>
  selectedFile: string | null
  onSelectFile: (path: string) => void
}) {
  const tree = React.useMemo(() => buildFileTree(files), [files])
  const [expanded, setExpanded] = React.useState<string[]>(["src", "src/tokens", "src/styles", "src/components"])
  const activeCode = selectedFile ? fileContents[selectedFile] ?? `// ${selectedFile}\n` : null

  return (
    <ResizablePanelGroup direction="vertical" autoSaveId="agent-workspace-files-v2">
      <ResizablePanel id="file-tree" defaultSize={selectedFile ? 42 : 100} minSize={18}>
        <div className="flex h-full flex-col">
          <div className="flex h-8 shrink-0 items-center justify-between px-3 text-ui-sm text-muted-foreground">
            <span className="truncate font-mono">workspace</span>
            <span className="font-mono text-ui-xs tabular-nums">{files.length} files</span>
          </div>
          <ScrollArea className="min-h-0 flex-1" viewportClassName="px-2 pb-2">
            <FileTree
              items={tree}
              value={selectedFile}
              onValueChange={(v, node) => {
                if (node.type === "file") onSelectFile(v)
              }}
              expanded={expanded}
              onExpandedChange={setExpanded}
              label="Workspace files"
            />
          </ScrollArea>
        </div>
      </ResizablePanel>
      <ResizableHandle />
      <ResizablePanel id="file-code" minSize={20} collapsible>
        {selectedFile ? (
          <ScrollArea className="h-full" viewportClassName="p-2">
            <AgentCodeBlock code={activeCode ?? ""} filename={selectedFile} maxHeight={2000} />
          </ScrollArea>
        ) : (
          <p className="p-6 text-center text-ui text-pretty text-muted-foreground">Select a file to inspect source.</p>
        )}
      </ResizablePanel>
    </ResizablePanelGroup>
  )
}

function BrowserDock({ initialUrl }: { initialUrl: string }) {
  const [url, setUrl] = React.useState("")
  const [draft, setDraft] = React.useState(initialUrl)
  const frameRef = React.useRef<HTMLIFrameElement>(null)

  React.useEffect(() => {
    setDraft(initialUrl)
  }, [initialUrl])

  return (
    <div className="flex h-full flex-col">
      <form
        className="flex h-10 shrink-0 items-center gap-1 px-2"
        onSubmit={(e) => {
          e.preventDefault()
          setUrl(/^https?:\/\//.test(draft) ? draft : `https://${draft}`)
        }}
      >
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label="Back"
          onClick={() => frameRef.current?.contentWindow?.history.back()}
          className="text-muted-foreground"
        >
          <ArrowLeftIcon className="rtl:-scale-x-100" />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label="Forward"
          onClick={() => frameRef.current?.contentWindow?.history.forward()}
          className="text-muted-foreground"
        >
          <ArrowRightIcon className="rtl:-scale-x-100" />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label="Reload preview"
          onClick={() => setUrl((u) => (u ? `${u.split("#")[0]}#${Date.now()}` : u))}
          className="text-muted-foreground"
        >
          <RotateCwIcon />
        </Button>
        <Input value={draft} onChange={(e) => setDraft(e.target.value)} aria-label="Address" className="h-7 flex-1" />
        {url && (
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label="Open in new tab"
            onClick={() => window.open(url, "_blank", "noopener")}
            className="text-muted-foreground"
          >
            <ExternalLinkIcon className="rtl:-scale-x-100" />
          </Button>
        )}
      </form>
      <div className="min-h-0 flex-1 border-t border-border">
        {url ? (
          <iframe
            ref={frameRef}
            title="Live browser preview"
            src={url}
            sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
            className="size-full bg-background"
          />
        ) : (
          <div className="flex h-full flex-col items-center justify-center gap-2 p-6 text-center">
            <GlobeIcon className="size-6 text-muted-foreground" />
            <p className="text-ui text-pretty text-muted-foreground">Enter a dev server URL and press Enter to preview.</p>
          </div>
        )}
      </div>
    </div>
  )
}

export function WorkspaceDock({
  tab,
  onTabChange,
  tabs,
  onTabsChange,
  onCollapse,
  terminals,
  onAddTerminal,
  onCloseTerminal,
  files,
  fileContents,
  selectedFile,
  onSelectFile,
  browserUrl,
  cwd,
  compact = false,
}: {
  tab: DockTab
  onTabChange: (tab: DockTab) => void
  tabs: DockTab[]
  onTabsChange: (tabs: DockTab[]) => void
  onCollapse: () => void
  terminals: TerminalTab[]
  onAddTerminal: () => void
  onCloseTerminal: (tabId: string) => void
  files: string[]
  fileContents: Record<string, string>
  selectedFile: string | null
  onSelectFile: (path: string) => void
  browserUrl: string
  cwd: string
  compact?: boolean
}) {
  const { t } = useI18n()
  const availableTabs: DockTab[] = ["terminal", "explorer", "browser"]
  const missing = availableTabs.filter((t) => !tabs.includes(t))

  return (
    <div data-slot="workspace-dock" className="flex h-full min-w-0 flex-col bg-background">
      <div className="flex h-11 shrink-0 items-center gap-1 border-b border-border px-2">
        <TabStrip
          variant="pill"
          value={tab}
          onValueChange={(v) => onTabChange(v as DockTab)}
          order={tabs}
          onReorder={(o) => onTabsChange(o as DockTab[])}
          onClose={(v) => {
            const next = tabs.filter((t) => t !== v)
            onTabsChange(next)
            if (!next.length) onCollapse()
            else if (v === tab) onTabChange(next[0])
          }}
          aria-label="Workspace panels"
          className="min-w-0 flex-1"
        >
          {tabs.map((panel) => (
            <TabStripItem key={panel} value={panel} icon={TAB_META[panel].icon}>
              {t(TAB_META[panel].label)}
            </TabStripItem>
          ))}
        </TabStrip>
        {missing.length > 0 && (
          <DockIconButton
            label={`Open ${TAB_META[missing[0]].label}`}
            onClick={() => {
              onTabsChange([...tabs, missing[0]])
              onTabChange(missing[0])
            }}
          >
            <PlusIcon />
          </DockIconButton>
        )}
        <DockIconButton label={compact ? "Close drawer" : "Hide panel"} shortcut={compact ? undefined : "⌘J"} onClick={onCollapse}>
          {compact ? <XIcon /> : <PanelRightIcon />}
        </DockIconButton>
      </div>

      <div className="min-h-0 flex-1">
        {tab === "terminal" && (
          <TerminalDock
            terminals={terminals}
            onAddTerminal={onAddTerminal}
            onCloseTerminal={onCloseTerminal}
            cwd={cwd}
            compact={compact}
          />
        )}
        {tab === "explorer" && (
          <FilesDock files={files} fileContents={fileContents} selectedFile={selectedFile} onSelectFile={onSelectFile} />
        )}
        {tab === "browser" && <BrowserDock initialUrl={browserUrl} />}
      </div>
    </div>
  )
}
