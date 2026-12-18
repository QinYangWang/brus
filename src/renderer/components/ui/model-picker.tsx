"use client";

import * as React from "react"
import { Combobox as ComboboxPrimitive } from "@base-ui/react/combobox"
import { Select as SelectPrimitive } from "@base-ui/react/select"

import { ZapIcon, CheckIcon, SearchIcon, ShieldIcon } from "lucide-react"
import { cn } from "@/lib/utils"
import { Button } from "@/components/ui/button"
import { ReasoningEffort } from "@/components/ui/reasoning-effort"
import { Input } from "@/components/ui/input"
import { Kbd } from "@/components/ui/kbd"
import {
  ComboboxContent,
  ComboboxEmpty,
  ComboboxGroup,
  ComboboxItem,
  ComboboxLabel,
  ComboboxList,
  ComboboxSearch,
  ComboboxSeparator,
} from "@/components/ui/combobox"
import { useLocale } from "@/components/ui/locale-provider"
import { Menu, MenuContent, MenuGroup, MenuItem, MenuLabel, MenuSeparator, MenuTrigger } from "@/components/ui/menu"

type PickerTone = "default" | "warning" | "destructive"

type PickerOption = {
  value: string
  label: string
  description?: string
  /** Leading glyph in the menu row and, when selected, on the trigger. */
  icon?: React.ReactNode
  /** Group heading; options with the same group sit together. */
  group?: string
  /** Colours the trigger while this option is selected (e.g. full access = warning). */
  tone?: PickerTone
  disabled?: boolean
}

type ComposerPickerProps = {
  options: PickerOption[]
  value?: string
  onValueChange?: (value: string) => void
  /** Accessible name of the trigger, e.g. "Model". */
  label: string
  /** Trigger glyph when the selected option has none. */
  icon?: React.ReactNode
  /** Heading above the options. */
  heading?: string
  /** Shown on the trigger when nothing is selected. */
  placeholder?: string
  side?: "top" | "bottom"
  align?: "start" | "center" | "end"
  disabled?: boolean
  className?: string
  /**
   * Extra content under the options (a "Manage models…" item). With `searchable` the list is not a
   * menu, so pass a plain button or link here instead of a `MenuItem`.
   */
  footer?: React.ReactNode
  /** A search field at the top of the list, filtering on label, value and group. Suits long lists. */
  searchable?: boolean
  /** Placeholder and accessible name of the search field. */
  searchPlaceholder?: string
  /** Shown when the search matches nothing. */
  emptyLabel?: React.ReactNode
  /** With `searchable`, show at most this many options per group until searching or "Show all". */
  maxPerGroup?: number
  /**
   * Inside a narrow `AgentComposer` (toolbar under 28rem: phones, tablets, split panes) show only the
   * glyph and chevron; the label stays the accessible name. Ignored when there is no glyph.
   * `ModePicker` and `EffortPicker` default to `true`, `ModelPicker` and `ComposerPicker` to `false`.
   */
  compact?: boolean
  /**
   * Show each option's `description` under its name. `ComposerPicker` and `ModePicker` default to `true`;
   * `ModelPicker` and `EffortPicker` default to `false`, so model and effort rows are the name alone.
   */
  showDescriptions?: boolean
  /** Extra content after the label on the trigger (a short readout of a linked setting). */
  triggerSuffix?: React.ReactNode
  /** Runs before the popup's own key handling; call `preventDefault` to claim a key. */
  onContentKeyDown?: (event: React.KeyboardEvent<HTMLDivElement>) => void
}

/**
 * Small ghost trigger + menu used in agent composers: shows the selected
 * option's icon and label, opens a list (with descriptions when `showDescriptions`) and a check
 * on the current choice. `ModelPicker`, `EffortPicker` and `ModePicker` are presets.
 */
function ComposerPicker(props: ComposerPickerProps) {
  if (props.searchable) return <ComposerPickerSearch {...props} />
  return <ComposerPickerMenu {...props} />
}

function groupOptions(options: PickerOption[]) {
  const map = new Map<string, PickerOption[]>()
  for (const o of options) {
    const key = o.group ?? ""
    map.set(key, [...(map.get(key) ?? []), o])
  }
  return [...map.entries()]
}

