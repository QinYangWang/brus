"use client";

import * as React from "react"
import { animate, motion, useMotionValue, useReducedMotion, useTransform } from "motion/react"

import { cn } from "@/lib/utils"
import { useLocale } from "@/components/ui/locale-provider"

/*
 * Inline reasoning effort slider: an elastic well with the label and current level printed
 * inside the track, a hash mark for every gap between levels, and pixel sparkles in the fill.
 * Drag, click or use the keyboard; the fill springs between levels and rubber-bands past the ends.
 *
 *   <ReasoningEffort value={effort} onValueChange={setEffort} />
 */

type ReasoningEffortValue = "off" | "low" | "medium" | "high" | "xhigh" | "max" | (string & {})

type ReasoningEffortLevel = { value: ReasoningEffortValue; label: string }

type ReasoningEffortSize = "sm" | "default"

type ReasoningEffortProps = Omit<React.ComponentProps<"div">, "defaultValue" | "onChange"> & {
  /** Levels, lowest first. */
  levels?: readonly ReasoningEffortLevel[]
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  /** Text printed at the left of the track; defaults to the localized "Reasoning effort". */
  label?: string
  size?: ReasoningEffortSize
  disabled?: boolean
  "aria-label"?: string
}

const CLICK_THRESHOLD = 3
const DEAD_ZONE = 32
const MAX_CURSOR_RANGE = 200
const MAX_STRETCH = 8
const HANDLE_BUFFER = 8
const LABEL_OFFSET = 16
const VALUE_OFFSET = 4
const GRAIN_CELL = 3

const EFFORT_SHORT: Record<string, string> = {
  off: "off",
  low: "low",
  medium: "med",
  high: "high",
  xhigh: "xhigh",
  max: "max",
}

const SPARKLE: Record<string, { density: number; speed: number }> = {
  off: { density: 0, speed: 0 },
  low: { density: 0.04, speed: 8 },
  medium: { density: 0.07, speed: 14 },
  high: { density: 0.1, speed: 24 },
  xhigh: { density: 0.14, speed: 34 },
  max: { density: 0.2, speed: 48 },
}

const SIZES = {
  sm: { track: "h-7", text: "text-ui-xs", handle: "h-3.5 w-0.75", hash: "h-2", radius: "rounded-control-md" },
  default: { track: "h-9", text: "text-ui-sm", handle: "h-4 w-1", hash: "h-2.5", radius: "rounded-control" },
} as const

function clamp(v: number, lo: number, hi: number) {
  return Math.max(lo, Math.min(hi, v))
}

function roundValue(val: number, step: number) {
  const s = step.toString()
  const dot = s.indexOf(".")
  const decimals = dot === -1 ? 0 : s.length - dot - 1
  return Number((Math.round(val / step) * step).toFixed(decimals))
}

function hashNoise(cell: number, tick: number) {
  const raw = Math.sin(cell * 127.1 + tick * 311.7) * 43_758.5453
  return raw - Math.floor(raw)
}

function shortLabel(level: ReasoningEffortLevel | undefined) {
  if (!level) return ""
  return EFFORT_SHORT[level.value] ?? level.label
}

