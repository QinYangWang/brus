import type { ModelProvider } from "./provider-icon"

export type RuntimeMode = "local"
export type AccessMode = "auto"
export type PreviewKind = "overview" | "billing" | "directory" | "portal" | "docs" | "custom"

export type HostProfile = {
  id: string
  name: string
  role: string
}

export type WorkspaceProject = {
  id: string
  name: string
  path: string
  branch: string
  branches: string[]
  defaultExpanded: boolean
}

export type AgentPreviewTab = {
  id: string
  title: string
  url: string
  kind: PreviewKind
  provider: ModelProvider
  modelLabel: string
  status: "checking" | "ready" | "idle"
}

export type SubagentTask = {
  id: string
  title: string
  provider: ModelProvider
  model: string
  previewTabId?: string
  status: "running" | "done"
}

export type EditedFile = {
  path: string
  oldText: string | null
  newText: string
}

export type WorkspaceOutput = {
  id: string
  title: string
  kind: "report" | "patch" | "note"
  updatedLabel: string
}

export type WorkspaceSource = {
  id: string
  label: string
  kind: "github" | "web" | "file"
  url?: string
  filePath?: string
}

export type TimelineEntry =
  | { id: string; kind: "user"; text: string }
  | { id: string; kind: "snapshot"; tabId: string; title: string; url: string; previewKind: PreviewKind }
  | { id: string; kind: "step"; icon: "key" | "flag" | "panel" | "terminal"; text: string; accentText?: string; toolName?: string; target?: string; status?: "active" | "complete" | "error" }
  | { id: string; kind: "assistant"; text: string; at: number }
  | { id: string; kind: "emphasis"; text: string; at: number }
  | { id: string; kind: "subagents"; heading: string; tasks: SubagentTask[] }
  | { id: string; kind: "edits"; files: EditedFile[]; undone?: boolean; at: number }

export type WorkspaceThread = {
  id: string
  projectId: string | null
  parentId?: string
  title: string
  updatedLabel?: string
  updatedAtLabel?: string
  pinned?: boolean
  archived?: boolean
  running?: boolean
  unread?: boolean
  previewTabIds?: string[]
  outputs?: WorkspaceOutput[]
  sources?: WorkspaceSource[]
  sessionPath?: string
  historyLoaded?: boolean
  entries: TimelineEntry[]
}

export type TerminalTab = {
  id: string
  title: string
}

export const HOSTS: HostProfile[] = [
  { id: "local", name: "Local", role: "This computer" },
]

export const EFFORT_LEVELS = [
  { value: "low", label: "Low" },
  { value: "medium", label: "Medium" },
  { value: "high", label: "High" },
]

export const RUNTIMES: { id: RuntimeMode; label: string; description: string }[] = [
  { id: "local", label: "Local", description: "Run Pi tools in the selected workspace" },
]

export const ACCESS_MODES = [
  { id: "auto", name: "Workspace", description: "Pi can read, edit and run commands in this workspace" },
] as const

export const SLASH_COMMANDS: { name: string; description: string; hint?: string }[] = []