const triggerClass =
  // Shrinks (label truncates) instead of pushing the composer toolbar wider.
  "min-w-0 shrink px-2 font-normal text-muted-foreground hover:text-foreground data-[tone=destructive]:text-destructive-text data-[tone=warning]:text-warning-text"

/** Trigger props and content shared by the menu and the searchable list. */
function usePickerTrigger({ options, value, label, icon, placeholder, compact = false, className, triggerSuffix }: ComposerPickerProps) {
  const { labels } = useLocale()
  const selected = options.find((o) => o.value === value)
  const glyph = selected?.icon ?? icon
  const shown = selected?.label ?? placeholder ?? labels.select
  const button = (
    <Button
      variant="ghost"
      size="sm"
      aria-label={`${label}: ${shown}`}
      data-slot="composer-picker"
      data-tone={selected?.tone ?? "default"}
      data-compact={(compact && !!glyph) || undefined}
      className={cn(triggerClass, className)}
    />
  )
  const content = (
    <>
      {glyph && <span className="flex shrink-0 items-center [&_svg]:size-3.5">{glyph}</span>}
      <span className={cn("min-w-0 truncate", compact && glyph && "@max-md/composer-toolbar:hidden")}>{shown}</span>
      {triggerSuffix != null && (
        <span data-slot="composer-picker-suffix" className={cn("shrink-0 opacity-64", compact && glyph && "@max-md/composer-toolbar:hidden")}>
          {triggerSuffix}
        </span>
      )}
    </>
  )
  return { selected, button, content }
}

function OptionBody({ option, showDescription }: { option: PickerOption; showDescription: boolean }) {
  return (
    <>
      {option.icon && <span className="flex h-4.5 shrink-0 items-center">{option.icon}</span>}
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate">{option.label}</span>
        {showDescription && option.description && <span className="text-ui-xs text-pretty text-muted-foreground">{option.description}</span>}
      </span>
    </>
  )
}

// Two-line rows (with descriptions) align to the top line; single-line rows keep the menu's row height.

/** Capture-phase key hook: a key the caller claims (preventDefault) never reaches the popup's own handling. */
function contentKeyDown(handler?: (event: React.KeyboardEvent<HTMLDivElement>) => void) {
  if (!handler) return undefined
  return (event: React.KeyboardEvent<HTMLDivElement>) => {
    handler(event)
    if (event.defaultPrevented) event.stopPropagation()
  }
}

function ComposerPickerMenu(props: ComposerPickerProps) {
  const { options, value, onValueChange, heading, side = "top", align = "start", disabled, footer, showDescriptions = true, onContentKeyDown } = props
  const { button, content } = usePickerTrigger(props)
  const groups = React.useMemo(() => groupOptions(options), [options])

  return (
    <Menu>
      <MenuTrigger disabled={disabled} render={button}>
        {content}
      </MenuTrigger>
      <MenuContent side={side} align={align} className="max-h-80 w-64" onKeyDownCapture={contentKeyDown(onContentKeyDown)}>
        {/* design-check-ignore menu-label-group -- a title above the groups renders as a plain heading */}
        {heading && <MenuLabel>{heading}</MenuLabel>}
        {groups.map(([group, items], gi) => (
          <React.Fragment key={group || gi}>
            {gi > 0 && <MenuSeparator />}
            <MenuGroup>
              {group && <MenuLabel>{group}</MenuLabel>}
              {items.map((o) => (
                <MenuItem
                  key={o.value}
                  data-value={o.value}
                  disabled={o.disabled}
                  onClick={() => onValueChange?.(o.value)}
                  className={cn(showDescriptions && o.description && "items-start py-1", o.tone === "warning" && "[&_svg]:text-warning-text", o.tone === "destructive" && "[&_svg]:text-destructive-text")}
                >
                  <OptionBody option={o} showDescription={showDescriptions} />
                  <span className="flex h-4.5 w-4 shrink-0 items-center justify-center">
                    {o.value === value && <CheckIcon className="!text-foreground" />}
                  </span>
                </MenuItem>
              ))}
            </MenuGroup>
          </React.Fragment>
        ))}
        {footer && (
          <>
            <MenuSeparator />
            {footer}
          </>
        )}
      </MenuContent>
    </Menu>
  )
}

type PickerGroup = { value: string; items: PickerOption[] }

function matches(o: PickerOption, words: string[]) {
  const hay = `${o.label} ${o.value} ${o.group ?? ""}`.toLowerCase()
  return words.every((w) => hay.includes(w))
}

