"use client";

import * as React from "react"
import { mergeProps } from "@base-ui/react/merge-props"
import { useRender } from "@base-ui/react/use-render"

import { ChevronRightIcon, ExternalLinkIcon } from "lucide-react"
import { cn } from "@/lib/utils"

/*
 * Settings pages in the native desktop shape: a section title, then a grouped
 * card of rows (label + help on the left, control on the right) split by
 * hairlines, with an optional footer band for Save. A sub-nav moves between
 * pages.
 *
 *   <SettingsSection>
 *     <SettingsSectionHeader>
 *       <SettingsSectionTitle>Notifications</SettingsSectionTitle>
 *       <SettingsSectionDescription>Choose what reaches your inbox.</SettingsSectionDescription>
 *     </SettingsSectionHeader>
 *     <SettingsGroup>
 *       <SettingsRow>
 *         <SettingsRowText>
 *           <SettingsRowTitle>Weekly digest</SettingsRowTitle>
 *           <SettingsRowDescription>Every Monday at 9:00.</SettingsRowDescription>
 *         </SettingsRowText>
 *         <Switch />
 *       </SettingsRow>
 *       <SettingsGroupFooter><Button size="sm">Save</Button></SettingsGroupFooter>
 *     </SettingsGroup>
 *   </SettingsSection>
 */

function SettingsSection({ className, ...props }: React.ComponentProps<"section">) {
  return <section data-slot="settings-section" className={cn("flex min-w-0 flex-col gap-3", className)} {...props} />
}

