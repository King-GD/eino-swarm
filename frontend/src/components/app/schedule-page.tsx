import { useEffect, useLayoutEffect, useRef, useState } from "react"

import { api } from "@/lib/api"
import { dataGenerationChanged } from "@/lib/data-generation"
import { resolveScheduleConversation, type ScheduleConversationNotice } from "@/lib/schedule-conversation"
import {
  canDeleteSchedule,
  inboxScheduleOrder,
  isLiveSchedule,
  isScheduleRunning,
  isScheduleTargetBusy,
  scheduleHeadline,
  scheduleRunProbeCandidate,
} from "@/lib/schedule-view"
import type { Schedule } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { useScheduleInboxUI } from "@/store/schedule-inbox-ui"
import { errorMessage } from "@/store/toasts"
import { ConfirmDeleteDialog } from "./confirm-delete-dialog"
import { leaveScheduledPage } from "./dest-rail"
import { ScheduleDestinationDialog } from "./schedule-destination-dialog"
import { ScheduleFormDialog } from "./schedule-form-dialog"
import { ScheduleTableRow } from "./schedule-inbox-row"

export function SchedulePage() {
  const t = useT()
  const open = useApp((s) => s.scheduleInboxOpen)
  const restoring = useApp((s) => s.meta?.startup === "restoring")
  const timeZone = useApp((s) => s.meta?.timezone)
  const dataGeneration = useApp((s) => s.meta?.data_generation)
  const schedules = useApp((s) => s.schedules)
  const listStatus = useApp((s) => s.scheduleListStatus)
  const threads = useApp((s) => s.threads)
  const error = useApp((s) => s.error)
  const pendingToggleIds = useApp((s) => s.pendingToggleIds)
  const runningNowIds = useApp((s) => s.runningNowIds)
  const { drawer, dialogRevision, openEdit, closeDrawer } = useScheduleInboxUI()
  const [notice, setNotice] = useState<ScheduleConversationNotice>()
  const [doomed, setDoomed] = useState<Schedule>()
  const [deletingIds, setDeletingIds] = useState<ReadonlySet<string>>(() => new Set())
  const [activeRunIds, setActiveRunIds] = useState<ReadonlySet<string>>(() => new Set())
  const navigation = useRef(0)
  const opening = useRef<{ id: string; request: number } | undefined>(undefined)
  const rows = inboxScheduleOrder(schedules.filter((row) => row.status !== "cancelled"))
  const probeRows = open
    ? rows.filter((row) => !runningNowIds.has(row.id) && scheduleRunProbeCandidate(row, threads))
    : []
  const probeKey = probeRows
    .map((row) => `${row.id}\t${row.status}\t${row.run_count}\t${row.updated_at}`)
    .join("\n")
  const selected = drawer?.mode === "edit"
    ? schedules.find((row) => row.id === drawer.schedule.id) ?? drawer.schedule
    : undefined
  const nowMs = Date.now()

  useEffect(() => {
    if (!open || !probeKey) {
      setActiveRunIds((prev) => (prev.size === 0 ? prev : new Set()))
      return
    }
    const ids = probeKey.split("\n").map((entry) => entry.split("\t")[0])
    let cancelled = false
    void Promise.allSettled(
      ids.map(async (id) => {
        const { runs } = await api.schedule(id)
        return { id, running: runs.some((item) => item.status === "running") }
      }),
    ).then((results) => {
      if (cancelled || dataGenerationChanged(dataGeneration, useApp.getState().meta?.data_generation)) return
      setActiveRunIds((prev) => {
        const next = new Set<string>()
        results.forEach((result, index) => {
          if (result.status === "fulfilled") {
            if (result.value.running) next.add(result.value.id)
          } else if (prev.has(ids[index])) {
            next.add(ids[index])
          }
        })
        return prev.size === next.size && [...prev].every((id) => next.has(id)) ? prev : next
      })
    })
    return () => { cancelled = true }
  }, [open, probeKey, dataGeneration])

  useLayoutEffect(() => () => { navigation.current++ }, [open])
  useLayoutEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented || doomed || useScheduleInboxUI.getState().drawer ||
        document.querySelector('[data-state="open"]:is([role="dialog"], [role="menu"])')) return
      if (event.target instanceof Element &&
        (event.target.closest("input, textarea, select") || (event.target instanceof HTMLElement && event.target.isContentEditable))) return
      event.preventDefault()
      leaveScheduledPage()
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [open, doomed])

  const canNavigate = (request: number, dataGeneration?: number) => {
    const ui = useScheduleInboxUI.getState()
    const current = useApp.getState()
    return request === navigation.current && current.scheduleInboxOpen &&
      !dataGenerationChanged(dataGeneration, current.meta?.data_generation) &&
      ui.dialogRevision === dialogRevision && !ui.drawer
  }

  const openConversation = async (row: Schedule) => {
    if (opening.current?.id === row.id && opening.current.request === navigation.current) return
    const request = ++navigation.current
    opening.current = { id: row.id, request }
    const state = useApp.getState()
    const dataGeneration = state.meta?.data_generation
    setNotice(undefined)
    state.setError(undefined)
    try {
      const result = await resolveScheduleConversation(row, state.threads)
      if (!canNavigate(request, dataGeneration)) return
      if ("id" in result) {
        void state.openThread(result.id)
        for (const id of result.unreadRunIds) await state.readScheduleRun(id)
      } else {
        setNotice(result.notice)
      }
    } catch (error) {
      if (canNavigate(request, dataGeneration)) state.setError(errorMessage(error))
    } finally {
      if (opening.current?.request === request) opening.current = undefined
    }
  }

  const runNow = async (row: Schedule) => {
    const state = useApp.getState()
    const current = state.schedules.find((item) => item.id === row.id)
    if (current?.status !== "active" || state.pendingToggleIds.has(row.id) ||
      isScheduleRunning(current, state.runningNowIds, activeRunIds) ||
      isScheduleTargetBusy(current, state.threads)) return
    const request = ++navigation.current
    const dataGeneration = state.meta?.data_generation
    setNotice(undefined)
    const turn = await state.runScheduleNow(row.id)
    if (turn?.thread_id && canNavigate(request, dataGeneration)) void state.openThread(turn.thread_id)
  }

  const remove = async (row: Schedule) => {
    setNotice(undefined)
    setDeletingIds((ids) => new Set(ids).add(row.id))
    try {
      await useApp.getState().deleteSchedule(row.id)
    } finally {
      setDeletingIds((ids) => new Set([...ids].filter((id) => id !== row.id)))
    }
  }

  if (!open) return null

  return (
    <section className="thin-scrollbar min-h-0 min-w-0 flex-1 overflow-y-auto px-3 py-5 sm:px-6 sm:py-6">
      {notice && (
        <p role="status" className="mb-3 rounded-lg border border-border bg-muted px-3 py-2 text-sm text-foreground">
          {t(notice)}
        </p>
      )}
      {rows.length === 0 && listStatus !== "ready" ? (
        <p role="status" className="rounded-2xl border border-border bg-muted/40 px-4 py-12 text-center text-sm text-muted-foreground">
          {t(listStatus === "loading" ? "schedule.loading" : "schedule.loadFailed")}
        </p>
      ) : rows.length === 0 ? (
        <p className="rounded-2xl border border-border bg-muted/40 px-4 py-12 text-center text-sm text-muted-foreground">
          {t("schedule.empty")}
        </p>
      ) : (
        <div className="thin-scrollbar overflow-x-auto rounded-3xl border border-border bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring"
          role="region" aria-labelledby="schedule-page-title" tabIndex={0} data-testid="schedule-table-scroll">
          <table className="w-full min-w-152 table-fixed text-start text-base" aria-labelledby="schedule-page-title">
            <colgroup>
              <col className="w-1/3" />
              <col />
              <col />
              <col className="w-32" />
              <col className="w-13" />
            </colgroup>
            <thead className="border-b border-border text-sm text-muted-foreground">
              <tr>
                <th scope="col" className="px-4 py-3 text-start font-medium">{t("schedule.taskName")}</th>
                <th scope="col" className="px-4 py-3 text-start font-medium">{t("schedule.planColumn")}</th>
                <th scope="col" className="px-4 py-3 text-start font-medium">{t("schedule.nextRunColumn")}</th>
                <th scope="col" className="px-4 py-3 text-start font-medium">{t("schedule.enabledColumn")}</th>
                <th scope="col"><span className="sr-only">{t("schedule.actions")}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {rows.map((row) => {
                const running = isScheduleRunning(row, runningNowIds, activeRunIds)
                const targetBusy = isScheduleTargetBusy(row, threads)
                const changing = pendingToggleIds.has(row.id) || deletingIds.has(row.id)
                return (
                  <ScheduleTableRow key={row.id} row={row} nowMs={nowMs} timeZone={timeZone}
                    restoring={restoring} running={running} targetBusy={targetBusy} changing={changing}
                    onToggle={(checked) => void useApp.getState().setScheduleEnabled(row.id, checked)}
                    onOpen={() => void openConversation(row)}
                    onRun={() => void runNow(row)}
                    onEdit={() => { navigation.current++; openEdit(row) }}
                    onDelete={() => { if (canDeleteSchedule(row)) { navigation.current++; setDoomed(row) } }}
                  />
                )
              })}
            </tbody>
          </table>
        </div>
      )}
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
          onCreate={useApp.getState().createSchedule}
          onUpdate={useApp.getState().patchSchedule}
          extraActions={selected && isLiveSchedule(selected) && (
            <ScheduleDestinationDialog schedule={selected} disabled={restoring} onUpdate={useApp.getState().patchSchedule} />
          )}
        />
      )}
      {doomed && (
        <ConfirmDeleteDialog open
          title={t("schedule.deleteTitle", { name: scheduleHeadline(doomed) || doomed.id })}
          description={t(doomed.kind === "thread" ? "schedule.deleteThreadDescription" : "schedule.deleteDescription")}
          confirmLabel={t("schedule.deleteTask")}
          cancelLabel={t("confirm.cancel")}
          confirmDisabled={restoring}
          onOpenChange={(next) => { if (!next) setDoomed(undefined) }}
          onConfirm={() => void remove(doomed)}
        />
      )}
    </section>
  )
}
