import { describe, expect, it } from "vitest"

import { RUNS_IN_NEW, runsInThreadValue } from "@/lib/schedule-dest"
import type { Schedule, ScheduleRun } from "@/lib/types"
import {
  applyArmedSchedule,
  applyCancelledSchedule,
  applyFiredThreadWake,
  cadenceAmount,
  conversationSchedules,
  inboxFilterMatch,
  inboxFilteredSchedules,
  inboxScheduleOrder,
  inboxSearchMatch,
  inboxStatusTab,
  isLiveSchedule,
  isLiveThreadWake,
  isScheduleDue,
  keepArmedWakes,
  laterScheduleDue,
  parseArmedSchedule,
  cadenceFormFields,
  cadenceCreateFields,
  scheduleCadenceSpec,
  scheduleHeadline,
  schedulePatchDiff,
  unreadFindings,
} from "./schedule-view"

function wait(partial: Partial<Schedule> = {}): Schedule {
  return {
    id: "sch_1",
    kind: "thread",
    origin_thread_id: "th_1",
    thread_id: "th_1",
    project_id: "",
    provider_id: "",
    model: "",
    title: "",
    prompt: "Continue the wait.",
    delay_s: 0,
    every_s: 60,
    cron: "",
    status: "done",
    next_run_at: "2026-09-19T01:00:00.000Z",
    run_count: 1,
    max_runs: 0,
    created_by: "manager",
    created_at: "2026-09-19T00:00:00.000Z",
    updated_at: "2026-09-19T00:00:00.000Z",
    ...partial,
  }
}

