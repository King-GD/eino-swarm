import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from "react"
import { ChevronDown, ChevronLeft, RefreshCw } from "lucide-react"
import { GraphBoard } from "../../../frontend/src/components/app/graph/graph-board"
import { GraphCorrectionDialog } from "../../../frontend/src/components/app/graph/graph-correction-dialog"
import type { GraphCorrectionDraft, GraphCorrectionRequest, GraphCorrectionResult, GraphCorrectionSourceDraft } from "../../../frontend/src/lib/graph/corrections"
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from "../../../frontend/src/components/ui/dialog"
import type { GraphReplayMode, GraphView } from "../../../frontend/src/lib/graph/types"
import { graphEn, graphZh, type GraphTranslate } from "../../../frontend/src/lib/messages-graph"
import { Button } from "./ui/button"
import { installAndroidBack } from "@/lib/android-back"
import { getLocale, t } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { OpGraphMerge } from "@/lib/rpc"
import { readPhoneGraph } from "@/lib/remote-graph"
import { savePhoneGraphCorrection } from "@/lib/remote-graph-correction"
import type { PhoneGraphReplay } from "@/lib/use-phone-graph-replay"

const translate = (key: keyof typeof graphEn, vars?: Record<string, string | number>) => {
  let text: string = (getLocale() === "zh" ? graphZh : graphEn)[key]
  for (const [name, value] of Object.entries(vars ?? {})) text = text.replaceAll(`{${name}}`, String(value))
  return text
}
// Read at use, not at import: the locale can change while the screen is open.
export const phoneGraphText: GraphTranslate = Object.defineProperty(translate, "locale", { get: getLocale }) as GraphTranslate

/** The phone has no event stream, so it polls with the revision and graph
 *  owner it holds. Both have to match before the PC answers unchanged: two
 *  graphs can share a revision. A running conversation is polled faster
 *  because its to-dos move. */
export const GRAPH_POLL_RUNNING_MS = 3000
export const GRAPH_POLL_IDLE_MS = 10000

type ReadError = "graph.loadFailed" | "graph.legacyTransfer" | "graph.transferTooLarge"
type Load = { link: RemoteLink; ownerId: string; view?: GraphView; error?: ReadError }