function SettingsSectionHeader({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="settings-section-header" className={cn("flex flex-col gap-1 px-1", className)} {...props} />
}

function SettingsSectionTitle({
  variant = "default",
  className,
  ...props
}: React.ComponentProps<"h2"> & { variant?: "default" | "eyebrow" }) {
  return (
    <h2
      data-slot="settings-section-title"
      data-variant={variant}
      className={cn(
        "font-heading text-balance",
        variant === "eyebrow"
          ? "text-ui-xs font-medium tracking-wider uppercase text-muted-foreground"
          : "text-ui-lg font-semibold icon-bold",
        className
      )}
      {...props}
    />
  )
}

function SettingsSectionDescription({ className, ...props }: React.ComponentProps<"p">) {
  return <p data-slot="settings-section-description" className={cn("text-ui text-pretty text-muted-foreground", className)} {...props} />
}

/** The grouped card. `tone="destructive"` frames a danger zone. */
function SettingsGroup({
  className,
  tone = "default",
  ...props
}: React.ComponentProps<"div"> & { tone?: "default" | "destructive" }) {
  return (
    <div
      data-slot="settings-group"
      data-tone={tone}
      className={cn(
        "frame-hairline flex flex-col overflow-hidden rounded-compact bg-card text-ui text-card-foreground shadow-raised",
        tone === "destructive" && "inset-ring inset-ring-destructive/30",
        className
      )}
      {...props}
    />
  )
}

type SettingsRowProps = useRender.ComponentProps<"div"> & {
  /**
   * The whole row is one control (opens a page, a link, a dialog): hover and press fill, focus ring,
   * a trailing chevron. Renders a `<button>` unless `render` gives another element (a router link).
   */
  interactive?: boolean
  /** Muted text before the chevron, such as the current value ("English", "3 connected"). */
  detail?: React.ReactNode
  /** Trailing chevron on an interactive row. */
  chevron?: boolean
  /** Row height: `default` for settings with a description, `sm` for dense one-line rows (shortcuts, details). */
  size?: "default" | "sm"
}

/**
 * One setting. Wraps the control under the text below `sm`. A `<label>` via `render` makes the
 * whole row toggle its control; `interactive` makes the row itself the control.
 */
function SettingsRow({ className, render, interactive = false, detail, chevron = true, size = "default", children, ...props }: SettingsRowProps) {
  const element = useRender({
    defaultTagName: interactive ? ("button" as "div") : "div",
    render,
    props: mergeProps<"div">(
      {
        ...(interactive && !render ? ({ type: "button" } as object) : null),
        className: cn(
          "flex min-h-14 flex-wrap items-center justify-between gap-x-6 gap-y-3 px-4 py-3 not-first:border-t not-first:border-border",
          size === "sm" && "min-h-10 gap-x-4 gap-y-1.5 py-2",
          interactive &&
            "w-full cursor-pointer flex-nowrap gap-x-3 text-start text-inherit outline-none hover:bg-secondary focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset active:bg-foreground/8 [-webkit-tap-highlight-color:transparent]",
          className
        ),
        children: interactive ? (
          <>
            {children}
            {detail != null && detail !== false && (
              <span data-slot="settings-row-detail" className="min-w-0 shrink truncate text-ui text-muted-foreground">
                {detail}
              </span>
            )}
            {chevron && <ChevronRightIcon aria-hidden data-slot="settings-row-chevron" className="size-4 shrink-0 text-muted-foreground rtl:rotate-180" />}
          </>
        ) : (
          children
        ),
      },
      props
    ),
    state: { slot: "settings-row", interactive, size },
  })
  return element
}

type SettingsRowLinkProps = useRender.ComponentProps<"a"> & {
  /** Muted text before the trailing icon. */
  detail?: React.ReactNode
  /** Trailing chevron. */
  chevron?: boolean
  /** Shows an external-link icon instead of the chevron, for pages that leave the app. */
  external?: boolean
}

/**
 * An interactive `SettingsRow` that renders a link by default and takes every anchor attribute
 * (`href`, `target`, `rel`, `download`). `target="_blank"` without `rel` gets `rel="noopener noreferrer"`.
 * Pass `render={<Link href="…" />}` for a router link.
 */
function SettingsRowLink({ render, target, rel, external = false, chevron = true, detail, children, ...props }: SettingsRowLinkProps) {
  const safeRel = rel ?? (target === "_blank" ? "noopener noreferrer" : undefined)
  const rowProps = { target, rel: safeRel, ...props } as Omit<SettingsRowProps, "interactive" | "render">
  if (!external) {
    return (
      <SettingsRow interactive render={(render ?? <a />) as SettingsRowProps["render"]} detail={detail} chevron={chevron} {...rowProps}>
        {children}
      </SettingsRow>
    )
  }
  return (
    <SettingsRow interactive render={(render ?? <a />) as SettingsRowProps["render"]} chevron={false} {...rowProps}>
      {children}
      {detail != null && detail !== false && (
        <span data-slot="settings-row-detail" className="min-w-0 shrink truncate text-ui text-muted-foreground">
          {detail}
        </span>
      )}
      <ExternalLinkIcon aria-hidden data-slot="settings-row-external" className="size-4 shrink-0 text-muted-foreground rtl:-scale-x-100" />
    </SettingsRow>
  )
}

function SettingsRowText({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="settings-row-text" className={cn("flex min-w-0 flex-1 basis-56 flex-col gap-0.5", className)} {...props} />
}

function SettingsRowTitle({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="settings-row-title" className={cn("text-ui font-medium", className)} {...props} />
}

function SettingsRowDescription({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="settings-row-description" className={cn("text-ui-sm text-pretty text-muted-foreground", className)} {...props} />
}

/** Holds the row's control(s); stays at its natural width. */
function SettingsRowControl({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="settings-row-control" className={cn("flex shrink-0 items-center gap-2", className)} {...props} />
}

/** A band under the rows for a note and the Save / Cancel actions. */
function SettingsGroupFooter({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="settings-group-footer"
      className={cn(
        "flex min-h-12 flex-wrap items-center justify-end gap-2 border-t border-border bg-muted px-4 py-2.5 text-ui-sm text-muted-foreground has-data-[slot=settings-footer-note]:justify-between",
        className
      )}
      {...props}
    />
  )
}

function SettingsFooterNote({ className, ...props }: React.ComponentProps<"p">) {
  return <p data-slot="settings-footer-note" className={cn("min-w-0 text-ui-sm text-muted-foreground", className)} {...props} />
}

/* ───────────────────────── Sub-nav ───────────────────────── */

/** Vertical list of settings pages (a horizontal, scrolling strip below `md`). */
function SettingsNav({ className, ...props }: React.ComponentProps<"nav">) {
  return (
    <nav
      data-slot="settings-nav"
      className={cn(
        "flex min-w-0 gap-0.5 overflow-x-auto scrollbar-none max-md:-mx-1 max-md:px-1 md:flex-col md:overflow-visible",
        className
      )}
      {...props}
    />
  )
}

type SettingsNavItemProps = useRender.ComponentProps<"a"> & {
  isActive?: boolean
  icon?: React.ReactNode
}

/** A page link. Pass your router's link with `render={<Link href="…" />}`. */
function SettingsNavItem({ isActive = false, icon, render, className, children, ...props }: SettingsNavItemProps) {
  return useRender({
    defaultTagName: "a",
    render,
    props: mergeProps<"a">(
      {
        "aria-current": isActive ? "page" : undefined,
        className: cn(
          "flex h-8 shrink-0 cursor-pointer items-center gap-2 rounded-control px-2.5 text-ui whitespace-nowrap text-foreground/80 outline-none hover:bg-secondary hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-4 [&_svg]:shrink-0",
          isActive && "bg-foreground/6 text-foreground hover:bg-foreground/6",
          className
        ),
        children: (
          <>
            {icon && (
              <span aria-hidden className={cn("flex text-muted-foreground", isActive && "text-foreground")}>
                {icon}
              </span>
            )}
            {children}
          </>
        ),
      },
      props
    ),
    state: { slot: "settings-nav-item", active: isActive },
  })
}

export {
  SettingsSection,
  SettingsSectionHeader,
  SettingsSectionTitle,
  SettingsSectionDescription,
  SettingsGroup,
  SettingsRow,
  SettingsRowLink,
  SettingsRowText,
  SettingsRowTitle,
  SettingsRowDescription,
  SettingsRowControl,
  SettingsGroupFooter,
  SettingsFooterNote,
  SettingsNav,
  SettingsNavItem,
}
export type { SettingsNavItemProps, SettingsRowProps, SettingsRowLinkProps }
