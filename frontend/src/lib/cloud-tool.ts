import { t, type Locale } from "./i18n"
import { getFofaToolDisplay } from "./fofa-tool-display-config"

export function parseCloudTool(text?: string): Record<string, unknown> {
  try {
    const parsed: unknown = JSON.parse(text ?? "")
    return typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)
      ? parsed as Record<string, unknown> : {}
  } catch {
    return {}
  }
}

export function gatewayToolDisplay(tool?: Record<string, unknown>) {
  if (tool?.type === "aigateway.tool" && typeof tool.tool_name === "string") {
    return getFofaToolDisplay(tool.tool_name)
  }
}

export function gatewayToolHeading(tool: Record<string, unknown>, locale: Locale) {
  if (tool.type === "aigateway.tool" && typeof tool.tool_name === "string") {
    const labels = {
      started: "notice.gatewayToolStarted",
      running: "notice.gatewayToolRunning",
      completed: "notice.gatewayToolCompleted",
      failed: "notice.gatewayToolFailed",
      cancelled: "notice.gatewayToolCancelled",
    } as const
    const status = tool.status
    if (status === "started" || status === "running" || status === "completed" || status === "failed" || status === "cancelled") {
      const stage = tool.stage
      const stages = {
        analyzing: "notice.gatewayToolAnalyzing",
        using_tools: "notice.gatewayToolUsingTools",
        reviewing_results: "notice.gatewayToolReviewingResults",
      } as const
      const label = status === "running" && (stage === "analyzing" || stage === "using_tools" || stage === "reviewing_results")
        ? stages[stage] : labels[status]
      return { name: tool.tool_name, status: t(locale, label) }
    }
  }
}

export function cloudToolSummary(tool: Record<string, unknown>, locale: Locale = "en"): string {
  const heading = gatewayToolHeading(tool, locale)
  if (heading) return `${heading.name} · ${heading.status}`
  return t(locale, "notice.cloudTool", {
    type: typeof tool.type === "string" ? tool.type : "?",
    status: typeof tool.status === "string" ? tool.status : "?",
  })
}

export function gatewayToolIdentity(tool?: Record<string, unknown>): string | undefined {
  if (tool?.type === "aigateway.tool" && typeof tool.request_id === "string" && typeof tool.id === "string") {
    return JSON.stringify([tool.request_id, tool.id])
  }
}