function SparkleFill({ level, fraction }: { level: string; fraction: number }) {
  const canvasRef = React.useRef<HTMLCanvasElement>(null)
  const levelRef = React.useRef(level)
  const fractionRef = React.useRef(fraction)
  React.useEffect(() => {
    levelRef.current = level
    fractionRef.current = fraction
  }, [level, fraction])

  React.useEffect(() => {
    const canvas = canvasRef.current
    const context = canvas?.getContext("2d")
    if (!canvas || !context) return
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return
    const dpr = Math.min(window.devicePixelRatio || 1, 2)
    let frame = 0
    const draw = (now: number) => {
      frame = requestAnimationFrame(draw)
      if (!(canvas.checkVisibility?.() ?? true)) return
      const host = canvas.parentElement
      const fill = host?.querySelector<HTMLElement>('[data-slot="reasoning-effort-fill"]')
      if (!host || !fill) return
      const hostRect = host.getBoundingClientRect()
      const fillRect = fill.getBoundingClientRect()
      const width = Math.round(hostRect.width * dpr)
      const height = Math.round(hostRect.height * dpr)
      if (canvas.width !== width || canvas.height !== height) {
        canvas.width = width
        canvas.height = height
      }
      context.clearRect(0, 0, width, height)
      const known = SPARKLE[levelRef.current]
      const { density, speed } =
        known ?? { density: 0.02 + fractionRef.current * 0.16, speed: 6 + fractionRef.current * 36 }
      if (density === 0) return
      const fillLeft = (fillRect.left - hostRect.left) * dpr
      const fillWidth = fillRect.width * dpr
      const cell = GRAIN_CELL * dpr
      const columns = Math.ceil(fillWidth / cell)
      const rows = Math.ceil(height / cell)
      const seconds = now / 1000
      context.fillStyle = getComputedStyle(canvas).color
      for (let index = 0; index < columns * rows; index += 1) {
        if (hashNoise(index, 1) > density) continue
        const phase = hashNoise(index, 2) * Math.PI * 2
        const twinkle = Math.sin(seconds * (speed / 4) + phase)
        if (twinkle < 0.75) continue
        context.globalAlpha = ((twinkle - 0.75) / 0.25) * 0.45
        context.fillRect(fillLeft + (index % columns) * cell, Math.floor(index / columns) * cell, cell + 0.5, cell + 0.5)
      }
      context.globalAlpha = 1
    }
    frame = requestAnimationFrame(draw)
    return () => cancelAnimationFrame(frame)
  }, [])

  return (
    <canvas
      aria-hidden
      ref={canvasRef}
      data-slot="reasoning-effort-grain"
      className="pointer-events-none absolute inset-0 z-10 h-full w-full text-primary-text"
    />
  )
}