/** The searchable list: a field at the top keeps focus, arrows move the highlight, Enter picks. */
function ComposerPickerSearch(props: ComposerPickerProps) {
  const { options, value, onValueChange, heading, side = "top", align = "start", disabled, footer, searchPlaceholder, emptyLabel, maxPerGroup, showDescriptions = true, onContentKeyDown } = props
  const { labels } = useLocale()
  const { selected, button, content } = usePickerTrigger(props)
  const [query, setQuery] = React.useState("")
  const [expanded, setExpanded] = React.useState<Set<string>>(() => new Set())

  const groups = React.useMemo<PickerGroup[]>(() => groupOptions(options).map(([g, items]) => ({ value: g, items })), [options])
  const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean)
  const searching = words.length > 0
  const hidden = new Map<string, number>()
  const filtered = groups
    .map((g) => {
      if (searching) return { ...g, items: g.items.filter((o) => matches(o, words)) }
      if (!maxPerGroup || expanded.has(g.value) || g.items.length <= maxPerGroup) return g
      const head = g.items.slice(0, maxPerGroup)
      // Keep the current choice visible even when it sits past the cap.
      const chosen = g.items.find((o) => o.value === value)
      const items = chosen && !head.includes(chosen) ? [...head, chosen] : head
      hidden.set(g.value, g.items.length - items.length)
      return { ...g, items }
    })
    .filter((g) => g.items.length > 0)
  const placeholderText = searchPlaceholder ?? labels.searchPlaceholder

  return (
    <ComboboxPrimitive.Root<PickerOption>
      items={groups}
      filteredItems={filtered}
      value={selected ?? null}
      onValueChange={(o) => {
        if (o) onValueChange?.(o.value)
      }}
      inputValue={query}
      onInputValueChange={setQuery}
      onOpenChange={(open) => {
        if (open) return
        setQuery("")
        setExpanded(new Set())
      }}
      itemToStringLabel={(o) => o.label}
      itemToStringValue={(o) => o.value}
      isItemEqualToValue={(a, b) => a.value === b.value}
      autoHighlight
      disabled={disabled}
    >
      <ComboboxPrimitive.Trigger render={button}>{content}</ComboboxPrimitive.Trigger>
      <ComboboxContent side={side} align={align} aria-label={props.label} className="w-72 max-w-(--available-width)" onKeyDownCapture={contentKeyDown(onContentKeyDown)}>
        {heading && <div className="px-2.5 pt-2 text-ui-sm font-medium text-muted-foreground">{heading}</div>}
        <ComboboxSearch placeholder={placeholderText} aria-label={placeholderText} />
        <ComboboxEmpty className="py-4">{emptyLabel ?? labels.noResults}</ComboboxEmpty>
        <ComboboxList className="max-h-80">
          {(group: PickerGroup, gi: number) => (
            <React.Fragment key={group.value || gi}>
              {gi > 0 && <ComboboxSeparator />}
              <ComboboxGroup items={group.items}>
                {group.value && <ComboboxLabel>{group.value}</ComboboxLabel>}
                <ComboboxPrimitive.Collection>
                  {(o: PickerOption) => (
                    <ComboboxItem key={o.value} value={o} data-value={o.value} disabled={o.disabled} className={cn(showDescriptions && o.description && "items-start py-1", o.tone === "warning" && "[&_svg]:text-warning-text", o.tone === "destructive" && "[&_svg]:text-destructive-text")}>
                      <OptionBody option={o} showDescription={showDescriptions} />
                    </ComboboxItem>
                  )}
                </ComboboxPrimitive.Collection>
                {(hidden.get(group.value) ?? 0) > 0 && (
                  <button
                    type="button"
                    tabIndex={-1}
                    data-slot="composer-picker-show-all"
                    // Keep focus in the search field.
                    onPointerDown={(e) => e.preventDefault()}
                    onClick={() => setExpanded((prev) => new Set(prev).add(group.value))}
                    className="flex min-h-6.5 w-full cursor-pointer items-center rounded-inner px-2 text-ui text-muted-foreground outline-none hover:bg-secondary hover:text-foreground"
                  >
                    {labels.showAll(group.items.length + (hidden.get(group.value) ?? 0))}
                  </button>
                )}
              </ComboboxGroup>
            </React.Fragment>
          )}
        </ComboboxList>
        {footer && <div className="border-t border-border p-1">{footer}</div>}
      </ComboboxContent>
    </ComboboxPrimitive.Root>
  )
}

