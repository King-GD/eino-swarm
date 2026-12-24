import { beforeEach, describe, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import { emptyTranscript } from "@/lib/transcript"
import type { Schedule } from "@/lib/types"
import { useApp } from "@/store/app"
import { activeWake, waitingThreadIds, wakeTargetsOpenThread } from "@/store/app-schedule"
import { useProjects } from "@/store/projects"

const fake = vi.hoisted(() => ({
  onEvent: undefined as ((ev: Record<string, unknown>) => void) | undefined,
  listed: 0,
  rows: [] as Schedule[],
  unread: 0,
  created: [] as Array<Record<string, unknown>>,
  patched: [] as Array<{ id: string; patch: Record<string, unknown> }>,
  deleted: [] as string[],
  ran: [] as string[],
  runBusy: false,
  runFail: "" as string,
  patchFail: false,
  marked: [] as string[],
  listFail: false,
}))

vi.mock("@/lib/api", () => {
  const thread = (id: string) => ({
    id,
    title: "New conversation",
    provider_id: "default",
    archived: false,
    created_at: new Date().toISOString(),
    last_active_at: new Date().toISOString(),
    running: false,
  })
  class ApiError extends Error {
    constructor(
      message: string,
      readonly status: number,
      readonly code?: string,
    ) {
      super(message)
    }
  }
  return {
    ApiError,
    api: {
      meta: async () => ({ mode: "web", configured: true, capabilities: {} }),
      models: async () => ({ models: [], default: "default", mock: true }),
      threads: async () => [thread("th_old")],
      projects: async () => [],
      thread: async (id: string) => ({
        thread: thread(id),
        status: { running: false },
      }),
      turns: async () => [],
      threadLog: async () => ({ events: [], has_more: false }),
      agentLog: async () => ({ events: [] }),
      files: async () => ({ workspace: "/tmp/ws", files: [] }),
      followups: async () => [],
      schedules: async () => {
        fake.listed += 1
        if (fake.listFail) throw new Error("offline")
        return { schedules: fake.rows, unread: fake.unread }
      },
      schedule: async (id: string) => ({
        schedule: fake.rows.find((row) => row.id === id),
        runs: [{ turn_id: "tn_1", status: "findings" }],
      }),
      createSchedule: async (body: Record<string, unknown>) => {
        fake.created.push(body)
        return { id: "sch_new", ...body, status: "active" }
      },
      patchSchedule: async (id: string, patch: Record<string, unknown>) => {
        fake.patched.push({ id, patch })
        if (fake.patchFail) throw new Error("update refused")
        return { id, ...patch }
      },
      deleteSchedule: async (id: string) => {
        fake.deleted.push(id)
      },
      runSchedule: async (id: string) => {
        if (fake.runBusy) {
          throw new ApiError("the conversation is already running", 409, "skipped_busy")
        }
        if (fake.runFail) {
          throw new Error(fake.runFail)
        }
        fake.ran.push(id)
        return { id: "tn_1", thread_id: "th_result", schedule_continue: true }
      },
      markScheduleRunRead: async (rid: string) => {
        fake.marked.push(rid)
      },
    },
  }
})

vi.mock("@/lib/stream", () => ({
  subscribeEvents: (
    _id: string,
    handlers: {
      onEvent?: (ev: Record<string, unknown>) => void
      onReady?: (p: unknown) => void
    },
  ) => {
    fake.onEvent = handlers.onEvent
    handlers.onReady?.({ status: { running: false } })
    return () => undefined
  },
}))

function wait(partial: Partial<Schedule> = {}): Schedule {
  return {
    id: "sch_1",
    kind: "thread",
    origin_thread_id: "th_old",
    thread_id: "th_old",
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
    created_by: "manager",
    created_at: "2026-09-19T00:00:00.000Z",
    updated_at: "2026-09-19T00:00:00.000Z",
    ...partial,
  }
}

beforeEach(() => {
  fake.onEvent = undefined
  fake.listed = 0
  fake.rows = [wait()]
  fake.unread = 2
  fake.created = []
  fake.patched = []
  fake.deleted = []
  fake.ran = []
  fake.runBusy = false
  fake.runFail = ""
  fake.marked = []
  fake.listFail = false
  useApp.setState({
    threads: [],
    activeId: undefined,
    status: { running: false },
    transcript: emptyTranscript(),
    followups: [],
    error: undefined,
    locale: "en",
    schedules: [],
    scheduleUnread: 0,
    scheduleInboxOpen: false,
  })
  useProjects.setState({
    projects: [],
    selectedId: undefined,
    memory: undefined,
    memoryProjectId: undefined,
    error: undefined,
    reviewing: false,
    reviewHint: undefined,
    pendingReviewTurnId: undefined,
  })
  vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
    cb(0)
    return 1
  })
  vi.stubGlobal("cancelAnimationFrame", () => undefined)
})

