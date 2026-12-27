import { Children, cloneElement, useId, type KeyboardEvent, type ReactNode } from "react"

import {
  Select,
  SelectContent,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { chromeTypeClass } from "@/lib/chrome-type"
import { cn } from "@/lib/utils"

export function navigateSettingsTabs(event: KeyboardEvent<HTMLDivElement>) {
  const list = event.currentTarget
  const tabs = Array.from(list.querySelectorAll<HTMLButtonElement>('button[role="tab"]:not(:disabled):not([aria-disabled=true])'))
    .filter(tab => tab.closest('[role="tablist"]') === list)
  let index = tabs.findIndex(tab => tab === event.target)
  if (event.target === list) {
    index = tabs.findIndex(tab => tab === list.ownerDocument.activeElement)
    if (index < 0) index = tabs.findIndex(tab => tab.getAttribute("aria-selected") === "true")
  }
  if (index < 0) return
  const vertical = list.getAttribute("aria-orientation") === "vertical"
  let next: number
  switch (event.key) {
    case "Home": next = 0; break
    case "End": next = tabs.length - 1; break
    case vertical ? "ArrowUp" : "ArrowLeft": next = (index + tabs.length - 1) % tabs.length; break
    case vertical ? "ArrowDown" : "ArrowRight": next = (index + 1) % tabs.length; break
    default: return
  }
  event.preventDefault()
  tabs[next].focus()
  tabs[next].click()
}

export function settingsMatch(
  query: string,
  ...parts: Array<string | undefined | null>
) {
  const q = query.trim().toLowerCase()
  if (!q) return true
  return parts.some((p) => (p ?? "").toLowerCase().includes(q))
}

/** One settings row. Title + hint left, a compact control hugging the right. */
export const settingsRowClass =
  "flex items-start justify-between gap-4 px-4 py-3"

/** Title and hint share a size. Color is the hierarchy, not weight or a
 *  smaller caption — Font size must not turn this into a bold form. */
export const settingsLabelClass = cn(chromeTypeClass, "text-foreground/90")

export const settingsHintClass = cn(chromeTypeClass, "mt-0.5 text-muted-foreground")

/** Light bordered control, same type as the row, not a grey chip. */
export const settingsSelectTriggerClass = cn(
  chromeTypeClass,
  "h-[32px] w-auto max-w-72 border-border bg-background px-2.5 text-foreground shadow-none",
)

function fieldControlClass(wide?: boolean) {
  return cn(
    "[&_input]:h-[32px] [&_input]:text-(length:--chrome-font-size) [&_input]:font-normal [&_input]:shadow-none",
    "[&_input[type=number]]:w-23 [&_input[type=number]]:px-2 [&_input[type=number]]:text-right [&_input[type=number]]:tabular-nums",
    wide
      ? "[&_input:not([type=number])]:w-72"
      : "[&_input:not([type=number])]:w-56",
  )
}

export function SettingsCopy({
  label,
  hint,
  badge,
  htmlFor,
}: {
  label: string
  hint?: string
  badge?: ReactNode
  htmlFor?: string
}) {
  const title = htmlFor ? (
    <label htmlFor={htmlFor} className={settingsLabelClass}>
      {label}
    </label>
  ) : (
    <p className={settingsLabelClass}>{label}</p>
  )
  return (
    <div className="min-w-0 flex-1">
      {badge ? (
        <div className="flex flex-wrap items-center gap-2">
          {title}
          {badge}
        </div>
      ) : (
        title
      )}
      {hint ? <p className={settingsHintClass}>{hint}</p> : null}
    </div>
  )
}

export function SettingsRow({
  label,
  hint,
  badge,
  query = "",
  search,
  htmlFor,
  controlClassName,
  anchor,
  children,
}: {
  label: string
  hint?: string
  badge?: ReactNode
  query?: string
  search?: Array<string | undefined | null>
  htmlFor?: string
  controlClassName?: string
  /** Stable key a caller can scroll to after opening this page. */
  anchor?: string
  children?: ReactNode
}) {
  if (!settingsMatch(query, label, hint, ...(search ?? []))) return null
  return (
    <div
      className={settingsRowClass}
      data-settings-row=""
      data-settings-field=""
      data-settings-key={anchor || undefined}
    >
      <SettingsCopy label={label} hint={hint} badge={badge} htmlFor={htmlFor} />
      {children ? (
        <div data-settings-control=""
          className={cn(
            "flex shrink-0 items-center justify-end pt-0.5",
            controlClassName,
          )}
        >
          {children}
        </div>
      ) : null}
    </div>
  )
}

/** One settings row: name and hint on the left, the control on the right.
 *  Chat-style sheets read as a list of decisions, not a stacked form. */
export function Field({
  label,
  hint,
  query = "",
  wide,
  controlClassName,
  anchor,
  children,
}: {
  label: string
  hint?: string
  query?: string
  /** URL / token fields. Numbers stay a short box either way. */
  wide?: boolean
  controlClassName?: string
  anchor?: string
  children: React.ReactElement<{ id?: string }>
}) {
  const id = useId()
  return (
    <SettingsRow
      label={label}
      hint={hint}
      query={query}
      htmlFor={id}
      anchor={anchor}
      controlClassName={cn(fieldControlClass(wide), controlClassName)}
    >
      {cloneElement(children, { id })}
    </SettingsRow>
  )
}

export function SettingsChoice({
  label,
  hint,
  badge,
  controlClassName,
  query = "",
  search,
  value,
  onValueChange,
  onOpenChange,
  placeholder,
  ariaLabel,
  disabled,
  children,
}: {
  label: string
  hint?: string
  badge?: ReactNode
  controlClassName?: string
  query?: string
  search?: Array<string | undefined | null>
  value?: string
  onValueChange: (value: string) => void
  onOpenChange?: (open: boolean) => void
  placeholder?: string
  ariaLabel?: string
  disabled?: boolean
  children: ReactNode
}) {
  return (
    <SettingsRow
      label={label}
      hint={hint}
      badge={badge}
      controlClassName={controlClassName}
      query={query}
      search={search}
    >
      <Select value={value} onValueChange={onValueChange} onOpenChange={onOpenChange} disabled={disabled}>
        <SelectTrigger
          aria-label={ariaLabel ?? label}
          className={settingsSelectTriggerClass}
        >
          <SelectValue placeholder={placeholder} />
        </SelectTrigger>
        <SelectContent>{children}</SelectContent>
      </Select>
    </SettingsRow>
  )
}

export function SettingsTwinChoice({
  label,
  hint,
  query = "",
  search,
  left,
  right,
}: {
  label: string
  hint?: string
  query?: string
  search?: Array<string | undefined | null>
  left: {
    value?: string
    onValueChange: (value: string) => void
    ariaLabel: string
    children: ReactNode
  }
  right: {
    value?: string
    onValueChange: (value: string) => void
    ariaLabel: string
    children: ReactNode
  }
}) {
  return (
    <SettingsRow label={label} hint={hint} query={query} search={search}>
      <div className="flex items-center gap-1.5">
        <Select value={left.value} onValueChange={left.onValueChange}>
          <SelectTrigger
            aria-label={left.ariaLabel}
            className={cn(settingsSelectTriggerClass, "max-w-48")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>{left.children}</SelectContent>
        </Select>
        <Select value={right.value} onValueChange={right.onValueChange}>
          <SelectTrigger
            aria-label={right.ariaLabel}
            className={cn(settingsSelectTriggerClass, "max-w-48")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>{right.children}</SelectContent>
        </Select>
      </div>
    </SettingsRow>
  )
}

export function SettingsSection({
  icon,
  title,
  description,
  action,
  children,
}: {
  /** Decorative mark beside the heading. The heading text stays the label; a
   *  page's sections are told apart by their words, not by a glyph. */
  icon?: ReactNode
  title?: string
  description?: string
  action?: ReactNode
  children: ReactNode
}) {
  const visible = Children.toArray(children).filter(Boolean)
  if (visible.length === 0) return null
  return (
    <section data-settings-section="" className="flex flex-col gap-2.5 [&:not(:has([data-settings-row]))]:hidden">
      {title || action ? (
        <div className="flex items-center justify-between gap-3">
          <div className="min-w-0">
            {title ? (
              <h3 className={cn(chromeTypeClass, "font-semibold text-foreground")}>
                {icon}
                {title}
              </h3>
            ) : null}
            {description ? (
              <p className={cn(chromeTypeClass, "mt-0.5 text-muted-foreground")}>
                {description}
              </p>
            ) : null}
          </div>
          {action}
        </div>
      ) : null}
      <div data-settings-group="" className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-card">
        {visible}
      </div>
    </section>
  )
}

/** One settings page. Centered reading column in the remaining pane —
 *  a max-width hugging the sidebar is the cheap look. */
export function SettingsPage({
  title,
  description,
  children,
}: {
  title: string
  description?: string
  children: ReactNode
}) {
  return (
    <div data-settings-page="" className="mx-auto flex w-full max-w-3xl flex-col gap-8 px-12 py-8">
      <div className="flex flex-col gap-1">
        <h2 className="text-2xl font-semibold tracking-tight text-foreground">
          {title}
        </h2>
        {description ? (
          <p className={cn(chromeTypeClass, "text-muted-foreground")}>
            {description}
          </p>
        ) : null}
      </div>
      {children}
    </div>
  )
}
