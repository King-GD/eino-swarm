import { useState } from "react"
import { AlertTriangle, Ban, Cloud, Loader2 } from "lucide-react"

import { gatewayToolPublicInput, gatewayToolQuery } from "@/lib/cloud-tool-arguments"
import { cloudToolSummary, gatewayToolDisplay, gatewayToolHeading } from "@/lib/cloud-tool"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"

const statusColors = {
  started: "text-running",
  running: "text-running",
  completed: "text-done",
  failed: "text-failed",
  cancelled: "text-muted-foreground",
}

const statusIcons = {
  started: Loader2,
  running: Loader2,
  completed: Cloud,
  failed: AlertTriangle,
  cancelled: Ban,
} as const

export function CloudToolNotice({ block, reveal }: { block: Block; reveal?: boolean }) {
  const t = useT()
  const [opened, setOpened] = useState(false)
  const tool = block.cloudTool ?? {}
  const display = gatewayToolDisplay(tool)
  if (block.quiet) return null
  const description = typeof tool.description === "string" ? tool.description : ""
  const gateway = tool.type === "aigateway.tool"
  const status = gateway ? tool.status : undefined
  const color = typeof status === "string" && Object.hasOwn(statusColors, status)
    ? statusColors[status as keyof typeof statusColors] : "text-muted-foreground"
  const Icon = typeof status === "string" && Object.hasOwn(statusIcons, status)
    ? statusIcons[status as keyof typeof statusIcons] : Cloud
  const raw = gateway && typeof tool.arguments === "string" ? tool.arguments : ""
  const input = display ? undefined : gatewayToolPublicInput(raw)
  const details = display
    ? gatewayToolQuery(raw, display, t.locale)
    : (gateway && typeof tool.message === "string" && tool.message) || description
  const heading = gatewayToolHeading(tool, t.locale)
  const summaryDetails = [details, input?.inline].filter(Boolean).join(" · ")
  const diagnostic = status === "failed"
    ? (typeof tool.error_message === "string" && tool.error_message) || (typeof tool.error_code === "string" && tool.error_code)
    : ""
  return (
    <div data-testid="cloud-tool-notice" role={gateway ? "status" : undefined}
      className="flex min-w-0 items-center gap-2 px-2 py-1 text-(length:--chrome-font-size) text-muted-foreground">
      <Icon aria-hidden className={`size-3.5 shrink-0 ${color}${status === "started" || status === "running" ? " animate-spin motion-reduce:animate-none" : ""}`} />
      <div className="min-w-0 flex-1 space-y-1 break-words">
        <p className="whitespace-pre-wrap">
          <span className="font-medium text-foreground">
            {heading ? (display?.title[t.locale] ?? heading.name) : cloudToolSummary(tool, t.locale)}
          </span>
          {summaryDetails && <>{" · "}<span>{summaryDetails}</span></>}
          {heading && <>{" · "}<span>{heading.status}</span></>}
        </p>
        {diagnostic && <p>{diagnostic}</p>}
        {input?.expanded && (
          <details open={opened || Boolean(reveal)} onToggle={(e) => setOpened(e.currentTarget.open)}>
            <summary className="cursor-pointer">{t("notice.gatewayToolInput")}</summary>
            <pre className="mt-1 max-h-56 overflow-auto whitespace-pre-wrap break-all rounded bg-background p-2">{input.expanded}</pre>
          </details>
        )}
        {typeof tool.provider_id === "string" && <p>{tool.provider_id}</p>}
      </div>
    </div>
  )
}
