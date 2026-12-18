import {
  createAgentSession,
  DefaultResourceLoader,
  getAgentDir,
  ModelRuntime,
  SessionManager,
  type AgentSession,
  type AgentSessionEvent,
} from "@earendil-works/pi-coding-agent"
import { BrowserWindow } from "electron"
import { createBrusEmphasisExtension } from "./extensions/brus-emphasis"
import { unlink } from "node:fs/promises"
import { IPC, type PiEvent, type PiModelInfo, type PiSessionSnapshot, type PromptRequest } from "../shared/ipc"

type ManagedSession = {
  session: AgentSession
  unsubscribe: () => void
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error)
}

function toolTarget(toolName: string, args: unknown): string | undefined {
  if (!args || typeof args !== "object") return undefined
  const values = args as Record<string, unknown>
  const preferred = toolName === "bash"
    ? values.command
    : values.path ?? values.filePath ?? values.command ?? values.pattern ?? values.query
  return typeof preferred === "string" ? preferred : undefined
}

function textContent(content: unknown): string {
  if (typeof content === "string") return content
  if (!Array.isArray(content)) return ""
  return content.map((block) => {
    if (block && typeof block === "object" && "type" in block && block.type === "text" && "text" in block) {
      return String(block.text)
    }
    return ""
  }).join("")
}

function sessionSnapshot(session: AgentSession, threadId: string, sessionPath: string): PiSessionSnapshot {
  const entries: PiSessionSnapshot["entries"] = []
  const toolResults = new Map<string, boolean>()
  for (const message of session.state.messages) {
    if (message.role === "toolResult") toolResults.set(message.toolCallId, message.isError)
  }

  session.state.messages.forEach((message, index) => {
    const isEmphasis = message.role === "custom" && message.customType === "pi-emphasis"
    if (message.role !== "user" && message.role !== "assistant" && !isEmphasis) return
    const text = textContent(message.content)
    const kind = isEmphasis ? "emphasis" : message.role as "user" | "assistant"
    if (text) entries.push({ id: `history:${index}:${message.timestamp}`, kind, text, at: message.timestamp })

    if (message.role === "assistant") {
      for (const [toolIndex, block] of message.content.entries()) {
        if (block.type !== "toolCall") continue
        const failed = toolResults.get(block.id)
        const target = toolTarget(block.name, block.arguments)
        entries.push({
          id: `history:${index}:tool:${toolIndex}:${block.id}`,
          kind: "step",
          icon: "terminal",
          text: block.name,
          at: message.timestamp,
          toolName: block.name,
          target,
          status: failed === undefined ? undefined : failed ? "error" : "complete",
        })
      }
    }
  })
  return { threadId, sessionId: session.sessionId, sessionPath, entries }
}

export class AgentController {
  private runtimePromise: Promise<ModelRuntime> | undefined
  private sessions = new Map<string, Promise<ManagedSession>>()

  private runtime() {
    this.runtimePromise ??= ModelRuntime.create()
    return this.runtimePromise
  }

  private async resourceLoader(cwd: string) {
    const loader = new DefaultResourceLoader({
      cwd,
      agentDir: getAgentDir(),
      extensionFactories: [createBrusEmphasisExtension()],
    })
    await loader.reload()
    return loader
  }

  async listModels(): Promise<PiModelInfo[]> {
    const runtime = await this.runtime()
    const models = await runtime.getAvailable()
    return models.map((model) => ({
      id: `${model.provider}/${model.id}`,
      modelId: model.id,
      name: model.name || model.id,
      provider: model.provider,
    }))
  }

  private emit(event: PiEvent) {
    for (const window of BrowserWindow.getAllWindows()) {
      if (!window.isDestroyed()) window.webContents.send(IPC.event, event)
    }
  }

  private forwardEvent(threadId: string, event: AgentSessionEvent) {
    switch (event.type) {
      case "agent_start":
        this.emit({ type: "run_start", threadId })
        break
      case "message_update":
        if (event.assistantMessageEvent.type === "text_delta") {
          this.emit({ type: "text_delta", threadId, delta: event.assistantMessageEvent.delta })
        }
        break
      case "message_end":
        if (event.message.role === "assistant" && event.message.stopReason === "error") {
          this.emit({
            type: "error",
            threadId,
            message: event.message.errorMessage || "The model request failed. Check the provider credentials.",
          })
        }
        if (event.message.role === "custom" && event.message.customType === "pi-emphasis") {
          const text = textContent(event.message.content)
          if (text) this.emit({ type: "emphasis", threadId, text })
        }
        break
      case "tool_execution_start":
        this.emit({ type: "tool_start", threadId, callId: event.toolCallId, toolName: event.toolName, target: toolTarget(event.toolName, event.args) })
        break
      case "tool_execution_end":
        this.emit({
          type: "tool_end",
          threadId,
          callId: event.toolCallId,
          toolName: event.toolName,
          isError: event.isError,
        })
        break
      case "auto_retry_start":
        this.emit({
          type: "notice",
          threadId,
          message: `Retry ${event.attempt}/${event.maxAttempts}: ${event.errorMessage}`,
        })
        break
      case "compaction_start":
        this.emit({ type: "notice", threadId, message: "Compacting conversation context…" })
        break
      case "agent_settled":
        this.emit({ type: "run_end", threadId, aborted: event.aborted })
        break
    }
  }

