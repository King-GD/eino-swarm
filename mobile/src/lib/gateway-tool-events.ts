import type { CloudToolEvent } from "./cloud-web-tools"
import { t } from "./i18n"

const stageLabels = {
  analyzing: "thread.gatewayToolAnalyzing",
  using_tools: "thread.gatewayToolUsingTools",
  reviewing_results: "thread.gatewayToolReviewingResults",
} as const

export function gatewayToolStage(stage: unknown): string {
  if (stage === "analyzing" || stage === "using_tools" || stage === "reviewing_results") return t(stageLabels[stage])
  return ""
}

export function gatewayToolObserver(emit: (tool: CloudToolEvent) => void): (data: string) => void {
  const calls = new Map<string, { activity: CloudToolEvent; description: string } | null>()
  let requestID = ""
  return (data) => {
    if (data.length > 16 << 10) return
    let event
    try { event = JSON.parse(data) } catch { return }
    if (event?.type !== "aigateway.tool" || event.version !== "2" ||
        !identity(event.request_id) || (requestID && event.request_id !== requestID) ||
        !identity(event.call_id) || !identity(event.tool_name)) return
    const previous = calls.get(event.call_id)
    if (event.kind === "lifecycle" && event.status === "started") {
      if (calls.has(event.call_id) || calls.size >= 4096) return
      requestID = event.request_id
      const description = publicLabel(event.description)
      const started: CloudToolEvent = {
        id: JSON.stringify([requestID, event.call_id]), callId: event.call_id, name: event.tool_name, status: "running",
        args: "", text: description, gatewayActivity: true,
      }
      calls.set(event.call_id, { activity: started, description })
      emit(started)
      return
    }
    if (!previous || event.tool_name !== previous.activity.name) return
    const { activity: call, description } = previous
    if (event.kind === "lifecycle" && ["failed", "cancelled", "completed"].includes(event.status)) {
      calls.set(event.call_id, null)
      emit({ ...call, status: event.status, text: call.args ? call.text : description })
      return
    }
    if (event.kind !== "data" || event.status !== "running") return
    let update: CloudToolEvent
    if (event.schema === "tool_arguments.v2" && event.default_display === true && event.data && typeof event.data === "object" && !Array.isArray(event.data)) {
      const args = JSON.stringify(event.data)
      if (args.length > 8 << 10) return
      const message = publicLabel(event.message)
      update = { ...call, args, text: message }
    } else if (event.schema === "agent_progress.v2") {
      const text = gatewayToolStage(event.data?.stage)
      if (!text) return
      update = { ...call, text }
    } else return
    calls.set(event.call_id, { activity: update, description })
    emit(update)
  }
}

function identity(value: unknown): value is string {
  return typeof value === "string" && value.trim() !== "" && value.length <= 256 && !/[\u0000-\u001f\u007f]/u.test(value)
}

function publicLabel(value: unknown): string {
  return typeof value === "string" && value.length <= 512 && !/[\u0000-\u001f\u007f]/u.test(value) ? value : ""
}