type ModelPickerSize = "sm" | "md" | "lg"

type ModelOption = {
  id: string
  name: string
  /** Kept for API compatibility; rows show the name, tag and id. */
  description?: string
  /** Provider name used for grouping, e.g. "OpenAI". */
  provider?: string
  /** Provider or model mark shown before the name. */
  icon?: React.ReactNode
  /** Short capability pill after the name, e.g. "fast" or "open". */
  tag?: string
  disabled?: boolean
  /** `false` for a model that can't reason: `ThinkingModelPicker` hides the effort control. */
  reasoning?: boolean
}

type ModelPickerProps = {
  /** Models to choose from; grouped by `provider` in listed order. */
  models: ModelOption[]
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  /** Accessible name of the trigger. */
  label?: string
  /** Trigger content when nothing is selected. */
  placeholder?: React.ReactNode
  size?: ModelPickerSize
  side?: "top" | "bottom"
  align?: "start" | "center" | "end"
  /** Provider logos keyed by provider name, used when a model has no `icon`. */
  logos?: Record<string, React.ReactNode>
  /** Model ids to hide from the list. */
  excludeModels?: string[]
  /** Select the first available model when the current value is not listed. */
  fallbackToFirst?: boolean
  searchPlaceholder?: string
  emptyLabel?: React.ReactNode
  /** Pinned content below the scrolling list inside the popup. */
  footer?: React.ReactNode
  /** Extra content after the model name on the trigger. */
  triggerSuffix?: React.ReactNode
  /** Runs before the popup's own key handling; preventDefault to claim a key. */
  onPopupKeyDown?: (event: React.KeyboardEvent<HTMLDivElement>) => void
  portalContainer?: SelectPrimitive.Portal.Props["container"]
  disabled?: boolean
  className?: string
}

type EffortLevel = { value: string; label: string; description?: string }

type ThinkingModelPickerProps = Omit<ModelPickerProps, "footer" | "triggerSuffix"> & {
  /** Effort levels, lowest first. Defaults to low / medium / high. */
  levels?: readonly EffortLevel[]
  effort: string
  onEffortChange: (effort: string) => void
}

const MODEL_TRIGGER_SIZE: Record<ModelPickerSize, string> = {
  sm: "h-7 gap-1.5 rounded-control-md px-2 text-ui-sm",
  md: "h-8 gap-2 rounded-control px-2.5 text-ui",
  lg: "h-9 gap-2 rounded-control px-3 text-ui-lg",
}

const EFFORT_FOOTER_SIZE = { lg: "default", md: "sm", sm: "sm" } as const

const EFFORT_SHORT: Record<string, string> = {
  off: "off",
  low: "low",
  medium: "med",
  high: "high",
  xhigh: "xhigh",
  max: "max",
}

function ModelLogo(model: ModelOption, logos: Record<string, React.ReactNode> | undefined, reserve: boolean) {
  const icon = model.icon ?? (model.provider ? logos?.[model.provider] : undefined)
  if (!icon) {
    return reserve ? <span aria-hidden data-slot="model-picker-logo" className="size-4 shrink-0" /> : null
  }
  return (
    <span
      aria-hidden
      data-slot="model-picker-logo"
      className="inline-flex size-4 shrink-0 items-center justify-center text-muted-foreground [&_img]:size-full [&_svg]:size-full [&_span]:size-full"
    >
      {icon}
    </span>
  )
}

function modelMatches(model: ModelOption, query: string) {
  const haystack = `${model.name} ${model.id} ${model.provider ?? ""}`.toLowerCase()
  return query
    .toLowerCase()
    .split(/\s+/u)
    .filter(Boolean)
    .every((part) => haystack.includes(part))
}

function groupModels(models: ModelOption[]) {
  const map = new Map<string, ModelOption[]>()
  for (const model of models) {
    const key = model.provider ?? ""
    const list = map.get(key)
    if (list) list.push(model)
    else map.set(key, [model])
  }
  return [...map.entries()]
}