describe("schedule-view", () => {
  it("uses the prompt when the title is empty", () => {
    expect(scheduleHeadline(wait())).toBe("Continue the wait.")
    expect(scheduleHeadline(wait({ title: "wake" }))).toBe("wake")
    expect(scheduleHeadline(wait({ title: "  " }))).toBe("Continue the wait.")
  })

  it("lists live waits ahead of done ones even when the done due time is earlier", () => {
    const done = wait({ id: "sch_old" })
    const live = wait({
      id: "sch_new",
      status: "active",
      next_run_at: "2026-09-19T04:00:00.000Z",
    })
    expect(inboxScheduleOrder([done, live]).map((row) => row.id)).toEqual([
      "sch_new",
      "sch_old",
    ])
  })

  it("splits the inbox into All / Active / Paused / Completed", () => {
    const done = wait({ id: "sch_old" })
    const cancelled = wait({ id: "sch_cancel", status: "cancelled" })
    const paused = wait({
      id: "sch_paused",
      status: "paused",
      next_run_at: "2026-09-19T03:00:00.000Z",
    })
    const live = wait({
      id: "sch_new",
      status: "active",
      next_run_at: "2026-09-19T04:00:00.000Z",
    })
    const rows = [done, cancelled, paused, live]
    expect(isLiveSchedule(live)).toBe(true)
    expect(isLiveSchedule(paused)).toBe(true)
    expect(isLiveSchedule(done)).toBe(false)
    expect(isLiveSchedule(cancelled)).toBe(false)
    expect(inboxStatusTab("")).toBe("active")
    expect(inboxStatusTab("paused")).toBe("paused")
    expect(inboxStatusTab("done")).toBe("completed")
    expect(inboxStatusTab("cancelled")).toBe("completed")
    expect(inboxFilterMatch(live, "active")).toBe(true)
    expect(inboxFilterMatch(paused, "active")).toBe(false)
    expect(inboxFilteredSchedules(rows, "active", "").map((row) => row.id)).toEqual([
      "sch_new",
    ])
    expect(inboxFilteredSchedules(rows, "paused", "").map((row) => row.id)).toEqual([
      "sch_paused",
    ])
    expect(inboxFilteredSchedules(rows, "completed", "").map((row) => row.id)).toEqual([
      "sch_old",
      "sch_cancel",
    ])
    expect(inboxFilteredSchedules(rows, "all", "").map((row) => row.id)).toEqual([
      "sch_paused",
      "sch_new",
      "sch_old",
      "sch_cancel",
    ])
  })

  it("filters the inbox by title or prompt without treating the query as a rule", () => {
    const named = wait({
      id: "sch_named",
      status: "active",
      title: "wake",
      prompt: "Continue the wait.",
    })
    const other = wait({
      id: "sch_other",
      status: "active",
      title: "other",
      prompt: "Stay parked.",
    })
    expect(inboxSearchMatch(named, "WAKE")).toBe(true)
    expect(inboxSearchMatch(named, "parked")).toBe(false)
    expect(inboxFilteredSchedules([named, other], "all", "wait").map((row) => row.id)).toEqual([
      "sch_named",
    ])
    expect(JSON.stringify(inboxFilteredSchedules([named, other], "all", "wait"))).not.toMatch(
      /CI|deploy|GitHub/,
    )
  })

  it("names cadence in whole minutes or hours when the seconds divide evenly", () => {
    expect(cadenceAmount(1)).toEqual({ n: 1, unit: "second" })
    expect(cadenceAmount(45)).toEqual({ n: 45, unit: "second" })
    expect(cadenceAmount(60)).toEqual({ n: 1, unit: "minute" })
    expect(cadenceAmount(1800)).toEqual({ n: 30, unit: "minute" })
    expect(cadenceAmount(3600)).toEqual({ n: 1, unit: "hour" })
    expect(cadenceAmount(0)).toEqual({ n: 0, unit: "second" })
    expect(scheduleCadenceSpec(wait({ every_s: 60, delay_s: 0, cron: "" }))).toEqual({
      kind: "every",
      seconds: 60,
    })
    expect(scheduleCadenceSpec(wait({ every_s: 0, delay_s: 15, cron: "" }))).toEqual({
      kind: "delay",
      seconds: 15,
    })
    expect(scheduleCadenceSpec(wait({ every_s: 0, delay_s: 0, cron: "0 * * * *" }))).toEqual({
      kind: "cron",
      expr: "0 * * * *",
    })
    expect(scheduleCadenceSpec(wait({ every_s: 0, delay_s: 0, cron: "" }))).toEqual({
      kind: "none",
    })
    expect(JSON.stringify(scheduleCadenceSpec(wait({ cron: "0 * * * *" })))).not.toMatch(
      /CI|deploy|GitHub/,
    )
  })

  it("treats a due slot as now", () => {
    const now = Date.parse("2026-09-21T05:00:00.000Z")
    expect(isScheduleDue("2026-09-21T04:59:00.000Z", now)).toBe(true)
    expect(isScheduleDue("2026-09-21T05:00:00.000Z", now)).toBe(true)
    expect(isScheduleDue("2026-09-21T05:01:00.000Z", now)).toBe(false)
    expect(isScheduleDue("not-a-time", now)).toBe(false)
  })

  it("keeps stored check times when a replayed arm chip is older", () => {
    const last = "2026-09-19T03:59:00.000Z"
    const live = wait({
      id: "sch_new",
      status: "active",
      last_run_at: last,
      next_run_at: "2026-09-19T04:00:00.000Z",
    })
    const payload = parseArmedSchedule(
      JSON.stringify({
        id: "sch_new",
        kind: "thread",
        status: "active",
        thread_id: "th_1",
        next_run_at: "2026-09-19T01:00:00.000Z",
      }),
    )
    const rows = applyArmedSchedule([live], payload, "th_1")
    expect(rows.find((row) => row.id === "sch_new")?.last_run_at).toBe(last)
    expect(rows.find((row) => row.id === "sch_new")?.next_run_at).toBe(
      "2026-09-19T04:00:00.000Z",
    )
    expect(laterScheduleDue("2026-09-19T04:00:00.000Z", "2026-09-19T01:00:00.000Z")).toBe(
      "2026-09-19T04:00:00.000Z",
    )
    expect(laterScheduleDue("", "2026-09-19T01:00:00.000Z")).toBe(
      "2026-09-19T01:00:00.000Z",
    )
  })

  it("applies an armed chip onto the list so the banner can paint before GET", () => {
    const payload = parseArmedSchedule(
      JSON.stringify({
        id: "sch_new",
        kind: "thread",
        title: "wake",
        prompt: "Continue the wait.",
        thread_id: "th_1",
        status: "active",
        next_run_at: "2026-09-19T04:00:00.000Z",
      }),
    )
    const rows = applyArmedSchedule([wait()], payload, "th_1")
    expect(rows[0]?.id).toBe("sch_new")
    expect(rows[0]?.status).toBe("active")
    expect(rows[0]?.prompt).toBe("Continue the wait.")
    expect(JSON.stringify(rows)).not.toMatch(/CI|deploy|GitHub/)
  })

  it("treats a thread chip without kind/status as still live", () => {
    expect(isLiveThreadWake(parseArmedSchedule('{"id":"sch_1"}'))).toBe(true)
    expect(
      isLiveThreadWake(parseArmedSchedule('{"id":"sch_1","kind":"standalone"}')),
    ).toBe(false)
    expect(
      isLiveThreadWake(parseArmedSchedule('{"id":"sch_1","status":"cancelled"}')),
    ).toBe(false)
  })

  it("marks a cancelled chip so the banner drops without waiting for GET", () => {
    const rows = applyCancelledSchedule(
      [wait({ id: "sch_1", status: "active" })],
      "sch_1",
    )
    expect(rows[0]?.status).toBe("cancelled")
  })

  it("marks this conversation's live wake done when it fires", () => {
    const rows = applyFiredThreadWake(
      [
        wait({ id: "sch_live", status: "active" }),
        wait({ id: "sch_other", thread_id: "th_other", status: "active" }),
      ],
      "th_1",
    )
    expect(rows.find((row) => row.id === "sch_live")?.status).toBe("done")
    expect(rows.find((row) => row.id === "sch_other")?.status).toBe("active")
    expect(applyFiredThreadWake(rows, "")).toBe(rows)
  })

  it("keeps the open conversation's armed wait when GET is still empty", () => {
    const armed = wait({ id: "sch_live", status: "active" })
    expect(
      keepArmedWakes([armed], [], { waiting: true, threadId: "th_1" }).map((row) => row.id),
    ).toEqual(["sch_live"])
    expect(keepArmedWakes([armed], [], { waiting: false, threadId: "th_1" })).toEqual([])
    expect(keepArmedWakes([armed], [], { waiting: true, threadId: "th_other" })).toEqual([])
    expect(
      keepArmedWakes([armed], [wait({ id: "sch_live", status: "active" })], {
        waiting: true,
        threadId: "th_1",
      }).map((row) => row.id),
    ).toEqual(["sch_live"])
  })

  it("diffs inbox edits so an unchanged cadence does not reset next_run_at", () => {
    const row = wait({
      title: "wake",
      prompt: "Continue the wait.",
      delay_s: 0,
      every_s: 60,
      cron: "",
    })
    expect(cadenceFormFields(row)).toEqual({ cadence: "every", value: "60" })
    expect(cadenceFormFields({ delay_s: 90, every_s: 0, cron: "" })).toEqual({
      cadence: "delay",
      value: "90",
    })
    expect(cadenceFormFields({ delay_s: 0, every_s: 0, cron: "0 * * * *" })).toEqual({
      cadence: "cron",
      value: "0 * * * *",
    })
    expect(cadenceCreateFields("every", "120")).toEqual({ every_s: 120 })
    expect(
      schedulePatchDiff(row, {
        title: "wake",
        prompt: "Continue the wait.",
        cadence: "every",
        cadenceValue: "60",
        runsIn: runsInThreadValue("th_1"),
        projectId: "none",
      }),
    ).toBeUndefined()
    expect(
      schedulePatchDiff(row, {
        title: "wake",
        prompt: "Continue the wait.",
        cadence: "every",
        cadenceValue: "60",
        runsIn: RUNS_IN_NEW,
        projectId: "pj_1",
      }),
    ).toEqual({ kind: "standalone", thread_id: "", project_id: "pj_1" })
    expect(
      schedulePatchDiff(row, {
        title: "Mine",
        prompt: "Continue the wait.",
        cadence: "every",
        cadenceValue: "60",
      }),
    ).toEqual({ title: "Mine" })
    expect(
      schedulePatchDiff(row, {
        title: "wake",
        prompt: "Check again.",
        cadence: "every",
        cadenceValue: "60",
      }),
    ).toEqual({ prompt: "Check again." })
    expect(
      schedulePatchDiff(row, {
        title: "wake",
        prompt: "Continue the wait.",
        cadence: "every",
        cadenceValue: "120",
      }),
    ).toEqual({ every_s: 120 })
    expect(
      schedulePatchDiff(row, {
        title: "wake",
        prompt: "Continue the wait.",
        cadence: "delay",
        cadenceValue: "60",
      }),
    ).toEqual({ delay_s: 60 })
    expect(
      JSON.stringify(
        schedulePatchDiff(row, {
          title: "wake",
          prompt: "Continue the wait.",
          cadence: "cron",
          cadenceValue: "0 9 * * *",
        }),
      ),
    ).not.toMatch(/CI|deploy|GitHub/)
  })
})

