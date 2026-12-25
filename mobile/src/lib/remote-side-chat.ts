import { SEALED_OVERHEAD } from "./crypto"
import { MAX_PAYLOAD } from "./frame"
import type { RemoteLink } from "./link"
import type { SelectedMessageRef } from "../../../frontend/src/lib/selection"
import { encodeRequest, nextRPCId, OpSideChat, OpSideChatCancel, OpSideChatDelta, OpSideChatHistory, PROTOCOL_V, type RemoteRequest, type SideChatExchange } from "./rpc"

export const SIDE_CHAT_QUESTION_BYTES = 4096
const ANSWER_BYTES = 8192
const HISTORY_PAIRS = 4
// Let the PC report the engine's 90-second deadline before the local waiter expires.
const SIDE_CHAT_RPC_TIMEOUT_MS = 100_000
const encoder = new TextEncoder()

export function sideChatQuestionTooLong(question: string): boolean {
  return encoder.encode(question.trim()).length > SIDE_CHAT_QUESTION_BYTES
}

export function clipSideChatQuote(quote: string): string {
  const bytes = encoder.encode(quote)
  if (bytes.length <= SIDE_CHAT_QUESTION_BYTES) return quote
  const suffix = "…"
  let end = SIDE_CHAT_QUESTION_BYTES - encoder.encode(suffix).length
  while ((bytes[end] & 0xc0) === 0x80) end--
  return new TextDecoder().decode(bytes.subarray(0, end)) + suffix
}

export class SideChatFailure extends Error {}

export async function requestSideChatHistory(link: RemoteLink, threadId: string): Promise<SideChatExchange[]> {
  const reply = await link.rpc({ op: OpSideChatHistory, thread_id: threadId })
  if (!reply.ok) throw new SideChatFailure(reply.code ?? "side_chat_unavailable")
  const exchanges = reply.side_chat_exchanges ?? []
  if (reply.op !== OpSideChatHistory || reply.thread_id !== threadId || !Array.isArray(exchanges)) {
    throw new SideChatFailure("side_chat_unavailable")
  }
  return exchanges.filter((row) => row && typeof row.question === "string" && typeof row.answer === "string")
}

export async function requestSideChat(link: RemoteLink, threadId: string, question: string, quote: string,
  exchanges: SideChatExchange[], signal: AbortSignal, onPreview: (preview: string) => void,
  quoteSource?: SelectedMessageRef): Promise<string> {
  const id = nextRPCId()
  const side_chat = { question, quote: quote || undefined, quote_source: quote ? quoteSource : undefined, history: exchanges.slice(-HISTORY_PAIRS) }
  const request = { id, op: OpSideChat, thread_id: threadId, side_chat } satisfies Omit<RemoteRequest, "v">
  // JSON escaping can push four individually valid exchanges over the sealed frame limit.
  while (encodeRequest({ v: PROTOCOL_V, ...request }).length + SEALED_OVERHEAD > MAX_PAYLOAD) {
    if (!side_chat.history.length) throw new SideChatFailure("invalid_side_chat")
    side_chat.history.shift()
  }

  let preview = ""
  let settled = false
  try {
    const reply = await link.rpc(request, {
      signal,
      dropOnTimeout: false,
      timeoutMs: SIDE_CHAT_RPC_TIMEOUT_MS,
      onSideChatDelta: (delta) => {
        if (signal.aborted || settled || delta.v !== PROTOCOL_V || !delta.ok || delta.op !== OpSideChatDelta ||
            delta.id !== id || delta.thread_id !== threadId || typeof delta.side_chat_delta !== "string") return
        const next = delta.side_chat_replace === true ? delta.side_chat_delta : preview + delta.side_chat_delta
        if (encoder.encode(next).length > ANSWER_BYTES) return
        preview = next
        onPreview(preview)
      },
    })
    if (signal.aborted) throw new DOMException("Aborted", "AbortError")
    if (reply.v !== PROTOCOL_V || reply.id !== id) throw new SideChatFailure("side_chat_unavailable")
    if (!reply.ok) {
      settled = true
      throw new SideChatFailure(reply.code ?? "side_chat_unavailable")
    }
    const answer = reply.side_chat_answer
    if (reply.op !== OpSideChat || reply.thread_id !== threadId || typeof answer !== "string" ||
        !answer.trim() || encoder.encode(answer).length > ANSWER_BYTES) throw new SideChatFailure("side_chat_unavailable")
    settled = true
    return answer
  } finally {
    if (!settled && link.alive()) {
      void link.rpc({ op: OpSideChatCancel, thread_id: threadId, call_id: id }, { dropOnTimeout: false }).catch(() => undefined)
    }
  }
}
