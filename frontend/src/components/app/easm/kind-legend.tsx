import { Layers, RotateCcw } from "lucide-react"
import { cn } from "@/lib/cn"
import {
  allKindsMerged, kindLabel, kindMode, mergeAllKinds, SHOW_ALL_KINDS, toggleKindHidden, toggleKindMerged, unmergeAllKinds, type KindModes,
} from "../../../lib/easm/model"
import { formatCount, useEasmText } from "../../../lib/easm/messages"
import type { DisplayKind } from "../../../lib/easm/types"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "../../ui/dropdown-menu"
import { KindIcon } from "./node-card"

const isOwnTrigger = (target: EventTarget | null, kind: DisplayKind) =>
  target instanceof Element && target.closest(`[data-kind-trigger="${kind}"]`) !== null

const legendButton ="pointer-events-auto relative grid size-6 shrink-0 place-items-center rounded-full border bg-card/95 shadow-sm outline-none hover:border-primary focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:border-primary"

/** The type icons. Each one opens a two-item menu: hide or show the type, and
 *  merge or unmerge it (only while it is shown). The icon carries the state: a
 *  hidden type is dimmed, a merged one has a small Layers mark. */
export function KindLegend({ kinds, counts, modes, onChange, container }: {
  kinds: DisplayKind[]
  counts?: ReadonlyMap<DisplayKind, number>
  modes: KindModes
  onChange?: (next: KindModes) => void
  /** Keeps menu focus inside the paired-phone sheet. */
  container?: HTMLElement | null
}) {
  const text = useEasmText()
  return (
    <div role="group" aria-label={text.kindFilter} className="flex min-w-0 flex-wrap justify-end gap-1">
      {kinds.map((kind) => {
        const label = kindLabel(kind, text)
        const mode = kindMode(modes, kind)
        const count = counts?.get(kind)
        const state = mode === "hide" ? text.kindHidden : mode === "group" ? text.kindMerged : undefined
        const name = [label, count === undefined ? undefined : formatCount(count, text), state].filter(Boolean).join(" · ")
        return (
          <DropdownMenu key={kind} modal={false}>
            {/* No hover tooltip: the menu returns focus to the icon when it
                closes, and a focus-opened tooltip would linger over the graph.
                The icon shows the state; the menu header names the type. */}
            <DropdownMenuTrigger asChild disabled={!onChange}>
              <button type="button" aria-label={name} data-kind-mode={mode} data-kind-trigger={kind} className={legendButton}>
                <KindIcon kind={kind} className={cn("size-[18px]", mode === "hide" && "opacity-35")} />
                {mode === "group" ? (
                  <span aria-hidden className="absolute -right-1 -bottom-1 grid size-3.5 place-items-center rounded-full border bg-background text-foreground">
                    <Layers className="size-2.5!" />
                  </span>
                ) : null}
              </button>
            </DropdownMenuTrigger>
            {/* A closed menu stays mounted for its exit animation and still
                listens for outside presses. Pressing its icon again in that
                moment reopens the menu, and the same press would count as
                outside and close it at once. The icon is never outside. */}
            <DropdownMenuContent container={container} align="end" className="min-w-36"
              onPointerDownOutside={(event) => { if (isOwnTrigger(event.detail.originalEvent.target, kind)) event.preventDefault() }}
              onFocusOutside={(event) => { if (isOwnTrigger(event.detail.originalEvent.target, kind)) event.preventDefault() }}>
              <DropdownMenuLabel className="flex items-center gap-2">
                <KindIcon kind={kind} className="size-4" />
                <span className="min-w-0 flex-1 truncate">{label}</span>
                {count === undefined ? null : <span className="tabular-nums">{formatCount(count, text)}</span>}
              </DropdownMenuLabel>
              <DropdownMenuSeparator />
              <DropdownMenuItem onSelect={() => onChange?.(toggleKindHidden(modes, kind))}>
                {mode === "hide" ? text.showKind : text.hideKind}
              </DropdownMenuItem>
              <DropdownMenuItem disabled={mode === "hide"} onSelect={() => onChange?.(toggleKindMerged(modes, kind))}>
                {mode === "group" ? text.unmergeKind : text.mergeKind}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )
      })}
    </div>
  )
}

/** One toggle for merging every shown type at once, and undoing it. Hidden
 *  types stay hidden either way. */
export function MergeAllButton({ kinds, modes, onChange, className }: {
  kinds: DisplayKind[]
  modes: KindModes
  onChange: (next: KindModes) => void
  className?: string
}) {
  const text = useEasmText()
  const merged = allKindsMerged(modes, kinds)
  return (
    <button type="button" aria-label={text.mergeAll} title={merged ? text.unmergeAll : text.mergeAll} aria-pressed={merged} data-testid="easm-merge-all"
      onClick={() => onChange(merged ? unmergeAllKinds(modes) : mergeAllKinds(modes))}
      className={cn(className, "aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground")}>
      <Layers className="size-4" aria-hidden />
    </button>
  )
}

/** The way back from any type choice, beside Merge all in the toolbar. It is
 *  offered only when Merge all cannot undo the change itself: a type is hidden,
 *  or only some shown types are merged. Its name and tooltip say what changed,
 *  so nodes never vanish unexplained; the legend icons already show which
 *  types, so it carries no count badge. Its slot stays reserved while it is not
 *  offered, so the right-aligned legend never rewraps when it comes and goes. */
export function ResetKindsButton({ kinds, modes, onChange, className }: {
  kinds: DisplayKind[]
  modes: KindModes
  onChange: (next: KindModes) => void
  className?: string
}) {
  const text = useEasmText()
  const hidden = kinds.filter((kind) => kindMode(modes, kind) === "hide").length
  const merged = kinds.filter((kind) => kindMode(modes, kind) === "group").length
  const offered = hidden > 0 || (merged > 0 && !allKindsMerged(modes, kinds))
  const status = [hidden ? text.hiddenKinds(hidden) : undefined, merged ? text.mergedKinds(merged) : undefined].filter(Boolean).join(" · ")
  const name = text.resetKindsTitle(status)
  return (
    <span data-testid={offered ? "easm-kind-status" : undefined} className="pointer-events-auto">
      {/* Mounted throughout so a screen reader hears the change as it happens. */}
      <span role="status" className="sr-only">{status}</span>
      <button type="button" aria-label={name} title={name} onClick={() => onChange(SHOW_ALL_KINDS)}
        disabled={!offered} className={cn(className, !offered && "invisible")}>
        <RotateCcw className="size-4" aria-hidden />
      </button>
    </span>
  )
}
