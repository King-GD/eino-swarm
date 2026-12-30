import { generationNotice } from "@/lib/transcript-generation"
import { ChevronDown, ChevronRight } from "lucide-react"
import { useEffect, useMemo, useState } from "react"

import { api } from "@/lib/api"
import { SCHEDULED_TOOL_PROSE_REJECTED } from "@/lib/transcript-trace"
import { reviewTraceMetadata } from "@/lib/review-diagnostics"
import { cloudToolSummary } from "@/lib/cloud-tool"
import { reviewNotice } from "@/lib/transcript-review"
import type { Locale } from "@/lib/i18n"
import { CopyButton } from "@/components/app/copy-button"
import { Badge } from "@/components/ui/badge"
import { Disclosure } from "@/components/ui/collapsible"
import type { TranscriptState } from "@/lib/transcript"
import type { Turn, UsageSnapshot } from "@/lib/types"
import {
  contextPercent,
  formatTokens,
  formatTurnBits,
  hasUsage,
} from "@/lib/usage"
import { useT, type Translate } from "@/lib/use-t"
import { cn, formatDuration, formatTime } from "@/lib/utils"

/** Status, cost, and the turn id — not the 800-line event dump. The dump is
 *  behind Full log; `zwai trace <id>` is still the real replay. */
export function TraceTab({
  turns,
  transcript,
  usage,
  focusedTurnId,
}: {
  turns: Turn[]
  transcript: TranscriptState
  usage?: UsageSnapshot | null
  focusedTurnId?: string
}) {
  const t = useT()
  const [logOpen, setLogOpen] = useState(false)
  const newestTurnId = transcript.turns.at(-1)?.id ?? turns.at(-1)?.id
  const latest = focusedTurnId ? turns.find((turn) => turn.id === focusedTurnId) : turns.at(-1)
  const current = focusedTurnId ? transcript.turns.find((turn) => turn.id === focusedTurnId) : transcript.turns.at(-1)
  const turnId = focusedTurnId ?? current?.id ?? latest?.id

  useEffect(() => {
    setLogOpen(Boolean(focusedTurnId))
  }, [turnId, focusedTurnId])

  const rows = useMemo(
    () => (turnId ? collectRows(transcript, turnId, t.locale) : []),
    [transcript, turnId, t.locale],
  )

  if (!turnId) {
    return (
      <p className="px-4 py-8 text-center text-xs text-muted-foreground">
        {t("panel.noTrace")}
      </p>
    )
  }

  const status = current?.status ?? latest?.status ?? ""
  const error = (current?.error || latest?.error || "").trim()
  const duration = latest?.duration_ms
    ? formatDuration(latest.duration_ms)
    : undefined

  return (
    <div className="flex flex-col gap-2 p-2">
      <div className="flex flex-wrap items-center [&>[role=alert]]:basis-full gap-1 rounded-md bg-muted/60 px-2 py-1.5">
        <span className="shrink-0 text-[11px] text-muted-foreground">
          {t("panel.turn")}
        </span>
        <code className="min-w-0 flex-1 truncate wrap-anywhere has-[~[role=alert]]:whitespace-normal font-mono text-[11px]">{turnId}</code>
        {/* The id is the whole troubleshooting story: `zwai trace <id>`. */}
        <CopyButton text={turnId} label={t("panel.copy")} />
      </div>

      <div className="flex flex-col gap-1 px-2">
        <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
          {status ? (
            <Badge
              data-testid="trace-status"
              variant={statusVariant(status)}
              className="px-1.5 py-0"
            >
              {statusLabel(status, t)}
            </Badge>
          ) : null}
          {duration ? <span>{duration}</span> : null}
          {latest?.model ? <span className="truncate">{latest.model}</span> : null}
          {latest?.reasoning_effort ? (
            <span>{t("panel.thinking", { level: latest.reasoning_effort })}</span>
          ) : null}
        </div>
        {error ? (
          <p
            data-testid="trace-error"
            className="whitespace-pre-wrap text-[12px] text-destructive"
          >
            {error}
          </p>
        ) : null}
      </div>

      <UsageSummary usage={!focusedTurnId || focusedTurnId === newestTurnId ? usage : undefined} />

      {rows.length > 0 ? (
        <Disclosure
          open={logOpen}
          onOpenChange={setLogOpen}
          testId="trace-log-toggle"
          failed={status === "error"}
          summary={
            <>
              {logOpen ? (
                <ChevronDown className="size-3.5 opacity-60" />
              ) : (
                <ChevronRight className="size-3.5 opacity-60" />
              )}
              <span>{t("panel.traceLog", { n: rows.length })}</span>
            </>
          }
        >
          <ModelCallOutcomes key={turnId} turnId={turnId} />
          <ul data-testid="trace-log" className="flex flex-col gap-0.5">
            {rows.map((row, i) => (
              <li
                key={`${row.at}-${i}`}
                className={cn(
                  "flex items-start gap-2 rounded px-2 py-1 text-[12px] hover:bg-accent/60",
                  (row.details || row.rejected) && "flex-wrap",
                  row.failed ? "text-destructive" : "",
                )}
              >
                <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                  {formatTime(row.at)}
                </span>
                <span className={cn("font-medium", row.rejected ? "min-w-0 wrap-anywhere" : "shrink-0")}>{row.kind}</span>
                <span className="shrink-0 text-muted-foreground">{row.agent}</span>
                <div
                  className={cn(
                    row.details || row.rejected ? "w-full min-w-0" : "min-w-0 flex-1 truncate",
                    row.failed ? "text-destructive" : "text-muted-foreground",
                  )}
                >
                  {row.rejected ? (
                    <RejectedToolOutput key={`${turnId}:${row.rejected.seq}`} turnId={turnId} {...row.rejected} />
                  ) : row.details ? (
                    <details>
                      <summary data-testid="review-trace-details" className="cursor-pointer truncate" title={row.text.split("\n")[0]}>{row.text.split("\n")[0]}</summary>
                      {row.text.includes("\n") ? <p className="mt-1 whitespace-pre-wrap">{row.text.split("\n").slice(1).join("\n")}</p> : null}
                      <pre className="thin-scrollbar max-h-80 overflow-auto whitespace-pre-wrap wrap-break-word">{row.details}</pre>
                    </details>
                  ) : row.text}
                </div>
              </li>
            ))}
          </ul>
        </Disclosure>
      ) : null}
    </div>
  )
}

