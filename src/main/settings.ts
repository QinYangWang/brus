import { SettingsManager, getAgentDir } from "@earendil-works/pi-coding-agent"
import { mkdir, readFile, rename, writeFile } from "node:fs/promises"
import path from "node:path"
import type { PiSettingsPatch, PiSettingsSnapshot } from "../shared/ipc"

export class SettingsController {
  private manager: SettingsManager
  private settingsPath = path.join(getAgentDir(), "settings.json")

  constructor(cwd: string) {
    this.manager = SettingsManager.create(cwd)
  }

  async read(): Promise<PiSettingsSnapshot> {
    await this.manager.reload()
    const retry = this.manager.getRetrySettings()
    return {
      defaultModel: this.manager.getDefaultProvider() && this.manager.getDefaultModel()
        ? `${this.manager.getDefaultProvider()}/${this.manager.getDefaultModel()}`
        : "automatic",
      defaultThinkingLevel: this.manager.getDefaultThinkingLevel() ?? "medium",
      steeringMode: this.manager.getSteeringMode(),
      followUpMode: this.manager.getFollowUpMode(),
      hideThinkingBlock: this.manager.getHideThinkingBlock(),
      enableSkillCommands: this.manager.getEnableSkillCommands(),
      cacheWarming: this.manager.getCacheWarmingMode(),
      transport: this.manager.getTransport(),
      defaultTools: this.manager.getDefaultTools() ?? ["read", "bash", "edit", "write"],
      compactionEnabled: this.manager.getCompactionEnabled(),
      compactionReserveTokens: this.manager.getCompactionReserveTokens(),
      compactionKeepRecentTokens: this.manager.getCompactionKeepRecentTokens(),
      retryEnabled: retry.enabled,
      retryMaxRetries: retry.maxRetries,
      sessionShareDestination: this.manager.getSessionShareDestination(),
      sessionDir: this.manager.getSessionDir() ?? "Default Pi session directory",
      shellPath: this.manager.getShellPath() ?? "",
      shellCommandPrefix: this.manager.getShellCommandPrefix() ?? "",
      extensionPaths: this.manager.getExtensionPaths(),
      skillPaths: this.manager.getSkillPaths(),
      promptTemplatePaths: this.manager.getPromptTemplatePaths(),
      themePaths: this.manager.getThemePaths(),
      enableAnalytics: this.manager.getEnableAnalytics(),
    }
  }

  private async writeRaw(update: (settings: Record<string, unknown>) => void) {
    await this.manager.flush()
    let current = "{}"
    try {
      current = await readFile(this.settingsPath, "utf8")
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error
    }
    const settings = JSON.parse(current) as Record<string, unknown>
    update(settings)
    await mkdir(path.dirname(this.settingsPath), { recursive: true })
    const temporary = `${this.settingsPath}.${process.pid}.tmp`
    await writeFile(temporary, `${JSON.stringify(settings, null, 2)}\n`, "utf8")
    await rename(temporary, this.settingsPath)
    await this.manager.reload()
  }

  async update(patch: PiSettingsPatch) {
    if (patch.defaultModel && patch.defaultModel !== "automatic") {
      const separator = patch.defaultModel.indexOf("/")
      if (separator > 0) {
        this.manager.setDefaultModelAndProvider(
          patch.defaultModel.slice(0, separator),
          patch.defaultModel.slice(separator + 1),
        )
      }
    }
    if (patch.defaultThinkingLevel) this.manager.setDefaultThinkingLevel(patch.defaultThinkingLevel)
    if (patch.steeringMode) this.manager.setSteeringMode(patch.steeringMode)
    if (patch.followUpMode) this.manager.setFollowUpMode(patch.followUpMode)
    if (patch.hideThinkingBlock !== undefined) this.manager.setHideThinkingBlock(patch.hideThinkingBlock)
    if (patch.enableSkillCommands !== undefined) this.manager.setEnableSkillCommands(patch.enableSkillCommands)
    if (patch.cacheWarming) this.manager.setCacheWarmingMode(patch.cacheWarming)
    if (patch.transport) this.manager.setTransport(patch.transport)
    if (patch.compactionEnabled !== undefined) this.manager.setCompactionEnabled(patch.compactionEnabled)
    if (patch.retryEnabled !== undefined) this.manager.setRetryEnabled(patch.retryEnabled)
    if (patch.sessionShareDestination) this.manager.setSessionShareDestination(patch.sessionShareDestination)
    if (patch.shellPath !== undefined) this.manager.setShellPath(patch.shellPath || undefined)
    if (patch.shellCommandPrefix !== undefined) this.manager.setShellCommandPrefix(patch.shellCommandPrefix || undefined)
    if (patch.extensionPaths) this.manager.setExtensionPaths(patch.extensionPaths)
    if (patch.skillPaths) this.manager.setSkillPaths(patch.skillPaths)
    if (patch.promptTemplatePaths) this.manager.setPromptTemplatePaths(patch.promptTemplatePaths)
    if (patch.themePaths) this.manager.setThemePaths(patch.themePaths)
    if (patch.enableAnalytics !== undefined) this.manager.setEnableAnalytics(patch.enableAnalytics)
    await this.manager.flush()

    const needsRawWrite = patch.defaultModel === "automatic"
      || patch.defaultTools !== undefined
      || patch.compactionReserveTokens !== undefined
      || patch.compactionKeepRecentTokens !== undefined
      || patch.retryMaxRetries !== undefined

    if (needsRawWrite) {
      await this.writeRaw((settings) => {
        if (patch.defaultModel === "automatic") {
          delete settings.defaultProvider
          delete settings.defaultModel
        }
        if (patch.defaultTools) settings.defaultTools = patch.defaultTools
        if (patch.compactionReserveTokens !== undefined || patch.compactionKeepRecentTokens !== undefined) {
          const current = (settings.compaction ?? {}) as Record<string, unknown>
          settings.compaction = {
            ...current,
            ...(patch.compactionReserveTokens !== undefined
              ? { reserveTokens: Math.max(0, Math.round(patch.compactionReserveTokens)) }
              : {}),
            ...(patch.compactionKeepRecentTokens !== undefined
              ? { keepRecentTokens: Math.max(0, Math.round(patch.compactionKeepRecentTokens)) }
              : {}),
          }
        }
        if (patch.retryMaxRetries !== undefined) {
          const current = (settings.retry ?? {}) as Record<string, unknown>
          settings.retry = { ...current, maxRetries: Math.max(0, Math.round(patch.retryMaxRetries)) }
        }
      })
    }
    return this.read()
  }
}
