"use client";

import * as React from "react"
import { useLocale } from "@/components/ui/locale-provider"

import { ArrowDownIcon, ArrowUpIcon, TrendingDownIcon, TrendingUpIcon } from "lucide-react"
import { cn } from "@/lib/utils"
import { Badge } from "@/components/ui/badge"
import { Sparkline, type SparklineProps } from "@/components/ui/sparkline"

/*
 * One KPI: a label, a big number, how it moved and a sparkline of the trend.
 *
 *   <StatCard>
 *     <StatCardHeader>
 *       <StatCardLabel>MRR</StatCardLabel>
 *       <StatCardDelta value={12.4} />
 *     </StatCardHeader>
 *     <StatCardValue>$48,210</StatCardValue>
 *     <StatCardFooter>
 *       <StatCardHint>vs. last 30 days</StatCardHint>
 *       <StatCardSparkline values={trend} />
 *     </StatCardFooter>
 *   </StatCard>
 *
 * The delta decides its own tone: up is good unless `invert` (churn, latency).
 * The sparkline follows the delta's tone unless you colour it yourself.
 */

type Tone = "positive" | "negative" | "neutral"
const StatCardContext = React.createContext<{ tone: Tone; setTone: (t: Tone) => void }>({ tone: "neutral", setTone: () => {} })

function StatCardGroup({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="stat-card-group"
      className={cn(
        "grid grid-cols-1 divide-y divide-border overflow-hidden rounded-compact bg-card shadow-border sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4 lg:divide-x",
        className
      )}
      {...props}
    />
  )
}

type StatCardProps = React.ComponentProps<"div"> & {
  size?: "sm" | "default"
}

function StatCard({ size = "default", className, children, ...props }: StatCardProps) {
  const [tone, setTone] = React.useState<Tone>("neutral")
  const ctx = React.useMemo(() => ({ tone, setTone }), [tone])
  return (
    <StatCardContext.Provider value={ctx}>
      <div
        data-slot="stat-card"
        data-tone={tone}
        data-size={size}
        className={cn(
          "group/stat flex min-w-0 flex-col gap-2 rounded-compact bg-card p-4 text-ui text-card-foreground shadow-raised",
          size === "sm" && "gap-1.5 p-3.5",
          "in-data-[slot=stat-card-group]:rounded-none in-data-[slot=stat-card-group]:bg-transparent in-data-[slot=stat-card-group]:shadow-none",
          className
        )}
        {...props}
      >
        {children}
      </div>
    </StatCardContext.Provider>
  )
}

function StatCardHeader({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="stat-card-header" className={cn("flex min-h-6 items-center justify-between gap-3", className)} {...props} />
}

function StatCardLabel({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="stat-card-label" className={cn("flex min-w-0 items-center gap-1.5 truncate text-ui text-muted-foreground [&_svg]:size-4 [&_svg]:shrink-0", className)} {...props} />
}

function StatCardRow({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="stat-card-row" className={cn("flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1", className)} {...props} />
}

function StatCardValue({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="stat-card-value"
      className={cn(
        "truncate text-2xl leading-tight font-semibold tracking-tight tabular-nums group-data-[size=sm]/stat:text-xl",
        className
      )}
      {...props}
    />
  )
}

type StatCardDeltaProps = Omit<React.ComponentProps<typeof Badge>, "children" | "variant"> & {
  /** Change as a number; its sign sets the arrow. */
  value: number
  /** Unit after the number. Default "%". */
  unit?: string
  /** A rise is bad (churn, errors, latency). */
  invert?: boolean
  /** Decimal places. Default 1. */
  precision?: number
  /** Badge pill (default) or compact inline trend readout. */
  variant?: "badge" | "inline"
  /** Prefix negative values with `-` (automatically enabled when `variant="inline"`). */
  signed?: boolean
}

function StatCardDelta({
  value,
  unit = "%",
  invert = false,
  precision = 1,
  variant = "badge",
  signed = false,
  className,
  ...props
}: StatCardDeltaProps) {
  const l10n = useLocale().labels

  const { setTone } = React.useContext(StatCardContext)
  const tone: Tone = value === 0 ? "neutral" : value > 0 !== invert ? "positive" : "negative"
  React.useLayoutEffect(() => setTone(tone), [tone, setTone])
  const ariaLabel = props["aria-label"] ?? `${value >= 0 ? l10n.up : l10n.down} ${Math.abs(value).toFixed(precision)}${unit}`
  const sign = (signed || variant === "inline") && value < 0 ? "-" : ""

  if (variant === "inline") {
    const Trend = value >= 0 ? TrendingUpIcon : TrendingDownIcon
    const spanProps = { ...props } as Record<string, unknown>
    delete spanProps.size
    delete spanProps.render
    return (
      <span
        data-slot="stat-card-delta"
        data-variant="inline"
        className={cn(
          "inline-flex shrink-0 items-center gap-1 text-ui-xs font-medium tabular-nums",
          tone === "positive" ? "text-success-text" : tone === "negative" ? "text-destructive-text" : "text-muted-foreground",
          className
        )}
        {...(spanProps as React.ComponentProps<"span">)}
        aria-label={ariaLabel}
      >
        {value !== 0 && <Trend className="size-3.5 shrink-0" />}
        {sign}
        {Math.abs(value).toFixed(precision)}
        {unit}
      </span>
    )
  }

  const Arrow = value >= 0 ? ArrowUpIcon : ArrowDownIcon
  const toneClass =
    tone === "positive"
      ? "bg-success-subtle text-success-text"
      : tone === "negative"
        ? "bg-destructive-subtle text-destructive-text"
        : undefined
  return (
    <Badge
      data-slot="stat-card-delta"
      size="sm"
      variant={tone === "neutral" ? "outline" : "chip"}
      className={cn("tabular-nums", toneClass, className)}
      {...props}
      aria-label={ariaLabel}
    >
      {value !== 0 && <Arrow />}
      {sign}
      {Math.abs(value).toFixed(precision)}
      {unit}
    </Badge>
  )
}

function StatCardFooter({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="stat-card-footer" className={cn("flex min-w-0 items-end justify-between gap-4", className)} {...props} />
}

function StatCardHint({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="stat-card-hint" className={cn("min-w-0 truncate text-ui-sm text-muted-foreground", className)} {...props} />
}

/** Sparkline tinted by the card's delta (success / destructive / muted). Pass a text colour to override. */
function StatCardSparkline({ className, ...props }: SparklineProps) {
  const { tone } = React.useContext(StatCardContext)
  return (
    <Sparkline
      data-slot="stat-card-sparkline"
      className={cn(
        "h-9 w-24 shrink-0",
        tone === "positive" ? "text-success-text" : tone === "negative" ? "text-destructive-text" : "text-muted-foreground",
        className
      )}
      {...props}
    />
  )
}

export { StatCard, StatCardGroup, StatCardHeader, StatCardLabel, StatCardRow, StatCardValue, StatCardDelta, StatCardFooter, StatCardHint, StatCardSparkline }
export type { StatCardDeltaProps, StatCardProps }