// Loading the full turn can be expensive. Fetch it only on expansion and
// retain just the selected call metadata, without the event bodies.
function ModelCallOutcomes({ turnId }: { turnId: string }) {
  const t = useT()
  const [calls, setCalls] = useState<"loading" | "unavailable" | string[]>()
  async function load() {
    if (calls === "loading") return
    setCalls("loading")
    try {
      const trace = await api.trace(turnId)
      if (trace.turn.id !== turnId) throw new Error("Unexpected turn")
      const fields = ["finish_reason", "response_status", "tool_call_signal", "request_id"] as const
      const lines = (trace.llm_calls ?? []).flatMap((value) => {
        if (!value || typeof value !== "object") return []
        const call = value as Record<string, unknown>
        if (call.turn_id !== turnId || call.thread_id !== trace.turn.thread_id) return []
        const details = fields.flatMap((field) => typeof call[field] === "string" && call[field] ? [`${field}=${call[field]}`] : [])
        if (!details.length) return []
        return [[call.agent_id, call.model, ...details].join(" · ")]
      })
      setCalls(lines)
    } catch {
      setCalls("unavailable")
    }
  }
  return (
    <details className="mb-1 px-2 py-1 text-xs" data-testid="trace-model-calls" onToggle={(event) => {
      if (event.currentTarget.open) void load()
    }}>
      <summary className="cursor-pointer text-muted-foreground">{t("panel.modelOutcomes")}</summary>
      {calls === "loading" && <p role="status">{t("panel.traceLoading")}</p>}
      {calls === "unavailable" && <p role="status">{t("panel.traceUnavailable")}</p>}
      {Array.isArray(calls) && (calls.length ? (
        <ol className="thin-scrollbar mt-1 max-h-64 overflow-auto font-mono text-[11px]">
          {calls.map((line, i) => (
            <li key={i} className="flex items-start gap-1 py-0.5">
              <span aria-hidden="true">{i + 1}.</span>
              <span className="min-w-0 wrap-anywhere">{line}</span>
            </li>
          ))}
        </ol>
      ) : <p>{t("panel.noModelOutcomes")}</p>)}
    </details>
  )
}

