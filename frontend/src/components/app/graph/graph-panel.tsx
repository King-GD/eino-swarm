import { ChevronDown } from "lucide-react"
import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { useT } from "@/lib/use-t"
import { graphAPI } from "@/lib/graph/api"
import type { GraphView } from "@/lib/graph/types"
import { useApp } from "@/store/app"
import { useGraph, type GraphOwner } from "@/store/graph"
import { GraphBoard } from "./graph-board"

type ExtractGraph = (threadId: string, clear: boolean, ownerId?: string) => Promise<boolean>

/** The work-record panel: the graph of what the agents found on top, the
 *  ordered to-dos below. The panel does not edit rows. Update starts a turn
 *  that records what this conversation has already established. */
export function GraphPanel({ threadId, projectId, running: runningOverride, replayMode: replayModeOverride, visible = true, onExtract }: GraphOwner & {
  running?: boolean
  replayMode?: "local" | "semantic"
  visible?: boolean
  onExtract?: ExtractGraph
}) {
  const t = useT()
  const liveRunning = useApp((s) => s.activeId === threadId && s.status.running)
  const liveReplayMode = useApp((s) => s.activeId === threadId && s.status.running
    ? s.turns.find((turn) => turn.id === s.status.turn_id)?.graph_replay_mode
    : undefined)
  const submitting = useApp((s) => Boolean(threadId && s.graphRequests.has(threadId)))
  const running = runningOverride ?? liveRunning
  const replayMode = replayModeOverride ?? liveReplayMode
  const [showProject, setShowProject] = useState(false)
  const [merging, setMerging] = useState(false)
  const [mergeStatus, setMergeStatus] = useState<"graph.merged" | "graph.mergeFailed">()
  const taskScope = Boolean(threadId && (!showProject || !projectId))
  const ownerId = taskScope ? threadId : projectId
  const { view: loaded, loading, connected, error, connect, refresh } = useGraph()
  const view = loaded?.owner_id === ownerId ? loaded : undefined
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
      onEnrich={(id) => useApp.getState().extractGraph(id, false, undefined, true)} />
  )
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-2 px-3 pt-3">
        {threadId && projectId && <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button size="sm" variant="outline" className="mr-auto gap-1 [&_svg]:size-3.5">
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
        {taskScope && running && replayMode && <span className="mr-auto text-xs text-muted-foreground" role="status">
          {t(replayMode === "semantic" ? "graph.enriching" : "graph.extracting")}
        </span>}
        {extract}
        {taskScope && projectId && <Button variant="outline" size="sm" title={t("graph.mergeHint")}
          disabled={merging || !(view?.total || view?.todos.length)} onClick={() => void merge()}>
          {t(merging ? "graph.merging" : "graph.merge")}
        </Button>}
      </div>
      {mergeStatus && <p className="px-3 pt-2 text-xs text-muted-foreground"
        role={mergeStatus === "graph.mergeFailed" ? "alert" : "status"}>{t(mergeStatus)}</p>}
      {error && <div className="flex items-center gap-2 px-3 pt-2 text-xs text-muted-foreground" role="alert">
        <span>{t("graph.loadFailed")}</span>
        <Button variant="outline" size="sm" onClick={() => void refresh()}>{t("graph.retry")}</Button>
      </div>}
      {view ? <GraphBoard key={ownerId} view={view} running={taskScope && running} visible={visible}
        connected={connected || !taskScope} t={t} /> : !error && (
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
  onEnrich: (threadId: string) => Promise<boolean>
}) {
  const t = useT()
  const [ask, setAsk] = useState(false)
  if (!threadId) return null
  const disabled = busy || !view
  const occupied = !!view && (view.subjects.length > 0 || view.todos.length > 0 || view.total > 0)
  const start = (ownerId?: string, semantic = false) => {
    if (disabled) return
    setAsk(false)
    void (semantic ? onEnrich(threadId) : ownerId ? onExtract(threadId, true, ownerId) : onExtract(threadId, false))
  }
  return (
    <>
      <Button type="button" variant="outline" size="sm" title={hint} disabled={disabled}
        onClick={() => { if (occupied) setAsk(true); else start() }}>
        {label}
      </Button>
      <Button type="button" variant="outline" size="sm" title={t("graph.enrichHint")} disabled={disabled}
        onClick={() => start(undefined, true)}>
        {t("graph.enrich")}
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
