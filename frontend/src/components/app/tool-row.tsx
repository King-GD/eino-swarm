import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  Loader2,
  Terminal,
} from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"

import { EditCountMarks } from "@/components/app/edit-diff"
import { MarqueeText } from "@/components/app/marquee"
import { ShellCommand } from "@/components/app/shell-command"
import { ToolResultBody } from "@/components/app/tool-result"
import { Disclosure } from "@/components/ui/collapsible"
import { applyCarriageReturns, lastLine } from "@/lib/carriage"
import { formatMCPProgress, isMCPTool } from "@/lib/mcp-progress"
import { toolDisplayName } from "@/lib/i18n"
import { execCommand, execPreview, toolRowSummary, viewTool } from "@/lib/tool-view"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { cn, formatClockTime } from "@/lib/utils"
import { useApp } from "@/store/app"

export function ToolRow({ block, reveal, elapsed, defaultCollapsed = false }: {
  block: Block
  reveal?: boolean
  elapsed?: ReactNode
  defaultCollapsed?: boolean
}) {
  const t = useT()
  const tool = block.tool
  const workspace = useApp((s) => tool?.name === "exec" ? s.taskWorkspace : undefined)
  // null until they click. useState(pending) opened a live exec and then
  // left the dump on screen after it returned — a wall nobody asked for.
  // Exec/python_runner stay collapsed; the latest line rides the summary.
  // edit/write too: the hunk is a wall, +N −M on the row is the signal.
  // Inspection views may watch other pending tools; user view folds their bodies.
  const [choice, setChoice] = useState<boolean | null>(null)
  const toolName = tool?.name
  const toolArgs = tool?.args
  const toolResult = tool?.result
  const toolFailed = tool?.failed
  const view = useMemo(() => {
    if (toolName === undefined || toolArgs === undefined) return undefined
    return viewTool(toolName, toolArgs, toolResult, toolFailed)
  }, [toolName, toolArgs, toolResult, toolFailed])
  if (!tool || !view) return null
  const summary = toolRowSummary({ ...view,
    summary: view.summaryKey ? t(view.summaryKey) : view.summary,
    error: view.errorKey ? t(view.errorKey) : view.error,
  })
  const command = tool.name === "exec" ? execCommand(tool.args) : ""
  const preview = command.trim() ? execPreview(command, tool.args, workspace ?? "") : undefined
  const liveLine = tool.pending && view.body ? lastLine(applyCarriageReturns(view.body)) : ""
  const mcpProgress = tool.pending && tool.writing === undefined && isMCPTool(tool.name)
    ? tool.progress ?? "" : undefined
  const pendingSummary = mcpProgress === undefined ? liveLine || summary : formatMCPProgress(mcpProgress, t)
  const watchLive =
    Boolean(tool.pending) &&
    tool.name !== "exec" &&
    tool.name !== "python_runner" &&
    !view.diff
  const expanded = (choice ?? (!defaultCollapsed && watchLive)) || Boolean(reveal)
  return (
    <Disclosure
      open={expanded}
      onOpenChange={setChoice}
      failed={view.failed}
      summary={
        <>
          {tool.pending ? (
            <Loader2 aria-hidden className="size-3.5 shrink-0 animate-spin text-running motion-reduce:animate-none" />
          ) : view.failed ? (
            <AlertTriangle className="size-3.5 shrink-0 text-destructive" />
          ) : (
            <Terminal className="size-3.5 shrink-0" />
          )}
          <span className={cn(
            "shrink-0 font-mono text-(length:--chrome-font-size) text-foreground",
            mcpProgress !== undefined && "max-w-1/2 truncate",
          )} title={tool.name}>{toolDisplayName(tool.name, t.locale)}</span>
          {preview ? (
            <span className="flex min-w-0 flex-1 items-center gap-2">
              <span className="min-w-0 overflow-hidden">
                <ShellCommand command={preview.command} compact />
              </span>
              <span title={preview.directory ?? t("tool.workspace")} className="max-w-1/4 shrink-0 truncate font-mono text-(length:--chrome-font-size) text-muted-foreground">
                · {preview.directory ?? t("tool.workspace")}
              </span>
              {liveLine ? <MarqueeText text={liveLine} active className="max-w-1/4 text-(length:--chrome-font-size) text-muted-foreground" /> : null}
            </span>
          ) : tool.pending ? (
            <MarqueeText
              text={pendingSummary}
              active
              className={view.failed ? "text-(length:--chrome-font-size) text-destructive" : "text-(length:--chrome-font-size) text-muted-foreground"}
            />
          ) : (
            <MarqueeText
              text={summary}
              className={view.failed ? "text-(length:--chrome-font-size) text-destructive" : "text-(length:--chrome-font-size) text-muted-foreground"}
            />
          )}
          {view.diff ? (
            <EditCountMarks added={view.diff.added} removed={view.diff.removed} />
          ) : null}
          {elapsed}
          <span className="ml-auto flex shrink-0 items-center gap-1.5">
            {/* Hidden unless the palette reads the log as timestamped
                lines (--tool-time-display). */}
            {block.at ? (
              <time data-tool-time="" dateTime={block.at} title={block.at} className="[display:var(--tool-time-display,none)] font-mono text-[10px] leading-none tabular-nums text-muted-foreground">
                {formatClockTime(block.at)}
              </time>
            ) : null}
            {expanded ? (
              <ChevronDown className="size-3.5 shrink-0 opacity-60" />
            ) : (
              <ChevronRight className="size-3.5 shrink-0 opacity-60" />
            )}
          </span>
        </>
      }
    >
      <ToolResultBody
        name={tool.name}
        args={tool.args}
        result={tool.result}
        failed={tool.failed}
        pending={tool.pending}
        mcpProgress={mcpProgress}
        view={view}
      />
    </Disclosure>
  )
}
