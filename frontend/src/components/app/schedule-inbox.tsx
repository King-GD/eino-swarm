import { useEffect, useState } from "react"
import { MoreHorizontal, Plus, Search } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { api } from "@/lib/api"
import { chromeTypeClass } from "@/lib/chrome-type"
import { leaveScheduledPage } from "@/components/app/dest-rail"
import {
  inboxFilteredSchedules,
  isLiveSchedule,
  unreadFindings,
  type InboxFilter,
} from "@/lib/schedule-view"
import type { ScheduleCreate, ScheduleRun } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"
import { useApp } from "@/store/app"
import { useScheduleInboxUI } from "@/store/schedule-inbox-ui"
import { ScheduleDestinationDialog } from "./schedule-destination-dialog"
import { ScheduleFormDialog } from "./schedule-form-dialog"
import { ScheduleInboxRow } from "./schedule-inbox-row"

const FILTERS = [
  ["active", "schedule.filterActive"],
  ["paused", "schedule.filterPaused"],
  ["completed", "schedule.filterCompleted"],
] as const

export function ScheduleListPane() {
  const t = useT()
  const error = useApp((s) => s.error)
  const schedules = useApp((s) => s.schedules)
  const drawer = useScheduleInboxUI((s) => s.drawer)
  const filter = useScheduleInboxUI((s) => s.filter)
  const query = useScheduleInboxUI((s) => s.query)
  const runs = useScheduleInboxUI((s) => s.runs)
  const setQuery = useScheduleInboxUI((s) => s.setQuery)
  const setFilter = useScheduleInboxUI((s) => s.setFilter)
  const openCreate = useScheduleInboxUI((s) => s.openCreate)
  const openEdit = useScheduleInboxUI((s) => s.openEdit)
  const [searchOpen, setSearchOpen] = useState(false)
  const showSearch = searchOpen || query.trim().length > 0
  useEffect(() => {
    if (!searchOpen) return
    document.getElementById("schedule-search")?.focus()
  }, [searchOpen])
  const section =
    filter === "paused"
      ? t("schedule.filterPaused")
      : filter === "completed"
        ? t("schedule.filterCompleted")
        : t("schedule.sectionUpcoming")

  const creating = drawer?.mode === "create"
  const selected =
    drawer?.mode === "edit"
      ? schedules.find((row) => row.id === drawer.schedule.id) ?? drawer.schedule
      : undefined
  const visible = inboxFilteredSchedules(schedules, filter, query)
  const listed =
    selected && !visible.some((row) => row.id === selected.id)
      ? [selected, ...visible]
      : visible
  const emptyText =
    schedules.length === 0
      ? t("schedule.empty")
      : query.trim()
        ? t("schedule.emptySearch")
        : t("schedule.emptyFilter")

  return (
    <div data-testid="schedule-list-pane" className="flex min-h-0 min-w-0 flex-1 flex-col">
      <div className="flex shrink-0 items-center justify-between gap-1 px-(--sidebar-list-px) pb-1 pt-2">
        <h1
          id="schedule-page-title"
          className={cn(chromeTypeClass, "min-w-0 flex-1 truncate font-medium text-sidebar-foreground")}
        >
          {t("schedule.inboxTitle")}
        </h1>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          data-testid="schedule-search-toggle"
          aria-expanded={showSearch}
          aria-label={t("schedule.search")}
          onClick={() => {
            if (showSearch && !query.trim()) {
              setSearchOpen(false)
              return
            }
            setSearchOpen(true)
          }}
        >
          <Search />
        </Button>
      </div>
      {showSearch ? (
        <div className="relative mx-(--sidebar-list-px) mb-1 shrink-0">
          <Input
            id="schedule-search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== "Escape") return
              e.preventDefault()
              e.stopPropagation()
              setQuery("")
              setSearchOpen(false)
            }}
            aria-label={t("schedule.search")}
            placeholder={t("schedule.searchPlaceholder")}
            className="h-8"
          />
        </div>
      ) : null}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        data-testid="schedule-create"
        aria-haspopup="dialog"
        aria-expanded={creating}
        className={cn(chromeTypeClass, "mx-(--sidebar-list-px) mb-1 shrink-0 justify-start gap-2 px-2")}
        style={{ height: "var(--sidebar-row-height)" }}
        onClick={() => openCreate()}
      >
        <Plus />
        {t("schedule.createOpen")}
      </Button>
      {error && !drawer ? (
        <div
          role="alert"
          aria-label={t("schedule.error")}
          className="mx-(--sidebar-list-px) mb-2 shrink-0 rounded-md border border-destructive/40 bg-destructive/10 px-2 py-1.5 text-sm text-destructive"
        >
          {error}
        </div>
      ) : null}
      <div className="flex shrink-0 items-center justify-between gap-1 px-(--sidebar-list-px) pb-1 pt-2">
        <p
          data-testid="schedule-section"
          className={cn(chromeTypeClass, "min-w-0 truncate font-medium text-sidebar-foreground")}
        >
          {section}
        </p>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              data-testid="schedule-filter-menu"
              aria-label={t("schedule.filterBy")}
            >
              <MoreHorizontal />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuLabel>{t("schedule.filterBy")}</DropdownMenuLabel>
            <DropdownMenuRadioGroup
              value={filter === "all" ? "active" : filter}
              onValueChange={(value) => setFilter(value as InboxFilter)}
            >
              {FILTERS.map(([id, key]) => (
                <DropdownMenuRadioItem
                  key={id}
                  value={id}
                  data-testid={`schedule-filter-${id}`}
                >
                  {t(key)}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {listed.length === 0 ? (
        <p className={cn(chromeTypeClass, "min-h-0 flex-1 px-(--sidebar-list-px) text-sidebar-foreground/60")}>
          {emptyText}
        </p>
      ) : (
        <ul
          data-testid="schedule-list"
          className="thin-scrollbar min-h-0 min-w-0 flex-1 overflow-y-auto overflow-x-hidden px-(--sidebar-list-px)"
        >
          {listed.map((row) => (
            <ScheduleInboxRow
              key={row.id}
              row={row}
              selected={selected?.id === row.id}
              runs={runs.filter((r) => r.schedule_id === row.id)}
              onSelect={() => openEdit(row)}
              onOpenFindings={(run) => void openFindings(run)}
            />
          ))}
        </ul>
      )}
    </div>
  )
}

async function openFindings(run: ScheduleRun) {
  const thread = (run.thread_id ?? "").trim()
  if (!thread) return
  const { readScheduleRun, openThread } = useApp.getState()
  const same = unreadFindings(useScheduleInboxUI.getState().runs)
    .filter((entry) => (entry.thread_id ?? "").trim() === thread)
  for (const entry of same.length ? same : [run]) await readScheduleRun(entry.id)
  await openThread(thread)
}

export function ScheduleDetail() {
  const t = useT()
  const restoring = useApp((s) => s.meta?.startup === "restoring")
  const error = useApp((s) => s.error)
  const open = useApp((s) => s.scheduleInboxOpen)
  const schedules = useApp((s) => s.schedules)
  const patchSchedule = useApp((s) => s.patchSchedule)
  const deleteSchedule = useApp((s) => s.deleteSchedule)
  const runScheduleNow = useApp((s) => s.runScheduleNow)
  const createSchedule = useApp((s) => s.createSchedule)
  const drawer = useScheduleInboxUI((s) => s.drawer)
  const dialogRevision = useScheduleInboxUI((s) => s.dialogRevision)
  const runs = useScheduleInboxUI((s) => s.runs)
  const setRuns = useScheduleInboxUI((s) => s.setRuns)
  const setFilter = useScheduleInboxUI((s) => s.setFilter)
  const closeDrawer = useScheduleInboxUI((s) => s.closeDrawer)

  const selected = drawer?.mode === "edit"
    ? schedules.find((row) => row.id === drawer.schedule.id) ?? drawer.schedule
    : undefined
  const findings = selected ? unreadFindings(runs.filter((run) => run.schedule_id === selected.id)) : []
  const latestFinding = findings[0]

  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented || drawer) return
      event.preventDefault()
      leaveScheduledPage()
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [open, drawer])

  useEffect(() => {
    if (!open) return
    let gone = false
    Promise.all(schedules.map((row) => api.schedule(row.id)))
      .then((details) => {
        if (!gone) setRuns(details.flatMap((detail) => detail.runs ?? []))
      })
      .catch(() => undefined)
    return () => { gone = true }
  }, [open, schedules, setRuns])

  if (!open) return null

  const submitCreate = async (body: ScheduleCreate) => {
    const saved = await createSchedule(body)
    if (saved && useScheduleInboxUI.getState().drawer === drawer) setFilter("active")
    return saved
  }

  return (
    <div className="flex min-h-0 flex-1 items-center justify-center p-6">
      <p className="max-w-sm text-center text-sm text-muted-foreground">{t("schedule.stageEmpty")}</p>
      {drawer && (
        <ScheduleFormDialog
          key={dialogRevision}
          open
          mode={drawer.mode}
          schedule={selected}
          disabled={restoring}
          error={error}
          onOpenChange={(next) => {
            if (!next && useScheduleInboxUI.getState().drawer === drawer) closeDrawer()
          }}
          onCreate={submitCreate}
          onUpdate={patchSchedule}
          extraActions={selected && (
            <>
              {isLiveSchedule(selected) && (
                <>
                  {selected.status === "active" || selected.status === "paused" ? (
                    <Button
                      type="button" variant="ghost" size="sm" disabled={restoring}
                      onClick={() => void patchSchedule(selected.id, { status: selected.status === "active" ? "paused" : "active" })}
                    >
                      {t(selected.status === "active" ? "schedule.pause" : "schedule.resume")}
                    </Button>
                  ) : null}
                  <Button type="button" variant="ghost" size="sm" disabled={restoring} onClick={() => void runScheduleNow(selected.id)}>
                    {t("schedule.runNow")}
                  </Button>
                  <Button
                    type="button" variant="ghost" size="sm" disabled={restoring}
                    onClick={() => { void deleteSchedule(selected.id); closeDrawer() }}
                  >
                    {t("schedule.cancel")}
                  </Button>
                  <ScheduleDestinationDialog schedule={selected} disabled={restoring} onUpdate={patchSchedule} />
                </>
              )}
              {latestFinding && (
                <Button type="button" variant="ghost" size="sm" onClick={() => void openFindings(latestFinding)}>
                  {findings.length === 1 ? t("schedule.openFindings") : t("schedule.openFindingsCount", { n: findings.length })}
                </Button>
              )}
            </>
          )}
        />
      )}
    </div>
  )
}