/** Centers the selected model in the scroller on open. */
function ModelScrollSelected({ scrollerRef }: { scrollerRef: React.RefObject<HTMLDivElement | null> }) {
  React.useEffect(() => {
    const scroller = scrollerRef.current
    const selected = scroller?.querySelector<HTMLElement>('[data-selected]')
    if (scroller && selected) {
      scroller.scrollTop = selected.offsetTop - scroller.clientHeight / 2 + selected.offsetHeight / 2
    }
  }, [scrollerRef])
  return <span hidden />
}

function ModelPicker({
  models,
  value,
  defaultValue,
  onValueChange,
  label,
  placeholder,
  size = "md",
  side = "bottom",
  align = "start",
  logos,
  excludeModels,
  fallbackToFirst = false,
  searchPlaceholder,
  emptyLabel,
  footer,
  triggerSuffix,
  onPopupKeyDown,
  portalContainer,
  disabled = false,
  className,
}: ModelPickerProps) {
  const { labels } = useLocale()
  const [inner, setInner] = React.useState(defaultValue)
  const current = value !== undefined ? value : inner
  const excluded = new Set(excludeModels)
  const visible = excluded.size ? models.filter((model) => !excluded.has(model.id)) : models
  const selected = visible.find((model) => model.id === current)
  const [query, setQuery] = React.useState("")
  const searchRef = React.useRef<HTMLInputElement>(null)
  const scrollerRef = React.useRef<HTMLDivElement>(null)
  const filtered = query ? visible.filter((model) => modelMatches(model, query)) : visible
  const grouped = React.useMemo(() => groupModels(filtered), [filtered])
  const placeholderText = searchPlaceholder ?? labels.searchPlaceholder

  const setValue = (next: string) => {
    if (value === undefined) setInner(next)
    onValueChange?.(next)
  }

  React.useEffect(() => {
    if (!fallbackToFirst) return
    if (!selected && visible[0]) setValue(visible[0].id)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fallbackToFirst, models, value])

  const focusSearch = () => requestAnimationFrame(() => searchRef.current?.focus())

  return (
    <SelectPrimitive.Root<string>
      items={visible.map((model) => ({ label: model.name, value: model.id }))}
      value={current}
      onValueChange={(next) => {
        if (typeof next === "string") setValue(next)
      }}
      onOpenChange={(open) => {
        if (open) focusSearch()
        else setQuery("")
      }}
      disabled={disabled}
    >
      <SelectPrimitive.Trigger
        data-slot="model-picker-trigger"
        data-size={size}
        aria-label={label ?? labels.model}
        className={cn(
          "inline-flex w-fit max-w-full min-w-0 shrink-0 cursor-pointer items-center gap-2 bg-transparent font-normal text-foreground transition-[background-color,color] duration-150 ease-out outline-none hover:bg-secondary focus-visible:ring-2 focus-visible:ring-ring data-disabled:pointer-events-none data-disabled:opacity-64 data-popup-open:bg-secondary aria-expanded:bg-secondary",
          MODEL_TRIGGER_SIZE[size],
          className
        )}
      >
        <SelectPrimitive.Value className="flex min-w-0 flex-1 items-center gap-2 truncate">
          {selected ? (
            <>
              {ModelLogo(selected, logos, Boolean(logos))}
              <span className="min-w-0 truncate font-normal" title={selected.name}>
                {selected.name}
              </span>
              {triggerSuffix}
            </>
          ) : (
            <span className="truncate text-muted-foreground">{placeholder ?? labels.select}</span>
          )}
        </SelectPrimitive.Value>
      </SelectPrimitive.Trigger>
      <SelectPrimitive.Portal container={portalContainer}>
        <SelectPrimitive.Positioner
          align={align}
          alignItemWithTrigger={false}
          side={side}
          sideOffset={4}
          className="isolate z-50"
        >
          <SelectPrimitive.Popup
            data-slot="model-picker-content"
            className="relative isolate z-50 flex max-h-(--available-height) w-max min-w-80 max-w-[min(24rem,90vw)] flex-col overflow-hidden rounded-panel bg-popover text-popover-foreground shadow-surface outline-none"
            onKeyDown={(event) => {
              onPopupKeyDown?.(event)
              if (event.defaultPrevented) return
              const typing = event.key.length === 1 && !(event.metaKey || event.ctrlKey || event.altKey)
              if ((typing || event.key === "Backspace") && document.activeElement !== searchRef.current) {
                event.preventDefault()
                event.stopPropagation()
                searchRef.current?.focus()
                setQuery(typing ? query + event.key : query.slice(0, -1))
              }
            }}
          >
            <div className="shrink-0 p-2 pb-1">
              <div className="flex h-8 items-center gap-2 rounded-control bg-background px-2.5 shadow-well transition-[box-shadow,background-color] focus-within:ring-2 focus-within:ring-ring dark:bg-input/32">
                <SearchIcon aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
                <Input
                  ref={searchRef}
                  value={query}
                  onChange={(event) => setQuery(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === "Escape" && query) {
                      event.stopPropagation()
                      setQuery("")
                      return
                    }
                    if (event.key.length === 1 || event.key === "Backspace") event.stopPropagation()
                  }}
                  placeholder={placeholderText}
                  aria-label={placeholderText}
                  autoComplete="off"
                  spellCheck={false}
                  className="h-full min-w-0 flex-1 rounded-none bg-transparent px-0 text-ui shadow-none focus-visible:ring-0 dark:bg-transparent"
                />
              </div>
            </div>

            <div
              ref={scrollerRef}
              data-slot="model-picker-scroller"
              className="relative h-72 min-h-0 shrink-0 overflow-y-auto overscroll-contain p-1 scrollbar-thin"
            >
              <ModelScrollSelected scrollerRef={scrollerRef} />
              {filtered.length === 0 ? (
                <p className="px-3 py-5 text-center text-ui-sm text-muted-foreground">
                  {emptyLabel ?? labels.noResults}
                </p>
              ) : (
                <SelectPrimitive.List className="relative z-10">
                  {grouped.map(([provider, group]) => (
                    <SelectPrimitive.Group key={provider || "_"} className="py-0.5">
                      {provider ? (
                        <SelectPrimitive.GroupLabel className="px-2 pt-1.5 pb-1 font-mono text-ui-2xs uppercase tracking-wide text-muted-foreground">
                          {provider}
                        </SelectPrimitive.GroupLabel>
                      ) : null}
                      {group.map((model) => (
                        <SelectPrimitive.Item
                          key={model.id}
                          value={model.id}
                          disabled={model.disabled}
                          data-slot="model-picker-item"
                          className="relative flex min-h-8 cursor-default items-center gap-2 rounded-control-sm py-1 pr-8 pl-2 text-ui outline-none select-none hover:bg-accent data-highlighted:bg-accent data-disabled:pointer-events-none data-disabled:opacity-64"
                        >
                          {ModelLogo(model, logos, Boolean(logos))}
                          <span className="shrink-0 truncate font-medium">{model.name}</span>
                          {model.tag ? (
                            <span className="shrink-0 rounded-control-sm border border-border px-1 py-px font-mono text-ui-2xs leading-none text-muted-foreground uppercase">
                              {model.tag}
                            </span>
                          ) : null}
                          <span className="ms-auto min-w-0 max-w-32 truncate font-mono text-ui-2xs text-muted-foreground/70" title={model.id}>
                            {model.id}
                          </span>
                          <SelectPrimitive.ItemIndicator className="absolute end-2 flex size-4 items-center justify-center">
                            <CheckIcon className="size-3.5 text-foreground" />
                          </SelectPrimitive.ItemIndicator>
                        </SelectPrimitive.Item>
                      ))}
                    </SelectPrimitive.Group>
                  ))}
                </SelectPrimitive.List>
              )}
            </div>

            {footer ? <div className="shrink-0 border-t border-border">{footer}</div> : null}
          </SelectPrimitive.Popup>
        </SelectPrimitive.Positioner>
      </SelectPrimitive.Portal>
    </SelectPrimitive.Root>
  )
}