export function PhoneWorkRecords({ link, threadId, projectId, generation, running, runningTurnId, replayMode, replay, correctionAvailable, correctionSource, covered, onBack }: {
  link: RemoteLink
  threadId: string
  projectId?: string
  generation: number
  running: boolean
  runningTurnId?: string
  replayMode?: GraphReplayMode
  replay?: PhoneGraphReplay
  correctionAvailable?: boolean
  correctionSource?: GraphCorrectionSourceDraft
  covered: boolean
  onBack: () => void
}) {
  const [showProject, setShowProject] = useState(false)
  const [merging, setMerging] = useState(false)
  const [mergeStatus, setMergeStatus] = useState<"graph.merged" | "graph.mergeFailed">()
  const [confirmReplay, setConfirmReplay] = useState(false)
  const [replayError, setReplayError] = useState<string>()
  const [correction, setCorrection] = useState<GraphCorrectionDraft | undefined>(() =>
    correctionSource ? { action: "add", source: correctionSource } : undefined)
  const [correctionPending, setCorrectionPending] = useState(false)
  const [undoRequest, setUndoRequest] = useState<GraphCorrectionRequest>()
  const [correctionNotice, setCorrectionNotice] = useState<"graph.correctionSaved" | "graph.correctionUndone">()
  const [correctionError, setCorrectionError] = useState<string>()
  const [highlightedLinkId, setHighlightedLinkId] = useState<string>()
  const correctionFlight = useRef<AbortController | undefined>(undefined)
  const correctionScope = useRef<{ link: RemoteLink; threadId: string; generation: number } | undefined>(undefined)
  const selectedProject = showProject ? projectId : undefined
  const ownerId = selectedProject ?? threadId
  const [load, setLoad] = useState<Load>()
  const held = useRef(0)
  const heldOwner = useRef("")
  const inFlight = useRef<AbortController | undefined>(undefined)
  const wasBusy = useRef(false)
  const current = load?.link === link && load.ownerId === ownerId ? load : undefined
  const view = current?.view
  const fatal = current?.error === "graph.legacyTransfer" || current?.error === "graph.transferTooLarge"
  const status = replay?.pending ?? (running ? replayMode : undefined)
  const busy = running || Boolean(replay?.pending)
  const replayDisabled = covered || busy || !view
  const occupied = Boolean(view && (view.total || view.subjects.length || view.todos.length))
  const correctionEnabled = correctionAvailable && !selectedProject && !covered
  const correctionOpen = Boolean(correction && correctionEnabled && view)
  const replayOpen = Boolean(!covered && !selectedProject && replay && confirmReplay)

  useLayoutEffect(() => {
    correctionScope.current = { link, threadId, generation }
    return () => {
      correctionScope.current = undefined
      correctionFlight.current?.abort()
      correctionFlight.current = undefined
    }
  }, [link, threadId, generation])

  const dismissDialog = useCallback(() => {
    if (correctionFlight.current) return true
    if (correctionOpen) setCorrection(undefined)
    else if (replayOpen) setConfirmReplay(false)
    else return false
    return true
  }, [correctionOpen, replayOpen])
  const back = () => { if (!dismissDialog()) onBack() }

  const backFromRecords = useEffectEvent(() => {
    if (covered) return false
    if (!correctionFlight.current) onBack()
    return true
  })
  // Keep this layer below the full-screen graph as its dialogs open and close.
  useEffect(() => installAndroidBack(() => backFromRecords()), [])
  useEffect(() => {
    if (correctionOpen || replayOpen) return installAndroidBack(dismissDialog)
  }, [correctionOpen, replayOpen, dismissDialog])

  const read = useCallback(async () => {
    if (inFlight.current) return
    const controller = new AbortController()
    inFlight.current = controller
    const scope = { link, ownerId }
    const failed = (error: ReadError) => setLoad((previous) => {
      const view = previous?.link === link && previous.ownerId === ownerId ? previous.view : undefined
      if (view && error === "graph.loadFailed") return previous
      return { ...scope, view, error }
    })
    try {
      const source = selectedProject ? { project_id: selectedProject } : { thread_id: threadId }
      const reply = await readPhoneGraph(link, source, generation, held.current, heldOwner.current || undefined, controller.signal)
      if (controller.signal.aborted) return
      const graph = reply.graph
      if (reply.ok && reply.data_generation === generation && graph && (!graph.owner || graph.owner === ownerId)) {
        if (graph.owner) heldOwner.current = graph.owner
        if (graph.unchanged) {
          setLoad((previous) => previous?.view && previous.error ? { ...previous, error: undefined } : previous)
          return
        }
        held.current = graph.revision
        setLoad({ ...scope, view: {
          owner_id: ownerId, revision: graph.revision, subjects: graph.subjects ?? [], links: graph.links ?? [],
          todos: graph.todos ?? [], total: graph.total ?? 0, more: Boolean(graph.more),
        } })
        return
      }
      if (reply.code === "graph_too_large" || (reply.ok && graph && reply.data_generation === undefined)) {
        failed("graph.legacyTransfer")
      } else {
        failed(reply.code === "graph_transfer_too_large" ? "graph.transferTooLarge" : "graph.loadFailed")
      }
    } catch {
      if (!controller.signal.aborted) failed("graph.loadFailed")
    } finally {
      if (inFlight.current === controller) inFlight.current = undefined
    }
  }, [link, threadId, generation, selectedProject, ownerId])

  useEffect(() => {
    held.current = 0
    heldOwner.current = ""
    setLoad(undefined)
    void read()
    return () => { inFlight.current?.abort(); inFlight.current = undefined }
  }, [read])

  useEffect(() => {
    if (fatal || covered) return
    const tick = () => { if (document.visibilityState !== "hidden") void read() }
    const timer = window.setInterval(tick, busy && !selectedProject ? GRAPH_POLL_RUNNING_MS : GRAPH_POLL_IDLE_MS)
    document.addEventListener("visibilitychange", tick)
    return () => { window.clearInterval(timer); document.removeEventListener("visibilitychange", tick) }
  }, [read, busy, selectedProject, fatal, covered])

  useEffect(() => {
    if (wasBusy.current && !busy && !selectedProject && !fatal && !covered) void read()
    wasBusy.current = busy
  }, [busy, selectedProject, fatal, covered, read])

  const manualRefresh = () => {
    inFlight.current?.abort()
    inFlight.current = undefined
    held.current = 0
    heldOwner.current = ""
    setLoad((previous) => previous?.view ? { ...previous, error: undefined } : undefined)
    void read()
  }

  const merge = async () => {
    if (!projectId || merging) return
    setMerging(true)
    setMergeStatus(undefined)
    try {
      const reply = await link.rpc({ op: OpGraphMerge, thread_id: threadId, project_id: projectId }, { dropOnTimeout: false })
      setMergeStatus(reply.ok ? "graph.merged" : "graph.mergeFailed")
    } catch {
      setMergeStatus("graph.mergeFailed")
    } finally {
      setMerging(false)
    }
  }

  const startReplay = async (mode: GraphReplayMode, clearOwner?: string) => {
    if (!replay || selectedProject || replayDisabled) return
    setConfirmReplay(false)
    setReplayError(undefined)
    setReplayError(await replay.start(mode, clearOwner))
  }

  const ownsCorrectionScope = () => correctionScope.current?.link === link &&
    correctionScope.current.threadId === threadId && correctionScope.current.generation === generation

  const submitCorrection = async (request: GraphCorrectionRequest) => {
    if (!correctionEnabled || !ownsCorrectionScope() || correctionFlight.current || !link.alive()) {
      throw new Error(t("workRecords.correctionUnavailable"))
    }
    const controller = new AbortController()
    correctionFlight.current = controller
    setCorrectionPending(true)
    try {
      return await savePhoneGraphCorrection(link, threadId, generation, request, controller.signal, phoneGraphText)
    } finally {
      if (correctionFlight.current === controller) {
        correctionFlight.current = undefined
        setCorrectionPending(false)
      }
    }
  }

  const openCorrection = (draft: GraphCorrectionDraft) => {
    setCorrectionError(undefined)
    setCorrection(draft)
  }

  const onSaved = (result: GraphCorrectionResult) => {
    if (!ownsCorrectionScope()) return
    setCorrection(undefined)
    setUndoRequest({ action: "undo", request_id: crypto.randomUUID(), undo_revision: result.revision })
    setHighlightedLinkId(result.link_id)
    setCorrectionNotice("graph.correctionSaved")
    manualRefresh()
  }

  const undoCorrection = async () => {
    if (!undoRequest || correctionFlight.current) return
    setCorrectionError(undefined)
    try {
      const result = await submitCorrection(undoRequest)
      if (!ownsCorrectionScope()) return
      setUndoRequest(undefined)
      setHighlightedLinkId(result.link_id)
      setCorrectionNotice("graph.correctionUndone")
      manualRefresh()
    } catch (error) {
      if (ownsCorrectionScope()) setCorrectionError(error instanceof Error ? error.message : phoneGraphText("graph.correctionFailed"))
    }
  }

  return <main inert={covered} aria-hidden={covered} className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-background">
    <header className="flex h-12 shrink-0 items-center gap-1 border-b border-border px-1">
      <Button type="button" variant="ghost" className="size-10 shrink-0 px-0" onClick={back} aria-label={t("thread.back")}>
        <ChevronLeft className="size-5" aria-hidden />
      </Button>
      <h1 className="min-w-0 flex-1 truncate text-sm font-medium">{phoneGraphText("graph.tab")}</h1>
      <Button type="button" variant="ghost" className="size-10 shrink-0 px-0"
        disabled={!current} onClick={manualRefresh} aria-label={phoneGraphText("graph.refresh")}>
        <RefreshCw className="size-4" aria-hidden />
      </Button>
    </header>
    {(projectId || replay || correctionEnabled) && <div className="flex shrink-0 flex-wrap items-center gap-1 px-3 pt-2">
      {projectId && <div className="relative">
        <select aria-label={t("workRecords.scope")} value={selectedProject ? "project" : "task"}
          className="h-10 appearance-none rounded-md border border-input bg-background pl-2 pr-7 text-xs font-medium focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
          disabled={Boolean(correction) || correctionPending}
          onChange={(event) => setShowProject(event.target.value === "project")}>
          <option value="task">{phoneGraphText("graph.taskScope")}</option>
          <option value="project">{phoneGraphText("graph.projectScope")}</option>
        </select>
        <ChevronDown aria-hidden className="pointer-events-none absolute right-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
      </div>}
      {correctionEnabled ? <Button type="button" variant="outline" className="px-2 text-xs"
        disabled={!view || correctionPending} onClick={() => openCorrection({ action: "add" })}>
        {phoneGraphText("graph.correctionAdd")}
      </Button> : null}
      {!selectedProject && replay && <>
        <Dialog open={replayOpen} onOpenChange={(open) => setConfirmReplay(open && occupied)}>
          <DialogTrigger asChild>
            <Button type="button" variant="outline" className="px-2 text-xs" disabled={replayDisabled}
              title={phoneGraphText("graph.extractHint")} onClick={() => { if (!occupied) void startReplay("local") }}>
              {phoneGraphText("graph.extract")}
            </Button>
          </DialogTrigger>
          <DialogContent hideClose className="w-[calc(100%_-_2rem)] max-w-sm gap-3 rounded-xl bg-background p-4">
            <DialogTitle>{phoneGraphText("graph.extractAsk")}</DialogTitle>
            <DialogDescription className="text-sm">{phoneGraphText("graph.extractAskBody")}</DialogDescription>
            <div className="flex flex-wrap justify-end gap-2">
              <Button type="button" variant="outline" className="px-2 text-xs" onClick={() => setConfirmReplay(false)}>
                {phoneGraphText("graph.extractCancel")}
              </Button>
              <Button type="button" className="px-2 text-xs" disabled={replayDisabled} onClick={() => void startReplay("local")}>
                {phoneGraphText("graph.extractKeep")}
              </Button>
              <Button type="button" variant="outline" className="px-2 text-xs" disabled={replayDisabled || !view?.owner_id}
                onClick={() => { if (view?.owner_id) void startReplay("local", view.owner_id) }}>
                {phoneGraphText("graph.extractClear")}
              </Button>
            </div>
          </DialogContent>
        </Dialog>
        <Button type="button" variant="outline" className="px-2 text-xs" disabled={replayDisabled}
          title={phoneGraphText("graph.enrichHint")} onClick={() => void startReplay("semantic")}>
          {phoneGraphText("graph.enrich")}
        </Button>
        {replay.basicAvailable && <Button type="button" variant="ghost" className="px-2 text-xs" disabled={replayDisabled}
          title={phoneGraphText("graph.subjectsAndLinksHint")} onClick={() => void startReplay("semantic_basic")}>
          {phoneGraphText("graph.subjectsAndLinks")}
        </Button>}
      </>}
      {projectId && !selectedProject && <Button type="button" variant="outline" className="px-2 text-xs"
        disabled={merging || !(view?.total || view?.todos.length)} onClick={() => void merge()}>
        {phoneGraphText(merging ? "graph.merging" : "graph.merge")}
      </Button>}
    </div>}
    {!selectedProject && status && <p className="px-3 pt-2 text-xs text-muted-foreground" role="status">
      {phoneGraphText(status === "local" ? "graph.extracting" : "graph.enriching")}
    </p>}
    {!selectedProject && replayError && <p className="px-3 pt-2 text-xs text-destructive" role="alert">{replayError}</p>}
    {mergeStatus && <p className="px-3 pt-2 text-xs text-muted-foreground"
      role={mergeStatus === "graph.mergeFailed" ? "alert" : "status"}>{phoneGraphText(mergeStatus)}</p>}
    {!selectedProject && correctionNotice ? <div className="flex items-center gap-2 px-3 pt-2 text-sm">
      <p role="status">{phoneGraphText(correctionNotice)}</p>
      {correctionEnabled && undoRequest ? <Button type="button" variant="outline" className="text-xs"
        disabled={correctionPending || Boolean(correction)} onClick={() => void undoCorrection()}>
        {phoneGraphText("graph.correctionUndo")}
      </Button> : null}
    </div> : null}
    {!selectedProject && correctionError ? <p role="alert" className="px-3 text-sm text-destructive">{correctionError}</p> : null}
    {correction && correctionEnabled && view ? <GraphCorrectionDialog draft={correction} view={view} t={phoneGraphText}
      onClose={() => setCorrection(undefined)} submit={submitCorrection} onSaved={onSaved} /> : null}
    <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      {!current ? <p role="status" className="p-3 text-sm text-muted-foreground">{phoneGraphText("graph.loading")}</p> : null}
      {current?.error ? <p role="alert" className="p-3 text-sm text-destructive">{phoneGraphText(current.error)}</p> : null}
      {view ? <GraphBoard key={ownerId} view={view} scope={selectedProject ? "project" : "task"}
        runningTurnId={!selectedProject && running ? runningTurnId : undefined} t={phoneGraphText}
        visible={!covered} installOverlayBack={covered ? undefined : installAndroidBack}
        onCorrect={correctionEnabled ? openCorrection : undefined}
        highlightedLinkId={selectedProject ? undefined : highlightedLinkId} /> : null}
    </div>
  </main>
}
