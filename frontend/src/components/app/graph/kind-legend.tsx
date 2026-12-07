import { Layers, RotateCcw } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { cn } from "../../../lib/cn"
import { allKindsMerged, kindMode, SHOW_ALL_KINDS, type KindModes } from "../../../lib/graph/view-model"
import { kindCssColor, kindIcon } from "./kind-style"

export interface ViewLegendItem { kind: string; label: string; count?: number }

export interface KindLegendText {
  legend: string
  hideKind?: string
  showKind?: string
  showAllKinds?: string
  mergeKind?: string
  unmergeKind?: string
  mergeAllKinds?: string
  unmergeAllKinds?: string
  kindHidden?: string
  kindMerged?: string
  hiddenKinds?: (n: number) => string
  mergedKinds?: (n: number) => string
}

const legendList = "m-0 flex min-w-0 list-none flex-wrap justify-end gap-1"
const legendButton = "pointer-events-auto relative grid size-6 shrink-0 place-items-center rounded-full border bg-card/95 shadow-sm outline-none hover:border-primary focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default"
const menuItem = "block w-full rounded-sm px-2 py-1.5 text-left text-xs hover:bg-accent focus:bg-accent focus:outline-none disabled:cursor-default disabled:opacity-40"

/** Toolbar toggle for merging every shown kind at once, and undoing it. */
export function MergeAllButton({ kinds, modes, fixedKind, text, onClick, className }: {
  kinds: readonly string[]
  modes: KindModes
  fixedKind?: string
  text: Pick<KindLegendText, "mergeAllKinds" | "unmergeAllKinds">
  onClick: () => void
  className: string
}) {
  if (!text.mergeAllKinds) return null
  const merged = allKindsMerged(modes, kinds, fixedKind)
  const title = merged && text.unmergeAllKinds ? text.unmergeAllKinds : text.mergeAllKinds
  return (
    <button type="button"
      className={cn(className, "aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground")}
      aria-label={text.mergeAllKinds} title={title} aria-pressed={merged}
      onClick={onClick}>
      <Layers className="size-4" aria-hidden />
    </button>
  )
}

/** Way back from any kind filter, matching EASM's `ResetKindsButton`: offered
 *  only when Merge-all cannot undo the choice itself (a kind is hidden, or only
 *  some kinds are merged). Reserves its toolbar slot with `invisible` so the
 *  right-aligned legend never rewraps when it appears and disappears. */
export function ResetKindsButton({ kinds, modes, fixedKind, text, onClick, className }: {
  kinds: readonly string[]
  modes: KindModes
  fixedKind?: string
  text: Pick<KindLegendText, "showAllKinds" | "hiddenKinds" | "mergedKinds">
  onClick: () => void
  className: string
}) {
  if (!text.showAllKinds) return null
  const hidden = kinds.filter((kind) => kindMode(modes, kind, fixedKind) === "hide").length
  const merged = kinds.filter((kind) => kindMode(modes, kind, fixedKind) === "merge").length
  const offered = hidden > 0 || (merged > 0 && !allKindsMerged(modes, kinds, fixedKind))
  const status = [
    hidden && text.hiddenKinds ? text.hiddenKinds(hidden) : undefined,
    merged && text.mergedKinds ? text.mergedKinds(merged) : undefined,
  ].filter(Boolean).join(" · ")
  const title = status ? `${text.showAllKinds} (${status})` : text.showAllKinds
  return (
    <span className="pointer-events-auto">
      <span role="status" className="sr-only">{status}</span>
      <button type="button" aria-label={text.showAllKinds} title={title}
        aria-hidden={!offered || undefined} tabIndex={offered ? 0 : -1} disabled={!offered}
        onClick={onClick} className={cn(className, !offered && "invisible")}>
        <RotateCcw className="size-4" aria-hidden />
      </button>
    </span>
  )
}

/** Per-kind icon legend with a keyboard-navigable, collision-aware action menu
 *  (Hide/Show and Merge/Split), matching EASM's `KindLegend`. */