function effortShort(level: EffortLevel | undefined) {
  if (!level) return ""
  return EFFORT_SHORT[level.value] ?? level.label
}

function EffortReadout({ level }: { level: EffortLevel | undefined }) {
  if (!level) return null
  return (
    <span
      aria-hidden
      className={cn(
        "ms-0.5 w-[4.5ch] shrink-0 font-mono text-ui-2xs leading-none",
        level.value === "off" ? "text-muted-foreground/70" : "text-primary-text"
      )}
    >
      {effortShort(level)}
    </span>
  )
}

/**
 * Model picker with a pinned thinking-select footer, copied from Neon's ThinkingModelSelect
 * structure and styled with PaneUI tokens: the trigger echoes the current effort, Tab and
 * Shift+Tab cycle levels while open, and a model with `reasoning: false` hides the footer.
 */
function ThinkingModelPicker({
  models,
  levels,
  effort,
  onEffortChange,
  value,
  defaultValue,
  size = "md",
  ...props
}: ThinkingModelPickerProps) {
  const { labels } = useLocale()
  const steps = levels ?? [
    { value: "low", label: labels.effortLow },
    { value: "medium", label: labels.effortMedium },
    { value: "high", label: labels.effortHigh },
  ]
  const selected = models.find((model) => model.id === (value ?? defaultValue))
  const thinks = selected?.reasoning !== false
  const current = steps.find((step) => step.value === effort)
  const index = Math.max(0, steps.findIndex((step) => step.value === effort))
  const cycle = (direction: number) => {
    const next = steps[(index + direction + steps.length) % steps.length]
    if (next) onEffortChange(next.value)
  }

  const footer = thinks ? (
    <div
      data-slot="thinking-model-picker-effort"
      role="presentation"
      onKeyDown={(event) => {
        if (event.key === "Tab") return
        event.stopPropagation()
      }}
      onPointerDown={(event) => event.stopPropagation()}
      className="flex items-center gap-2 bg-muted/25 p-1.5"
    >
      <ReasoningEffort
        levels={steps}
        value={effort}
        onValueChange={onEffortChange}
        size={EFFORT_FOOTER_SIZE[size]}
        disabled={props.disabled}
        className="min-w-0 flex-1"
      />
      <Kbd size="sm" className="shrink-0 lowercase">tab</Kbd>
    </div>
  ) : undefined

  return (
    <ModelPicker
      {...props}
      models={models}
      value={value}
      defaultValue={defaultValue}
      size={size}
      footer={footer}
      triggerSuffix={thinks ? <EffortReadout level={current} /> : undefined}
      onPopupKeyDown={(event) => {
        props.onPopupKeyDown?.(event)
        if (event.defaultPrevented || !thinks) return
        if (event.key === "Tab") {
          event.preventDefault()
          event.stopPropagation()
          cycle(event.shiftKey ? -1 : 1)
        }
      }}
    />
  )
}

