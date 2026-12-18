"use client";

import * as React from "react"

import {
  FileIcon,
  GitBranchIcon,
  GlobeIcon,
  MaximizeIcon,
  PlusIcon,
  XIcon,
} from "lucide-react"
import { cn } from "@/lib/utils"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Loader } from "@/components/ui/loader"

import { ProviderIcon } from "./provider-icon"
import type {
  AgentPreviewTab,
  PreviewKind,
  SubagentTask,
  WorkspaceOutput,
  WorkspaceSource,
} from "./workspace-store"

/** Miniature web application surfaces rendered cleanly inside cards using theme tokens only. */
export function PreviewCardArtwork({ kind, title, url }: { kind: PreviewKind; title: string; url: string }) {
  if (kind === "overview") {
    return (
      <div className="flex h-full flex-col bg-background p-2.5 text-foreground select-none">
        <div className="flex items-center justify-between gap-2 pb-2 text-ui-2xs text-muted-foreground">
          <span className="font-mono truncate">{url}</span>
          <span className="rounded-full bg-secondary px-1.5 py-0.5 font-medium text-foreground">Staging</span>
        </div>
        <div className="grid flex-1 grid-cols-[1.25fr_1fr] gap-2 rounded-lg bg-info p-2.5 text-info-foreground">
          <div className="flex flex-col justify-between">
            <div className="text-ui-sm font-semibold text-balance">Surface Token Audit</div>
            <div className="flex items-baseline gap-1 font-mono text-xl font-semibold tabular-nums">
              <span>98%</span>
              <span className="text-ui-2xs font-normal opacity-80">pass</span>
            </div>
          </div>
          <div className="flex flex-col justify-between rounded-md bg-background/95 p-2 text-foreground shadow-raised">
            <div className="text-ui-2xs font-medium text-muted-foreground">Active targets</div>
            <div className="flex flex-col gap-1">
              <div className="h-1.5 w-full rounded-full bg-primary/80" />
              <div className="h-1.5 w-3/4 rounded-full bg-muted" />
            </div>
            <div className="h-4 w-full rounded-sm bg-primary" />
          </div>
        </div>
      </div>
    )
  }

  if (kind === "billing") {
    return (
      <div className="flex h-full flex-col justify-between bg-surface-standout p-3 text-standout-foreground select-none dark:bg-background dark:text-foreground">
        <div className="flex items-center justify-between gap-2">
          <span className="font-mono text-ui-xs opacity-75">PLANS & CREDITS</span>
          <span className="rounded-full bg-standout-foreground/15 px-2 py-0.5 text-ui-2xs font-medium dark:bg-secondary">Dark surface</span>
        </div>
        <div className="mx-auto flex w-4/5 flex-col gap-2 rounded-xl bg-standout-foreground/10 p-3 dark:bg-muted/75">
          <div className="text-ui-sm font-medium">Confirm seat allocation</div>
          <div className="h-5 rounded-md bg-standout-foreground/12 px-2 py-1 font-mono text-ui-2xs opacity-80 dark:bg-background/75">
            enterprise-staging
          </div>
          <div className="flex h-5 items-center justify-center rounded-md bg-destructive text-ui-2xs font-medium text-destructive-foreground">
            Verify contrast
          </div>
        </div>
        <div className="font-mono text-ui-2xs opacity-60 tabular-nums">{url}</div>
      </div>
    )
  }

  if (kind === "directory") {
    return (
      <div className="flex h-full gap-2 bg-shell p-2.5 text-foreground select-none">
        <div className="flex w-16 shrink-0 flex-col gap-1.5 rounded-lg bg-card p-1.5 shadow-raised">
          <div className="h-2 w-10 rounded-sm bg-foreground/75" />
          <div className="h-2 w-12 rounded-sm bg-primary/25" />
          <div className="h-2 w-9 rounded-sm bg-muted" />
          <div className="h-2 w-11 rounded-sm bg-muted" />
        </div>
        <div className="flex min-w-0 flex-1 flex-col gap-2 rounded-lg bg-card p-2 shadow-raised">
          <div className="flex items-center justify-between gap-2">
            <span className="truncate text-ui-xs font-medium">{title}</span>
            <span className="rounded-full bg-success-subtle px-1.5 py-0.5 text-ui-2xs font-medium text-success-text">OK</span>
          </div>
          <div className="grid grid-cols-3 gap-1.5">
            <div className="h-7 rounded-md bg-muted/70 p-1">
              <div className="h-1.5 w-6 rounded-sm bg-foreground/30" />
            </div>
            <div className="h-7 rounded-md bg-muted/70 p-1">
              <div className="h-1.5 w-8 rounded-sm bg-primary/35" />
            </div>
            <div className="h-7 rounded-md bg-muted/70 p-1">
              <div className="h-1.5 w-5 rounded-sm bg-foreground/30" />
            </div>
          </div>
          <div className="mt-auto flex flex-col gap-1">
            <div className="h-1.5 w-full rounded-full bg-muted" />
            <div className="h-1.5 w-2/3 rounded-full bg-muted" />
          </div>
        </div>
      </div>
    )
  }

  if (kind === "portal" || kind === "docs") {
    return (
      <div className="flex h-full flex-col gap-2 bg-background p-2.5 text-foreground select-none">
        <div className="flex items-center justify-between rounded-lg bg-info-subtle px-2.5 py-2">
          <div className="min-w-0">
            <div className="truncate text-ui-xs font-semibold text-info-text">{title}</div>
            <div className="truncate font-mono text-ui-2xs text-muted-foreground">v2.5 token release gate</div>
          </div>
          <span className="rounded-md bg-warning px-1.5 py-0.5 text-ui-2xs font-medium text-warning-foreground">Review</span>
        </div>
        <div className="grid flex-1 grid-cols-3 gap-1.5">
          <div className="flex flex-col justify-between rounded-lg bg-muted/65 p-2">
            <div className="size-3.5 rounded-sm bg-primary/70" />
            <div className="h-1.5 w-full rounded-full bg-foreground/20" />
          </div>
          <div className="flex flex-col justify-between rounded-lg bg-muted/65 p-2">
            <div className="size-3.5 rounded-sm bg-chart-2" />
            <div className="h-1.5 w-4/5 rounded-full bg-foreground/20" />
          </div>
          <div className="flex flex-col justify-between rounded-lg bg-muted/65 p-2">
            <div className="size-3.5 rounded-sm bg-chart-3" />
            <div className="h-1.5 w-3/4 rounded-full bg-foreground/20" />
          </div>
        </div>
      </div>
    )
  }

  return (
    <div className="flex h-full flex-col items-center justify-center gap-1.5 bg-shell p-4 text-center">
      <GlobeIcon className="size-5 text-muted-foreground" />
      <div className="max-w-full truncate text-ui-sm font-medium text-foreground">{title}</div>
      <div className="max-w-full truncate font-mono text-ui-2xs text-muted-foreground">{url}</div>
    </div>
  )
}

