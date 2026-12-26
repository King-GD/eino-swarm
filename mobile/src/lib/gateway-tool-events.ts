import type { CloudToolEvent } from "./cloud-web-tools"
import { t } from "./i18n"

export type GatewayAgentPart = { kind: "reasoning" | "answer"; text: string; order: number }
export type GatewayAgentText = { parts?: GatewayAgentPart[]; eventIndex?: number; size?: number }
export const maxGatewayToolCalls = 4096
export const maxGatewayAgentText = 256 << 10
export const maxGatewayToolKeyLength = 1031 // Two 256-character IDs, escaped as a JSON pair.

const stageLabels = {
  analyzing: "thread.gatewayToolAnalyzing",
  using_tools: "thread.gatewayToolUsingTools",
  reviewing_results: "thread.gatewayToolReviewingResults",
} as const

export function gatewayToolStage(stage: unknown): string {
  if (stage === "analyzing" || stage === "using_tools" || stage === "reviewing_results") return t(stageLabels[stage])
  return ""
}

export function gatewayToolCallID(requestID: unknown, callID: unknown): string | undefined {
  if (identity(requestID) && identity(callID)) return JSON.stringify([requestID, callID])
}

export function gatewayToolFailure(status: unknown, code: unknown, message: unknown): Pick<CloudToolEvent, "errorCode" | "errorMessage"> {
  if (status !== "failed" || typeof code !== "string" || !/^[a-z0-9_]{1,128}$/.test(code)) return {}
  const validMessage = typeof message === "string" && message.length <= 512 &&
    new TextEncoder().encode(message).length <= 512 && !/[\p{Cc}\p{Bidi_Control}]/u.test(message)
  return { errorCode: code, errorMessage: validMessage && message ? message : undefined }
}

export function appendGatewayAgentText(agent: GatewayAgentText | undefined, schema: unknown, text: unknown, index: unknown, order: number): GatewayAgentText | undefined {
  const kind = schema === "agent_reasoning.v2" ? "reasoning" : schema === "agent_output.v2" && agent ? "answer" : undefined
  if (!kind || typeof text !== "string" || text.length === 0 || typeof index !== "number" ||
      !Number.isSafeInteger(index) || index > 256 || index <= (agent?.eventIndex ?? 0)) return
  const size = (agent?.size ?? 0) + text.length
  if (size > maxGatewayAgentText) return
  return { parts: [...(agent?.parts ?? []), { kind, text, order }], eventIndex: index, size }
}

export function gatewayToolObserver(emit: (tool: CloudToolEvent) => void): (data: string) => void {
  const calls = new Map<string, { activity: CloudToolEvent; description: string; message?: string } | null>()
  let requestID = ""
  let order = 0
  return (data) => {
    if (data.length > 16 << 10) return
    let event
    try { event = JSON.parse(data) } catch { return }
    if (event?.type !== "aigateway.tool" || event.version !== "2" ||
        !identity(event.request_id) || (requestID && event.request_id !== requestID) ||
        !identity(event.call_id) || !identity(event.tool_name)) return
    const parentId = gatewayToolCallID(event.request_id, event.parent_call_id)
    if (event.parent_call_id !== undefined && (!parentId || !calls.get(event.parent_call_id))) return
    const previous = calls.get(event.call_id)
    if (event.kind === "lifecycle" && event.status === "started") {
      if (calls.has(event.call_id) || calls.size >= maxGatewayToolCalls) return
      requestID = event.request_id
      const description = publicLabel(event.description)
      const started: CloudToolEvent = {
        id: JSON.stringify([requestID, event.call_id]), callId: event.call_id, name: event.tool_name, status: "running",
        args: "", text: description, gatewayActivity: true, parentId, gatewayAgent: event.agent === true ? {} : undefined,
        activityOrder: ++order,
      }
      calls.set(event.call_id, { activity: started, description })
      emit(started)
      return
    }
    if (!previous || event.tool_name !== previous.activity.name || parentId !== previous.activity.parentId) return
    const { activity: call, description } = previous
    if (event.kind === "lifecycle" && ["failed", "cancelled", "completed"].includes(event.status)) {
      calls.set(event.call_id, null)
      emit({ ...call, status: event.status, text: previous.message || description,
        ...gatewayToolFailure(event.status, event.error_code, event.message) })
      return
    }
    if (event.kind !== "data" || event.status !== "running") return
    let update: CloudToolEvent
    if (event.schema === "tool_arguments.v2" && event.default_display === true && event.data && typeof event.data === "object" && !Array.isArray(event.data)) {
      const args = publicArgumentObject(data)
      if (!args || args.length > 8 << 10) return
      const message = publicLabel(event.message)
      previous.message = message
      update = { ...call, args, text: message || description }
    } else if (event.schema === "agent_progress.v2") {
      const text = gatewayToolStage(event.data?.stage)
      if (!text) return
      update = { ...call, text }
    } else {
      const gatewayAgent = appendGatewayAgentText(call.gatewayAgent, event.schema, event.data?.text, event.event_index, ++order)
      if (!gatewayAgent) return
      update = { ...call, gatewayAgent }
    }
    previous.activity = update
    emit(update)
  }
}

function identity(value: unknown): value is string {
  return typeof value === "string" && value.trim() !== "" && value.length <= 256 && !/[\u0000-\u001f\u007f]/u.test(value)
}

function publicLabel(value: unknown): string {
  return typeof value === "string" && value.length <= 512 && !/[\u0000-\u001f\u007f]/u.test(value) ? value : ""
}

// The frame has already passed JSON.parse and the public tool_arguments.v2
// checks. Slice only its top-level data object so large IDs keep their digits.
// Skip quoted strings as a whole, including escaped quotes and braces.
function publicArgumentObject(frame: string): string | undefined {
  let depth = 0
  let start: number | undefined
  let raw: string | undefined
  for (const match of frame.matchAll(/"(?:[^"\\]|\\.)*"|[[\]{}]/g)) {
    const token = match[0]
    if (token.startsWith('"')) {
      if (depth === 1 && JSON.parse(token) === "data") {
        const prefix = /^\s*:\s*(?=\{)/.exec(frame.slice(match.index! + token.length))
        if (prefix) start = match.index! + token.length + prefix[0].length
      }
    } else if (token === "[" || token === "{") {
      depth++
    } else if (--depth === 1 && start !== undefined) {
      raw = frame.slice(start, match.index! + 1)
      start = undefined
    }
  }
  return raw
}
