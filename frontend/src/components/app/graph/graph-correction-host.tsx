import { useEffect, useState } from "react"
import { graphAPI } from "@/lib/graph/api"
import type { GraphView } from "@/lib/graph/types"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { useGraph } from "@/store/graph"
import { canCorrectWorkRecords, useGraphCorrections } from "@/store/graph-corrections"
import { GraphCorrectionDialog } from "./graph-correction-dialog"

export function GraphCorrectionHost({ threadId, onOpenGraph }: { threadId?: string; onOpenGraph: () => void }) {
  const t = useT()
  const current = useGraphCorrections((state) => state.session)
  const generation = useApp((state) => state.meta?.data_generation ?? 0)
  const available = useApp((state) => canCorrectWorkRecords(state.meta))
  const session = available && current?.threadId === threadId && current?.generation === generation ? current : undefined
  const [snapshot, setSnapshot] = useState<{ sessionId: string; view: GraphView }>()

  useEffect(() => {
    if (current && !session) useGraphCorrections.getState().close(current.id)
  }, [current, session])

  useEffect(() => {
    if (!session) return
    const request = new AbortController()
    void graphAPI.taskRecords(session.threadId, request.signal).then((view) => {
      if (!request.signal.aborted && view.owner_id === session.threadId) setSnapshot({ sessionId: session.id, view })
    }).catch(() => undefined)
    return () => request.abort()
  }, [session])

  if (!session) return null
  return <GraphCorrectionDialog key={session.id} draft={session.draft} t={t}
    view={snapshot?.sessionId === session.id ? snapshot.view : undefined}
    submit={(request) => graphAPI.correct(session.threadId, { ...request, data_generation: session.generation })}
    onClose={() => useGraphCorrections.getState().close(session.id)}
    onSaved={(result) => {
      const correction = useGraphCorrections.getState()
      const { activeId, meta } = useApp.getState()
      if (correction.session?.id !== session.id || activeId !== session.threadId ||
        !canCorrectWorkRecords(meta) || (meta?.data_generation ?? 0) !== session.generation) return
      correction.saved(session, result)
      const graph = useGraph.getState()
      if (graph.owner?.threadId === session.threadId) void graph.refresh()
      onOpenGraph()
    }} />
}
