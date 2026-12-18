import * as React from "react"
import {
  ArrowLeftIcon,
  BlocksIcon,
  InboxIcon,
  SettingsIcon,
  SidebarIcon,
  SlidersIcon,
  SparklesIcon,
  SquareTerminalIcon,
  TrashIcon,
} from "lucide-react"
import type { BrandIconSource } from "@/components/ui/brand-icon"
import { useI18n, type LocalePreference, type MessageKey } from "@/i18n"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import type { PiModelInfo, PiSettingsPatch, PiSettingsSnapshot } from "../../../../shared/ipc"
import type { WorkspaceThread } from "./workspace-store"

export type SkillGlyphKey = "file" | "scroll" | "users" | "chart" | "table" | "code" | "plug"

export type SkillEntry = {
  id: string
  title: string
  description: string
  enabled: boolean
  brandIcon?: BrandIconSource
  chipTone?: "neutral" | "primary" | "success" | "warning" | "destructive"
  chipIcon?: SkillGlyphKey
}

export type McpEntry = {
  id: string
  title: string
  endpoint: string
  description: string
  enabled: boolean
  brandIcon?: BrandIconSource
  chipTone?: "neutral" | "primary" | "success" | "warning" | "destructive"
  chipIcon?: SkillGlyphKey
}

export type SettingsSectionId = "general" | "models" | "tools" | "sessions" | "resources" | "archived"

type SettingsNavItem = {
  id: SettingsSectionId
  label: MessageKey
  icon: React.ComponentType<{ className?: string }>
}

const SETTINGS_GROUPS: { label: MessageKey; items: SettingsNavItem[] }[] = [
  {
    label: "Pi Agent",
    items: [
      { id: "general", label: "General", icon: SettingsIcon },
      { id: "models", label: "Models", icon: BlocksIcon },
      { id: "tools", label: "Tools", icon: SquareTerminalIcon },
      { id: "sessions", label: "Sessions", icon: SlidersIcon },
      { id: "resources", label: "Resources", icon: SparklesIcon },
    ],
  },
  {
    label: "Workspace",
    items: [{ id: "archived", label: "Archived", icon: InboxIcon }],
  },
]

const THINKING_OPTIONS = ["off", "minimal", "low", "medium", "high", "xhigh", "max"]
const TOOL_NAMES = ["read", "bash", "powershell", "edit", "write", "grep", "find", "ls"]

export function SettingsSidebar({
  activeSection,
  onSelectSection,
  onBack,
}: {
  activeSection: SettingsSectionId
  onSelectSection: (section: SettingsSectionId) => void
  onBack: () => void
}) {
  const { t } = useI18n()
  return (
    <div className="flex h-full min-h-0 flex-col bg-shell text-foreground">
      <div className="desktop-window-drag desktop-window-titlebar desktop-sidebar-window-row flex h-[var(--titlebar-height)] shrink-0 items-center px-3 text-ui leading-none font-semibold">
        {t("Settings")}
      </div>
      <ScrollArea className="min-h-0 flex-1" viewportClassName="p-3">
        <nav aria-label="Settings" className="flex flex-col gap-4">
          {SETTINGS_GROUPS.map((group) => (
            <div key={group.label} className="flex flex-col gap-1">
              <div className="px-2.5 pb-1 text-ui-xs font-medium text-fg-tertiary">{t(group.label)}</div>
              {group.items.map((item) => {
                const Icon = item.icon
                return (
                  <button
                    key={item.id}
                    type="button"
                    aria-current={activeSection === item.id ? "page" : undefined}
                    onClick={() => onSelectSection(item.id)}
                    className={`flex h-8 items-center gap-2 rounded-control px-2.5 text-ui transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring ${activeSection === item.id ? "bg-fill-active font-medium text-foreground" : "text-muted-foreground hover:bg-fill-hover hover:text-foreground"}`}
                  >
                    <Icon className="size-3.5 shrink-0" />
                    <span>{t(item.label)}</span>
                  </button>
                )
              })}
            </div>
          ))}
        </nav>
      </ScrollArea>
      <div className="shrink-0 p-3">
        <Button variant="ghost" size="sm" onClick={onBack} className="w-full justify-start text-muted-foreground">
          <ArrowLeftIcon data-icon="inline-start" />
          <span>{t("Back")}</span>
        </Button>
      </div>
    </div>
  )
}

