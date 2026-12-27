import { ChevronDown } from "lucide-react"
import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { useT } from "@/lib/use-t"
import { graphAPI } from "@/lib/graph/api"
import type { GraphCorrectionDraft } from "@/lib/graph/corrections"
import { graphSubjectsAndLinks, type GraphEnrichmentMode, type GraphReplayMode, type GraphView } from "@/lib/graph/types"
import { useApp } from "@/store/app"
import { useGraph, type GraphOwner } from "@/store/graph"
import { canCorrectWorkRecords, useGraphCorrections } from "@/store/graph-corrections"
import { GraphBoard } from "./graph-board"
import { graphCorrectionError } from "./graph-correction-dialog"

type ExtractGraph = (threadId: string, clear: boolean, ownerId?: string) => Promise<boolean>

/** The work-record panel keeps human task corrections beside recorded findings. */
export function GraphPanel({ threadId, projectId, running: runningOverride, replayMode: replayModeOverride, visible = true, onExtract }: GraphOwner & {
  running?: boolean
  replayMode?: GraphReplayMode
  visible?: boolean
  onExtract?: ExtractGraph
}) {
  const t = useT()
  const liveRunning = useApp((s) => s.activeId === threadId && s.status.running)
  const runningTurnId = useApp((s) => s.activeId === threadId && s.status.running ? s.status.turn_id : undefined)
  const liveReplayMode = useApp((s) => s.activeId === threadId && s.status.running
    ? s.turns.find((turn) => turn.id === s.status.turn_id)?.graph_replay_mode
    : undefined)
  const submitting = useApp((s) => Boolean(threadId && s.graphRequests.has(threadId)))
  const generation = useApp((s) => s.meta?.data_generation ?? 0)
  const available = useApp((s) => canCorrectWorkRecords(s.meta))
  const receipt = useGraphCorrections((s) =>
    s.receipt?.threadId === threadId && s.receipt?.generation === generation ? s.receipt : undefined)
  const [undoPending, setUndoPending] = useState(false)
  const [undoError, setUndoError] = useState<string>()
  const running = runningOverride ?? liveRunning
  const replayMode = replayModeOverride ?? liveReplayMode
  const [showProject, setShowProject] = useState(false)
  const [merging, setMerging] = useState(false)
  const [mergeStatus, setMergeStatus] = useState<"graph.merged" | "graph.mergeFailed">()
  const taskScope = Boolean(threadId && (!showProject || !projectId))
  const ownerId = taskScope ? threadId : projectId
  const { view: loaded, loading, connected, error, connect, refresh } = useGraph()
  const view = loaded?.owner_id === ownerId ? loaded : undefined
  const canCorrect = taskScope && !!threadId && available && !running && !submitting
  const openCorrection = (draft: GraphCorrectionDraft) => {
    if (threadId && canCorrect) useGraphCorrections.getState().open(threadId, generation, draft)
  }
  useEffect(() => {
    if (receipt) setShowProject(false)
    setUndoError(undefined)
  }, [receipt])
  useEffect(() => {
    if (ownerId) return connect(taskScope ? { threadId: ownerId } : { projectId: ownerId })
  }, [ownerId, taskScope, connect])
  const merge = async () => {
    if (!threadId || !projectId || merging) return
    setMerging(true)
    setMergeStatus(undefined)
    try {
      await graphAPI.merge(threadId, projectId)
      setMergeStatus("graph.merged")
      if (useGraph.getState().owner?.projectId === projectId) void refresh()
    } catch {
      setMergeStatus("graph.mergeFailed")
    } finally {
      setMerging(false)
    }
  }
  const extract = (
    <ExtractButton key={ownerId} view={view} threadId={taskScope ? threadId : undefined} busy={running || submitting}
      label={t("graph.extract")} hint={t("graph.extractHint")}
      onExtract={onExtract ?? ((id, clear, ownerId) => useApp.getState().extractGraph(id, clear, ownerId))}
      onEnrich={(id, mode) => useApp.getState().extractGraph(id, false, undefined, mode ?? true)} />
  )
  const undo = async () => {
    if (!receipt || receipt.undone || undoPending || !canCorrect) return
    setUndoPending(true)
    setUndoError(undefined)
    try {
      await graphAPI.correct(receipt.threadId, { action: "undo", undo_revision: receipt.result.revision,
        request_id: receipt.undoRequestId, data_generation: receipt.generation })
      useGraphCorrections.getState().undone(receipt.undoRequestId)
      if (useGraph.getState().owner?.threadId === receipt.threadId) void refresh()
    } catch (err) {
      setUndoError(graphCorrectionError(err, t))
    } finally {
      setUndoPending(false)
    }
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-x-[12px] gap-y-[8px] px-3 pt-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-[12px] gap-y-[8px] empty:hidden">
          {threadId && projectId && <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="sm" variant="outline" className="gap-1 [&_svg]:size-3.5">
                {t(taskScope ? "graph.taskScope" : "graph.projectScope")}
                <ChevronDown aria-hidden className="text-muted-foreground" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
              <DropdownMenuRadioGroup value={taskScope ? "task" : "project"} onValueChange={(scope) => setShowProject(scope === "project")}>
                <DropdownMenuRadioItem value="task">{t("graph.taskScope")}</DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="project">{t("graph.projectScope")}</DropdownMenuRadioItem>
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>}
          {taskScope && running && replayMode && <span className="text-xs text-muted-foreground" role="status">
            {t(replayMode === "local" ? "graph.extracting" : "graph.enriching")}
          </span>}
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-x-[6px] gap-y-[8px] empty:hidden">
          {extract}
          {taskScope ? <Button type="button" variant="outline" size="sm" disabled={!canCorrect}
            onClick={() => openCorrection({ action: "add" })}>{t("graph.correctionAdd")}</Button> : null}
          {taskScope && projectId && <Button variant="outline" size="sm" title={t("graph.mergeHint")}
            disabled={merging || !(view?.total || view?.todos.length)} onClick={() => void merge()}>
            {t(merging ? "graph.merging" : "graph.merge")}
          </Button>}
        </div>
      </div>
      {mergeStatus && <p className="shrink-0 wrap-anywhere px-3 pt-2 text-xs text-muted-foreground"
        role={mergeStatus === "graph.mergeFailed" ? "alert" : "status"}>{t(mergeStatus)}</p>}
      {taskScope && receipt ? <div className="flex shrink-0 flex-wrap items-center gap-[8px] wrap-anywhere px-3 pt-2 text-sm">
        <span role="status">{t(receipt.undone ? "graph.correctionUndone" : "graph.correctionSaved")}</span>
        {!receipt.undone ? <Button type="button" variant="ghost" size="sm" disabled={!canCorrect || undoPending}
          onClick={() => void undo()}>{t("graph.correctionUndo")}</Button> : null}
        {undoError ? <span role="alert" className="text-destructive">{undoError}</span> : null}
      </div> : null}
      {error && <div className="flex shrink-0 flex-wrap items-center gap-[8px] wrap-anywhere px-3 pt-2 text-xs text-muted-foreground" role="alert">
        <span>{t("graph.loadFailed")}</span>
        <Button variant="outline" size="sm" onClick={() => void refresh()}>{t("graph.retry")}</Button>
      </div>}
      {view ? <GraphBoard key={ownerId} view={view} scope={taskScope ? "task" : "project"}
        runningTurnId={taskScope && running ? runningTurnId : undefined} visible={visible}
        connected={connected || !taskScope} t={t} onCorrect={canCorrect ? openCorrection : undefined}
        highlightedLinkId={taskScope && !receipt?.undone ? receipt?.result.link_id : undefined} /> : !error && (
        <p className="p-3 text-xs text-muted-foreground" role="status">{t(loading ? "graph.loading" : "graph.empty")}</p>
      )}
    </div>
  )
}

