"use client";

import * as React from "react"

import {
  CheckIcon,
  ChevronDownIcon,
  CopyIcon,
  GitBranchIcon,
  SparklesIcon,
} from "lucide-react"
import { cn } from "@/lib/utils"
import { useI18n } from "@/i18n"
import { ActionSwapBlurIcon } from "@/components/ui/action-swap-blur"
import { Badge } from "@/components/ui/badge"
import { EditedFilesCard } from "@/components/ui/edited-files-card"
import { Loader } from "@/components/ui/loader"
import { MessageAction, MessageActions } from "@/components/ui/message"
import { StreamingResponse } from "@/components/ui/streaming-response"
import { AgentActivity, type AgentActivityItem } from "@/components/ui/agent-activity"

import { TimelineSnapshotCard } from "./floating-previews"
import { ProviderIcon } from "./provider-icon"
import type { EditedFile, PreviewKind, TimelineEntry, WorkspaceThread } from "./workspace-store"

const clockFormatter = new Intl.DateTimeFormat("en-GB", {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
  timeZone: "UTC",
})

const formatClock = (ms: number) => clockFormatter.format(ms)

function SubagentGroup({
  entry,
  focusedTabId,
  onSelectSubagentTab,
}: {
  entry: Extract<TimelineEntry, { kind: "subagents" }>
  focusedTabId: string | null
  onSelectSubagentTab: (tabId: string) => void
}) {
  const [expanded, setExpanded] = React.useState(true)
  return (
    <div data-slot="subagent-tree" className="flex flex-col gap-1.5">
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded((v) => !v)}
        className="inline-flex w-fit cursor-pointer items-center gap-1.5 rounded-md py-0.5 text-ui text-muted-foreground transition-colors duration-150 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
      >
        <GitBranchIcon className="size-3.5 shrink-0" />
        <span>{entry.heading}</span>
        <ChevronDownIcon
          className={cn("size-3.5 transition-transform duration-150", !expanded && "-rotate-90 rtl:rotate-90")}
        />
      </button>

      {expanded && (
        <div className="relative ms-1.5 flex flex-col gap-1 border-s border-border ps-4">
          {entry.tasks.map((task) => {
            const focused = !!task.previewTabId && task.previewTabId === focusedTabId
            return (
              <div key={task.id} className="relative flex items-center gap-2">
                <span aria-hidden className="absolute -start-4 top-1/2 h-px w-3 bg-border" />
                <button
                  type="button"
                  onClick={() => task.previewTabId && onSelectSubagentTab(task.previewTabId)}
                  className={cn(
                    "flex min-w-0 flex-1 cursor-pointer items-center justify-between gap-3 rounded-lg px-2 py-1 text-start text-ui transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring",
                    focused ? "bg-fill-active text-foreground" : "hover:bg-fill-hover",
                  )}
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <SparklesIcon className="size-3.5 shrink-0 text-muted-foreground" />
                    <span className="shrink-0 text-muted-foreground">Spawned</span>
                    <ProviderIcon provider={task.provider} className="size-3.5 shrink-0" />
                    <span className="truncate font-medium text-foreground">{task.title}</span>
                  </span>

                  <Badge variant="chip" size="sm" className="shrink-0">
                    <span className="inline-flex items-center gap-1.5">
                      <ProviderIcon provider={task.provider} className="size-3" />
                      <span>{task.model}</span>
                      {task.status === "running" && (
                        <Loader variant="ring" size="sm" label="Running" className="size-2.5 text-muted-foreground" />
                      )}
                    </span>
                  </Badge>
                </button>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

function AssistantBlock({ entry, running, onFork }: { entry: Extract<TimelineEntry, { kind: "assistant" }>; running: boolean; onFork: () => void }) {
  const { t } = useI18n()
  const [copied, setCopied] = React.useState(false)
  return (
    <div className="group/msg flex flex-col gap-1.5">
      <StreamingResponse
        text={entry.text}
        status={running ? "streaming" : "complete"}
        showActions={false}
      />
      <MessageActions visible={!running} className="-ms-1.5 mt-0">
        <MessageAction
          label={copied ? t("Copied") : t("Copy")}
          onClick={() => {
            void navigator.clipboard?.writeText(entry.text)
            setCopied(true)
            window.setTimeout(() => setCopied(false), 1400)
          }}
        >
          <ActionSwapBlurIcon value={copied ? "copied" : "copy"} className="size-3.5">
            {copied ? <CheckIcon /> : <CopyIcon />}
          </ActionSwapBlurIcon>
        </MessageAction>
        <MessageAction label={t("Duplicate thread")} onClick={onFork}>
          <GitBranchIcon />
        </MessageAction>
        <time className="ms-1.5 text-ui-xs text-muted-foreground tabular-nums">{formatClock(entry.at)}</time>
      </MessageActions>
    </div>
  )
}

export function TimelineView({
  thread,
  focusedTabId,
  onSelectSubagentTab,
  onExpandSnapshot,
  onUndoEdits,
  onReviewEdits,
  onRevealFile,
  onForkThread,
}: {
  thread: WorkspaceThread
  focusedTabId: string | null
  onSelectSubagentTab: (tabId: string) => void
  onExpandSnapshot: (snap: { id: string; title: string; url: string; kind: PreviewKind }) => void
  onUndoEdits: (entryId: string) => void
  onReviewEdits: (files: EditedFile[]) => void
  onRevealFile: (path: string) => void
  onForkThread: (entryId: string, summaryText: string) => void
}) {
  const latestAssistantId = thread.entries.findLast((entry) => entry.kind === "assistant")?.id
  return (
    <div className="flex flex-col gap-3.5">
      {/* Entries */}
      <div className="flex flex-col gap-3">
        {thread.entries.map((entry, index) => {
          switch (entry.kind) {
            case "user":
              return (
                <div key={entry.id} className="flex justify-end">
                  <div className="max-w-4/5 rounded-2xl bg-secondary px-3.5 py-2 text-ui-lg leading-relaxed text-pretty whitespace-pre-wrap text-foreground">
                    {entry.text}
                  </div>
                </div>
              )
            case "snapshot":
              return (
                <TimelineSnapshotCard
                  key={entry.id}
                  title={entry.title}
                  url={entry.url}
                  kind={entry.previewKind}
                  onExpand={() =>
                    onExpandSnapshot({ id: entry.tabId, title: entry.title, url: entry.url, kind: entry.previewKind })
                  }
                />
              )
            case "step": {
              if (thread.entries[index - 1]?.kind === "step") return null
              const steps = []
              for (let cursor = index; cursor < thread.entries.length && thread.entries[cursor].kind === "step"; cursor++) {
                steps.push(thread.entries[cursor] as Extract<TimelineEntry, { kind: "step" }>)
              }
              const items: AgentActivityItem[] = steps.map((step) => {
                const label = <>{step.text}{step.accentText && <span className="font-medium text-primary-text">{step.accentText}</span>}</>
                if (!step.toolName) return { id: step.id, type: "step", label, status: step.status }
                return {
                  id: step.id,
                  type: "tool",
                  action: step.toolName === "bash" ? "run" : step.toolName,
                  target: step.target ?? step.toolName,
                  status: step.status,
                }
              })
              return (
                <AgentActivity
                  key={entry.id}
                  items={items}
                  status={thread.running && index + steps.length === thread.entries.length ? "working" : "complete"}
                  defaultOpen={false}
                  collapseOnComplete
                />
              )
            }
            case "assistant":
              return (
                <AssistantBlock
                  key={entry.id}
                  entry={entry}
                  running={!!thread.running && entry.id === latestAssistantId}
                  onFork={() => onForkThread(entry.id, entry.text)}
                />
              )
            case "emphasis":
              return (
                <div key={entry.id} data-slot="pi-emphasis" className="flex">
                  <Badge variant="chip" size="sm" className="bg-primary-subtle text-primary-text">
                    <SparklesIcon />
                    <span>{entry.text}</span>
                  </Badge>
                </div>
              )
            case "subagents":
              return (
                <SubagentGroup
                  key={entry.id}
                  entry={entry}
                  focusedTabId={focusedTabId}
                  onSelectSubagentTab={onSelectSubagentTab}
                />
              )
            case "edits":
              return (
                <EditedFilesCard
                  key={entry.id}
                  defaultOpen={false}
                  files={entry.files}
                  title={entry.undone ? `Reverted ${entry.files.length} files` : undefined}
                  onUndo={entry.undone ? undefined : () => onUndoEdits(entry.id)}
                  onReview={() => onReviewEdits(entry.files)}
                  onRevealFile={onRevealFile}
                />
              )
            default:
              return null
          }
        })}
      </div>
    </div>
  )
}
