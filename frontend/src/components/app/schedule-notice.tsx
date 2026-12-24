import { Clock } from "lucide-react"

import { ScheduleWaitActions } from "@/components/app/schedule-wait-actions"
import { WaitMark } from "@/components/app/wait-mark"
import { localizeNotice } from "@/lib/i18n"
import { formatScheduleTimestamp, scheduleHeadline } from "@/lib/schedule-view"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"

export function isScheduleId(detail?: string): boolean {
  return Boolean(detail?.trim().startsWith("sch_"))
}

/** Armed / cancelled / fired chips. CompactNotice would treat sch_… as a briefing. */
export function isScheduleNotice(block: Block): boolean {
  if (block.scheduleFired || isScheduleId(block.detail)) return true
  return (
    block.text === "A wait is armed." ||
    block.text === "A wait was cancelled." ||
    block.text === "Scheduled check."
  )
}

const SCHEDULE_CHECK_PREFIX = "This turn is a scheduled check."

export function extractScheduledPrompt(userText?: string): string {
  const raw = (userText ?? "").trim()
  if (!raw || !raw.startsWith(SCHEDULE_CHECK_PREFIX)) return ""
  const sep = raw.indexOf("\n\n")
  if (sep < 0) return ""
  return raw.slice(sep + 2).trim()
}

function formatFiredTime(iso?: string): string {
  const raw = iso?.trim()
  if (!raw) return ""
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return ""
  return new Intl.DateTimeFormat(undefined, {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(date)
}

export function ScheduleNotice({
  block,
  onCancel,
  onRunNow,
}: {
  block: Block
  onCancel?: (id: string) => void
  onRunNow?: (id: string) => void
}) {
  const t = useT()
  const id = isScheduleId(block.detail) ? block.detail!.trim() : ""
  const running = useApp((s) => s.status.running)
  const deleteSchedule = useApp((s) => s.deleteSchedule)
  const runScheduleNow = useApp((s) => s.runScheduleNow)
  const row = useApp((s) =>
    id ? s.schedules.find((item) => item.id === id) : undefined,
  )
  const firedPrompt = useApp((s) => {
    const turn = block.turnId ? s.turns.find((item) => item.id === block.turnId) : undefined
    const fromTurn = extractScheduledPrompt(turn?.user_text)
    if (fromTurn) return fromTurn
    const byId = id ? s.schedules.find((item) => item.id === id) : undefined
    if (byId?.prompt?.trim()) return byId.prompt.trim()
    const activeId = s.activeId
    if (!activeId) return ""
    const activeThread = s.threads.find((item) => item.id === activeId)
    const sourceId = activeThread?.schedule_source?.schedule_id?.trim()
    if (sourceId) {
      const fromSource = s.schedules.find((item) => item.id === sourceId)?.prompt?.trim()
      if (fromSource) return fromSource
    }
    const threadWaits = s.schedules.filter(
      (item) => item.kind === "thread" && item.thread_id === activeId && item.status === "active",
    )
    if (threadWaits.length === 1 && threadWaits[0].prompt?.trim()) {
      return threadWaits[0].prompt.trim()
    }
    return ""
  })
  if (block.quiet || !block.text) return null
  const armed = block.text === "A wait is armed." && Boolean(id)
  const live = armed && (!row || row.status === "active")
  const fired = !live && (Boolean(block.scheduleFired) || block.text === "Scheduled check.")
  if (fired) {
    const firedAt = formatFiredTime(block.at)
    if (firedPrompt) {
      return (
        <div
          data-testid="schedule-notice"
          data-schedule-variant="fired"
          className="my-2 rounded-lg border border-border/80 bg-muted/35 px-3 py-2 text-(length:--chrome-font-size)"
        >
          <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <Clock className="size-3.5 shrink-0" aria-hidden />
            <span className="stream-text">{localizeNotice(block.text, t.locale)}</span>
            {firedAt ? (
              <time
                data-testid="schedule-fired-at"
                dateTime={block.at}
                title={formatScheduleTimestamp(block.at!)}
                className="ml-auto shrink-0 tabular-nums text-muted-foreground/80"
              >
                {firedAt}
              </time>
            ) : null}
          </div>
          <p
            data-testid="schedule-fired-prompt"
            className="thin-scrollbar mt-1 max-h-48 overflow-y-auto whitespace-pre-wrap wrap-break-word text-sm leading-relaxed text-foreground"
          >
            {firedPrompt}
          </p>
        </div>
      )
    }
    return (
      <div
        data-testid="schedule-notice"
        data-schedule-variant="fired"
        className="my-3 flex items-center gap-3 text-(length:--chrome-font-size) text-muted-foreground"
      >
        <span aria-hidden className="h-px flex-1 bg-border/60" />
        <span className="inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-full border border-border/70 bg-muted/30 px-2.5 py-0.5 leading-5">
          <Clock className="size-3 shrink-0" aria-hidden />
          <span className="stream-text whitespace-pre-wrap">
            {localizeNotice(block.text, t.locale)}
          </span>
          {firedAt ? (
            <time
              data-testid="schedule-fired-at"
              dateTime={block.at}
              title={formatScheduleTimestamp(block.at!)}
              className="shrink-0 text-xs tabular-nums text-muted-foreground/80"
            >
              {firedAt}
            </time>
          ) : null}
        </span>
        <span aria-hidden className="h-px flex-1 bg-border/60" />
      </div>
    )
  }
  if (!live) {
    return (
      <div
        data-testid="schedule-notice"
        data-schedule-variant="quiet"
        className="my-1.5 flex items-start gap-1.5 text-(length:--chrome-font-size) text-muted-foreground"
      >
        {armed ? (
          <WaitMark className="mt-0.5 size-3.5" />
        ) : (
          <Clock className="mt-0.5 size-3.5 shrink-0" aria-hidden />
        )}
        <p className="min-w-0 flex-1 stream-text whitespace-pre-wrap leading-5">
          {localizeNotice(block.text, t.locale)}
        </p>
      </div>
    )
  }
  const headline = row ? scheduleHeadline(row) : ""
  const when = row?.next_run_at ? formatScheduleTimestamp(row.next_run_at) : ""
  const last = row?.last_run_at
  return (
    <div
      data-testid="schedule-notice"
      data-schedule-variant="live"
      className="my-2 flex items-start gap-2 rounded-lg border border-border bg-muted/50 px-3 py-2 text-(length:--chrome-font-size) text-muted-foreground"
    >
      <WaitMark className="mt-0.5 size-3.5" />
      <div className="min-w-0 flex-1">
        <p className="stream-text whitespace-pre-wrap">
          {localizeNotice(block.text, t.locale)}
        </p>
        {when ? (
          <p data-testid="schedule-next" className="mt-0.5 text-(length:--chrome-font-size)">
            {t("schedule.nextCheck", { time: when })}
          </p>
        ) : null}
        {last ? (
          <time data-testid="schedule-last" dateTime={last} className="mt-0.5 block">
            {t("schedule.lastCheck", { time: formatScheduleTimestamp(last) })}
          </time>
        ) : null}
        {headline ? (
          <p data-testid="schedule-prompt" className="mt-0.5 truncate text-(length:--chrome-font-size)">
            {headline}
          </p>
        ) : null}
      </div>
      <ScheduleWaitActions
        running={running}
        onRunNow={() => {
          if (onRunNow) onRunNow(id)
          else void runScheduleNow(id)
        }}
        onCancel={() => {
          if (onCancel) onCancel(id)
          else void deleteSchedule(id)
        }}
      />
    </div>
  )
}
