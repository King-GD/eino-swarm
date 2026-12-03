import { Maximize2 } from "lucide-react"
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { cn } from "../../../lib/cn"
import type { EasmSectionStatus } from "../../../lib/easm/data"
import { Button } from "../../ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../ui/dialog"
import { applyKindModes, groupKind, indexResult, kindCounts, kindLabel, kindMode, resultKinds, SHOW_ALL_KINDS, type KindModes } from "../../../lib/easm/model"
import { useEasmText } from "../../../lib/easm/messages"
import type { DisplayKind, EasmResult } from "../../../lib/easm/types"
import { AssetGraph } from "./asset-graph"
import { CloudTable } from "./cloud-table"
import { HeatTrend } from "./heat-trend"
import { SupplyTable } from "./supply-table"

/** The EASM graph and collection results, stacked in the side panel and side
 *  by side in the enlarged dialog. */
export function EasmPanel({ result, savedNodeIds, graphLoading, heatStatus, componentsStatus, cloudsStatus, visible = true, sheet, headerActions }: {
  result: EasmResult
  savedNodeIds: ReadonlySet<string>
  graphLoading?: boolean
  heatStatus?: EasmSectionStatus
  componentsStatus?: EasmSectionStatus
  cloudsStatus?: EasmSectionStatus
  visible?: boolean
  sheet?: HTMLElement | null
  /** Controls the host keeps for the panel, such as closing this instance.
   *  They share the subject row so the panel needs no separate control band. */
  headerActions?: ReactNode
}) {
  const text = useEasmText()
  // Show, merge or hide per type. The side panel and the dialog share it, so
  // enlarging the graph keeps what the user chose; which merged groups are open
  // is view state below, and showing every type returns the original graph.
  const [modes, setModes] = useState<KindModes>(SHOW_ALL_KINDS)
  const kinds = useMemo(() => resultKinds(result.nodes), [result.nodes])
  const counts = useMemo(() => kindCounts(result.nodes), [result.nodes])
  const shown = useMemo(() => applyKindModes(result, modes, (kind) => kindLabel(kind, text), savedNodeIds), [modes, result, savedNodeIds, text])
  // Hover reads real ties from the graph before merging.
  const sourceIndex = useMemo(() => indexResult(result), [result])
  const index = useMemo(() => shown === result ? sourceIndex : indexResult(shown), [result, shown, sourceIndex])
  const source = useMemo(() => ({ result, index: sourceIndex }), [result, sourceIndex])
  const root = sourceIndex.rootId ? sourceIndex.byId.get(sourceIndex.rootId) : undefined
  const subject = root?.label || result.title
  const registryId = root?.detail?.registry_id ?? ""
  const previousSubject = useRef({ subject, registryId })
  const groups = useMemo(() => {
    const byId = new Map<string, DisplayKind>()
    for (const node of shown.nodes) {
      const kind = groupKind(node)
      if (kind) byId.set(node.id, kind)
    }
    return byId
  }, [shown])
  const [open, setOpen] = useState(false)
  // One collapse state for the side panel and the dialog: enlarging the graph
  // must not unfold what the user folded. A new subject is a new tree.
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(() => new Set())
  // Groups start folded, so a kind that arrives later is folded too; only the
  // groups the user opened are remembered.
  const [openGroups, setOpenGroups] = useState<ReadonlySet<DisplayKind>>(() => new Set())
  useEffect(() => {
    // Every portrait uses the same root ID. A later batch can identify the
    // same subject by registry or add a registry ID to its existing name.
    const previous = previousSubject.current
    const changed = registryId && previous.registryId
      ? registryId !== previous.registryId
      : subject !== previous.subject
    previousSubject.current = { subject, registryId: registryId || (changed ? "" : previous.registryId) }
    if (!changed) return
    setCollapsed(new Set())
    setOpenGroups(new Set())
  }, [subject, registryId])
  const activeCollapsed = useMemo(() => {
    const all = new Set(collapsed)
    for (const [id, kind] of groups) if (!openGroups.has(kind)) all.add(id)
    for (const id of all) if ((index.descendants.get(id) ?? 0) === 0) all.delete(id)
    return all
  }, [collapsed, groups, openGroups, index.descendants])
  const changeCollapsed = useCallback((next: Set<string>) => {
    setOpenGroups((previous) => {
      const open = new Set(previous)
      for (const [id, kind] of groups) {
        if (!index.descendants.get(id)) continue
        if (next.has(id)) open.delete(kind)
        else open.add(kind)
      }
      return open
    })
    setCollapsed((previous) => {
      // A type filter can temporarily remove a branch or its last child.
      const folded = new Set([...previous].filter((id) => !index.descendants.get(id)))
      for (const id of next) if (!groups.has(id)) folded.add(id)
      return folded
    })
  }, [groups, index.descendants])
  // A type that stops being merged forgets that its group was open, so merging
  // it again starts folded. Branches the user collapsed elsewhere stay as they are.
  const changeModes = useCallback((next: KindModes) => {
    setModes(next)
    setOpenGroups((open) => new Set([...open].filter((kind) => kindMode(next, kind) === "group")))
  }, [])
  const expand = sheet === undefined ? () => setOpen(true) : undefined
  const heatLoading = heatStatus === "loading"
  const componentsLoading = componentsStatus === "loading"
  const cloudsLoading = cloudsStatus === "loading"
  const showHeat = result.heat.length > 0 || heatLoading
  const showComponents = result.components.length > 0 || componentsLoading
  const showClouds = (result.clouds?.length ?? 0) > 0 || cloudsLoading
  const showMetrics = showHeat || showComponents || showClouds
  return (
    <section aria-label="EASM" className="flex h-full min-h-0 flex-col">
      <div className="flex items-center justify-between gap-1 border-b px-3 py-2" data-testid="easm-panel-header">
        <span className="truncate font-medium">{subject}</span>
        <div className="flex shrink-0 items-center gap-1">
          {expand ? <Button size="icon" variant="ghost" aria-label={text.expand} title={text.expandGraph} onClick={expand}><Maximize2 className="size-4" /></Button> : null}
          {headerActions}
        </div>
      </div>
      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-2">
        <AssetGraph result={shown} index={index} source={source} loading={graphLoading} visible={visible && !open} sheet={sheet} collapsed={activeCollapsed} onCollapseChange={changeCollapsed} kinds={kinds} counts={counts} allNodes={result.nodes} modes={modes} onModesChange={changeModes} />
        {showHeat && <HeatTrend heat={result.heat} loading={heatLoading} className="flex h-[260px] flex-col rounded-xl border bg-card p-3" />}
        {showComponents && <SupplyTable components={result.components} loading={componentsLoading} className="h-[360px]" sheet={sheet} visible={visible && !open} />}
        {showClouds && <CloudTable clouds={result.clouds} loading={cloudsLoading} className="h-[300px]" />}
      </div>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="flex h-[94dvh] w-[96vw] max-w-none flex-col gap-0 overflow-hidden p-0">
          <header className="shrink-0 border-b px-5 py-4 pr-12">
            <DialogTitle>{text.graphTitle(subject)}</DialogTitle>
            <DialogDescription className="sr-only">{text.graphDescription}</DialogDescription>
          </header>
          <div className={cn("grid min-h-0 flex-1 grid-cols-1 gap-3 overflow-y-auto p-4 md:overflow-hidden", showMetrics && "md:grid-cols-[minmax(0,1.7fr)_minmax(300px,1fr)]")}>
            <AssetGraph result={shown} index={index} source={source} loading={graphLoading} visible={visible} expanded collapsed={activeCollapsed} onCollapseChange={changeCollapsed} kinds={kinds} counts={counts} allNodes={result.nodes} modes={modes} onModesChange={changeModes} />
            {showMetrics && <div className="flex min-h-0 flex-col gap-3">
              {showHeat && <HeatTrend heat={result.heat} loading={heatLoading} className="flex h-[260px] flex-col rounded-xl border bg-card p-3 md:h-auto md:min-h-0 md:flex-1" />}
              {showComponents && <SupplyTable components={result.components} loading={componentsLoading} className="h-[360px] md:h-auto md:flex-1" />}
              {showClouds && <CloudTable clouds={result.clouds} loading={cloudsLoading} className="h-[300px] md:h-auto md:flex-1" />}
            </div>}
          </div>
        </DialogContent>
      </Dialog>
    </section>
  )
}