// The conversation stream carries only the diagnostic identity. Load the
// original model text exclusively on an explicit Trace expansion.
function RejectedToolOutput({ turnId, seq, messageId }: { turnId: string; seq: number; messageId?: string }) {
  const t = useT()
  const [source, setSource] = useState<"loading" | "unavailable" | { text: string }>()
  async function load() {
    if (source && source !== "unavailable") return
    setSource("loading")
    try {
      const trace = await api.trace(turnId)
      const row = trace.events.find((ev) => ev.kind === SCHEDULED_TOOL_PROSE_REJECTED &&
        ev.turn_id === turnId && ev.seq === seq && ev.message_id === messageId)
      if (trace.turn.id === turnId && row?.text) {
        setSource({ text: row.text })
        return
      }
    } catch {
      // Closing and reopening this row retries a failed read.
    }
    setSource("unavailable")
  }
  return (
    <details data-testid="rejected-tool-output" onToggle={(event) => {
      if (event.currentTarget.open) void load()
    }}>
      <summary className="cursor-pointer">{t("panel.rejectedToolOutput")}</summary>
      {source === "loading" && <p role="status">{t("panel.traceLoading")}</p>}
      {source === "unavailable" && <p role="status">{t("panel.traceUnavailable")}</p>}
      {typeof source === "object" && <pre className="thin-scrollbar max-h-80 overflow-auto whitespace-pre-wrap wrap-break-word">{source.text}</pre>}
    </details>
  )
}

function UsageSummary({ usage }: { usage?: UsageSnapshot | null }) {
  const t = useT()
  if (!hasUsage(usage)) return null
  const used = usage.context_tokens
  const limit = usage.context_window
  const pct = contextPercent(used, limit)
  const turn = formatTurnBits(usage.turn, t.locale)
  return (
    <div
      data-testid="trace-usage"
      className="flex flex-col gap-0.5 px-2 text-[11px] text-muted-foreground"
    >
      <p>
        {pct !== undefined ? `${t("usage.contextPct", { pct })} · ` : ""}
        {limit > 0
          ? t("usage.tokensOf", {
              used: formatTokens(used),
              limit: formatTokens(limit),
            })
          : t("usage.tokens", { used: formatTokens(used) })}
      </p>
      {turn ? <p>{t("usage.turnBilled", { line: turn })}</p> : null}
      {usage.thread.calls > 0 ? (
        <p>
          {t("usage.conversation", {
            tokens: formatTokens(usage.thread.total_tokens),
            n: usage.thread.calls,
            calls: usage.thread.calls === 1 ? t("usage.call") : t("usage.calls"),
          })}
        </p>
      ) : null}
    </div>
  )
}

function statusLabel(status: string, t: Translate): string {
  if (status === "running") return t("status.running")
  if (status === "done") return t("status.done")
  if (status === "error") return t("status.failed")
  if (status === "cancelled") return t("status.cancelled")
  return status
}

function statusVariant(status: string): "warning" | "success" | "danger" | "outline" {
  if (status === "running") return "warning"
  if (status === "done") return "success"
  if (status === "error") return "danger"
  return "outline"
}

function collectRows(transcript: TranscriptState, turnId: string, locale: Locale) {
  const rows: {
    at: string
    kind: string
    agent: string
    text: string
    failed: boolean
    details?: string
    rejected?: { seq: number; messageId?: string }
  }[] = []
  for (const id of transcript.agentOrder) {
    for (const b of transcript.agents[id].blocks) {
      if (b.turnId !== turnId) continue
      rows.push({
        at: b.at,
        rejected: b.traceKind === SCHEDULED_TOOL_PROSE_REJECTED ? { seq: b.seq, messageId: b.messageId } : undefined,
        kind: b.traceKind ?? (b.askRecovery ? "ask_recovered" : b.generation ? "generation_interrupted" : b.cloudTool ? "builtin_tool" : b.kind === "tool" ? (b.tool?.name ?? "tool") : b.kind),
        agent: b.agentId || id,
        text: b.askRecovery ? (b.askRecovery.tool_call_id ?? "") : b.generation ? generationNotice(b.generation, locale) : b.cloudTool ? cloudToolSummary(b.cloudTool, locale) : b.review ? (reviewNotice(b.review, locale) ?? b.text) : b.kind === "tool" ? (b.tool?.args ?? "") : b.text,
        details: b.question?.result ? JSON.stringify(b.question.result, null, 2) : b.askRecovery ? JSON.stringify(b.askRecovery, null, 2) : b.generation ? JSON.stringify({ message_id: b.messageId, ...b.generation }, null, 2) : b.cloudTool || b.traceKind === "model_backoff" ? b.detail : b.review ? reviewTraceMetadata(b.review) : undefined,
        failed: b.kind === "error" || Boolean(b.tool?.failed) || Boolean(b.review?.err) || Boolean(b.question?.result && !b.question.answers),
      })
    }
  }
  for (const event of transcript.recoveryEvents ?? []) {
    if (event.turn_id !== turnId) continue
    rows.push({
      at: event.created_at,
      kind: event.kind,
      agent: event.kind === "desktop_recovery" ? "desktop" : "engine",
      text: event.text ?? "",
      details: JSON.stringify(event, null, 2),
      failed: false,
    })
  }
  return rows.sort((a, b) => a.at.localeCompare(b.at))
}
