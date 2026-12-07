export interface GoalVerification {
  callId: string
  resultSeq: number
}

/** A verified completion links a durable, earlier manager exec result. */
export function goalVerification(event: {
  seq: number
  turn_id?: string
  agent_id?: string
  text?: string
}): GoalVerification | undefined {
  if (!event.turn_id || event.agent_id !== "manager" || !event.text) return
  try {
    const payload = JSON.parse(event.text) as Record<string, unknown> | null
    const callId = payload?.verification_call_id
    const resultSeq = payload?.verification_seq
    if (typeof callId === "string" && callId.trim() && typeof resultSeq === "number" &&
      Number.isSafeInteger(resultSeq) && resultSeq > 0 && resultSeq < event.seq) {
      return { callId, resultSeq }
    }
  } catch {
    // Legacy and clipped payloads can still show the completion notice.
  }
}
