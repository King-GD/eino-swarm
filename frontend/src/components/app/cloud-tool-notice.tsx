import { Cloud } from "lucide-react"

import { cloudToolArguments } from "@/lib/cloud-tool-arguments"
import { cloudToolSummary } from "@/lib/cloud-tool"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"

export function CloudToolNotice({ block }: { block: Block }) {
  const t = useT()
  if (block.quiet) return null
  const tool = block.cloudTool ?? {}
  const description = typeof tool.description === "string" ? tool.description : ""
  const details = tool.type === "aigateway.tool"
    ? (typeof tool.message === "string" ? tool.message : "") || cloudToolArguments(tool.arguments) || description
    : description
  const diagnostic = tool.type === "aigateway.tool" && tool.status === "failed"
    ? (typeof tool.error_message === "string" && tool.error_message) || (typeof tool.error_code === "string" && tool.error_code)
    : ""
  return (
    <div data-testid="cloud-tool-notice" role={tool.type === "aigateway.tool" ? "status" : undefined} className="my-2 flex items-start gap-2 rounded-lg border border-border bg-muted/50 px-3 py-2 text-(length:--chrome-font-size) text-muted-foreground">
      <Cloud aria-hidden className="mt-0.5 size-3.5 shrink-0" />
      <p className="min-w-0 flex-1 whitespace-pre-wrap">
        {cloudToolSummary(tool, t.locale)}
        {details ? <span className="block break-words">{details}</span> : null}
        {diagnostic ? <span className="block break-words text-destructive">{diagnostic}</span> : null}
        {typeof tool.provider_id === "string" ? <span className="ml-2">{tool.provider_id}</span> : null}
      </p>
    </div>
  )
}
