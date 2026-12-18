import path from "node:path"
import { statSync } from "node:fs"
import {
  app,
  BrowserWindow,
  dialog,
  ipcMain,
  Menu,
  nativeTheme,
  shell,
  type MenuItemConstructorOptions,
} from "electron"
import { AgentController } from "./agent"
import { configureBrusAgentDirectory, getBrusMigrationOptions, prepareBrusAgentDirectory, resolveBrusMigration } from "./agent-directory"
import { SettingsController } from "./settings"
import { TerminalController } from "./terminal"
import { listFiles, readWorkspaceFile, readWorkspaceImport } from "./workspace"
import { IPC, type MigrationResolution, type MigrationState, type PiSettingsPatch, type PromptRequest, type TerminalCreateRequest, type WindowMenuAnchor, type WorkspaceImport } from "../shared/ipc"

app.setName("Brus")
configureBrusAgentDirectory()

const isMac = process.platform === "darwin"
const TITLE_BAR_HEIGHT = 40
const TITLE_BAR_COLOR = nativeTheme.shouldUseDarkColors ? "#000000" : "#f7f7f7"
const TITLE_BAR_SYMBOL_COLOR = nativeTheme.shouldUseDarkColors ? "#f2f2f2" : "#242424"
const menuTemplate: MenuItemConstructorOptions[] = [
  ...(isMac ? [{
    label: "Brus",
    submenu: [
      { role: "about" },
      { type: "separator" },
      { role: "services" },
      { type: "separator" },
      { role: "hide" },
      { role: "hideOthers" },
      { role: "unhide" },
      { type: "separator" },
      { role: "quit" },
    ],
  } as MenuItemConstructorOptions] : []),
  { label: "File", submenu: [isMac ? { role: "close" } : { role: "quit" }] },
  { role: "editMenu" },
  { role: "viewMenu" },
  { role: "windowMenu" },
]
const applicationMenu = Menu.buildFromTemplate(menuTemplate)

const agents = new AgentController()
const terminals = new TerminalController()
const defaultWorkspace = process.env.PI_WORKSPACE ?? (app.isPackaged ? app.getPath("home") : process.cwd())
let settings: SettingsController
let agentReady: Promise<void> = Promise.resolve()
let migrationState: MigrationState = { required: false, categories: [] }
const pendingImports = new Map<string, WorkspaceImport>()
const hasSingleInstanceLock = app.requestSingleInstanceLock()
if (!hasSingleInstanceLock) app.quit()

function flushImports(window: BrowserWindow) {
  if (window.isDestroyed() || window.webContents.isLoading()) return
  for (const [directory, value] of pendingImports) {
    window.webContents.send(IPC.workspaceImport, value)
    pendingImports.delete(directory)
  }
}

async function importDirectory(directory: string) {
  await app.whenReady()
  await agentReady
  const stat = statSync(directory)
  if (!stat.isDirectory()) return
  const value = await readWorkspaceImport(directory)
  if (process.env.BRUS_DEBUG) console.log("Import workspace", directory, value.sessions.length, "sessions")
  pendingImports.set(directory, value)
  for (const window of BrowserWindow.getAllWindows()) flushImports(window)
}

function directoryArgument(arguments_: string[]) {
  for (const argument of [...arguments_].reverse()) {
    if (!argument || argument.startsWith("-") || argument === ".") continue
    try {
      const candidate = path.resolve(argument)
      if (statSync(candidate).isDirectory()) return candidate
    } catch {
      // Not a directory argument.
    }
  }
  return null
}

app.on("open-file", (event, directory) => {
  event.preventDefault()
  void importDirectory(directory).catch((error) => console.error("Failed to import folder", error))
})

app.on("second-instance", (_event, commandLine) => {
  const window = BrowserWindow.getAllWindows()[0]
  if (window) {
    if (window.isMinimized()) window.restore()
    window.focus()
  }
  const directory = directoryArgument(commandLine.slice(1))
  if (directory) void importDirectory(directory).catch((error) => console.error("Failed to import folder", error))
})

function assertDirectory(directory: string) {
  if (!path.isAbsolute(directory)) throw new Error("Workspace path must be absolute")
}

