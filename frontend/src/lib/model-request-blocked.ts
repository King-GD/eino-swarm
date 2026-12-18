export const MODEL_REQUEST_BLOCKED = "model_request_blocked"

export const FILTERED_RESPONSE_MESSAGE = "the model response was stopped by content filtering"

const legacyBlocks = new Set([
  "model api request failed: http 403 forbidden: request blocked by the integration security guard",
  `model api request failed: ${FILTERED_RESPONSE_MESSAGE}`,
  "the model service stopped the response because of content filtering",
])

export function isModelRequestBlocked(text?: string): boolean {
  return text === MODEL_REQUEST_BLOCKED || legacyBlocks.has((text ?? "").trim().toLowerCase().replace(/\.$/, ""))
}

type TranscriptBlock = { kind: string; turnId?: string; text: string; generation?: { reason: string } }

/** Keep generation receipts for Trace and stream reduction. Chat shows the
 * terminal notice when available even if the two events arrived out of order. */
export function visibleModelRequestNotices<T extends TranscriptBlock>(blocks: T[]): T[] {
  const blockedTurns = new Set(blocks.filter((b) => b.kind === "error" && b.turnId && isModelRequestBlocked(b.text)).map((b) => b.turnId))
  if (!blockedTurns.size) return blocks
  return blocks.filter((b) => b.generation?.reason !== MODEL_REQUEST_BLOCKED || !blockedTurns.has(b.turnId))
}