function Section({ title, description, children }: { title: string; description?: string; children: React.ReactNode }) {
  const { t } = useI18n()
  return (
    <section className="flex flex-col gap-3">
      <div>
        <h2 className="text-ui-lg font-medium text-foreground">{t(title as MessageKey)}</h2>
        {description && <p className="mt-1 text-ui text-pretty text-muted-foreground">{t(description as MessageKey)}</p>}
      </div>
      <div className="overflow-hidden rounded-xl bg-card shadow-border">{children}</div>
    </section>
  )
}

function Row({ title, description, children }: { title: string; description?: string; children: React.ReactNode }) {
  const { t } = useI18n()
  return (
    <div className="flex min-h-14 items-center justify-between gap-6 border-b border-border px-4 py-3 last:border-b-0">
      <div className="min-w-0 flex-1">
        <div className="text-ui font-medium text-foreground">{t(title as MessageKey)}</div>
        {description && <div className="mt-0.5 text-ui-xs text-pretty text-muted-foreground">{t(description as MessageKey)}</div>}
      </div>
      <div className="shrink-0">{children}</div>
    </div>
  )
}

function SelectField({ value, options, onChange, label }: { value: string; options: readonly { value: string; label: string }[]; onChange: (value: string) => void; label: string }) {
  const { t } = useI18n()
  return (
    <Select value={value} onValueChange={(next) => { if (next !== null) onChange(next) }}>
      <SelectTrigger aria-label={t(label as MessageKey)} className="w-56">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map((option) => <SelectItem key={option.value} value={option.value}>{t(option.label as MessageKey)}</SelectItem>)}
      </SelectContent>
    </Select>
  )
}

function NumberField({ value, onSave, label }: { value: number; onSave: (value: number) => void; label: string }) {
  const { t } = useI18n()
  return (
    <Input
      key={value}
      type="number"
      min={0}
      aria-label={t(label as MessageKey)}
      defaultValue={value}
      className="w-32"
      onBlur={(event) => {
        const next = Math.max(0, Number.parseInt(event.currentTarget.value, 10))
        if (Number.isFinite(next) && next !== value) onSave(next)
      }}
    />
  )
}

function TextField({ value, onSave, label, placeholder }: { value: string; onSave: (value: string) => void; label: string; placeholder?: string }) {
  const { t } = useI18n()
  return (
    <Input
      key={value}
      aria-label={t(label as MessageKey)}
      defaultValue={value}
      placeholder={placeholder ? t(placeholder as MessageKey) : undefined}
      className="w-64"
      onBlur={(event) => {
        const next = event.currentTarget.value.trim()
        if (next !== value) onSave(next)
      }}
    />
  )
}

function PathsField({ value, onSave, label }: { value: string[]; onSave: (value: string[]) => void; label: string }) {
  const { t } = useI18n()
  return (
    <textarea
      key={value.join("\n")}
      aria-label={t(label as MessageKey)}
      defaultValue={value.join("\n")}
      rows={3}
      placeholder={t("One path per line")}
      className="w-72 resize-y rounded-control border border-input bg-background px-2.5 py-2 font-mono text-ui-xs text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring"
      onBlur={(event) => {
        const next = event.currentTarget.value.split("\n").map((entry) => entry.trim()).filter(Boolean)
        if (next.join("\n") !== value.join("\n")) onSave(next)
      }}
    />
  )
}

