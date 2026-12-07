import type { HistoryWork, RemoteEvent, ThreadDetail, TurnView, WakeView } from "./rpc"
import type { CompactBlock } from "./transcript"

export type ArmedSchedulePayload = {
  id?: string
  kind?: string
  title?: string
  prompt?: string
  thread_id?: string
  origin_thread_id?: string
  status?: string
  next_run_at?: string
}

export function parseArmedSchedule(text?: string): ArmedSchedulePayload | undefined {
  const raw = text?.trim() ?? ""
  if (!raw.startsWith("{")) return undefined
  try {
    const body = JSON.parse(raw) as ArmedSchedulePayload
    if (typeof body.id !== "string" || !body.id.trim()) return undefined
    return body
  } catch {
    return undefined
  }
}

export function isLiveThreadWake(payload: ArmedSchedulePayload | undefined): boolean {
  if (!payload) return false
  const kind = (payload.kind ?? "thread").trim() || "thread"
  const status = (payload.status ?? "active").trim() || "active"
  return kind === "thread" && status === "active"
}

export function scheduleHeadline(row: { title?: string; prompt?: string }): string {
  const title = (row.title ?? "").trim()
  if (title) return title
  return (row.prompt ?? "").trim()
}

export function laterScheduleDue(a?: string, b?: string): string {
  const left = (a ?? "").trim()
  const right = (b ?? "").trim()
  const ta = Date.parse(left)
  const tb = Date.parse(right)
  if (Number.isNaN(ta)) return right || left
  if (Number.isNaN(tb)) return left
  return ta >= tb ? left : right
}

export function applyWakeDetail(
  detail: ThreadDetail,
  ev: { kind: string; text?: string },
): ThreadDetail {
  if (ev.kind === "schedule") {
    const payload = parseArmedSchedule(ev.text)
    if (!isLiveThreadWake(payload) || !payload?.id) return detail
    const target = (payload.thread_id ?? "").trim() || detail.id
    if (target && target !== detail.id) return detail
    const existing = detail.wake?.id === payload.id ? detail.wake : undefined
    const wake: WakeView = {
      id: payload.id,
      title: payload.title ?? existing?.title ?? "",
      prompt: payload.prompt ?? existing?.prompt ?? "",
      last_run_at: existing?.last_run_at,
      next_run_at: laterScheduleDue(existing?.next_run_at, payload.next_run_at),
    }
    return { ...detail, waiting: true, wake }
  }
  if (ev.kind === "schedule_cancelled") {
    const id = (ev.text ?? "").trim()
    if (id && detail.wake?.id && detail.wake.id !== id) return detail
    return { ...detail, waiting: false, wake: undefined }
  }
  if (ev.kind === "schedule_fired") {
    return { ...detail, waiting: false, wake: undefined }
  }
  return detail
}

export function scheduleReportOutcome(text: string): "quiet" | "findings" | undefined {
  try {
    const body = JSON.parse(text) as { quiet?: unknown; findings?: unknown } | null
    if (body?.quiet === true) return "quiet"
    if (typeof body?.findings === "string") return body.findings.trim() ? "findings" : "quiet"
  } catch {
    return undefined
  }
}

export function scheduleCompletionQuiet(blocks: CompactBlock[], event: RemoteEvent): boolean | undefined {
  if (event.kind !== "done" || !event.turn_id || (event.role && event.role !== "manager")) return undefined
  if (typeof event.schedule_quiet === "boolean") return event.schedule_quiet
  // Older hosts only published the report. It can explain a successful
  // completion after the terminal arrives, and carries no live disposition.
  for (let i = blocks.length - 1; i >= 0; i--) {
    const block = blocks[i]
    if (block.turnId !== event.turn_id) continue
    if (block.scheduleCheck === "quiet") return true
    if (block.scheduleCheck === "findings") return false
    if (block.scheduleCheck === "fired") return !event.text.trim()
  }
}

export function quietScheduleTurns(blocks: CompactBlock[], turns: TurnView[] = []): Set<string> {
  const quiet = new Set(turns.filter((turn) => turn.quiet && turn.status === "done").map((turn) => turn.id))
  for (const block of blocks) {
    if (!block.turnId || block.agentId) continue
    if (block.scheduleQuiet === true) quiet.add(block.turnId)
    if (block.scheduleQuiet === false) quiet.delete(block.turnId)
  }
  return quiet
}

/** Omit deferred work when both its bounds lie within the observed quiet
 *  check. Agent logs keep the original ranges. */
export function scheduleHistoryWork(ranges: HistoryWork[] | undefined, blocks: CompactBlock[], quiet: Set<string>) {
  if (!ranges?.length || !quiet.size) return ranges
  const bounds = new Map<string, { fired?: number; end?: number }>()
  for (const block of blocks) {
    if (!block.turnId || !block.sourceSeq || block.agentId || !quiet.has(block.turnId)) continue
    const bound = bounds.get(block.turnId) ?? {}
    if (block.scheduleCheck === "fired") bound.fired = block.sourceSeq
    if (block.kind === "turn_end") bound.end = block.sourceSeq
    bounds.set(block.turnId, bound)
  }
  const enclosing = [...bounds.values()]
  return ranges.filter(({ from, through }) => !enclosing.some(({ fired, end }) => fired && end && fired < from && through < end))
}
