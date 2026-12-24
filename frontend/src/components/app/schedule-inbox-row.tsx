import { MoreHorizontal, Pencil, Play, Trash2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Switch } from "@/components/ui/switch"
import { formatScheduleNextRun, formatSchedulePlan } from "@/lib/schedule-plan"
import { canDeleteSchedule, scheduleHeadline } from "@/lib/schedule-view"
import type { Schedule } from "@/lib/types"
import { useT } from "@/lib/use-t"

export function ScheduleTableRow({
  row, nowMs, timeZone, restoring, running, targetBusy = false, changing, onToggle, onOpen, onRun, onEdit, onDelete,
}: {
  row: Schedule
  nowMs: number
  timeZone?: string
  restoring: boolean
  running: boolean
  targetBusy?: boolean
  changing: boolean
  onToggle: (checked: boolean) => void
  onOpen: () => void
  onRun: () => void
  onEdit: () => void
  onDelete: () => void
}) {
  const t = useT()
  const headline = scheduleHeadline(row) || row.id
  const plan = formatSchedulePlan(row, t)
  const nextRun = running ? t("schedule.statusRunning") : formatScheduleNextRun(row, t, nowMs, timeZone)
  const enabled = row.status === "active"
  const status = enabled ? "schedule.enabled" : row.status === "done" ? "schedule.completed" : "schedule.statusPaused"
  const deletable = canDeleteSchedule(row)
  return (
    <tr data-testid="schedule-row" data-schedule-id={row.id} className="h-16">
      <td className="px-4 py-2">
        <button type="button" onClick={onOpen} title={headline}
          className="block w-full truncate rounded-sm text-start font-medium outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring">
          {headline}
        </button>
      </td>
      <td className="truncate px-4 py-2 text-muted-foreground" title={plan} data-testid="schedule-plan">{plan}</td>
      <td className="truncate px-4 py-2 text-muted-foreground" title={nextRun} data-testid="schedule-next-run">{nextRun}</td>
      <td className="px-4 py-2">
        <div className="flex items-center gap-2 whitespace-nowrap">
          <Switch checked={enabled} disabled={restoring || row.status === "done" || running || changing}
            aria-label={t("schedule.taskEnabled", { name: headline })}
            onCheckedChange={onToggle}
          />
          <span className="text-xs text-muted-foreground">{t(status)}</span>
        </div>
      </td>
      <td className="py-2 pr-3 text-end">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button type="button" variant="ghost" size="icon-sm" aria-label={t("schedule.taskActions", { name: headline })}>
              <MoreHorizontal aria-hidden="true" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="rounded-2xl p-2 [&_[role=menuitem]]:px-3 [&_[role=menuitem]]:py-2 [&_[role=menuitem]]:text-sm">
            <DropdownMenuItem disabled={restoring || row.status !== "active" || running || targetBusy || changing} onSelect={onRun}>
              <Play aria-hidden="true" /> {t("schedule.runNow")}
            </DropdownMenuItem>
            <DropdownMenuItem disabled={changing} onSelect={onEdit}>
              <Pencil aria-hidden="true" /> {t("schedule.editTask")}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              destructive
              disabled={restoring || changing || !deletable}
              title={!deletable ? t("schedule.deleteCompletedThreadUnavailable") : undefined}
              onSelect={onDelete}
            >
              <Trash2 aria-hidden="true" /> {t("schedule.deleteTask")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </td>
    </tr>
  )
}