function EffortSlider({
  label,
  value,
  min,
  max,
  step,
  formatValue,
  size,
  disabled,
  onValueChange,
  "aria-label": ariaLabel,
}: {
  label: string
  value: number
  min: number
  max: number
  step: number
  formatValue: (value: number) => string
  size: ReasoningEffortSize
  disabled: boolean
  onValueChange: (value: number) => void
  "aria-label"?: string
}) {
  const reduce = useReducedMotion()
  const dims = SIZES[size]
  const wrapperRef = React.useRef<HTMLDivElement>(null)
  const trackRef = React.useRef<HTMLDivElement>(null)
  const labelRef = React.useRef<HTMLSpanElement>(null)
  const valueRef = React.useRef<HTMLSpanElement>(null)
  const [isInteracting, setIsInteracting] = React.useState(false)
  const [isDragging, setIsDragging] = React.useState(false)
  const [isHovered, setIsHovered] = React.useState(false)
  const [keyboardFocusRing, setKeyboardFocusRing] = React.useState(false)
  const pointerDownPos = React.useRef<{ x: number; y: number } | null>(null)
  const pendingPointerFocusRef = React.useRef(false)
  const isClickRef = React.useRef(true)
  const animRef = React.useRef<ReturnType<typeof animate> | null>(null)
  const wrapperRectRef = React.useRef<DOMRect | null>(null)
  const scaleRef = React.useRef(1)

  const span = max - min || 1
  const percentage = ((value - min) / span) * 100
  const isActive = isInteracting || isHovered
  const displayValue = formatValue(value)
  const fillPercent = useMotionValue(percentage)
  const fillWidth = useTransform(fillPercent, (pct) => `${pct}%`)
  const handleLeft = useTransform(fillPercent, (pct) => `max(4px, calc(${pct}% - 8px))`)
  const rubberStretch = useMotionValue(0)
  const rubberWidth = useTransform(rubberStretch, (s) => `calc(100% + ${Math.abs(s)}px)`)
  const rubberX = useTransform(rubberStretch, (s) => (s < 0 ? s : 0))

  const positionToValue = React.useCallback(
    (clientX: number) => {
      const rect = wrapperRectRef.current
      if (!rect) return min
      const sceneX = (clientX - rect.left) / scaleRef.current
      const nativeWidth = wrapperRef.current?.offsetWidth ?? rect.width
      const percent = clamp(sceneX / nativeWidth, 0, 1)
      return clamp(min + percent * span, min, max)
    },
    [min, max, span]
  )

  const animateFillTo = React.useCallback(
    (target: number) => {
      animRef.current?.stop()
      if (reduce) {
        fillPercent.jump(target)
        animRef.current = null
        return
      }
      animRef.current = animate(fillPercent, target, {
        type: "spring",
        stiffness: 300,
        damping: 25,
        mass: 0.8,
        onComplete: () => {
          animRef.current = null
        },
      })
    },
    [fillPercent, reduce]
  )

  React.useEffect(() => {
    if (isInteracting || animRef.current) return
    if (Math.abs(fillPercent.get() - percentage) < 0.5) {
      fillPercent.jump(percentage)
      return
    }
    animateFillTo(percentage)
  }, [percentage, isInteracting, fillPercent, animateFillTo])

  const computeRubberStretch = React.useCallback((clientX: number, sign: number) => {
    const rect = wrapperRectRef.current
    if (!rect) return 0
    const distancePast = sign < 0 ? rect.left - clientX : clientX - rect.right
    const overflow = Math.max(0, distancePast - DEAD_ZONE)
    return sign * MAX_STRETCH * Math.sqrt(Math.min(overflow / MAX_CURSOR_RANGE, 1))
  }, [])

  const handlePointerDown = (e: React.PointerEvent) => {
    if (disabled) return
    e.preventDefault()
    e.currentTarget.setPointerCapture(e.pointerId)
    pointerDownPos.current = { x: e.clientX, y: e.clientY }
    isClickRef.current = true
    setIsInteracting(true)
    pendingPointerFocusRef.current = true
    setKeyboardFocusRing(false)
    trackRef.current?.focus({ preventScroll: true })
    requestAnimationFrame(() => {
      pendingPointerFocusRef.current = false
    })
    const wrapper = wrapperRef.current
    if (wrapper) {
      const rect = wrapper.getBoundingClientRect()
      wrapperRectRef.current = rect
      scaleRef.current = rect.width / wrapper.offsetWidth
    }
  }

  const handlePointerMove = (e: React.PointerEvent) => {
    if (!isInteracting || !pointerDownPos.current) return
    const dx = e.clientX - pointerDownPos.current.x
    const dy = e.clientY - pointerDownPos.current.y
    if (isClickRef.current && Math.hypot(dx, dy) > CLICK_THRESHOLD) {
      isClickRef.current = false
      setIsDragging(true)
    }
    if (isClickRef.current) return
    const rect = wrapperRectRef.current
    if (rect && !reduce) {
      if (e.clientX < rect.left) rubberStretch.jump(computeRubberStretch(e.clientX, -1))
      else if (e.clientX > rect.right) rubberStretch.jump(computeRubberStretch(e.clientX, 1))
      else rubberStretch.jump(0)
    }
    const raw = positionToValue(e.clientX)
    const next = roundValue(clamp(raw, min, max), step)
    animRef.current?.stop()
    animRef.current = null
    fillPercent.jump(((next - min) / span) * 100)
    onValueChange(next)
  }

  const handlePointerUp = (e: React.PointerEvent) => {
    if (!isInteracting) return
    const raw = positionToValue(e.clientX)
    const discrete = span / step
    const snapped = isClickRef.current
      ? discrete <= 10
        ? clamp(min + Math.round((raw - min) / step) * step, min, max)
        : clamp(Math.round(((raw - min) / span) * 10) * (span / 10) + min, min, max)
      : roundValue(clamp(raw, min, max), step)
    animateFillTo(((snapped - min) / span) * 100)
    onValueChange(snapped)
    if (!reduce && rubberStretch.get() !== 0) {
      animate(rubberStretch, 0, { type: "spring", visualDuration: 0.35, bounce: 0.15 })
    }
    setIsInteracting(false)
    setIsDragging(false)
    pointerDownPos.current = null
  }

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (disabled) return
    const arrow = e.shiftKey ? step * 10 : step
    let next: number | null = null
    if (e.key === "ArrowRight" || e.key === "ArrowUp") next = value + arrow
    else if (e.key === "ArrowLeft" || e.key === "ArrowDown") next = value - arrow
    else if (e.key === "Home") next = min
    else if (e.key === "End") next = max
    if (next === null) return
    e.preventDefault()
    setKeyboardFocusRing(true)
    const snapped = roundValue(clamp(next, min, max), step)
    animateFillTo(((snapped - min) / span) * 100)
    onValueChange(snapped)
  }

  const [dodge, setDodge] = React.useState({ left: 38, right: 72 })
  React.useLayoutEffect(() => {
    const wrapper = wrapperRef.current
    if (!wrapper) return
    const measure = () => {
      const width = wrapper.offsetWidth
      if (width <= 0) return
      const leftLabel = labelRef.current?.offsetWidth
      const rightValue = valueRef.current?.offsetWidth
      const left = leftLabel ? ((LABEL_OFFSET + leftLabel + HANDLE_BUFFER) / width) * 100 : 38
      const right = rightValue ? ((width - VALUE_OFFSET - rightValue - HANDLE_BUFFER) / width) * 100 : 72
      setDodge((prev) => (prev.left === left && prev.right === right ? prev : { left, right }))
    }
    measure()
    if (typeof ResizeObserver === "undefined") return
    const observer = new ResizeObserver(measure)
    observer.observe(wrapper)
    if (labelRef.current) observer.observe(labelRef.current)
    if (valueRef.current) observer.observe(valueRef.current)
    return () => observer.disconnect()
  }, [label, displayValue])

  const valueDodge = percentage < dodge.left || percentage > dodge.right
  const handleOpacity = !isActive ? 0 : valueDodge ? 0.1 : isDragging ? 0.8 : 0.5
  const discrete = span / step
  const hashCount = discrete <= 10 ? Math.max(0, Math.round(discrete) - 1) : 9
  const hashPct = (i: number) => (discrete <= 10 ? (((i + 1) * step) / span) * 100 : (i + 1) * 10)

  return (
    <div ref={wrapperRef} data-slot="reasoning-effort-slider" className={cn("relative", dims.track)}>
      <motion.div
        ref={trackRef}
        role="slider"
        tabIndex={disabled ? -1 : 0}
        data-slot="reasoning-effort-track"
        data-active={isActive || undefined}
        data-focus-visible={keyboardFocusRing || undefined}
        aria-label={ariaLabel ?? label}
        aria-orientation="horizontal"
        aria-valuemin={min}
        aria-valuemax={max}
        aria-valuenow={value}
        aria-valuetext={displayValue}
        aria-disabled={disabled || undefined}
        className={cn(
          "group/elastic absolute inset-0 cursor-pointer touch-none overflow-hidden bg-muted outline-none select-none",
          dims.radius,
          "data-[focus-visible=true]:ring-2 data-[focus-visible=true]:ring-ring/50 data-[focus-visible=true]:ring-offset-1 data-[focus-visible=true]:ring-offset-background",
          disabled && "cursor-not-allowed opacity-50"
        )}
        style={{ width: rubberWidth, x: rubberX }}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerUp}
        onPointerCancel={handlePointerUp}
        onFocus={() => !pendingPointerFocusRef.current && setKeyboardFocusRing(true)}
        onBlur={() => setKeyboardFocusRing(false)}
        onKeyDown={handleKeyDown}
        onMouseEnter={() => setIsHovered(true)}
        onMouseLeave={() => setIsHovered(false)}
      >
        <div aria-hidden className="pointer-events-none absolute inset-0">
          {Array.from({ length: hashCount }, (_, i) => (
            <div
              key={i}
              className={cn(
                "absolute top-1/2 w-px -translate-x-1/2 -translate-y-1/2 rounded-full bg-transparent transition-colors duration-200 group-data-active/elastic:bg-primary/45",
                dims.hash
              )}
              style={{ left: `${hashPct(i)}%` }}
            />
          ))}
        </div>
        <motion.div
          data-slot="reasoning-effort-fill"
          aria-hidden
          className="pointer-events-none absolute inset-y-0 left-0 bg-primary/14 transition-colors group-data-active/elastic:bg-primary/24"
          style={{ width: fillWidth }}
        />
        <motion.div
          data-slot="reasoning-effort-handle"
          aria-hidden
          className={cn("pointer-events-none absolute top-1/2 rounded-full bg-primary", dims.handle)}
          style={{ left: handleLeft, y: "-50%" }}
          animate={{
            opacity: handleOpacity,
            scaleX: isActive ? 1 : 0.25,
            scaleY: isActive && valueDodge ? 0.75 : 1,
          }}
          transition={
            reduce
              ? { duration: 0 }
              : {
                  scaleX: { type: "spring", visualDuration: 0.25, bounce: 0.15 },
                  scaleY: { type: "spring", visualDuration: 0.2, bounce: 0.1 },
                  opacity: { duration: 0.15 },
                }
          }
        />
        <span
          ref={labelRef}
          aria-hidden
          className={cn(
            "pointer-events-none absolute top-1/2 left-3 inline-flex -translate-y-1/2 items-center font-medium text-muted-foreground",
            dims.text
          )}
        >
          {label}
        </span>
        <span
          ref={valueRef}
          aria-hidden
          className={cn(
            "pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 font-mono font-medium text-muted-foreground group-data-active/elastic:text-primary-text",
            dims.text
          )}
        >
          {displayValue}
        </span>
      </motion.div>
    </div>
  )
}