export function TimelineSnapshotCard({
  title,
  url,
  kind,
  onExpand,
}: {
  title: string
  url: string
  kind: PreviewKind
  onExpand?: () => void
}) {
  return (
    <button
      type="button"
      onClick={onExpand}
      className="group relative w-full max-w-sm cursor-pointer overflow-hidden rounded-2xl bg-card text-start shadow-raised transition-shadow duration-150 outline-none hover:shadow-raised-hover focus-visible:ring-2 focus-visible:ring-ring"
    >
      <div className="h-36 overflow-hidden">
        <PreviewCardArtwork kind={kind} title={title} url={url} />
      </div>
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 z-10 rounded-2xl shadow-border"
      />
    </button>
  )
}

function SourceKindIcon({ kind }: { kind: WorkspaceSource["kind"] }) {
  if (kind === "github") return <GitBranchIcon className="size-4 shrink-0 text-muted-foreground" />
  if (kind === "web") return <GlobeIcon className="size-4 shrink-0 text-muted-foreground" />
  return <FileIcon className="size-4 shrink-0 text-muted-foreground" />
}

export function WorkspaceSummaryCard({
  outputs,
  subagents,
  sources,
  onCreateOutput,
  onRemoveOutput,
  onOpenOutput,
  onSelectSubagentTab,
  onAddSource,
  onOpenSource,
  className,
}: {
  outputs: WorkspaceOutput[]
  subagents: SubagentTask[]
  sources: WorkspaceSource[]
  onCreateOutput: () => void
  onRemoveOutput: (outputId: string) => void
  onOpenOutput: (output: WorkspaceOutput) => void
  onSelectSubagentTab: (tabId: string) => void
  onAddSource: () => void
  onOpenSource: (source: WorkspaceSource) => void
  className?: string
}) {
  const [subagentsExpanded, setSubagentsExpanded] = React.useState(false)
  const [sourcesExpanded, setSourcesExpanded] = React.useState(false)

  const doneCount = subagents.filter((s) => s.status === "done").length
  const runningCount = subagents.length - doneCount
  const subagentSummary =
    runningCount === 0
      ? `${doneCount} completed`
      : doneCount > 0
        ? `${doneCount} completed · ${runningCount} running`
        : `${runningCount} active`

  const visibleSources = sourcesExpanded ? sources : sources.slice(0, 2)

  return (
    <div
      data-slot="workspace-summary-card"
      className={cn(
        "pointer-events-auto relative shrink-0 overflow-hidden rounded-2xl bg-card shadow-raised",
        className,
      )}
    >
      <div className="flex flex-col divide-y divide-border">
        {/* Outputs section */}
        <section aria-label="Outputs" className="px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-ui-xs font-medium text-muted-foreground">Outputs</span>
            <button
              type="button"
              aria-label="Create output"
              data-slot="summary-create-output-btn"
              onClick={onCreateOutput}
              className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted-foreground transition-colors duration-150 outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            >
              <PlusIcon className="size-3.5" />
            </button>
          </div>
          {outputs.length === 0 ? (
            <button
              type="button"
              onClick={onCreateOutput}
              className="mt-2 w-full cursor-pointer rounded-md text-start text-ui text-muted-foreground transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            >
              Create output
            </button>
          ) : (
            <div className="mt-2 flex flex-col gap-1">
              {outputs.map((output) => (
                <div key={output.id} data-slot="summary-output-item" className="group/output flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => onOpenOutput(output)}
                    className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-md py-0.5 text-start text-ui text-foreground/90 transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    <FileIcon className="size-3.5 shrink-0 text-muted-foreground" />
                    <span className="min-w-0 flex-1 truncate">{output.title}</span>
                    <span className="shrink-0 font-mono text-ui-2xs text-muted-foreground tabular-nums">
                      {output.updatedLabel}
                    </span>
                  </button>
                  <button
                    type="button"
                    aria-label={`Remove ${output.title}`}
                    onClick={() => onRemoveOutput(output.id)}
                    className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted-foreground opacity-0 transition-[opacity,background-color,color] duration-150 outline-none group-hover/output:opacity-100 hover:bg-fill-hover hover:text-foreground focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    <XIcon className="size-3" />
                  </button>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* Subagents section */}
        <section aria-label="Subagents" className="px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-ui-xs font-medium text-muted-foreground">Subagents</span>
          </div>
          {subagents.length === 0 ? (
            <p className="mt-2 text-ui text-muted-foreground">No subagents yet</p>
          ) : (
            <div className="mt-2 flex flex-col gap-2">
              <button
                type="button"
                aria-expanded={subagentsExpanded}
                data-slot="summary-subagents-toggle"
                onClick={() => setSubagentsExpanded((v) => !v)}
                className="flex w-full cursor-pointer items-center gap-2 rounded-md py-0.5 text-start text-ui text-foreground/90 transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
              >
                <span className="flex items-center gap-1.5">
                  {subagents.map((task) => (
                    <ProviderIcon key={task.id} provider={task.provider} className="size-4 shrink-0" />
                  ))}
                </span>
                <span className="min-w-0 truncate tabular-nums">{subagentSummary}</span>
              </button>

              {subagentsExpanded && (
                <div className="flex flex-col gap-1">
                  {subagents.map((task) => (
                    <button
                      key={task.id}
                      type="button"
                      onClick={() => task.previewTabId && onSelectSubagentTab(task.previewTabId)}
                      className="flex min-w-0 cursor-pointer items-center gap-2 rounded-md px-1.5 py-1 text-start text-ui-xs text-foreground/85 transition-colors duration-150 outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                    >
                      <ProviderIcon provider={task.provider} className="size-3.5 shrink-0" />
                      <span className="min-w-0 flex-1 truncate">{task.title}</span>
                      {task.status === "running" ? (
                        <Loader variant="ring" size="sm" label="Running" className="size-3 shrink-0 text-success-text" />
                      ) : (
                        <span className="shrink-0 font-mono text-ui-2xs text-muted-foreground">{task.model}</span>
                      )}
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}
        </section>

        {/* Sources section */}
        <section aria-label="Sources" className="px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-ui-xs font-medium text-muted-foreground">Sources</span>
            <button
              type="button"
              aria-label="Add source"
              data-slot="summary-add-source-btn"
              onClick={onAddSource}
              className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted-foreground transition-colors duration-150 outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            >
              <PlusIcon className="size-3.5" />
            </button>
          </div>
          {sources.length === 0 ? (
            <button
              type="button"
              onClick={onAddSource}
              className="mt-2 w-full cursor-pointer rounded-md text-start text-ui text-muted-foreground transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            >
              Add source
            </button>
          ) : (
            <div className="mt-2 flex flex-col gap-1.5">
              {visibleSources.map((source) => (
                <button
                  key={source.id}
                  type="button"
                  data-slot="summary-source-item"
                  onClick={() => onOpenSource(source)}
                  className="flex min-w-0 cursor-pointer items-center gap-2 rounded-md py-0.5 text-start text-ui text-foreground/85 transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <SourceKindIcon kind={source.kind} />
                  <span className="min-w-0 flex-1 truncate">{source.label}</span>
                </button>
              ))}
              {sources.length > 2 && (
                <button
                  type="button"
                  data-slot="summary-sources-toggle-btn"
                  onClick={() => setSourcesExpanded((v) => !v)}
                  className="flex w-full cursor-pointer items-center gap-2 rounded-md py-0.5 text-start text-ui text-muted-foreground transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <GitBranchIcon className="size-4 shrink-0" />
                  <span>{sourcesExpanded ? "Show less" : "View all"}</span>
                </button>
              )}
            </div>
          )}
        </section>
      </div>

      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 z-10 rounded-2xl shadow-border"
      />
    </div>
  )
}

export function FloatingPreviews({
  outputs,
  subagents,
  sources,
  onCreateOutput,
  onRemoveOutput,
  onOpenOutput,
  onAddSource,
  onOpenSource,
  tabs,
  focusedTabId,
  onFocusTab,
  onExpandTab,
  onCloseTab,
}: {
  outputs: WorkspaceOutput[]
  subagents: SubagentTask[]
  sources: WorkspaceSource[]
  onCreateOutput: () => void
  onRemoveOutput: (outputId: string) => void
  onOpenOutput: (output: WorkspaceOutput) => void
  onAddSource: () => void
  onOpenSource: (source: WorkspaceSource) => void
  tabs: AgentPreviewTab[]
  focusedTabId: string | null
  onFocusTab: (tabId: string) => void
  onExpandTab: (tab: AgentPreviewTab) => void
  onCloseTab: (tabId: string) => void
}) {
  return (
    <aside
      data-slot="floating-previews"
      aria-label="Workspace summary and previews"
      className="pointer-events-none scrollbar-thin absolute inset-y-1 end-1 z-20 hidden w-80 flex-col gap-3 overflow-y-auto p-3 lg:flex"
    >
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

      {tabs.map((tab) => {
        const focused = tab.id === focusedTabId
        return (
          <div
            key={tab.id}
            data-slot="floating-preview-card"
            data-tab-id={tab.id}
            data-focused={focused || undefined}
            className={cn(
              "pointer-events-auto relative flex shrink-0 flex-col rounded-2xl bg-card shadow-raised transition-[box-shadow,opacity] duration-150 hover:shadow-raised-hover",
              focused && "ring-2 ring-primary/50",
            )}
          >
            <div className="flex flex-col overflow-hidden rounded-2xl">
              <div className="flex h-8 shrink-0 items-center gap-1.5 border-b border-border bg-shell px-2.5">
                <ProviderIcon provider={tab.provider} className="size-3.5 shrink-0" />
                <button
                  type="button"
                  onClick={() => onFocusTab(tab.id)}
                  className="min-w-0 flex-1 cursor-pointer truncate text-start text-ui-xs font-medium text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {tab.title}
                </button>
                <button
                  type="button"
                  aria-label={`Expand ${tab.title}`}
                  onClick={() => onExpandTab(tab)}
                  className="relative inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-lg text-muted-foreground transition-colors duration-150 outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <MaximizeIcon className="size-3" />
                </button>
                <button
                  type="button"
                  aria-label={`Close ${tab.title}`}
                  onClick={() => onCloseTab(tab.id)}
                  className="relative inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-lg text-muted-foreground transition-colors duration-150 outline-none hover:bg-fill-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <XIcon className="size-3" />
                </button>
              </div>

              <button
                type="button"
                onClick={() => onExpandTab(tab)}
                aria-label={`Preview ${tab.title}`}
                className="h-36 w-full cursor-pointer overflow-hidden text-start outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
              >
                <PreviewCardArtwork kind={tab.kind} title={tab.title} url={tab.url} />
              </button>
            </div>

            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 z-10 rounded-2xl shadow-border"
            />
          </div>
        )
      })}
    </aside>
  )
}

export function PreviewExpandedDialog({
  tab,
  onClose,
  onOpenInDockBrowser,
}: {
  tab: AgentPreviewTab | null
  onClose: () => void
  onOpenInDockBrowser: (tab: AgentPreviewTab) => void
}) {
  return (
    <Dialog open={tab !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-2xl">
        {tab && (
          <>
            <DialogHeader>
              <DialogTitle>
                <span className="flex items-center gap-2 icon-bold">
                  <ProviderIcon provider={tab.provider} className="size-4" />
                  <span>{tab.title}</span>
                  <Badge variant="chip" size="sm">
                    {tab.modelLabel}
                  </Badge>
                </span>
              </DialogTitle>
              <DialogDescription>
                <span className="font-mono text-ui-xs">{tab.url}</span>
              </DialogDescription>
            </DialogHeader>
            <div className="h-72 overflow-hidden rounded-xl bg-card shadow-raised">
              <PreviewCardArtwork kind={tab.kind} title={tab.title} url={tab.url} />
            </div>
            <div className="flex items-center justify-end gap-2">
              <Button variant="outline" size="sm" onClick={onClose}>
                Close
              </Button>
              <Button
                variant="default"
                size="sm"
                onClick={() => {
                  onOpenInDockBrowser(tab)
                  onClose()
                }}
              >
                <GlobeIcon data-icon="inline-start" />
                Open in Dock Browser
              </Button>
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
