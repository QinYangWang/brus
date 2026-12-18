export type ThinkingLevel = "off" | "minimal" | "low" | "medium" | "high" | "xhigh" | "max"

export type PiSettingsSnapshot = {
  defaultModel: string
  defaultThinkingLevel: ThinkingLevel
  steeringMode: "all" | "one-at-a-time"
  followUpMode: "all" | "one-at-a-time"
  hideThinkingBlock: boolean
  enableSkillCommands: boolean
  cacheWarming: "off" | "streaming" | "idle"
  transport: "auto" | "sse" | "websocket" | "websocket-cached"
  defaultTools: string[]
  compactionEnabled: boolean
  compactionReserveTokens: number
  compactionKeepRecentTokens: number
  retryEnabled: boolean
  retryMaxRetries: number
  sessionShareDestination: "auto" | "gist" | "radius"
  sessionDir: string
  shellPath: string
  shellCommandPrefix: string
  extensionPaths: string[]
  skillPaths: string[]
  promptTemplatePaths: string[]
  themePaths: string[]
  enableAnalytics: boolean
}

export type PiSettingsPatch = Partial<Omit<PiSettingsSnapshot, "sessionDir">>

export type PiModelInfo = {
  id: string
  modelId: string
  name: string
  provider: string
}

export type WorkspaceInfo = {
  name: string
  path: string
  branch: string
  branches: string[]
}

export type PromptRequest = {
  threadId: string
  text: string
  cwd: string
  modelId?: string
  thinkingLevel: ThinkingLevel
  sessionPath?: string
}

export type PiSessionSummary = {
  id: string
  path: string
  title: string
  modified: number
}

export type WorkspaceImport = {
  workspace: WorkspaceInfo
  sessions: PiSessionSummary[]
}

export type PiSessionSnapshot = {
  threadId: string
  sessionId: string
  sessionPath: string
  entries: (
    | { id: string; kind: "user" | "assistant" | "emphasis"; text: string; at: number }
    | { id: string; kind: "step"; icon: "terminal"; text: string; at: number; toolName?: string; target?: string; status?: "active" | "complete" | "error" }
  )[]
}

export type PiEvent =
  | { type: "run_start"; threadId: string }
  | { type: "run_end"; threadId: string; aborted: boolean }
  | { type: "text_delta"; threadId: string; delta: string }
  | { type: "tool_start"; threadId: string; callId: string; toolName: string; target?: string }
  | { type: "tool_end"; threadId: string; callId: string; toolName: string; isError: boolean }
  | { type: "notice"; threadId: string; message: string }
  | { type: "emphasis"; threadId: string; text: string }
  | { type: "error"; threadId: string; message: string }

export type MigrationCategoryInfo = {
  id: string
  count: number
  migrated?: boolean
}

export type MigrationState = {
  required: boolean
  categories: MigrationCategoryInfo[]
}

export type MigrationResolution =
  | { action: "migrate"; categories: string[] }
  | { action: "fresh" }

export type BootstrapState = WorkspaceImport & {
  models: PiModelInfo[]
  migration: MigrationState
}

export type TerminalCreateRequest = {
  id: string
  cwd: string
  cols: number
  rows: number
}

export type TerminalEvent =
  | { type: "data"; id: string; data: string }
  | { type: "exit"; id: string; exitCode: number }

export type WindowMenuAnchor = { x: number; y: number }

export type PiDesktopApi = {
  platform: NodeJS.Platform
  bootstrap: () => Promise<BootstrapState>
  getSettings: () => Promise<PiSettingsSnapshot>
  getMigrationOptions: () => Promise<MigrationState>
  resolveMigration: (resolution: MigrationResolution) => Promise<void>
  updateSettings: (patch: PiSettingsPatch) => Promise<PiSettingsSnapshot>
  selectWorkspace: () => Promise<WorkspaceImport | null>
  openSession: (threadId: string, sessionPath: string) => Promise<PiSessionSnapshot>
  prompt: (request: PromptRequest) => Promise<void>
  abort: (threadId: string) => Promise<void>
  deleteSession: (threadId: string, sessionPath?: string) => Promise<void>
  listFiles: (cwd: string) => Promise<string[]>
  readFile: (cwd: string, path: string) => Promise<string>
  terminalCreate: (request: TerminalCreateRequest) => Promise<void>
  terminalWrite: (id: string, data: string) => Promise<void>
  terminalResize: (id: string, cols: number, rows: number) => Promise<void>
  terminalClose: (id: string) => Promise<void>
  onTerminalEvent: (listener: (event: TerminalEvent) => void) => () => void
  openExternal: (url: string) => Promise<void>
  showAppMenu: (anchor: WindowMenuAnchor) => Promise<void>
  setWindowTheme: (theme: "light" | "dark") => Promise<void>
  onFullscreenChange: (listener: (fullscreen: boolean) => void) => () => void
  onEvent: (listener: (event: PiEvent) => void) => () => void
  onWorkspaceImport: (listener: (value: WorkspaceImport) => void) => () => void
  workspaceReady: () => void
}

export const IPC = {
  bootstrap: "pi:bootstrap",
  getSettings: "pi:get-settings",
  getMigrationOptions: "pi:get-migration-options",
  resolveMigration: "pi:resolve-migration",
  updateSettings: "pi:update-settings",
  selectWorkspace: "pi:select-workspace",
  openSession: "pi:open-session",
  workspaceImport: "workspace:import",
  workspaceReady: "workspace:ready",
  prompt: "pi:prompt",
  abort: "pi:abort",
  deleteSession: "pi:delete-session",
  listFiles: "workspace:list-files",
  readFile: "workspace:read-file",
  terminalCreate: "terminal:create",
  terminalWrite: "terminal:write",
  terminalResize: "terminal:resize",
  terminalClose: "terminal:close",
  terminalEvent: "terminal:event",
  openExternal: "shell:open-external",
  showAppMenu: "window:show-app-menu",
  setWindowTheme: "window:set-theme",
  fullscreenChanged: "window:fullscreen",
  event: "pi:event",
} as const
