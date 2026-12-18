import { spawn, type IPty } from "@lydell/node-pty"
import { BrowserWindow } from "electron"
import { IPC, type TerminalCreateRequest, type TerminalEvent } from "../shared/ipc"

export class TerminalController {
  private terminals = new Map<string, IPty>()

  private emit(event: TerminalEvent) {
    for (const window of BrowserWindow.getAllWindows()) {
      if (!window.isDestroyed()) window.webContents.send(IPC.terminalEvent, event)
    }
  }

  create(request: TerminalCreateRequest) {
    this.close(request.id)
    const shell = process.platform === "win32"
      ? process.env.COMSPEC || "powershell.exe"
      : process.env.SHELL || "/bin/zsh"
    const environment = Object.fromEntries(
      Object.entries(process.env).filter((entry): entry is [string, string] => typeof entry[1] === "string"),
    )
    const terminal = spawn(shell, process.platform === "win32" ? [] : ["-l"], {
      name: "xterm-256color",
      cwd: request.cwd,
      env: environment,
      cols: Math.max(20, Math.round(request.cols)),
      rows: Math.max(4, Math.round(request.rows)),
    })
    this.terminals.set(request.id, terminal)
    terminal.onData((data) => {
      if (this.terminals.get(request.id) === terminal) this.emit({ type: "data", id: request.id, data })
    })
    terminal.onExit(({ exitCode }) => {
      // A React remount or rapid tab switch may already have created a replacement.
      // Never let the old PTY delete or report over the replacement.
      if (this.terminals.get(request.id) !== terminal) return
      this.terminals.delete(request.id)
      this.emit({ type: "exit", id: request.id, exitCode })
    })
  }

  write(id: string, data: string) {
    this.terminals.get(id)?.write(data)
  }

  resize(id: string, cols: number, rows: number) {
    this.terminals.get(id)?.resize(Math.max(20, Math.round(cols)), Math.max(4, Math.round(rows)))
  }

  close(id: string) {
    const terminal = this.terminals.get(id)
    if (!terminal) return
    this.terminals.delete(id)
    terminal.kill()
  }

  dispose() {
    for (const id of this.terminals.keys()) this.close(id)
  }
}