export function KindLegend({ legend, modes = SHOW_ALL_KINDS, fixedKind, text, onToggleKind, onMergeKind }: {
  legend: readonly ViewLegendItem[]
  modes?: KindModes
  fixedKind?: string
  text: KindLegendText
  onToggleKind?: (kind: string) => void
  onMergeKind?: (kind: string) => void
}) {
  const [openKind, setOpenKind] = useState<string | null>(null)
  const [alignLeft, setAlignLeft] = useState(false)
  const menuRef = useRef<HTMLDivElement>(null)
  const triggerRefs = useRef<Map<string, HTMLButtonElement>>(new Map())

  const closeAndFocus = (restoreFocus: boolean) => {
    const kind = openKind
    setOpenKind(null)
    if (restoreFocus && kind) triggerRefs.current.get(kind)?.focus()
  }

  useEffect(() => {
    if (!openKind) return
    const close = (event: PointerEvent) => {
      if (event.target instanceof Element && event.target.closest(`[data-kind-menu="${openKind}"]`)) return
      setOpenKind(null)
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return
      event.stopPropagation()
      const kind = openKind
      setOpenKind(null)
      triggerRefs.current.get(kind)?.focus()
    }
    document.addEventListener("pointerdown", close, true)
    document.addEventListener("keydown", escape)
    return () => {
      document.removeEventListener("pointerdown", close, true)
      document.removeEventListener("keydown", escape)
    }
  }, [openKind])

  const openMenu = (kind: string, button: HTMLButtonElement, focusFirst = false) => {
    if (openKind === kind) {
      setOpenKind(null)
      return
    }
    const rect = button.getBoundingClientRect()
    // Flip to left-aligned if opening right-aligned would clip past the left edge.
    setAlignLeft(rect.right > 0 && rect.right < 180)
    setOpenKind(kind)
    if (focusFirst) {
      queueMicrotask(() => {
        const first = menuRef.current?.querySelector<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')
        first?.focus()
      })
    }
  }

  const handleMenuKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    const items = [...(menuRef.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)') ?? [])]
    if (!items.length) return
    const index = items.indexOf(document.activeElement as HTMLButtonElement)
    if (event.key === "ArrowDown") {
      event.preventDefault()
      items[(index + 1) % items.length].focus()
    } else if (event.key === "ArrowUp") {
      event.preventDefault()
      items[(index - 1 + items.length) % items.length].focus()
    } else if (event.key === "Home") {
      event.preventDefault()
      items[0].focus()
    } else if (event.key === "End") {
      event.preventDefault()
      items[items.length - 1].focus()
    } else if (event.key === "Tab") {
      setOpenKind(null)
    }
  }

  if (!legend.length) return null
  return (
    <ul role="list" aria-label={text.legend} className={legendList}>
      {legend.map(({ kind, label, count }) => {
        const mode = kindMode(modes, kind, fixedKind)
        const fixed = kind === fixedKind
        const name = [label, count === undefined ? undefined : String(count),
          mode === "hide" ? text.kindHidden : mode === "merge" ? text.kindMerged : undefined].filter(Boolean).join(" · ")
        const open = openKind === kind
        return (
          <li key={kind} className="relative flex min-w-0 items-center" data-kind-menu={kind}>
            <button type="button" aria-label={name} data-kind-mode={mode} data-kind-trigger={kind}
              aria-haspopup="menu" aria-expanded={open}
              ref={(el) => { if (el) triggerRefs.current.set(kind, el); else triggerRefs.current.delete(kind) }}
              onClick={(event) => openMenu(kind, event.currentTarget)}
              onKeyDown={(event) => {
                if (event.key === "ArrowDown") {
                  event.preventDefault()
                  openMenu(kind, event.currentTarget, true)
                }
              }}
              className={cn(legendButton, mode === "hide" && "opacity-35")}>
              <span aria-hidden className="grid size-5 place-items-center rounded-full" style={{ backgroundColor: kindCssColor(kind) }}>
                <img src={kindIcon(kind)} alt="" className="size-[60%]" />
              </span>
              {mode === "merge" ? <span aria-hidden className="absolute -right-1 -bottom-1 grid size-3.5 place-items-center rounded-full border bg-background">
                <Layers className="size-2.5!" />
              </span> : null}
            </button>
            {open ? (
              <div ref={menuRef} role="menu" aria-label={label} onKeyDown={handleMenuKeyDown}
                className={cn(
                  "pointer-events-auto absolute top-full z-20 mt-1 min-w-40 rounded-md border bg-popover p-1 text-popover-foreground shadow-md",
                  alignLeft ? "left-0" : "right-0",
                )}>
                <p className="m-0 flex items-center gap-2 px-2 py-1.5 text-xs font-medium">
                  <span aria-hidden className="grid size-4 place-items-center rounded-full" style={{ backgroundColor: kindCssColor(kind) }}>
                    <img src={kindIcon(kind)} alt="" className="size-[60%]" />
                  </span>
                  <span className="min-w-0 flex-1 truncate">{label}</span>
                  {count === undefined ? null : <span className="tabular-nums text-muted-foreground">{count}</span>}
                </p>
                <div aria-hidden className="my-1 h-px bg-border" />
                <button type="button" role="menuitem" className={menuItem} disabled={fixed}
                  onClick={() => { closeAndFocus(false); onToggleKind?.(kind) }}>
                  {mode === "hide" ? text.showKind : text.hideKind}
                </button>
                <button type="button" role="menuitem" className={menuItem} disabled={fixed || mode === "hide"}
                  onClick={() => { closeAndFocus(false); onMergeKind?.(kind) }}>
                  {mode === "merge" ? text.unmergeKind : text.mergeKind}
                </button>
              </div>
            ) : null}
          </li>
        )
      })}
    </ul>
  )
}