function createWindow() {
  const window = new BrowserWindow({
    width: 1440,
    height: 920,
    minWidth: 900,
    minHeight: 640,
    title: "Brus",
    backgroundColor: nativeTheme.shouldUseDarkColors ? "#151515" : "#f7f7f7",
    titleBarStyle: "hidden",
    trafficLightPosition: isMac ? { x: 14, y: Math.round((TITLE_BAR_HEIGHT - 12) / 2) } : undefined,
    titleBarOverlay: isMac ? undefined : {
      color: TITLE_BAR_COLOR,
      symbolColor: TITLE_BAR_SYMBOL_COLOR,
      height: TITLE_BAR_HEIGHT,
    },
    autoHideMenuBar: !isMac,
    show: false,
    webPreferences: {
      preload: path.join(import.meta.dirname, "../preload/index.mjs"),
      contextIsolation: true,
      nodeIntegration: false,
      // electron-vite emits an ESM preload; sandboxed preloads only support CJS.
      sandbox: false,
    },
  })

  window.once("ready-to-show", () => window.show())
  window.on("enter-full-screen", () => window.webContents.send(IPC.fullscreenChanged, true))
  window.on("leave-full-screen", () => window.webContents.send(IPC.fullscreenChanged, false))
  window.webContents.setWindowOpenHandler(({ url }) => {
    if (/^https?:\/\//.test(url)) void shell.openExternal(url)
    return { action: "deny" }
  })

  if (process.env.ELECTRON_RENDERER_URL) {
    void window.loadURL(process.env.ELECTRON_RENDERER_URL)
  } else {
    void window.loadFile(path.join(import.meta.dirname, "../renderer/index.html"))
  }
}

app.whenReady().then(async () => {
  if (!hasSingleInstanceLock) return
  agentReady = prepareBrusAgentDirectory().then((state) => {
    migrationState = state
  })
  await agentReady
  settings = new SettingsController(defaultWorkspace)
  Menu.setApplicationMenu(applicationMenu)
  ipcMain.on(IPC.workspaceReady, (event) => {
    const window = BrowserWindow.fromWebContents(event.sender)
    if (window) flushImports(window)
  })

  ipcMain.handle(IPC.bootstrap, async () => {
    const [imported, models] = await Promise.all([
      readWorkspaceImport(defaultWorkspace),
      agents.listModels(),
    ])
    return { ...imported, models, migration: migrationState }
  })
  ipcMain.handle(IPC.getSettings, () => settings.read())
  ipcMain.handle(IPC.updateSettings, (_event, patch: PiSettingsPatch) => settings.update(patch))
  ipcMain.handle(IPC.getMigrationOptions, () => getBrusMigrationOptions())
  ipcMain.handle(IPC.resolveMigration, async (_event, resolution: MigrationResolution) => {
    await agentReady
    await resolveBrusMigration(resolution)
    migrationState = { required: false, categories: [] }
    agents.resetConfiguration()
    await settings.read()
  })
  ipcMain.handle(IPC.selectWorkspace, async () => {
    const result = await dialog.showOpenDialog({ properties: ["openDirectory"] })
    return result.canceled || !result.filePaths[0] ? null : readWorkspaceImport(result.filePaths[0])
  })
  ipcMain.handle(IPC.openSession, (_event, threadId: string, sessionPath: string) => agents.openSession(threadId, sessionPath))
  ipcMain.handle(IPC.prompt, (_event, request: PromptRequest) => {
    assertDirectory(request.cwd)
    return agents.prompt(request)
  })
  ipcMain.handle(IPC.abort, (_event, threadId: string) => agents.abort(threadId))
  ipcMain.handle(IPC.deleteSession, (_event, threadId: string, sessionPath?: string) => agents.deleteSession(threadId, sessionPath))
  ipcMain.handle(IPC.listFiles, (_event, cwd: string) => {
    assertDirectory(cwd)
    return listFiles(cwd)
  })
  ipcMain.handle(IPC.readFile, (_event, cwd: string, filePath: string) => {
    assertDirectory(cwd)
    return readWorkspaceFile(cwd, filePath)
  })
  ipcMain.handle(IPC.terminalCreate, (_event, request: TerminalCreateRequest) => {
    assertDirectory(request.cwd)
    terminals.create(request)
  })
  ipcMain.handle(IPC.terminalWrite, (_event, id: string, data: string) => terminals.write(id, data))
  ipcMain.handle(IPC.terminalResize, (_event, id: string, cols: number, rows: number) => terminals.resize(id, cols, rows))
  ipcMain.handle(IPC.terminalClose, (_event, id: string) => terminals.close(id))
  ipcMain.handle(IPC.openExternal, (_event, url: string) => {
    if (!/^https?:\/\//.test(url)) throw new Error("Only HTTP(S) links can be opened")
    return shell.openExternal(url)
  })
  ipcMain.handle(IPC.showAppMenu, (event, anchor: WindowMenuAnchor) => {
    const window = BrowserWindow.fromWebContents(event.sender)
    if (!window || isMac) return
    applicationMenu.popup({
      window,
      x: Math.max(0, Math.round(anchor.x)),
      y: Math.max(0, Math.round(anchor.y)),
    })
  })
  ipcMain.handle(IPC.setWindowTheme, (event, theme: "light" | "dark") => {
    const window = BrowserWindow.fromWebContents(event.sender)
    if (!window || isMac || (theme !== "light" && theme !== "dark")) return
    window.setTitleBarOverlay({
      color: theme === "dark" ? "#000000" : "#f7f7f7",
      symbolColor: theme === "dark" ? "#f2f2f2" : "#242424",
      height: TITLE_BAR_HEIGHT,
    })
  })

  createWindow()
  const initialDirectory = directoryArgument(process.argv.slice(app.isPackaged ? 1 : 2))
  if (process.env.BRUS_DEBUG) console.log("Launch arguments", process.argv, "directory", initialDirectory)
  if (initialDirectory) void importDirectory(initialDirectory).catch((error) => console.error("Failed to import folder", error))
  app.on("activate", () => {
    if (BrowserWindow.getAllWindows().length === 0) createWindow()
  })
}).catch((error) => {
  console.error("Unable to initialize Brus agent directory", error)
  app.quit()
})

app.on("window-all-closed", () => {
  if (process.platform !== "darwin") app.quit()
})

app.on("before-quit", () => {
  agents.dispose()
  terminals.dispose()
})
