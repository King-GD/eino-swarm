import { Cloud } from "lucide-react"

import { cloudToolArguments } from "@/lib/cloud-tool-arguments"
import { cloudToolSummary } from "@/lib/cloud-tool"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"

const statusColors = {
  started: "text-running",
  running: "text-running",
  completed: "text-done",
  failed: "text-failed",
  cancelled: "text-muted-foreground",
}

export function CloudToolNotice({ block }: { block: Block }) {
  const t = useT()
  if (block.quiet) return null
  const tool = block.cloudTool ?? {}
  const description = typeof tool.description === "string" ? tool.description : ""
  const gateway = tool.type === "aigateway.tool"
  const status = gateway ? tool.status : undefined
  const color = typeof status === "string" && Object.hasOwn(statusColors, status)
    ? statusColors[status as keyof typeof statusColors] : "text-muted-foreground"
  const raw = gateway && typeof tool.arguments === "string" ? tool.arguments : ""
  const input = cloudToolArguments(raw)
  const details = (gateway && typeof tool.message === "string" && tool.message) || description
  const diagnostic = status === "failed"
    ? (typeof tool.error_message === "string" && tool.error_message) || (typeof tool.error_code === "string" && tool.error_code)
    : ""
  return (
    <div data-testid="cloud-tool-notice" role={gateway ? "status" : undefined}
      className={`my-2 flex items-center gap-2 rounded-lg border px-3 py-2 text-(length:--chrome-font-size) ${status === "failed" ? "border-failed/50 bg-failed/5" : "border-border bg-muted/50"}`}>
      <Cloud aria-hidden className={`size-4 shrink-0 ${color}`} />
      <div className="min-w-0 flex-1 space-y-1 break-words text-content-foreground">
        <p className="font-medium text-foreground">{cloudToolSummary(tool, t.locale)}</p>
        {details && <p>{details}</p>}
        {diagnostic && <p>{diagnostic}</p>}
        {input && <p>{input}</p>}
        {typeof tool.provider_id === "string" && <p>{tool.provider_id}</p>}
      </div>
    </div>
  )
}
