import { describe, expect, it } from "vitest"

import type { Schedule } from "@/lib/types"
import { resetScheduleInboxUI, useScheduleInboxUI } from "./schedule-inbox-ui"

function row(partial: Partial<Schedule> = {}): Schedule {
  return {
    id: "sch_1",
    kind: "standalone",
    origin_thread_id: "",
    thread_id: "",
    project_id: "",
    provider_id: "",
    model: "",
    title: "Periodic check",
    prompt: "Continue the wait.",
    delay_s: 0,
    every_s: 60,
    cron: "",
    status: "active",
    next_run_at: "2026-09-19T04:00:00.000Z",
    run_count: 0,
    max_runs: 0,
    created_by: "human",
    created_at: "2026-09-19T00:00:00.000Z",
    updated_at: "2026-09-19T00:00:00.000Z",
    ...partial,
  }
}

describe("schedule inbox ui", () => {
  it("opens each dialog as a new editing session", () => {
    resetScheduleInboxUI()
    const ui = useScheduleInboxUI.getState()
    ui.openCreate()
    const first = useScheduleInboxUI.getState().dialogRevision
    expect(useScheduleInboxUI.getState().drawer).toEqual({ mode: "create" })
    ui.closeDrawer()
    ui.openCreate()
    expect(useScheduleInboxUI.getState().dialogRevision).toBeGreaterThan(first)
    ui.openEdit(row())
    expect(useScheduleInboxUI.getState().drawer).toEqual({ mode: "edit", schedule: row() })
    ui.reset()
    expect(useScheduleInboxUI.getState().drawer).toBeNull()
    expect(useScheduleInboxUI.getState().filter).toBe("active")
  })
})
