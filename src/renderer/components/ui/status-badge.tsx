import type * as React from "react"
import {
  AlertTriangleIcon,
  BanIcon,
  CheckIcon,
  CircleHelpIcon,
  ClockIcon,
  DollarSignIcon,
  EyeIcon,
  FileEditIcon,
  FlaskConicalIcon,
  GitBranchIcon,
  LightbulbIcon,
  LoaderIcon,
  LockIcon,
  PencilIcon,
  PinIcon,
  PlusIcon,
  RocketIcon,
  SearchIcon,
  ShieldAlertIcon,
  SkipForwardIcon,
  StarIcon,
  TrashIcon,
  UserIcon,
  UsersIcon,
  WrenchIcon,
  XIcon,
} from "lucide-react"
import { cn } from "@/lib/utils"
import { Badge } from "@/components/ui/badge"
import { EMPHASIS_SYNONYMS, EMPHASIS_VOCABULARY } from "../../../shared/emphasis"

type Tone = "error" | "warning" | "success" | "danger" | "mode" | "owner" | "neutral"
type Icon = React.ComponentType<{ className?: string }>

const ICONS: Record<string, Icon> = {
  done: CheckIcon, passed: CheckIcon, complete: CheckIcon, completed: CheckIcon, finished: CheckIcon,
  ok: CheckIcon, ready: CheckIcon, verified: CheckIcon, approved: CheckIcon,
  observed: EyeIcon, review: EyeIcon, preview: EyeIcon, recommended: StarIcon,
  fixed: WrenchIcon, implement: WrenchIcon, live: RocketIcon, shipped: RocketIcon,
  failed: XIcon, fail: XIcon, failing: XIcon, error: XIcon, rejected: XIcon,
  blocked: BanIcon, broken: BanIcon, unsafe: ShieldAlertIcon, down: XIcon,
  "needs you": UserIcon, decision: GitBranchIcon, unverified: CircleHelpIcon, "at risk": AlertTriangleIcon,
  "in progress": LoaderIcon, pending: ClockIcon, waiting: ClockIcon, partial: LoaderIcon, skipped: SkipForwardIcon,
  inferred: LightbulbIcon, brainstorm: LightbulbIcon, new: PlusIcon, changed: PencilIcon, draft: FileEditIcon,
  optional: CircleHelpIcon, "costs money": DollarSignIcon, destructive: TrashIcon, irreversible: LockIcon,
  investigate: SearchIcon, qualify: FlaskConicalIcon, owned: UserIcon, shared: UsersIcon, foreign: LockIcon,
  keep: PinIcon,
}

const TONE_WORDS = Object.fromEntries(
  Object.entries(EMPHASIS_VOCABULARY).map(([tone, words]) => [tone, words.map((word) => word.toLowerCase())]),
) as Record<Exclude<Tone, "neutral">, string[]>

const KNOWN = [...new Set([...Object.values(TONE_WORDS).flat(), ...Object.keys(ICONS), ...Object.keys(EMPHASIS_SYNONYMS)])]
  .sort((a, b) => b.length - a.length)

const TONE_CLASSES: Record<Tone, string> = {
  error: "bg-destructive-subtle text-destructive-text",
  warning: "bg-warning-subtle text-warning-text",
  success: "bg-success-subtle text-success-text",
  danger: "bg-destructive text-destructive-foreground",
  mode: "bg-info text-info-foreground",
  owner: "bg-info-subtle text-info-text",
  neutral: "bg-info-subtle text-info-text",
}

function splitLabel(label: string) {
  const text = label.replace(/\s+/g, " ").trim()
  const lower = text.toLowerCase()
  const known = KNOWN.find((word) => lower === word || (lower.startsWith(word) && /[ :]/.test(lower[word.length] ?? "")))
  const canonical = known ? EMPHASIS_SYNONYMS[known] : undefined
  const key = (canonical ?? known ?? lower).toLowerCase()
  return {
    key,
    word: canonical && known ? canonical + text.slice(known.length) : text,
    icon: ICONS[key],
  }
}

export function StatusBadge({ label, className }: { label: string; className?: string }) {
  const { key, word, icon: Icon } = splitLabel(label)
  const tone = (Object.keys(TONE_WORDS) as Exclude<Tone, "neutral">[])
    .find((name) => TONE_WORDS[name].includes(key)) ?? "neutral"
  return (
    <Badge
      data-slot="pi-emphasis"
      data-tone={tone}
      size="sm"
      className={cn("mx-0.5 rounded-full align-middle", TONE_CLASSES[tone], className)}
    >
      {Icon && <Icon />}
      <span>{word || label.trim()}</span>
    </Badge>
  )
}
