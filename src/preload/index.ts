import { contextBridge, ipcRenderer } from "electron"
import { IPC, type PiDesktopApi, type PiEvent, type TerminalEvent, type WorkspaceImport } from "../shared/ipc"

const api: PiDesktopApi = {
  platform: process.platform,
  bootstrap: () => ipcRenderer.invoke(IPC.bootstrap),
  getSettings: () => ipcRenderer.invoke(IPC.getSettings),
  getMigrationOptions: () => ipcRenderer.invoke(IPC.getMigrationOptions),
  resolveMigration: (resolution) => ipcRenderer.invoke(IPC.resolveMigration, resolution),
  updateSettings: (patch) => ipcRenderer.invoke(IPC.updateSettings, patch),
  selectWorkspace: () => ipcRenderer.invoke(IPC.selectWorkspace),
  openSession: (threadId, sessionPath) => ipcRenderer.invoke(IPC.openSession, threadId, sessionPath),
  prompt: (request) => ipcRenderer.invoke(IPC.prompt, request),
  abort: (threadId) => ipcRenderer.invoke(IPC.abort, threadId),
  deleteSession: (threadId, sessionPath) => ipcRenderer.invoke(IPC.deleteSession, threadId, sessionPath),
  listFiles: (cwd) => ipcRenderer.invoke(IPC.listFiles, cwd),
  readFile: (cwd, path) => ipcRenderer.invoke(IPC.readFile, cwd, path),
  terminalCreate: (request) => ipcRenderer.invoke(IPC.terminalCreate, request),
  terminalWrite: (id, data) => ipcRenderer.invoke(IPC.terminalWrite, id, data),
  terminalResize: (id, cols, rows) => ipcRenderer.invoke(IPC.terminalResize, id, cols, rows),
  terminalClose: (id) => ipcRenderer.invoke(IPC.terminalClose, id),
  onTerminalEvent: (listener) => {
    const handler = (_event: Electron.IpcRendererEvent, payload: TerminalEvent) => listener(payload)
    ipcRenderer.on(IPC.terminalEvent, handler)
    return () => ipcRenderer.removeListener(IPC.terminalEvent, handler)
  },
  openExternal: (url) => ipcRenderer.invoke(IPC.openExternal, url),
  showAppMenu: (anchor) => ipcRenderer.invoke(IPC.showAppMenu, anchor),
  setWindowTheme: (theme) => ipcRenderer.invoke(IPC.setWindowTheme, theme),
  onFullscreenChange: (listener) => {
    const handler = (_event: Electron.IpcRendererEvent, fullscreen: boolean) => listener(fullscreen)
    ipcRenderer.on(IPC.fullscreenChanged, handler)
    return () => ipcRenderer.removeListener(IPC.fullscreenChanged, handler)
  },
  onEvent: (listener) => {
    const handler = (_event: Electron.IpcRendererEvent, payload: PiEvent) => listener(payload)
    ipcRenderer.on(IPC.event, handler)
    return () => ipcRenderer.removeListener(IPC.event, handler)
  },
  onWorkspaceImport: (listener) => {
    const handler = (_event: Electron.IpcRendererEvent, payload: WorkspaceImport) => listener(payload)
    ipcRenderer.on(IPC.workspaceImport, handler)
    return () => ipcRenderer.removeListener(IPC.workspaceImport, handler)
  },
  workspaceReady: () => ipcRenderer.send(IPC.workspaceReady),
}

contextBridge.exposeInMainWorld("env", { platform: process.platform })
contextBridge.exposeInMainWorld("piDesktop", api)
