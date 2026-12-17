import type { Block } from "./transcript"
import { block } from "./transcript-blocks"
import type { SwarmEvent } from "./types"

export const GRAPH_ENRICHMENT_TRACE_KINDS = [
  "graph_enrichment_retry",
  "graph_enrichment_review",
  "graph_enrichment_call",
  "graph_enrichment_parse",
] as const

export const MODEL_ATTEMPT_REJECTED = "model_attempt_rejected"
export const SCHEDULED_TOOL_PROSE_REJECTED = "scheduled_tool_prose_rejected"

/** Engine receipts kept for Trace. History rows carry raw tool arguments;
 *  MCP and account receipts carry diagnostic JSON. None of them is a chat row. */
const ENGINE_RECEIPT_KINDS = new Set([
  "history_read_started",
  "history_report_requested",
  "history_registry_inherited",
  "worker_progress",
  "mcp_catalog",
  "mcp_execution_blocked",
  "account_profile",
  MODEL_ATTEMPT_REJECTED,
  SCHEDULED_TOOL_PROSE_REJECTED,
  ...GRAPH_ENRICHMENT_TRACE_KINDS,
])

/** Rows that live on the manager as quiet blocks so the Trace tab's Full log
 *  lists them, without a chat row or an invented worker in the roster.
 *  A title is sidebar metadata; a session briefing is read by compact and
 *  the reviewer, not by the person in the chat. A decisions result is a
 *  background call and stays out of the conversation. */
export function traceOnlyBlock(ev: SwarmEvent): Block | undefined {
  if (ev.kind === "decision") {
    return { ...block(ev, "trace", ev.text || ev.err || ""), quiet: true, traceKind: "decision" }
  }
  if (ev.kind === "title" || ev.kind === "session_memory") {
    return { ...block(ev, ev.kind, ev.text || ev.err || ""), quiet: true }
  }
  if (ev.kind === "composer_prediction") {
    return { ...block(ev, "trace", ev.text || ev.err || ""), quiet: true, traceKind: "composer_prediction" }
  }
  if (!ENGINE_RECEIPT_KINDS.has(ev.kind)) return undefined
  return { ...block(ev, "trace", ev.text || ""), quiet: true, traceKind: ev.kind }
}