function ReasoningEffort({
  levels: levelsProp,
  value,
  defaultValue,
  onValueChange,
  label,
  size = "default",
  disabled = false,
  "aria-label": ariaLabel,
  className,
  ...props
}: ReasoningEffortProps) {
  const { labels } = useLocale()
  const levels = React.useMemo<readonly ReasoningEffortLevel[]>(
    () =>
      levelsProp ?? [
        { value: "off", label: labels.effortOff },
        { value: "low", label: labels.effortLow },
        { value: "medium", label: labels.effortMedium },
        { value: "high", label: labels.effortHigh },
        { value: "xhigh", label: labels.effortExtraHigh },
        { value: "max", label: labels.effortMax },
      ],
    [levelsProp, labels]
  )
  const [inner, setInner] = React.useState(defaultValue ?? levels[0]?.value ?? "off")
  const current = value !== undefined ? value : inner
  const index = Math.max(0, levels.findIndex((level) => level.value === current))
  const level = levels[index]
  const labelText = label ?? labels.reasoningEffort

  const commit = (next: number) => {
    const target = levels[clamp(Math.round(next), 0, levels.length - 1)]
    if (!target || target.value === level?.value) return
    if (value === undefined) setInner(target.value)
    onValueChange?.(target.value)
  }

  return (
    <div
      data-slot="reasoning-effort"
      data-size={size}
      data-disabled={disabled || undefined}
      className={cn("relative w-full", className)}
      {...props}
    >
      <SparkleFill level={level?.value ?? "off"} fraction={levels.length > 1 ? index / (levels.length - 1) : 0} />
      <EffortSlider
        label={labelText}
        aria-label={ariaLabel ?? labels.reasoningEffort}
        value={index}
        min={0}
        max={Math.max(0, levels.length - 1)}
        step={1}
        formatValue={(next) => shortLabel(levels[clamp(Math.round(next), 0, levels.length - 1)])}
        size={size}
        disabled={disabled}
        onValueChange={commit}
      />
    </div>
  )
}

export { ReasoningEffort }
export type { ReasoningEffortProps, ReasoningEffortLevel, ReasoningEffortSize }