describe("schedule store", () => {
  it("clears Waiting when the server pauses the conversation's only wake", async () => {
    useApp.setState({
      activeId: "th_old",
      status: { running: false, waiting: true },
      schedules: [wait()],
    })
    fake.rows = [wait({ status: "paused" })]
    await useApp.getState().refreshSchedules()
    expect(useApp.getState().status.waiting).toBe(false)
    expect(useApp.getState().schedules[0].status).toBe("paused")
  })

  it("keeps Waiting when another wake for the same conversation remains active", async () => {
    useApp.setState({
      activeId: "th_old",
      status: { running: false, waiting: true },
      schedules: [wait(), wait({ id: "sch_2" })],
    })
    fake.rows = [wait({ status: "paused" }), wait({ id: "sch_2" })]
    await useApp.getState().refreshSchedules()
    expect(useApp.getState().status.waiting).toBe(true)
  })

  it("refreshes the inbox list and unread count", async () => {
    await useApp.getState().refreshSchedules()
    expect(useApp.getState().schedules).toEqual([
      expect.objectContaining({ id: "sch_1", title: "Periodic check" }),
    ])
    expect(useApp.getState().scheduleUnread).toBe(2)
  })

  it("loads waits on boot and when the thread list refreshes", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    expect(fake.listed).toBeGreaterThanOrEqual(1)
    const afterBoot = fake.listed
    await useApp.getState().refreshThreads()
    expect(fake.listed).toBeGreaterThan(afterBoot)
  })

  it("sets a localized error when run-now hits a busy conversation", async () => {
    fake.runBusy = true
    await expect(useApp.getState().runScheduleNow("sch_1")).resolves.toBeUndefined()
    expect(fake.ran).toEqual([])
    expect(useApp.getState().error).toBe(
      "The conversation is already running a turn.",
    )
  })

  it("returns the accepted turn to a Run now caller and leaves navigation to that caller", async () => {
    useApp.setState({ activeId: "th_old" })
    await expect(useApp.getState().runScheduleNow("sch_1")).resolves.toMatchObject({
      id: "tn_1", thread_id: "th_result",
    })
    expect(useApp.getState().activeId).toBe("th_old")
  })

  it("paints the open conversation running when run-now fires a thread wake", async () => {
    useApp.setState({
      activeId: "th_old",
      status: { running: false },
      threads: [
        {
          id: "th_old",
          title: "New conversation",
          project_id: "",
          provider_id: "default",
          reasoning_effort: "",
          archived: false,
          created_at: new Date().toISOString(),
          last_active_at: new Date().toISOString(),
          running: false,
        },
      ],
    })
    await useApp.getState().refreshSchedules()
    await useApp.getState().runScheduleNow("sch_1")
    expect(fake.ran).toEqual(["sch_1"])
    expect(useApp.getState().status.running).toBe(true)
    expect(useApp.getState().threads.find((row) => row.id === "th_old")?.running).toBe(
      true,
    )
  })

  it("reverts that paint when run-now fails for a reason other than busy", async () => {
    fake.runFail = "the wait is not active"
    const verification = { state: "failed", exit_code: 3 } as const
    useApp.setState({
      activeId: "th_old",
      status: { running: false, goal_verification: verification },
      threads: [
        {
          id: "th_old",
          title: "New conversation",
          project_id: "",
          provider_id: "default",
          reasoning_effort: "",
          archived: false,
          created_at: new Date().toISOString(),
          last_active_at: new Date().toISOString(),
          running: false,
        },
      ],
    })
    await useApp.getState().refreshSchedules()
    await useApp.getState().runScheduleNow("sch_1")
    expect(fake.ran).toEqual([])
    expect(useApp.getState().status.running).toBe(false)
    expect(useApp.getState().status.goal_verification).toEqual(verification)
    expect(useApp.getState().error).toBe("the wait is not active")
  })

  it("clears that error when the inbox closes", async () => {
    fake.runBusy = true
    await useApp.getState().runScheduleNow("sch_1")
    useApp.getState().openScheduleInbox()
    useApp.getState().closeScheduleInbox()
    expect(useApp.getState().scheduleInboxOpen).toBe(false)
    expect(useApp.getState().error).toBeUndefined()
  })

  it("leaves Scheduled when opening a conversation", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    useApp.getState().openScheduleInbox()
    expect(useApp.getState().scheduleInboxOpen).toBe(true)
    const id = useApp.getState().activeId
    expect(id).toBeTruthy()
    await useApp.getState().openThread(id!)
    expect(useApp.getState().scheduleInboxOpen).toBe(false)
    expect(useApp.getState().activeId).toBe(id)
  })

  it("refreshes waits when a due tick is skipped busy", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    const afterBoot = fake.listed
    fake.onEvent?.({
      kind: "schedule_skipped",
      seq: 11,
      thread_id: "th_old",
      agent_id: "manager",
      text: "sch_1",
      created_at: "2026-09-19T00:00:00.000Z",
    })
    await Promise.resolve()
    expect(fake.listed).toBeGreaterThan(afterBoot)
  })

  it("does not toast when a background wait fetch fails", async () => {
    fake.listFail = true
    useApp.setState({ error: undefined })
    await useApp.getState().refreshSchedules({ silent: true })
    expect(useApp.getState().error).toBeUndefined()
  })

  it("refreshes waits when the live stream arms, fires, reports, or cancels one", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    const afterBoot = fake.listed
    fake.onEvent?.({
      kind: "schedule",
      seq: 11,
      thread_id: "th_old",
      agent_id: "manager",
      text: '{"id":"sch_1"}',
      created_at: "2026-09-19T00:00:00.000Z",
    })
    await Promise.resolve()
    expect(useApp.getState().schedules.some((row) => row.id === "sch_1")).toBe(true)
    expect(fake.listed).toBeGreaterThan(afterBoot)
    const afterArm = fake.listed
    fake.onEvent?.({
      kind: "schedule_fired",
      seq: 12,
      thread_id: "th_old",
      turn_id: "tn_2",
      agent_id: "manager",
      text: "Scheduled check.",
      created_at: "2026-09-19T00:00:01.000Z",
    })
    await Promise.resolve()
    expect(fake.listed).toBeGreaterThan(afterArm)
  })

  it("does not let a stale empty GET wipe an armed wait", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    fake.rows = []
    fake.onEvent?.({
      kind: "schedule",
      seq: 11,
      thread_id: "th_old",
      turn_id: "tn_1",
      agent_id: "manager",
      text: '{"id":"sch_armed","kind":"thread","status":"active","thread_id":"th_old"}',
      created_at: "2026-09-19T00:00:00.000Z",
    })
    expect(useApp.getState().status.waiting).toBe(true)
    await useApp.getState().refreshSchedules()
    expect(useApp.getState().schedules.some((row) => row.id === "sch_armed")).toBe(true)
    expect(useApp.getState().status.waiting).toBe(true)
  })

  it("keeps Waiting after done when a thread wake was armed this turn", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    fake.onEvent?.({
      kind: "schedule",
      seq: 11,
      thread_id: "th_old",
      turn_id: "tn_1",
      agent_id: "manager",
      text: '{"id":"sch_1","kind":"thread","status":"active","thread_id":"th_old"}',
      created_at: "2026-09-19T00:00:00.000Z",
    })
    expect(useApp.getState().status.waiting).toBe(true)
    fake.onEvent?.({
      kind: "done",
      seq: 12,
      thread_id: "th_old",
      turn_id: "tn_1",
      agent_id: "manager",
      created_at: "2026-09-19T00:00:01.000Z",
    })
    expect(useApp.getState().status.running).toBe(false)
    expect(useApp.getState().status.waiting).toBe(true)
  })

  it("drops Waiting when that wait fires so a one-shot does not look parked", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    fake.onEvent?.({
      kind: "schedule",
      seq: 11,
      thread_id: "th_old",
      turn_id: "tn_1",
      agent_id: "manager",
      text: '{"id":"sch_1","kind":"thread","status":"active","thread_id":"th_old"}',
      created_at: "2026-09-19T00:00:00.000Z",
    })
    fake.onEvent?.({
      kind: "done",
      seq: 12,
      thread_id: "th_old",
      turn_id: "tn_1",
      agent_id: "manager",
      created_at: "2026-09-19T00:00:01.000Z",
    })
    fake.rows = []
    fake.onEvent?.({
      kind: "schedule_fired",
      seq: 13,
      thread_id: "th_old",
      turn_id: "tn_2",
      agent_id: "manager",
      text: "Scheduled check.",
      created_at: "2026-09-19T00:00:02.000Z",
    })
    expect(useApp.getState().status.running).toBe(true)
    expect(useApp.getState().status.waiting).toBe(false)
    fake.onEvent?.({
      kind: "done",
      seq: 14,
      thread_id: "th_old",
      turn_id: "tn_2",
      agent_id: "manager",
      created_at: "2026-09-19T00:00:03.000Z",
    })
    await useApp.getState().refreshSchedules()
    expect(useApp.getState().status.running).toBe(false)
    expect(useApp.getState().status.waiting).toBe(false)
    expect(useApp.getState().schedules.some((row) => row.status === "active")).toBe(
      false,
    )
  })
})