function run(partial: Partial<ScheduleRun> = {}): ScheduleRun {
  return {
    id: "srun_1",
    schedule_id: "sch_1",
    thread_id: "th_1",
    turn_id: "tn_1",
    status: "findings",
    summary: "one thing changed",
    unread: true,
    created_at: "2026-09-19T03:00:00.000Z",
    updated_at: "2026-09-19T03:00:00.000Z",
    ...partial,
  }
}

describe("conversationSchedules", () => {
  it("lists a wake aimed here and a job that minted the chat", () => {
    const home = "th_home"
    const bound = wait({
      id: "sch_bound",
      kind: "thread",
      thread_id: home,
      status: "active",
      title: "aimed here",
      next_run_at: "2026-10-07T02:00:00.000Z",
    })
    const paused = wait({
      id: "sch_paused",
      kind: "thread",
      thread_id: home,
      status: "paused",
      title: "paused here",
      next_run_at: "2026-10-07T04:00:00.000Z",
    })
    const finished = wait({
      id: "sch_done",
      kind: "thread",
      thread_id: home,
      status: "done",
      title: "finished here",
      next_run_at: "2026-10-07T03:00:00.000Z",
    })
    const cancelled = wait({
      id: "sch_cancel",
      kind: "thread",
      thread_id: home,
      status: "cancelled",
      title: "cancelled here",
    })
    const elsewhere = wait({
      id: "sch_else",
      kind: "thread",
      thread_id: "th_other",
      status: "active",
      title: "aimed elsewhere",
    })
    const minted = wait({
      id: "sch_mint",
      kind: "standalone",
      thread_id: "",
      status: "cancelled",
      title: "minted it",
      next_run_at: "2026-10-07T05:00:00.000Z",
    })
    const rows = [elsewhere, cancelled, finished, minted, paused, bound]
    expect(conversationSchedules(rows, home, ["sch_mint"]).map((row) => row.id)).toEqual([
      "sch_bound",
      "sch_paused",
      "sch_mint",
    ])
    expect(conversationSchedules(rows, "  ", ["sch_mint"])).toEqual([])
    expect(conversationSchedules(rows, "th_other", []).map((row) => row.id)).toEqual(["sch_else"])
    expect(JSON.stringify(conversationSchedules(rows, home, ["sch_mint"]))).not.toMatch(
      /CI|deploy|GitHub/,
    )
  })

  it("hides finished bound waits but keeps terminal jobs that created the conversation", () => {
    const rows = [
      wait({ id: "sch_done", status: "done" }),
      wait({ id: "sch_cancelled", status: "cancelled" }),
      wait({ id: "sch_created_done", kind: "standalone", thread_id: "", status: "done" }),
      wait({ id: "sch_created_cancelled", kind: "standalone", thread_id: "", status: "cancelled" }),
    ]
    expect(conversationSchedules(rows, "th_1", [])).toEqual([])
    expect(
      conversationSchedules(rows, "th_1", ["sch_created_done", "sch_created_cancelled"])
        .map((row) => row.id),
    ).toEqual(["sch_created_done", "sch_created_cancelled"])
  })
})

describe("unreadFindings", () => {
  it("keeps unread findings and errors that still have a conversation", () => {
    const rows = unreadFindings([
      run({ id: "srun_old", created_at: "2026-09-19T03:00:00.000Z" }),
      run({
        id: "srun_new",
        created_at: "2026-09-19T04:00:00.000Z",
        summary: "later change",
      }),
      run({ id: "srun_quiet", status: "quiet", unread: false }),
      run({ id: "srun_read", unread: false }),
      run({ id: "srun_notarget", thread_id: "" }),
      run({ id: "srun_err", status: "error", created_at: "2026-09-19T03:30:00.000Z" }),
    ])
    expect(rows.map((row) => row.id)).toEqual(["srun_new", "srun_err", "srun_old"])
  })

  it("does not treat a sample body as the filter", () => {
    expect(JSON.stringify(unreadFindings([run()]))).not.toMatch(/CI|deploy|GitHub/)
  })
})
