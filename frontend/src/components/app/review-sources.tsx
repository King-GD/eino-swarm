import { useEffect, useState } from "react"
import { graphAPI } from "@/lib/graph/api"
import type { GraphView } from "@/lib/graph/types"
import type { ReviewOutcome } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"

export function ReviewSources({ outcome, turnId }: { outcome: ReviewOutcome; turnId: string }) {
  const t = useT()
  const thread = useApp(state => state.meta?.swarm?.graph && state.activeId === outcome.evidenceThread ? state.activeId : undefined)
  const generation = useApp(state => state.meta?.data_generation)
  const [snapshot, setSnapshot] = useState<{ view: GraphView; generation?: number }>()
  useEffect(() => {
    if (!thread) return
    const controller = new AbortController()
    void graphAPI.taskRecords(thread, controller.signal).then(view => {
      if (!controller.signal.aborted && view.owner_id === thread) setSnapshot({ view, generation })
    }).catch(() => {})
    return () => controller.abort()
  }, [thread, generation, turnId])
  const byEvent = new Map<number, Set<string>>()
  if (thread && snapshot?.generation === generation && snapshot?.view.owner_id === thread) {
    for (const row of [...snapshot.view.subjects, ...snapshot.view.links, ...snapshot.view.todos]) {
      for (const citation of row.evidence ?? []) {
        if (!citation.seq || citation.url || citation.unavailable || citation.thread_id !== thread || citation.turn_id !== turnId) continue
        const records = byEvent.get(citation.seq) ?? new Set<string>()
        records.add(row.id)
        byEvent.set(citation.seq, records)
      }
    }
  }
  return <div className="mt-2 break-all text-xs text-muted-foreground">
    {outcome.evidence?.map((item, index) => {
      const ids = new Set(item.sources.flatMap(seq => [...(byEvent.get(seq) ?? [])]))
      return <p key={index}>
        {t(item.target === "memory" ? "memory.notes" : "memory.skills")} · {turnId} {item.sources.map(seq => "#" + seq).join(", ")}
        {ids.size ? <span className="block">{t("memory.sharedSources")}: {[...ids].slice(0, 8).join(", ")}{ids.size > 8 ? "…" : ""}</span> : null}
      </p>
    })}
  </div>
}