describe("activeWake", () => {
  it("finds the active thread wake for that conversation", () => {
    const rows = [
      wait({ id: "sch_other", thread_id: "th_other" }),
      wait({ id: "sch_paused", status: "paused" }),
      wait({ id: "sch_job", kind: "standalone", thread_id: "" }),
      wait({ id: "sch_wake" }),
    ]
    expect(activeWake(rows, "th_old")?.id).toBe("sch_wake")
    expect(activeWake(rows, "th_missing")).toBeUndefined()
    expect(activeWake(rows, undefined)).toBeUndefined()
    expect(wakeTargetsOpenThread(wait(), "th_old")).toBe(true)
    expect(wakeTargetsOpenThread(wait({ kind: "standalone" }), "th_old")).toBe(false)
    expect(wakeTargetsOpenThread(wait(), "th_other")).toBe(false)
  })

  it("collects parked thread wakes and ignores jobs, paused rows, and blanks", () => {
    expect(
      waitingThreadIds([
        wait({ id: "sch_wake" }),
        wait({ id: "sch_other", thread_id: "th_other" }),
        wait({ id: "sch_paused", status: "paused" }),
        wait({ id: "sch_job", kind: "standalone", thread_id: "th_old" }),
        wait({ id: "sch_blank", thread_id: "" }),
      ]),
    ).toEqual(new Set(["th_old", "th_other"]))
    expect(waitingThreadIds(undefined)).toEqual(new Set())
  })

  it("unions listing waiting so a stale schedule list still paints the clock", () => {
    expect(
      waitingThreadIds([wait({ id: "sch_wake" })], [
        { id: "th_old" },
        { id: "th_listed", waiting: true },
      ]),
    ).toEqual(new Set(["th_old", "th_listed"]))
  })
})