  private async getSession(request: PromptRequest) {
    const existing = this.sessions.get(request.threadId)
    if (existing) return (await existing).session

    const creating = (async (): Promise<ManagedSession> => {
      const runtime = await this.runtime()
      let model
      if (request.modelId) {
        const separator = request.modelId.indexOf("/")
        const provider = request.modelId.slice(0, separator)
        const modelId = request.modelId.slice(separator + 1)
        model = runtime.getModel(provider, modelId)
        if (!model) throw new Error(`Unknown or unavailable model: ${request.modelId}`)
      }

      const resourceLoader = await this.resourceLoader(request.cwd)
      const { session } = await createAgentSession({
        cwd: request.cwd,
        modelRuntime: runtime,
        resourceLoader,
        model,
        thinkingLevel: request.thinkingLevel,
        sessionManager: request.sessionPath ? SessionManager.open(request.sessionPath) : SessionManager.create(request.cwd),
      })
      const unsubscribe = session.subscribe((event) => this.forwardEvent(request.threadId, event))
      return { session, unsubscribe }
    })()

    this.sessions.set(request.threadId, creating)
    try {
      return (await creating).session
    } catch (error) {
      this.sessions.delete(request.threadId)
      throw error
    }
  }

  async prompt(request: PromptRequest) {
    if (!request.text.trim()) return
    try {
      const session = await this.getSession(request)
      if (request.modelId) {
        const separator = request.modelId.indexOf("/")
        const model = session.modelRuntime.getModel(
          request.modelId.slice(0, separator),
          request.modelId.slice(separator + 1),
        )
        if (!model) throw new Error(`Unknown or unavailable model: ${request.modelId}`)
        if (session.model?.provider !== model.provider || session.model.id !== model.id) {
          await session.setModel(model)
        }
      }
      session.setThinkingLevel(request.thinkingLevel)
      await session.prompt(request.text, {
        streamingBehavior: session.isStreaming ? "followUp" : undefined,
      })
    } catch (error) {
      this.emit({ type: "error", threadId: request.threadId, message: errorMessage(error) })
      throw error
    }
  }

  async openSession(threadId: string, sessionPath: string): Promise<PiSessionSnapshot> {
    const existing = this.sessions.get(threadId)
    if (existing) return sessionSnapshot((await existing).session, threadId, sessionPath)

    const creating = (async (): Promise<ManagedSession> => {
      const sessionManager = SessionManager.open(sessionPath)
      const resourceLoader = await this.resourceLoader(sessionManager.getCwd())
      const { session } = await createAgentSession({
        cwd: sessionManager.getCwd(),
        modelRuntime: await this.runtime(),
        resourceLoader,
        sessionManager,
      })
      const unsubscribe = session.subscribe((event) => this.forwardEvent(threadId, event))
      return { session, unsubscribe }
    })()
    this.sessions.set(threadId, creating)
    try {
      return sessionSnapshot((await creating).session, threadId, sessionPath)
    } catch (error) {
      this.sessions.delete(threadId)
      throw error
    }
  }

  async abort(threadId: string) {
    const managed = await this.sessions.get(threadId)
    if (managed) await managed.session.abort()
  }

  async deleteSession(threadId: string, sessionPath?: string) {
    const pending = this.sessions.get(threadId)
    this.sessions.delete(threadId)
    let managed: ManagedSession | undefined
    if (pending) {
      managed = await pending
      await managed.session.abort()
      managed.unsubscribe()
      managed.session.dispose()
    }
    const sessionFile = managed?.session.sessionFile ?? sessionPath
    if (sessionFile) {
      try {
        await unlink(sessionFile)
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error
      }
    }
  }

  resetConfiguration() {
    this.dispose()
    this.runtimePromise = undefined
  }

  dispose() {
    for (const pending of this.sessions.values()) {
      void pending.then(({ session, unsubscribe }) => {
        unsubscribe()
        session.dispose()
      })
    }
    this.sessions.clear()
  }
}
