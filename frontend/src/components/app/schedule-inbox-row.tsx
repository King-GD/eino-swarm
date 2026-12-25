import { Button } from "@/components/ui/button"
import { formatScheduleNextRun, formatSchedulePlan } from "@/lib/schedule-plan"
import { formatScheduleTimestamp, scheduleHeadline, unreadFindings } from "@/lib/schedule-view"
import type { Schedule, ScheduleRun } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"
import { useApp } from "@/store/app"

export function scheduleMetaLine(
  row: Schedule,
  t: Parameters<typeof formatSchedulePlan>[1],
  nowMs?: number,
  timeZone?: string,
): string {
  return [formatScheduleNextRun(row, t, nowMs, timeZone), formatSchedulePlan(row, t)].filter(Boolean).join(" · ")
}

export function ScheduleInboxRow({
  row,
  runs,
  selected = false,
  onSelect,
  onOpenFindings,
}: {
  row: Schedule
  runs: ScheduleRun[]
  selected?: boolean
  onSelect: () => void
  onOpenFindings: (run: ScheduleRun) => void
}) {
  const t = useT()
  const timeZone = useApp((s) => s.meta?.timezone)
  const headline = scheduleHeadline(row) || row.id
  const last = row.last_run_at
  const findings = unreadFindings(runs)
  const prompt = (row.prompt ?? "").trim()
  const blurb = (row.title ?? "").trim() && prompt && prompt !== (row.title ?? "").trim() ? prompt : ""
  return (
    <li
      data-testid="schedule-row"
      data-schedule-id={row.id}
      data-selected={selected ? "true" : undefined}
      className={cn("min-w-0 shrink-0 rounded-md", selected && "bg-sidebar-accent")}
    >
      <div className="min-w-0 px-2 py-2">
        <button
          type="button"
          data-testid="schedule-row-toggle"
          aria-haspopup="dialog"
          aria-expanded={selected}
          aria-current={selected ? "true" : undefined}
          className="block w-full min-w-0 text-left"
          onClick={onSelect}
        >
          <p className="truncate text-sm font-medium text-sidebar-foreground">{headline}</p>
          <p className="mt-0.5 truncate text-xs text-muted-foreground">
            {scheduleMetaLine(row, t, undefined, timeZone)}
          </p>
          {last ? (
            <time
              data-testid="schedule-last"
              dateTime={last}
              className="mt-0.5 block text-xs text-muted-foreground"
            >
              {t("schedule.lastCheck", { time: formatScheduleTimestamp(last) })}
            </time>
          ) : null}
          {blurb ? (
            <p
              data-testid="schedule-row-blurb"
              className="mt-1 line-clamp-2 text-xs leading-snug text-muted-foreground"
            >
              {blurb}
            </p>
          ) : null}
        </button>
        <FindingsControl findings={findings} onOpen={onOpenFindings} />
      </div>
    </li>
  )
}

function FindingsControl({
  findings,
  onOpen,
}: {
  findings: ScheduleRun[]
  onOpen: (run: ScheduleRun) => void
}) {
  const t = useT()
  if (findings.length === 0) return null
  const latest = findings[0]
  const label =
    findings.length === 1
      ? t("schedule.openFindings")
      : t("schedule.openFindingsCount", { n: findings.length })
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      className="mt-1 h-auto px-0 text-xs text-muted-foreground"
      onClick={() => onOpen(latest)}
    >
      {label}
    </Button>
  )
}