describe("engine restoration schedule admission", () => {
  it("does not mutate schedules or paint Run now working while restoration is pending", async () => {
    useApp.setState({ meta: { startup: "restoring" } as import("@/lib/types").Meta })
    const state = useApp.getState()
    await state.createSchedule({ prompt: "Perform an independent check.", every_s: 60 })
    expect(await state.patchSchedule("sch_1", { status: "paused" })).toBe(false)
    await state.deleteSchedule("sch_1")
    await state.runScheduleNow("sch_1")
    expect(fake.created).toEqual([])
    expect(fake.patched).toEqual([])
    expect(fake.deleted).toEqual([])
    expect(fake.ran).toEqual([])
    expect(useApp.getState().status.running).toBe(false)
    useApp.setState({ meta: undefined })
  })
})


it("returns an explicit schedule creation acknowledgement and retains a refused draft", async () => {
  const action = useApp.getState().createSchedule
  const body = { prompt: "Inspect the operation.", every_s: 60 }
  expect(await action(body)).toBe(true)
  useApp.setState({ meta: { startup: "restoring" } as import("@/lib/types").Meta })
  expect(await action(body)).toBe(false)
  expect(fake.created).toHaveLength(1)
  useApp.setState({ meta: undefined })
})

it("acknowledges schedule updates only when PATCH succeeds", async () => {
  const action = useApp.getState().patchSchedule
  const patch = { prompt: "Review the current state." }
  fake.patchFail = true
  try {
    expect(await action("sch_1", patch)).toBe(false)
    expect(useApp.getState().error).toBe("update refused")
  } finally {
    fake.patchFail = false
  }
  expect(await action("sch_1", patch)).toBe(true)
  expect(fake.patched).toEqual([{ id: "sch_1", patch }, { id: "sch_1", patch }])
})

