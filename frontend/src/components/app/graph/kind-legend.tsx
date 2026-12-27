import { Layers, RotateCcw } from "lucide-react"
import { useEffect, useState } from "react"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger,
} from "../../ui/dropdown-menu"
import { cn } from "../../../lib/cn"
import { allKindsMerged, kindMode, SHOW_ALL_KINDS, type KindModes } from "../../../lib/graph/view-model"
import { kindCssColor, kindIcon } from "./kind-style"

export type InstallOverlayBack = (handler: () => boolean) => () => void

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

const legendList = "m-0 flex min-w-0 max-w-full list-none flex-wrap justify-end gap-[4px]"
const legendButton = "pointer-events-auto relative grid size-6 shrink-0 place-items-center rounded-full border bg-card/95 shadow-sm outline-none hover:border-primary focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default"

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
export function KindLegend({ legend, modes = SHOW_ALL_KINDS, fixedKind, text, active = true, installOverlayBack, onToggleKind, onMergeKind }: {
  legend: readonly ViewLegendItem[]
  modes?: KindModes
  fixedKind?: string
  text: KindLegendText
  active?: boolean
  installOverlayBack?: InstallOverlayBack
  onToggleKind?: (kind: string) => void
  onMergeKind?: (kind: string) => void
}) {
  const [openKind, setOpenKind] = useState<string | null>(null)
  const menuOpen = active && legend.some(({ kind }) => kind === openKind)
  useEffect(() => {
    if (!menuOpen) {
      setOpenKind(null)
      return
    }
    return installOverlayBack?.(() => { setOpenKind(null); return true })
  }, [menuOpen, installOverlayBack])

  if (!legend.length) return null
  return (
    <ul role="list" aria-label={text.legend} className={legendList}>
      {legend.map(({ kind, label, count }) => {
        const mode = kindMode(modes, kind, fixedKind)
        const fixed = kind === fixedKind
        const name = [label, count === undefined ? undefined : String(count),
          mode === "hide" ? text.kindHidden : mode === "merge" ? text.kindMerged : undefined].filter(Boolean).join(" · ")
        return (
          // Reserve the badge overhang even before merging so toggling a kind keeps its row.
          <li key={kind} className="flex shrink-0 items-center pb-1 pr-1">
            <DropdownMenu open={menuOpen && openKind === kind} onOpenChange={(open) => setOpenKind(open ? kind : null)}>
              <DropdownMenuTrigger asChild>
                <button type="button" aria-label={name} data-kind-mode={mode}
                  className={cn(legendButton, mode === "hide" && "opacity-35")}>
                  <span aria-hidden className="grid size-5 place-items-center rounded-full" style={{ backgroundColor: kindCssColor(kind) }}>
                    <img src={kindIcon(kind)} alt="" className="size-[60%]" />
                  </span>
                  {mode === "merge" ? <span aria-hidden className="absolute -right-1 -bottom-1 grid size-3.5 place-items-center rounded-full border bg-background">
                    <Layers className="size-2.5!" />
                  </span> : null}
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" collisionPadding={8} loop>
                <DropdownMenuLabel className="flex items-center gap-2 text-popover-foreground">
                  <span aria-hidden className="grid size-4 place-items-center rounded-full" style={{ backgroundColor: kindCssColor(kind) }}>
                    <img src={kindIcon(kind)} alt="" className="size-[60%]" />
                  </span>
                  <span className="min-w-0 flex-1 truncate">{label}</span>
                  {count === undefined ? null : <span className="tabular-nums text-muted-foreground">{count}</span>}
                </DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuItem disabled={fixed} onSelect={() => onToggleKind?.(kind)}>
                  {mode === "hide" ? text.showKind : text.hideKind}
                </DropdownMenuItem>
                <DropdownMenuItem disabled={fixed || mode === "hide"} onSelect={() => onMergeKind?.(kind)}>
                  {mode === "merge" ? text.unmergeKind : text.mergeKind}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </li>
        )
      })}
    </ul>
  )
}
