import { useEffect, useRef, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { Check, RefreshCw, X } from "lucide-react"

import { t } from "@/lib/i18n"
import type { ModelChoice } from "@/lib/rpc"

/** Android renders native select options outside the WebView's CSS. Keep the
 * model catalog in the app so its type scale and wrapping match the chat. */
export function ModelPicker({
  models,
  providerId,
  model,
  readOnlyLabel,
  onSelect,
  onClose,
  onRefresh,
  refreshBusy = false,
  refreshError,
}: {
  models: ModelChoice[]
  providerId: string
  model: string
  readOnlyLabel?: string
  onSelect: (providerId: string, model: string) => void
  onClose: () => void
  onRefresh?: () => void | Promise<void>
  refreshBusy?: boolean
  refreshError?: string
}) {
  const groups: { id: string; label: string; rows: ModelChoice[] }[] = []
  for (const row of models) {
    if (!row.model) continue
    const name = row.provider_label || row.provider_id
    const label = row.catalog_group === "original" ? t("account.originalInterface", { name }) : name
    const group = groups.find((item) => item.id === row.provider_id)
    if (group) group.rows.push(row)
    else groups.push({ id: row.provider_id, label, rows: [row] })
  }

  const label = t("composer.model")
  return (
    <PickerSheet label={label} onClose={onClose} action={onRefresh ? (
      <button
        type="button"
        aria-label={t("composer.refreshModels")}
        aria-busy={refreshBusy || undefined}
        disabled={refreshBusy}
        className="flex min-h-10 shrink-0 items-center gap-1 rounded-full px-3 text-xs text-foreground active:bg-accent disabled:opacity-40"
        onClick={() => void onRefresh()}
      >
        <RefreshCw className={refreshBusy ? "size-4 animate-spin motion-reduce:animate-none" : "size-4"} aria-hidden />
        {t("composer.refreshModels")}
      </button>
    ) : null}>
      {readOnlyLabel ? (
        <div className="min-h-0 overflow-y-auto px-4 py-3 text-sm">
          <p className="wrap-anywhere">{readOnlyLabel}</p>
          <p className="mt-1 text-muted-foreground">{t("composer.managedModelHint")}</p>
        </div>
      ) : <>
          {refreshError ? <p role="alert" className="px-3 py-2 text-sm text-destructive">{refreshError}</p> : null}
          {models.length === 0 ? <p className="px-3 py-3 text-sm text-muted-foreground">{t("composer.noModels")}</p> : null}
          <div role="radiogroup" aria-label={t("composer.model")} className="min-h-0 overflow-y-auto overscroll-contain px-2 py-2">
            {groups.map((group) => (
              <div key={group.id} role="group" aria-label={group.label}>
                <h3 className="px-3 py-2 text-xs font-semibold text-muted-foreground">{group.label}</h3>
                {group.rows.map((row) => {
                  const selected = row.provider_id === providerId && row.model === model
                  return (
                    <button
                      key={row.provider_id + "\t" + row.model}
                      type="button"
                      role="radio"
                      aria-checked={selected}
                      title={row.ready === false ? t("composer.modelUnavailable") : undefined}
                      className={`flex min-h-11 w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm active:bg-accent ${row.ready === false ? "text-muted-foreground" : "text-foreground"}`}
                      onClick={() => onSelect(row.provider_id, row.model)}
                    >
                      <span className="min-w-0 flex-1 break-all">{row.label || row.model}</span>
                      {selected ? <Check className="size-4 shrink-0 text-primary" aria-hidden /> : null}
                    </button>
                  )
                })}
              </div>
            ))}
          </div>
      </>}
    </PickerSheet>
  )
}

export function ThinkingPicker({ levels, value, unverified, onSelect, onClose }: {
  levels: string[]
  value: string
  unverified: boolean
  onSelect: (level: string) => void
  onClose: () => void
}) {
  const label = t("composer.thinking")
  return (
    <PickerSheet label={label} onClose={onClose}>
      <div role="radiogroup" aria-label={label} className="min-h-0 overflow-y-auto overscroll-contain p-2">
        {["", ...levels].map((level) => (
          <button key={level} type="button" role="radio" aria-checked={level === value}
            className="flex min-h-11 w-full items-center justify-between gap-3 rounded-lg px-3 py-2 text-left text-sm active:bg-accent"
            onClick={() => onSelect(level)}>
            {thinkingLabel(level, unverified)}
            {level === value ? <Check className="size-4 shrink-0 text-primary" aria-hidden /> : null}
          </button>
        ))}
      </div>
    </PickerSheet>
  )
}

export function thinkingLabel(level: string, unverified = false) {
  if (level === "") return t("composer.thinkingDefault")
  if (level === "none") return t(unverified ? "reason.noneUnverified" : "reason.none")
  if (level === "low") return t("reason.low")
  if (level === "medium") return t("reason.medium")
  if (level === "high") return t("reason.high")
  return level
}

function PickerSheet({ label, action, onClose, children }: {
  label: string
  action?: ReactNode
  onClose: () => void
  children: ReactNode
}) {
  const closeRef = useRef(onClose)
  const closeButton = useRef<HTMLButtonElement>(null)
  closeRef.current = onClose

  useEffect(() => {
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    closeButton.current?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.stopPropagation()
        closeRef.current()
      }
    }
    window.addEventListener("keydown", onKey)
    const previousBack = window.__zwaiAndroidBack
    const back = () => {
      closeRef.current()
      return true
    }
    window.__zwaiAndroidBack = back
    return () => {
      window.removeEventListener("keydown", onKey)
      if (window.__zwaiAndroidBack === back) window.__zwaiAndroidBack = previousBack
      if (document.activeElement === document.body) previousFocus?.focus({ preventScroll: true })
    }
  }, [])

  return createPortal(
    <div className="fixed inset-0 z-50 flex items-end justify-center">
      <button type="button" className="absolute inset-0 bg-foreground/40" aria-hidden tabIndex={-1} onClick={onClose} />
      <div role="dialog" aria-modal="true" aria-label={label}
        className="relative z-10 flex max-h-[80vh] w-full max-w-lg flex-col rounded-t-2xl border border-border bg-background pb-[env(safe-area-inset-bottom)]">
        <div className="flex items-center justify-between border-b border-border px-4 py-2">
          <h2 className="flex-1 text-base font-semibold">{label}</h2>
          {action}
          <button ref={closeButton} type="button" aria-label={t("home.close")} onClick={onClose}
            className="flex size-10 items-center justify-center rounded-full text-muted-foreground active:bg-accent">
            <X className="size-5" aria-hidden />
          </button>
        </div>
        {children}
      </div>
    </div>,
    document.body,
  )
}
