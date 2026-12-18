import * as React from "react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { useI18n } from "@/i18n"
import type { MigrationResolution, MigrationState } from "../../shared/ipc"

const CATEGORY_TEXT: Record<string, { en: string; zh: string; detailEn: string; detailZh: string }> = {
  settings: { en: "Settings", zh: "设置", detailEn: "Preferences and keybindings", detailZh: "偏好设置和快捷键" },
  credentials: { en: "Credentials", zh: "凭据", detailEn: "Provider authentication (auth.json)", detailZh: "提供商认证信息（auth.json）" },
  models: { en: "Models", zh: "模型", detailEn: "Custom models and model metadata", detailZh: "自定义模型和模型元数据" },
  sessions: { en: "Sessions", zh: "历史会话", detailEn: "Conversation history and branches", detailZh: "会话历史和分支" },
  extensions: { en: "Extensions & packages", zh: "扩展和软件包", detailEn: "Extensions and installed Pi packages", detailZh: "扩展和已安装的 Pi 软件包" },
  skills: { en: "Skills", zh: "技能", detailEn: "Custom agent skills", detailZh: "自定义 Agent 技能" },
  prompts: { en: "Prompt templates", zh: "提示词模板", detailEn: "Custom slash-command templates", detailZh: "自定义斜杠命令模板" },
  themes: { en: "Themes", zh: "主题", detailEn: "Custom Pi themes", detailZh: "自定义 Pi 主题" },
  instructions: { en: "Instructions", zh: "指令文件", detailEn: "AGENTS, SYSTEM and APPEND_SYSTEM files", detailZh: "AGENTS、SYSTEM 和 APPEND_SYSTEM 文件" },
}

export function MigrationDialog({ state, onDismiss }: { state: MigrationState; onDismiss: () => void }) {
  const { locale } = useI18n()
  const zh = locale === "zh-CN"
  const [selected, setSelected] = React.useState<Set<string>>(() => new Set(state.categories.filter((category) => !category.migrated).map((category) => category.id)))
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState<string | null>(null)

  async function resolve(resolution: MigrationResolution) {
    const api = window.piDesktop
    if (!api) return
    setBusy(true)
    setError(null)
    try {
      await api.resolveMigration(resolution)
      window.location.reload()
    } catch (reason) {
      setBusy(false)
      setError(reason instanceof Error ? reason.message : String(reason))
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !busy) onDismiss() }}>
      <DialogContent className="max-w-xl" showClose={false}>
        <DialogHeader>
          <DialogTitle>{zh ? "选择要迁移到 Brus 的内容" : "Choose what to migrate to Brus"}</DialogTitle>
          <DialogDescription>
            {zh
              ? "默认选择检测到的类别。Brus 只复制所选内容，不会修改原 Pi 数据。"
              : "Detected categories are selected by default. Brus copies only your selection and never modifies the original Pi data."}
          </DialogDescription>
        </DialogHeader>

        <div className="flex max-h-80 flex-col gap-2 overflow-y-auto py-1">
          {state.categories.map((category) => {
            const text = CATEGORY_TEXT[category.id]
            const checked = selected.has(category.id)
            return (
              <label key={category.id} className="flex cursor-pointer items-start gap-3 rounded-xl bg-card p-3 shadow-border hover:bg-fill-hover">
                <Checkbox
                  className="mt-0.5"
                  checked={checked}
                  aria-label={text ? (zh ? text.zh : text.en) : category.id}
                  onCheckedChange={(value) => {
                    setSelected((previous) => {
                      const next = new Set(previous)
                      if (value) next.add(category.id)
                      else next.delete(category.id)
                      return next
                    })
                  }}
                />
                <span className="min-w-0 flex-1">
                  <span className="block text-ui font-medium text-foreground">{text ? (zh ? text.zh : text.en) : category.id}</span>
                  <span className="mt-0.5 block text-ui-xs text-muted-foreground">{text ? (zh ? text.detailZh : text.detailEn) : ""}</span>
                </span>
                <span className="shrink-0 text-ui-xs text-muted-foreground tabular-nums">{category.count} {zh ? "项" : "items"}{category.migrated ? (zh ? " · 已迁移" : " · migrated") : ""}</span>
              </label>
            )
          })}
        </div>

        {error && <p role="alert" className="text-ui text-destructive-text">{error}</p>}

        <div className="flex flex-wrap items-center justify-between gap-2 pt-2">
          <Button variant="ghost" size="sm" disabled={busy} onClick={onDismiss}>{zh ? "暂不" : "Not now"}</Button>
          <div className="flex items-center gap-2">
            <Button variant="secondary" size="sm" disabled={busy} onClick={() => void resolve({ action: "fresh" })}>
              {zh ? "全新开始" : "Start fresh"}
            </Button>
            <Button size="sm" disabled={busy || selected.size === 0} onClick={() => void resolve({ action: "migrate", categories: [...selected] })}>
              {busy ? (zh ? "正在迁移…" : "Migrating…") : zh ? `迁移所选 (${selected.size})` : `Migrate selected (${selected.size})`}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
