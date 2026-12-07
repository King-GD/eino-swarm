import { block } from "./transcript-blocks"
import type { Block } from "./transcript"
import type { SwarmEvent } from "./types"

import { applyAnswerBackoff, modelBackoffNotice, scheduleAnswerBackoff, type ScheduleAnswerBackoff } from "./transcript-backoff"

export interface BackoffContext extends ScheduleAnswerBackoff {
  scope: "origin" | "schedule_answer" | "unknown"
  cooldownId?: string
  attempt?: number
  callers: { agentId: string; role?: string; seq: number }[]
}

/** Only durable attribution and allowlisted diagnostics enter the explanation. */
export function modelBackoffContext(text: string | undefined, agentId: string, role?: string, seq = 0): BackoffContext {
  const context: BackoffContext = { scope: "unknown", callers: [{ agentId, role, seq }] }
  try {
    const body = JSON.parse(text ?? "")
    if (!body || typeof body !== "object") return context
    if (body.scope === "origin") context.scope = "origin"
    if (body.scope === "schedule_answer" || typeof body.candidate_id === "string") context.scope = "schedule_answer"
    if (context.scope === "origin" && typeof body.cooldown_id === "string" && body.cooldown_id) context.cooldownId = body.cooldown_id
    if (Number.isSafeInteger(body.attempt) && body.attempt > 0) context.attempt = body.attempt
    if (["classification_unavailable", "classification_invalid", "classification_deferred"].includes(body.code)) context.code = body.code
    Object.assign(context, scheduleAnswerBackoff(text))
  } catch { /* Older receipts may have no structured context. */ }
  return context
}

export function backoffBlocks(blocks: Block[], ev: SwarmEvent, role?: string): Block[] {
  const context = modelBackoffContext(ev.text, ev.agent_id || "manager", ev.role || role, ev.seq)
  const existing = context.cooldownId ? blocks.find((old) => old.cooldownId === context.cooldownId) : undefined
  if (existing?.backoff) {
    const previous = existing.backoff
    const caller = context.callers[0]
    if (previous.callers.some((old) => old.agentId === caller.agentId)) return blocks
    return blocks.map((old) => old.id === existing.id
      ? { ...old, backoff: { ...previous, callers: [...previous.callers, caller] } } : old)
  }
  const notice = modelBackoffNotice(ev.text)
  if (context.recovered) {
    const row = { ...block(ev, "trace", ""), quiet: true, backoff: context }
    return blocks.some((old) => old.id === row.id) ? blocks : applyAnswerBackoff(blocks, row, ev.seq, (old) => old.seq)
  }
  if (!notice) return blocks
  const row = "traceOnly" in notice
    ? { ...block(ev, "trace", context.code ?? ""), quiet: true, traceKind: ev.kind, detail: JSON.stringify({
      scope: "schedule_answer", candidate_id: notice.candidateId, attempt: context.attempt,
      code: context.code, detail: context.detail, wait_ms: notice.waitMs, last_failure: context.lastFailure,
    }, null, 2) }
    : { ...block(ev, "notice", notice.text), cooldownId: notice.cooldownId, backoff: context }
  return blocks.some((old) => old.id === row.id) ? blocks : applyAnswerBackoff(blocks, row, ev.seq, (old) => old.seq)
}

export function rewindBackoff(block: Block, fromSeq: number): Block {
  if (!block.backoff) return block
  const backoff = { ...block.backoff, callers: block.backoff.callers.filter((caller) => caller.seq < fromSeq) }
  if (backoff.resolvedAt !== undefined && backoff.resolvedAt >= fromSeq) delete backoff.resolvedAt
  return { ...block, backoff }
}