export function SettingsStage({
  section,
  onOpenMobileNav,
  models,
  archivedThreads,
  onDeleteArchivedThread,
  onOpenMigration,
  theme,
  onSelectTheme,
}: {
  section: SettingsSectionId
  onOpenMobileNav?: () => void
  models: PiModelInfo[]
  archivedThreads: WorkspaceThread[]
  onDeleteArchivedThread: (threadId: string) => void
  onOpenMigration: () => void
  theme: "light" | "dark"
  onSelectTheme: (theme: "light" | "dark") => void
}) {
  const { preference, setPreference, t } = useI18n()
  const [settings, setSettings] = React.useState<PiSettingsSnapshot | null>(null)
  const [error, setError] = React.useState<string | null>(null)

  React.useEffect(() => {
    let active = true
    void window.piDesktop?.getSettings().then((value) => {
      if (active) setSettings(value)
    }).catch((reason) => {
      if (active) setError(reason instanceof Error ? reason.message : String(reason))
    })
    return () => { active = false }
  }, [])

  const update = (patch: PiSettingsPatch) => {
    const api = window.piDesktop
    if (!api) return
    setError(null)
    void api.updateSettings(patch).then(setSettings).catch((reason) => {
      setError(reason instanceof Error ? reason.message : String(reason))
    })
  }

  const title = SETTINGS_GROUPS.flatMap((group) => group.items).find((item) => item.id === section)?.label ?? "Settings"

  return (
    <div className="flex h-full min-h-0 flex-col bg-background text-foreground">
      <header className="desktop-window-drag desktop-window-titlebar desktop-window-controls-right flex h-[var(--titlebar-height)] shrink-0 items-center gap-2 px-4">
        {onOpenMobileNav && (
          <Button variant="ghost" size="icon-sm" aria-label="Open settings navigation" onClick={onOpenMobileNav}>
            <SidebarIcon />
          </Button>
        )}
        <h1 className="text-ui font-medium">{t(title as MessageKey)}</h1>
      </header>
      <ScrollArea className="min-h-0 flex-1" viewportClassName="scrollbar-thin">
        <main className="mx-auto flex w-full max-w-3xl flex-col gap-8 p-6 pb-12">
          {error && <p role="alert" className="rounded-lg bg-destructive-subtle px-3 py-2 text-ui text-destructive-text">{error}</p>}
          {!settings && section !== "archived" && !error && <p className="text-ui text-muted-foreground">{t("Loading Pi settings")}</p>}

          {section === "general" && settings && (
            <>
              <Section title="Desktop" description="Brus application preferences.">
                <Row title="Theme" description="Controls the desktop interface and native window controls.">
                  <SelectField label="Desktop theme" value={theme} onChange={(value) => onSelectTheme(value as "light" | "dark")} options={[{ value: "light", label: "Light" }, { value: "dark", label: "Dark" }]} />
                </Row>
                <Row title="Language" description="Choose the language used by the Brus interface.">
                  <SelectField label="Language" value={preference} onChange={(value) => setPreference(value as LocalePreference)} options={[{ value: "system", label: "System" }, { value: "en", label: "English" }, { value: "zh-CN", label: "简体中文" }]} />
                </Row>
              </Section>
              <Section title="Migration" description="Migration settings description">
                <Row title="Pi Agent">
                  <Button variant="secondary" size="sm" onClick={onOpenMigration}>{t("Continue migration")}</Button>
                </Row>
              </Section>
              <Section title="Interaction" description="Pi queue and transcript behavior.">
                <Row title="Steering messages" description="Delivery mode for messages that steer an active run.">
                  <SelectField label="Steering mode" value={settings.steeringMode} onChange={(value) => update({ steeringMode: value as PiSettingsSnapshot["steeringMode"] })} options={[{ value: "one-at-a-time", label: "One at a time" }, { value: "all", label: "All" }]} />
                </Row>
                <Row title="Follow-up messages" description="Delivery mode for queued follow-up messages.">
                  <SelectField label="Follow-up mode" value={settings.followUpMode} onChange={(value) => update({ followUpMode: value as PiSettingsSnapshot["followUpMode"] })} options={[{ value: "one-at-a-time", label: "One at a time" }, { value: "all", label: "All" }]} />
                </Row>
                <Row title="Hide thinking blocks" description="Hide reasoning content from Pi transcripts.">
                  <Switch aria-label="Hide thinking blocks" checked={settings.hideThinkingBlock} onCheckedChange={(checked) => update({ hideThinkingBlock: checked })} />
                </Row>
              </Section>
              <Section title="Privacy">
                <Row title="Analytics" description="Pi analytics are disabled by default and only enabled explicitly here.">
                  <Switch aria-label="Enable analytics" checked={settings.enableAnalytics} onCheckedChange={(checked) => update({ enableAnalytics: checked })} />
                </Row>
              </Section>
            </>
          )}

          {section === "models" && settings && (
            <Section title="Model defaults" description="Used when Pi creates a new session.">
              <Row title="Default model" description="Automatic follows Pi's normal startup selection.">
                <SelectField label="Default model" value={settings.defaultModel} onChange={(value) => update({ defaultModel: value })} options={[{ value: "automatic", label: "Automatic" }, ...models.map((model) => ({ value: model.id, label: `${model.name} (${model.provider})` }))]} />
              </Row>
              <Row title="Default thinking level">
                <SelectField label="Default thinking level" value={settings.defaultThinkingLevel} onChange={(value) => update({ defaultThinkingLevel: value as PiSettingsSnapshot["defaultThinkingLevel"] })} options={THINKING_OPTIONS.map((value) => ({ value, label: value }))} />
              </Row>
              <Row title="Cache warming" description="Idle warming can make provider requests between runs and may incur charges.">
                <SelectField label="Cache warming" value={settings.cacheWarming} onChange={(value) => update({ cacheWarming: value as PiSettingsSnapshot["cacheWarming"] })} options={[{ value: "off", label: "Off" }, { value: "streaming", label: "Streaming only" }, { value: "idle", label: "Streaming and idle" }]} />
              </Row>
              <Row title="Provider transport" description="Used by providers that support multiple transports.">
                <SelectField label="Transport" value={settings.transport} onChange={(value) => update({ transport: value as PiSettingsSnapshot["transport"] })} options={["auto", "sse", "websocket", "websocket-cached"].map((value) => ({ value, label: value }))} />
              </Row>
            </Section>
          )}

          {section === "tools" && settings && (
            <>
              <Section title="Default tools" description="Changes apply to new Pi sessions.">
                <div className="grid gap-3 p-4 sm:grid-cols-2">
                  {TOOL_NAMES.map((tool) => (
                    <label key={tool} className="flex items-center justify-between gap-3 rounded-lg bg-background px-3 py-2 text-ui">
                      <span className="font-mono">{tool}</span>
                      <Switch aria-label={`Enable ${tool}`} checked={settings.defaultTools.includes(tool)} onCheckedChange={(checked) => update({ defaultTools: checked ? [...settings.defaultTools, tool] : settings.defaultTools.filter((name) => name !== tool) })} />
                    </label>
                  ))}
                </div>
              </Section>
              <Section title="Shell">
                <Row title="Shell executable" description="Leave empty to use the platform default.">
                  <TextField label="Shell executable" value={settings.shellPath} onSave={(value) => update({ shellPath: value })} placeholder="/bin/zsh" />
                </Row>
                <Row title="Command prefix" description="Prepended to every Pi shell command.">
                  <TextField label="Shell command prefix" value={settings.shellCommandPrefix} onSave={(value) => update({ shellCommandPrefix: value })} placeholder="Optional" />
                </Row>
              </Section>
            </>
          )}

          {section === "sessions" && settings && (
            <>
              <Section title="Compaction" description="Automatic context compaction for Pi sessions.">
                <Row title="Automatic compaction">
                  <Switch aria-label="Automatic compaction" checked={settings.compactionEnabled} onCheckedChange={(checked) => update({ compactionEnabled: checked })} />
                </Row>
                <Row title="Reserve tokens" description="Free context threshold that starts compaction.">
                  <NumberField label="Compaction reserve tokens" value={settings.compactionReserveTokens} onSave={(value) => update({ compactionReserveTokens: value })} />
                </Row>
                <Row title="Keep recent tokens" description="Recent context retained without summarization.">
                  <NumberField label="Keep recent tokens" value={settings.compactionKeepRecentTokens} onSave={(value) => update({ compactionKeepRecentTokens: value })} />
                </Row>
              </Section>
              <Section title="Retries">
                <Row title="Automatic retries" description="Retry transient agent-level failures.">
                  <Switch aria-label="Automatic retries" checked={settings.retryEnabled} onCheckedChange={(checked) => update({ retryEnabled: checked })} />
                </Row>
                <Row title="Maximum retries">
                  <NumberField label="Maximum retries" value={settings.retryMaxRetries} onSave={(value) => update({ retryMaxRetries: value })} />
                </Row>
              </Section>
              <Section title="Storage and sharing">
                <Row title="Session directory" description="Configured through Pi settings or environment overrides.">
                  <span className="max-w-72 truncate font-mono text-ui-xs text-muted-foreground" title={settings.sessionDir}>{settings.sessionDir}</span>
                </Row>
                <Row title="Share destination">
                  <SelectField label="Session share destination" value={settings.sessionShareDestination} onChange={(value) => update({ sessionShareDestination: value as PiSettingsSnapshot["sessionShareDestination"] })} options={[{ value: "auto", label: "Automatic" }, { value: "gist", label: "GitHub Gist" }, { value: "radius", label: "Radius" }]} />
                </Row>
              </Section>
            </>
          )}

          {section === "resources" && settings && (
            <Section title="Resource discovery" description="Paths are stored in Pi user settings and loaded for new sessions.">
              <Row title="Skill commands" description="Register skills as /skill:name commands.">
                <Switch aria-label="Enable skill commands" checked={settings.enableSkillCommands} onCheckedChange={(checked) => update({ enableSkillCommands: checked })} />
              </Row>
              <Row title="Extensions"><PathsField label="Extension paths" value={settings.extensionPaths} onSave={(value) => update({ extensionPaths: value })} /></Row>
              <Row title="Skills"><PathsField label="Skill paths" value={settings.skillPaths} onSave={(value) => update({ skillPaths: value })} /></Row>
              <Row title="Prompt templates"><PathsField label="Prompt template paths" value={settings.promptTemplatePaths} onSave={(value) => update({ promptTemplatePaths: value })} /></Row>
              <Row title="Themes"><PathsField label="Theme paths" value={settings.themePaths} onSave={(value) => update({ themePaths: value })} /></Row>
            </Section>
          )}

          {section === "archived" && (
            <Section title="Archived" description="Archived conversations are hidden from projects. Deletion permanently removes the local Pi session file.">
              {archivedThreads.length === 0 ? (
                <p className="p-6 text-center text-ui text-muted-foreground">{t("No archived conversations")}</p>
              ) : archivedThreads.map((thread) => (
                <div key={thread.id} className="flex items-center gap-3 border-b border-border px-4 py-3 last:border-b-0">
                  <InboxIcon className="size-4 shrink-0 text-muted-foreground" />
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-ui font-medium">{thread.title}</div>
                    <div className="text-ui-xs text-muted-foreground">{t("Entries", { count: thread.entries.length })}</div>
                  </div>
                  <Button variant="ghost" size="icon-sm" aria-label={`Delete ${thread.title}`} className="text-destructive-text" onClick={() => onDeleteArchivedThread(thread.id)}>
                    <TrashIcon />
                  </Button>
                </div>
              ))}
            </Section>
          )}
        </main>
      </ScrollArea>
    </div>
  )
}