function ExtractButton({ threadId, view, busy, label, hint, onExtract, onEnrich }: {
  threadId?: string
  view?: GraphView
  busy: boolean
  label: string
  hint: string
  onExtract: ExtractGraph
  onEnrich: (threadId: string, mode?: GraphEnrichmentMode) => Promise<boolean>
}) {
  const t = useT()
  const [ask, setAsk] = useState(false)
  if (!threadId) return null
  const disabled = busy || !view
  const occupied = !!view && (view.subjects.length > 0 || view.todos.length > 0 || view.total > 0)
  const start = (ownerId?: string) => {
    if (disabled) return
    setAsk(false)
    void (ownerId ? onExtract(threadId, true, ownerId) : onExtract(threadId, false))
  }
  return (
    <>
      <Button type="button" variant="outline" size="sm" title={hint} disabled={disabled}
        onClick={() => { if (occupied) setAsk(true); else start() }}>
        {label}
      </Button>
      <Button type="button" variant="outline" size="sm" title={t("graph.enrichHint")} disabled={disabled}
        onClick={() => void onEnrich(threadId)}>
        {t("graph.enrich")}
      </Button>
      <Button type="button" variant="outline" size="sm" title={t("graph.subjectsAndLinksHint")} disabled={disabled}
        onClick={() => void onEnrich(threadId, graphSubjectsAndLinks)}>
        {t("graph.subjectsAndLinks")}
      </Button>
      <Dialog open={ask} onOpenChange={setAsk}>
        <DialogContent>
          <DialogTitle>{t("graph.extractAsk")}</DialogTitle>
          <DialogDescription>{t("graph.extractAskBody")}</DialogDescription>
          <div className="flex flex-wrap justify-end gap-2">
            <Button type="button" variant="outline" size="sm" onClick={() => setAsk(false)}>{t("graph.extractCancel")}</Button>
            <Button type="button" size="sm" disabled={disabled} onClick={() => start()}>{t("graph.extractKeep")}</Button>
            <Button type="button" variant="outline" size="sm" disabled={disabled || !view?.owner_id}
              onClick={() => { if (view?.owner_id) start(view.owner_id) }}>{t("graph.extractClear")}</Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}