type EffortPickerProps = Omit<ComposerPickerProps, "options" | "label"> & {
  levels?: EffortLevel[]
  label?: string
}

/** Reasoning effort (thought level), with a bolt glyph. */
function EffortPicker({ levels, label, icon, heading, compact = true, showDescriptions = false, ...props }: EffortPickerProps) {
  const { labels } = useLocale()
  const defaults: EffortLevel[] = [
    { value: "low", label: labels.effortLow, description: labels.effortLowDescription },
    { value: "medium", label: labels.effortMedium, description: labels.effortMediumDescription },
    { value: "high", label: labels.effortHigh, description: labels.effortHighDescription },
  ]
  return (
    <ComposerPicker
      compact={compact}
      showDescriptions={showDescriptions}
      options={(levels ?? defaults).map((l) => ({ ...l }))}
      label={label ?? labels.reasoningEffort}
      heading={heading ?? labels.reasoningEffort}
      icon={icon ?? <ZapIcon />}
      {...props}
    />
  )
}

type ModeOption = { id: string; name: string; description?: string; icon?: React.ReactNode; tone?: PickerTone }

type ModePickerProps = Omit<ComposerPickerProps, "options" | "label"> & {
  modes: ModeOption[]
  label?: string
}

/** Agent mode / access level ("Ask", "Auto", "Full access"); a mode can colour the trigger with `tone`. */
function ModePicker({ modes, label, icon, compact = true, ...props }: ModePickerProps) {
  const { labels } = useLocale()
  const options = modes.map<PickerOption>((m) => ({
    value: m.id,
    label: m.name,
    description: m.description,
    icon: m.icon,
    tone: m.tone,
  }))
  return <ComposerPicker options={options} label={label ?? labels.mode} icon={icon ?? <ShieldIcon />} compact={compact} {...props} />
}

export {
  ComposerPicker,
  ModelPicker,
  ThinkingModelPicker,
  EffortPicker,
  ModePicker,
  type ComposerPickerProps,
  type PickerOption,
  type PickerTone,
  type ModelOption,
  type ModelPickerProps,
  type ThinkingModelPickerProps,
  type EffortLevel,
  type EffortPickerProps,
  type ModeOption,
  type ModePickerProps,
}