describe("data generation reset for manual launch locks", () => {
  it("clears Run now locks and invalidates stale launch callbacks when data_generation changes", async () => {
    const row = wait({ id: "sch_backup", kind: "standalone", thread_id: "", running: undefined })
    fake.rows = [row]
    useApp.setState({
      schedules: [row],
      meta: { data_generation: 1 } as import("@/lib/types").Meta,
    })

    // Establish a Run now launch lock on a legacy schedule payload (no `running` field).
    const turn = await useApp.getState().runScheduleNow("sch_backup")
    expect(turn?.id).toBeTruthy()
    expect(useApp.getState().runningNowIds.has("sch_backup")).toBe(true)

    // Another client restores a pre-run backup (data_generation advances to 2)
    // whose runs no longer contain launch.turnId.
    const metaSpy = vi.spyOn(api, "meta").mockResolvedValueOnce({ data_generation: 2 } as import("@/lib/types").Meta)
    const threadsSpy = vi.spyOn(api, "threads").mockResolvedValueOnce([])
    const scheduleSpy = vi.spyOn(api, "schedule").mockResolvedValue({ schedule: row, runs: [] })
    try {
      await useApp.getState().syncThreads()
      expect(useApp.getState().meta?.data_generation).toBe(2)
      expect(useApp.getState().runningNowIds.size).toBe(0)

      // Subsequent refreshes must keep the restored idle task unlocked and toggleable.
      await useApp.getState().refreshSchedules()
      expect(useApp.getState().runningNowIds.size).toBe(0)
      await useApp.getState().setScheduleEnabled("sch_backup", false)
      expect(fake.patched.at(-1)).toEqual({ id: "sch_backup", patch: { status: "paused" } })

      // An in-flight runScheduleNow started before a generation jump must not re-lock after restore.
      let finishRun!: (value: import("@/lib/types").Turn) => void
      const runSpy = vi.spyOn(api, "runSchedule").mockImplementationOnce(
        () => new Promise((resolve) => { finishRun = resolve }),
      )
      try {
        const pending = useApp.getState().runScheduleNow("sch_backup")
        expect(useApp.getState().runningNowIds.has("sch_backup")).toBe(true)
        vi.spyOn(api, "meta").mockResolvedValueOnce({ data_generation: 3 } as import("@/lib/types").Meta)
        vi.spyOn(api, "threads").mockResolvedValueOnce([])
        await useApp.getState().syncThreads()
        expect(useApp.getState().runningNowIds.size).toBe(0)
        finishRun({ id: "tn_stale", thread_id: "th_stale", schedule_continue: true } as import("@/lib/types").Turn)
        const staleResult = await pending
        expect(staleResult).toBeUndefined()
        expect(useApp.getState().runningNowIds.size).toBe(0)
      } finally {
        runSpy.mockRestore()
      }
    } finally {
      metaSpy.mockRestore()
      threadsSpy.mockRestore()
      scheduleSpy.mockRestore()
    }
  })

  it("discards a delayed patchSchedule response after data_generation changes", async () => {
    const oldRow = wait({ id: "sch_old", title: "Old generation", status: "active" })
    const newRow = wait({ id: "sch_new", title: "Restored generation", status: "active" })
    fake.rows = [oldRow]
    useApp.setState({
      schedules: [oldRow],
      meta: { data_generation: 1 } as import("@/lib/types").Meta,
    })
    let finishPatch!: (value: import("@/lib/types").Schedule) => void
    const patchSpy = vi.spyOn(api, "patchSchedule").mockImplementationOnce(
      () => new Promise((resolve) => { finishPatch = resolve }),
    )
    try {
      const pending = useApp.getState().patchSchedule("sch_old", { status: "paused" })
      useApp.setState({
        schedules: [newRow],
        meta: { data_generation: 2 } as import("@/lib/types").Meta,
      })
      finishPatch({ ...oldRow, status: "paused" })
      expect(await pending).toBe(false)
      expect(useApp.getState().schedules).toEqual([newRow])
    } finally {
      patchSpy.mockRestore()
    }
  })
})
