import * as React from "react"
import { FitAddon } from "@xterm/addon-fit"
import { Terminal as XTerm } from "@xterm/xterm"
import "@xterm/xterm/css/xterm.css"

function xtermTheme() {
  const dark = document.documentElement.classList.contains("dark")
  return {
    background: dark ? "#151515" : "#ffffff",
    foreground: dark ? "#f2f2f2" : "#242424",
    cursor: dark ? "#f2f2f2" : "#242424",
    selectionBackground: dark ? "#4f6b8a" : "#bfd7ef",
  }
}

export function TerminalPane({ id, cwd, clearVersion = 0 }: { id: string; cwd: string; clearVersion?: number }) {
  const containerRef = React.useRef<HTMLDivElement>(null)
  const terminalRef = React.useRef<XTerm | null>(null)

  React.useEffect(() => {
    const container = containerRef.current
    const api = window.piDesktop
    if (!container) return

    const terminal = new XTerm({
      allowProposedApi: true,
      cursorBlink: true,
      cursorStyle: "block",
      fontFamily: '"SFMono-Regular", "SF Mono", Menlo, Consolas, monospace',
      fontSize: 12,
      scrollback: 10_000,
      theme: xtermTheme(),
    })
    const fit = new FitAddon()
    terminal.loadAddon(fit)
    terminal.open(container)
    terminalRef.current = terminal
    fit.fit()

    if (!api) {
      terminal.writeln("Brus terminal requires the Electron runtime.")
      return () => terminal.dispose()
    }

    const input = terminal.onData((data) => void api.terminalWrite(id, data))
    const unsubscribe = api.onTerminalEvent((event) => {
      if (event.id !== id) return
      if (event.type === "data") terminal.write(event.data)
      else terminal.writeln(`\r\n[Process exited with code ${event.exitCode}]`)
    })
    void api.terminalCreate({ id, cwd, cols: terminal.cols, rows: terminal.rows }).catch((error) => {
      terminal.writeln(`Unable to start terminal: ${error instanceof Error ? error.message : String(error)}`)
    })

    const observer = new ResizeObserver(() => {
      fit.fit()
      api.terminalResize(id, terminal.cols, terminal.rows).catch(() => {})
    })
    observer.observe(container)

    const themeObserver = new MutationObserver(() => {
      terminal.options.theme = xtermTheme()
    })
    themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] })
    container.addEventListener("click", () => terminal.focus())

    return () => {
      observer.disconnect()
      themeObserver.disconnect()
      input.dispose()
      unsubscribe()
      terminal.dispose()
      terminalRef.current = null
      void api.terminalClose(id)
    }
  }, [id, cwd])

  React.useEffect(() => {
    if (clearVersion > 0) terminalRef.current?.clear()
  }, [clearVersion])

  return (
    <div
      ref={containerRef}
      data-terminal-id={id}
      aria-label={`Terminal ${id}`}
      className="h-full min-h-0 w-full overflow-hidden bg-background px-2 py-1"
    />
  )
}
