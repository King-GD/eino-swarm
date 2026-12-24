import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { ErrorBanner } from "./app-chrome"
import { SchedulePage } from "./schedule-page"
import { api, ApiError } from "@/lib/api"
import { setDeskDest } from "@/lib/desk-nav"
import { emptyTranscript } from "@/lib/transcript"
import type { Meta, Schedule, ScheduleRun, Thread, Turn } from "@/lib/types"
import { useApp } from "@/store/app"
import { useScheduleInboxUI } from "@/store/schedule-inbox-ui"

const fake = vi.hoisted(() => ({
  rows: [] as Schedule[],
  runs: [] as ScheduleRun[],
  marked: vi.fn(),
}))

vi.mock("@/lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api")>()
  return { ...actual, api: {
    ...actual.api,
    schedules: vi.fn(async () => ({ schedules: fake.rows, unread: 0 })),
    schedule: vi.fn(async (id: string) => ({
      schedule: fake.rows.find((row) => row.id === id)!,
      runs: fake.runs.filter((run) => run.schedule_id === id),
    })),
    threads: vi.fn(async () => []),
    thread: vi.fn(async (id: string) => {
      const thread = useApp.getState().threads.find((thread) => thread.id === id)
      if (!thread) throw new ApiError("Gone", 404)
      return { thread, status: { running: thread.running } }
    }),
    runSchedule: vi.fn(),
    markScheduleRunRead: fake.marked,
    patchSchedule: vi.fn(async (id: string, patch: Partial<Schedule>) => {
      const updated = { ...fake.rows.find((row) => row.id === id)!, ...patch }
      fake.rows = fake.rows.map((row) => row.id === id ? updated : row)
      return updated
    }),
    deleteSchedule: vi.fn(async (id: string) => {
      fake.rows = fake.rows.map((row) => row.id === id ? { ...row, status: "cancelled" } : row)
    }),
  } }
})

const actualOpenThread = useApp.getState().openThread
const openThread = vi.fn(async (id: string) => {
  useApp.getState().closeScheduleInbox()
  useApp.setState({ activeId: id })
})

function wait(partial: Partial<Schedule> = {}): Schedule {
  return {
    id: "sch_1", title: "Periodic check", prompt: "Inspect the current state.",
    kind: "standalone", thread_id: "", origin_thread_id: "", project_id: "",
    provider_id: "", model: "", delay_s: 0, every_s: 60, cron: "", max_runs: 0,
    status: "active", next_run_at: "2099-11-30T16:10:00Z", run_count: 0,
    created_by: "human", created_at: "", updated_at: "", ...partial,
  }
}

function run(id: string, thread_id: string, partial: Partial<ScheduleRun> = {}): ScheduleRun {
  return {
    id, schedule_id: "sch_1", thread_id, turn_id: id, status: "findings",
    summary: "", unread: true, created_at: "", updated_at: "", ...partial,
  }
}

function renderPage(schedules: Schedule[] = [wait()], loaded = true) {
  fake.rows = schedules
  useApp.setState({ schedules, scheduleListStatus: loaded ? "ready" : "loading" })
  return render(<><h1 id="schedule-page-title">Scheduled</h1><ErrorBanner /><SchedulePage /></>)
}

function openActions(name = "Periodic check") {
  const button = screen.getByRole("button", { name: `Actions for ${name}` })
  fireEvent.keyDown(button, { key: "ArrowDown" })
}

function chooseAction(action: string, name?: string) {
  openActions(name)
  fireEvent.click(screen.getByRole("menuitem", { name: action }))
}

beforeEach(() => {
  vi.clearAllMocks()
  fake.runs = []
  setDeskDest("chats")
  setDeskDest("scheduled")
  useApp.setState({
    locale: "en", scheduleInboxOpen: true, threads: [], activeId: undefined,
    meta: undefined, error: undefined, status: { running: false },
    openThread,
  })
  return () => useApp.setState({ openThread: actualOpenThread })
})

describe("Scheduled task table", () => {
  it("orders the visible tasks and shows separate plan, next run and enabled columns", () => {
    useApp.setState({ meta: { timezone: "Asia/Shanghai" } as Meta })
    renderPage([
      wait({ id: "done", title: "Finished", status: "done" }),
      wait({ id: "cancelled", title: "Deleted", status: "cancelled" }),
      wait({ id: "paused", title: "Parked", status: "paused", next_run_at: "2099-12-02T17:00:00Z" }),
      wait({ cron: "10 0 * * *", every_s: 0 }),
    ])
    expect(screen.getByRole("table", { name: "Scheduled" })).toBeVisible()
    const rows = screen.getAllByTestId("schedule-row")
    expect(rows.map((row) => row.dataset.scheduleId)).toEqual(["sch_1", "paused", "done"])
    expect(within(rows[0]).getByTestId("schedule-plan")).toHaveTextContent("Daily 00:10")
    expect(within(rows[0]).getByTestId("schedule-next-run")).toHaveTextContent("Dec 1 00:10")
    expect(within(rows[0]).getByRole("switch")).toBeChecked()
    expect(within(rows[1]).getByRole("switch")).not.toBeChecked()
    expect(within(rows[2]).getByRole("switch")).toBeDisabled()
    expect(screen.getByRole("button", { name: "Periodic check" })).toHaveAttribute("title", "Periodic check")
    expect(api.schedule).not.toHaveBeenCalled()
  })

  it("shows loading while the first list request is pending and only then shows the empty state", async () => {
    let finish!: (result: Awaited<ReturnType<typeof api.schedules>>) => void
    vi.mocked(api.schedules).mockImplementationOnce(() => new Promise((resolve) => { finish = resolve }))
    renderPage([], false)
    const loading = useApp.getState().refreshSchedules()
    expect(screen.getByRole("status")).toHaveTextContent("Loading scheduled tasks…")
    expect(screen.queryByText("No scheduled tasks yet.")).toBeNull()
    await act(async () => {
      finish({ schedules: [], unread: 0 })
      await loading
    })
    expect(screen.getByText("No scheduled tasks yet.")).toBeVisible()
  })

  it("keeps Scheduled open when Escape cancels an inline rename or another control handles it", () => {
    renderPage()
    const onCancel = vi.fn()
    render(<input aria-label="Rename conversation" onKeyDown={onCancel} />)
    const input = screen.getByRole("textbox", { name: "Rename conversation" })
    input.focus()
    fireEvent.keyDown(input, { key: "Escape" })
    expect(onCancel).toHaveBeenCalledOnce()
    expect(useApp.getState().scheduleInboxOpen).toBe(true)

    render(<button onKeyDown={(event) => event.preventDefault()}>Dismiss popover</button>)
    fireEvent.keyDown(screen.getByRole("button", { name: "Dismiss popover" }), { key: "Escape" })
    expect(useApp.getState().scheduleInboxOpen).toBe(true)
    fireEvent.keyDown(screen.getByTestId("schedule-table-scroll"), { key: "Escape" })
    expect(useApp.getState().scheduleInboxOpen).toBe(false)
  })

  it("shows empty copy without a duplicate create button and lets the dialog handle the first Escape", () => {
    renderPage([])
    expect(screen.getByText("No scheduled tasks yet.")).toBeVisible()
    expect(screen.queryByRole("button", { name: "New task" })).toBeNull()
    act(() => useScheduleInboxUI.getState().openCreate())
    const dialog = screen.getByRole("dialog", { name: "New scheduled task" })
    expect(within(dialog).getByLabelText("Task")).toHaveFocus()
    expect(within(dialog).getByLabelText("Time")).toHaveValue("09:00")
    fireEvent.keyDown(dialog, { key: "Escape" })
    expect(dialog).not.toBeInTheDocument()
    expect(useApp.getState().scheduleInboxOpen).toBe(true)
    fireEvent.keyDown(window, { key: "Escape" })
    expect(useApp.getState().scheduleInboxOpen).toBe(false)
  })

  it("shows an unrun-task notice after checking detail without running or opening a thread", async () => {
    renderPage()
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    expect(await screen.findByRole("status")).toHaveTextContent("This task has not run yet and has no conversation.")
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith("sch_1")
    expect(api.runSchedule).not.toHaveBeenCalled()
    expect(openThread).not.toHaveBeenCalled()
  })

  it.each([
    [{ target_thread_id: " projected " }, "projected"],
    [{ kind: "thread", thread_id: " bound " }, "bound"],
  ])("opens a known destination from the fresh detail for %j", async (fields, id) => {
    useApp.setState({ threads: [{ id, archived: false } as Thread] })
    renderPage([wait(fields)])
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledWith(id))
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith("sch_1")
  })

  it("opens a first automatic result that the list has not seen and coalesces double clicks", async () => {
    renderPage()
    const fire = run("first", "fresh")
    useApp.setState({ threads: [{ id: "fresh", archived: false } as Thread] })
    let reply!: (result: Awaited<ReturnType<typeof api.schedule>>) => void
    vi.mocked(api.schedule).mockImplementationOnce(() => new Promise((resolve) => { reply = resolve }))
    const title = screen.getByRole("button", { name: "Periodic check" })
    fireEvent.click(title)
    fireEvent.click(title)
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith("sch_1")
    await act(async () => reply({ schedule: wait({ run_count: 1 }), runs: [fire] }))
    expect(openThread).toHaveBeenCalledExactlyOnceWith("fresh")
    expect(fake.marked).toHaveBeenCalledExactlyOnceWith("first")
  })

  it("uses a concurrently retargeted binding even before its first run", async () => {
    renderPage([wait({ kind: "thread", thread_id: "previous" })])
    fake.rows = [wait({ kind: "thread", thread_id: "current" })]
    useApp.setState({ threads: [{ id: "previous" }, { id: "current" }] as Thread[] })
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("current"))
  })

  it.each([
    [true, "findings", "unread"],
    [false, "findings", "recent"],
    [false, "quiet", "quiet-new"],
  ])("ranks surviving historical threads for unread=%s and recent=%s", async (unread, recentStatus, expected) => {
    fake.runs = [
      run("01", "quiet-old", { status: "quiet", unread: false }),
      run("02", "unread", { status: "error", unread }),
      run("03", "recent", { status: recentStatus, unread: false }),
      run("04", "quiet-new", { status: "quiet", unread: false }),
      run("05", "archived", { status: "findings" }),
    ].filter((item) => recentStatus !== "quiet" || item.thread_id !== "unread")
    useApp.setState({ threads: ["quiet-old", "unread", "recent", "quiet-new", "archived"]
      .map((id) => ({ id, archived: id === "archived" } as Thread)) })
    renderPage([wait({ run_count: fake.runs.length })])
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith(expected))
    expect(fake.marked.mock.calls).toEqual(unread ? [["02"]] : [])
  })

  it("falls back to a verified bound conversation when the detail request is unavailable", async () => {
    renderPage([wait({ kind: "thread", thread_id: "bound", run_count: 1 })])
    useApp.setState({ threads: [{ id: "bound", archived: false } as Thread] })
    vi.mocked(api.schedule).mockRejectedValueOnce(new Error("Unable to load this task"))
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("bound"))
  })

  it.each(["deleted", "archived"])("rejects a stale %s target and uses a surviving manual quiet conversation", async (status) => {
    const stale = { id: "stale", archived: false } as Thread
    useApp.setState({ threads: [stale, { id: "quiet", archived: false } as Thread] })
    if (status === "deleted") vi.mocked(api.thread).mockRejectedValueOnce(new ApiError("Gone", 404))
    else vi.mocked(api.thread).mockResolvedValueOnce({ thread: { ...stale, archived: true }, status: { running: false } })
    fake.runs = [run("removed", "stale"), run("quiet-run", "quiet", { status: "quiet", unread: false })]
    renderPage([wait({ target_thread_id: "stale", run_count: 2 })])
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("quiet"))
    expect(api.thread).toHaveBeenNthCalledWith(1, "stale")
    expect(api.thread).toHaveBeenNthCalledWith(2, "quiet")
    expect(fake.marked).not.toHaveBeenCalled()
  })

  it.each([undefined, "result"])("acknowledges only unread runs for the opened conversation (target %s)", async (target_thread_id) => {
    fake.runs = [
      run("archived", "archived"),
      run("missing", "missing", { status: "error" }),
      run("live", "result", { status: "running" }),
      run("read", "result", { unread: false }),
      run("earlier-result", "result"),
      run("other-result", "different"),
    ]
    useApp.setState({ threads: [{ id: "archived", archived: true } as Thread, { id: "result", archived: false } as Thread] })
    renderPage([wait({ target_thread_id, run_count: fake.runs.length })])
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("result"))
    expect(fake.marked.mock.calls).toEqual([["earlier-result"]])
  })

  it("bounds historical lookup without probing hundreds of archived quiet runs", async () => {
    fake.runs = Array.from({ length: 500 }, (_, i) =>
      run(`quiet_${i}`, `th_quiet_${i}`, { status: "quiet", unread: false }),
    )
    renderPage([wait({ run_count: 500 })])
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    expect(await screen.findByRole("status")).toHaveTextContent("No conversation is available for this task.")
    expect(api.thread).not.toHaveBeenCalled()
    expect(openThread).not.toHaveBeenCalled()
  })

  it("prioritizes a fresh uncataloged unread result ahead of an older cached quiet conversation", async () => {
    useApp.setState({ threads: [{ id: "old-quiet", archived: false } as Thread] })
    vi.mocked(api.thread).mockImplementation(async (id: string) => ({
      thread: { id, archived: false } as Thread,
      status: { running: false },
    }))
    fake.runs = [
      run("quiet-old", "old-quiet", { status: "quiet", unread: false }),
      run("unread-new", "fresh-unread", { status: "findings", unread: true }),
    ]
    renderPage([wait({ run_count: 2 })])
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("fresh-unread"))
    expect(fake.marked).toHaveBeenCalledExactlyOnceWith("unread-new")
  })

  it("shows lookup failures on the page, with no navigation", async () => {
    vi.mocked(api.schedule).mockRejectedValueOnce(new Error("Unable to load this task"))
    renderPage([wait({ run_count: 1 })])
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("Unable to load this task")
    expect(openThread).not.toHaveBeenCalled()
  })

  it("moves to the conversation from the acknowledged Run now response while the listing refresh is pending", async () => {
    let refresh!: (rows: Thread[]) => void
    vi.mocked(api.threads).mockImplementationOnce(() => new Promise((resolve) => { refresh = resolve }))
    vi.mocked(api.runSchedule).mockResolvedValueOnce({ id: "tn_a", thread_id: "th_a", status: "running" } as Turn)
    renderPage()
    chooseAction("Run now")
    await waitFor(() => expect(openThread).toHaveBeenCalledWith("th_a"))
    expect(api.runSchedule).toHaveBeenCalledOnce()
    expect(api.threads).toHaveBeenCalledOnce()
    await act(async () => refresh([]))
  })

  it("keeps an acknowledged launch locked through an older list and the post-launch refresh", async () => {
    const task = wait({ running: false })
    const other = wait({ id: "other", title: "Another task" })
    renderPage([task, other])
    let staleList!: (result: Awaited<ReturnType<typeof api.schedules>>) => void
    let threads!: (rows: Thread[]) => void
    let freshList!: (result: Awaited<ReturnType<typeof api.schedules>>) => void
    let acknowledge!: (turn: Turn) => void
    vi.mocked(api.schedules)
      .mockImplementationOnce(() => new Promise((resolve) => { staleList = resolve }))
      .mockImplementationOnce(() => new Promise((resolve) => { freshList = resolve }))
    vi.mocked(api.threads).mockImplementationOnce(() => new Promise((resolve) => { threads = resolve }))
    vi.mocked(api.runSchedule).mockImplementationOnce(() => new Promise((resolve) => { acknowledge = resolve }))
    const beforeLaunch = useApp.getState().refreshSchedules()
    chooseAction("Run now")
    fireEvent.click(screen.getByRole("button", { name: "Another task" }))
    await act(async () => acknowledge({ id: "turn", thread_id: "new", status: "running" } as Turn))
    await act(async () => {
      staleList({ schedules: [task, other], unread: 0 })
      await beforeLaunch
    })
    expect(openThread).not.toHaveBeenCalled()
    const row = within(screen.getByRole("row", { name: /Periodic check/ }))
    try {
      expect(row.getByTestId("schedule-next-run")).toHaveTextContent("Running")
      expect(row.getByRole("switch")).toBeDisabled()
      fireEvent.click(row.getByRole("switch"))
      openActions()
      expect(screen.getByRole("menuitem", { name: "Run now" })).toHaveAttribute("aria-disabled", "true")
      fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" })
      expect(api.patchSchedule).not.toHaveBeenCalled()
    } finally {
      await act(async () => threads([]))
      await act(async () => freshList({ schedules: [task, other], unread: 0 }))
    }
    expect(row.getByRole("switch")).toBeEnabled()
  })

  it("holds a legacy launch until its exact run is terminal, including after a detail failure", async () => {
    renderPage()
    const starting = run("launched", "result", { turn_id: "new-turn", status: "running", unread: false })
    fake.runs = [run("older", "result", { turn_id: "old-turn" }), starting]
    vi.mocked(api.runSchedule).mockResolvedValueOnce({ id: "new-turn", thread_id: "result", status: "running" } as Turn)

    await act(async () => { await useApp.getState().runScheduleNow("sch_1") })
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith("sch_1")
    expect(screen.getByTestId("schedule-next-run")).toHaveTextContent("Running")

    vi.mocked(api.schedule).mockRejectedValueOnce(new Error("Detail temporarily unavailable"))
    await act(async () => useApp.getState().refreshSchedules())
    expect(screen.getByRole("switch")).toBeDisabled()
    expect(screen.queryByRole("alert")).toBeNull()

    fake.runs = [fake.runs[0], { ...starting, status: "findings" }]
    await act(async () => useApp.getState().refreshSchedules())
    expect(screen.getByRole("switch")).toBeEnabled()
    expect(screen.getByTestId("schedule-next-run")).not.toHaveTextContent("Running")
  })

  it.each([
    { running: false, target_thread_id: "current", project_id: "selected" },
    { target_thread_id: "current", project_id: "selected" },
    { kind: "thread", thread_id: "current", project_id: "selected" },
    { project_id: "selected" },
  ])("leaves a retargeted idle task enabled when an older result is running (%j)", (fields) => {
    renderPage([wait(fields)])
    act(() => useApp.setState({ threads: [
      { id: "historical", running: true, project_id: "old", schedule_source: { schedule_id: "sch_1" } } as Thread,
      { id: "current", running: false, project_id: "selected" } as Thread,
    ] }))
    expect(screen.getByRole("switch")).toBeEnabled()
    expect(screen.getByTestId("schedule-next-run")).not.toHaveTextContent("Running")
    openActions()
    expect(screen.getByRole("menuitem", { name: "Run now" })).not.toHaveAttribute("aria-disabled")
  })

  it("does not reopen a conversation after the reader leaves during Run now", async () => {
    let acknowledge!: (turn: Turn) => void
    vi.mocked(api.runSchedule).mockImplementationOnce(() => new Promise((resolve) => { acknowledge = resolve }))
    renderPage()
    chooseAction("Run now")
    expect(screen.getByRole("switch")).toBeDisabled()
    fireEvent.keyDown(window, { key: "Escape" })
    expect(useApp.getState().scheduleInboxOpen).toBe(false)
    await act(async () => acknowledge({ thread_id: "th_late", status: "running" } as Turn))
    expect(openThread).not.toHaveBeenCalled()
  })

  it("pauses a row once, disables Run now, then re-enables the row", async () => {
    renderPage()
    const toggle = screen.getByRole("switch")
    fireEvent.click(toggle)
    fireEvent.click(toggle)
    await waitFor(() => expect(toggle).not.toBeChecked())
    expect(api.patchSchedule).toHaveBeenCalledExactlyOnceWith("sch_1", { status: "paused" })
    expect(screen.getByTestId("schedule-next-run")).toHaveTextContent("Paused")
    openActions()
    expect(screen.getByRole("menuitem", { name: "Run now" })).toHaveAttribute("aria-disabled", "true")
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" })
    expect(useApp.getState().scheduleInboxOpen).toBe(true)
    fireEvent.click(toggle)
    await waitFor(() => expect(toggle).toBeChecked())
    openActions()
    expect(screen.getByRole("menuitem", { name: "Run now" })).not.toHaveAttribute("aria-disabled")
  })

  it.each([
    [{ running: true }, undefined],
    [{}, { startup: "restoring" } as Meta],
  ] as const)("blocks run and pause while unavailable (%j)", (partial, meta) => {
    useApp.setState({ meta })
    renderPage([wait(partial)])
    expect(screen.getByRole("switch")).toBeDisabled()
    openActions()
    expect(screen.getByRole("menuitem", { name: "Run now" })).toHaveAttribute("aria-disabled", "true")
  })

  it.each([
    [{ running: true, status: "done" }, [], false],
    [{ target_thread_id: "th_live" }, [{ id: "th_live", running: true } as Thread], true],
    [{ kind: "thread", thread_id: "th_live" }, [{ id: "th_live", running: true } as Thread], true],
    [{}, [{ id: "th_live", running: true, schedule_source: { schedule_id: "sch_1" } } as Thread], true],
  ] as const)("shows Running and disables Run now and the switch when a schedule run is active (%j)", async (fields, threads, needsRun) => {
    if (needsRun) fake.runs = [run("live", "th_live", { status: "running", unread: false })]
    renderPage([wait(fields)])
    act(() => useApp.setState({ threads: [...threads] }))
    await waitFor(() => expect(screen.getByTestId("schedule-next-run")).toHaveTextContent("Running"))
    expect(screen.getByRole("switch")).toBeDisabled()
    openActions()
    expect(screen.getByRole("menuitem", { name: "Run now" })).toHaveAttribute("aria-disabled", "true")
  })

  it.each([
    ["active bound thread", { kind: "thread", thread_id: "bound", status: "active" }, [{ id: "bound", running: true } as Thread], true, true],
    ["paused bound thread", { kind: "thread", thread_id: "bound", status: "paused" }, [{ id: "bound", running: true } as Thread], true, true],
    ["done bound thread", { kind: "thread", thread_id: "bound", status: "done" }, [{ id: "bound", running: true } as Thread], false, true],
    ["paused standalone result thread", { status: "paused", target_thread_id: "res" }, [{ id: "res", running: true, schedule_source: { schedule_id: "sch_1" } } as Thread], true, true],
    ["done standalone result thread", { status: "done" }, [{ id: "res", running: true, schedule_source: { schedule_id: "sch_1" } } as Thread], false, true],
    ["active legacy standalone result thread", { status: "active" }, [{ id: "res", running: true, schedule_source: { schedule_id: "sch_1" } } as Thread], true, false],
  ] as const)("does not mistake ordinary human chat for a running schedule (%s)", async (_label, fields, threads, switchEnabled, runDisabled) => {
    fake.runs = [run("prior", threads[0].id, { status: "findings", unread: false })]
    renderPage([wait(fields)])
    act(() => useApp.setState({ threads: [...threads] }))
    await waitFor(() => expect(api.schedule).toHaveBeenCalledWith("sch_1"))
    expect(screen.getByTestId("schedule-next-run")).not.toHaveTextContent("Running")
    if (switchEnabled) expect(screen.getByRole("switch")).toBeEnabled()
    else expect(screen.getByRole("switch")).toBeDisabled()
    openActions()
    if (runDisabled) {
      expect(screen.getByRole("menuitem", { name: "Run now" })).toHaveAttribute("aria-disabled", "true")
    } else {
      expect(screen.getByRole("menuitem", { name: "Run now" })).not.toHaveAttribute("aria-disabled")
    }
  })

  it("opens an edit form from the menu and saves only changed fields", async () => {
    renderPage()
    chooseAction("Edit task")
    expect(screen.getByLabelText("Task")).toHaveValue("Inspect the current state.")
    expect(screen.getByLabelText("Interval")).toHaveValue(1)
    fireEvent.change(screen.getByLabelText("Task"), { target: { value: "Review the current state." } })
    fireEvent.change(screen.getByLabelText("Interval"), { target: { value: "2" } })
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(api.patchSchedule).toHaveBeenCalledExactlyOnceWith("sch_1", { prompt: "Review the current state.", every_s: 120 })
    expect(screen.getByRole("button", { name: "Periodic check" })).toBeVisible()
    expect(screen.getByTestId("schedule-plan")).toHaveTextContent("Every 2 minutes")
  })

  it("keeps the confirmed pause when refresh fails and an older listing returns active", async () => {
    const active = wait()
    renderPage([active])
    let respond!: (result: Awaited<ReturnType<typeof api.schedules>>) => void
    vi.mocked(api.schedules)
      .mockImplementationOnce(() => new Promise((resolve) => { respond = resolve }))
      .mockRejectedValueOnce(new Error("Unable to refresh tasks"))
    const stale = useApp.getState().refreshSchedules()

    fireEvent.click(screen.getByRole("switch"))
    expect(await screen.findByRole("alert")).toHaveTextContent("Unable to refresh tasks")
    await act(async () => {
      respond({ schedules: [active], unread: 0 })
      await stale
    })
    expect(screen.getByRole("switch")).not.toBeChecked()
    expect(screen.getByTestId("schedule-next-run")).toHaveTextContent("Paused")
    openActions()
    expect(screen.getByRole("menuitem", { name: "Run now" })).toHaveAttribute("aria-disabled", "true")
  })

  it("keeps the row when it completes while the delete confirmation is open", async () => {
    renderPage([wait({ every_s: 0, delay_s: 60 })])
    chooseAction("Delete task")
    fake.rows = [wait({ every_s: 0, delay_s: 60, status: "done", run_count: 1 })]
    vi.mocked(api.deleteSchedule).mockResolvedValueOnce(undefined)
    vi.mocked(api.schedules).mockRejectedValueOnce(new Error("Unable to refresh tasks"))
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete task" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("This engine did not remove the completed task.")
    expect(screen.getByTestId("schedule-row")).toBeVisible()
    expect(screen.getByTestId("schedule-next-run")).toHaveTextContent("Done")
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith("sch_1")
    // Consume the unused list failure when the detail verification is sufficient.
    await act(async () => useApp.getState().refreshSchedules())
  })

  it("keeps the row and surfaces the error when deletion cannot be verified", async () => {
    renderPage()
    chooseAction("Delete task")
    vi.mocked(api.schedule).mockRejectedValueOnce(new Error("Unable to verify deletion"))
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete task" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("Unable to verify deletion")
    expect(screen.getByTestId("schedule-row")).toBeVisible()
  })

  it("removes a deleted task when its detail endpoint returns 404", async () => {
    renderPage()
    chooseAction("Delete task")
    vi.mocked(api.schedule).mockRejectedValueOnce(new ApiError("Gone", 404))
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete task" }))
    await waitFor(() => expect(screen.queryByTestId("schedule-row")).toBeNull())
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith("sch_1")
  })

  it("keeps completed tasks visible when a legacy engine acknowledges deletion without applying it", async () => {
    vi.mocked(api.deleteSchedule).mockResolvedValueOnce(undefined)
    renderPage([wait({ status: "done" })])
    chooseAction("Delete task")
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete task" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("This engine did not remove the completed task.")
    expect(screen.getByTestId("schedule-row")).toBeVisible()
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith("sch_1")
  })

  it.each(["cancelled", "removed"])("hides a %s completed task while keeping the conversation, history and files", async (result) => {
    const threads = [{ id: "th_result", title: "Review results" } as Thread]
    const transcript = { ...emptyTranscript(), turns: [{ id: "turn", agentIds: [], userText: "", status: "done" as const, final: "Review finished." }] }
    const files = [{ path: "report.txt", name: "report.txt", size: 27, dir: false, modified: "" }]
    const runs = [run("saved", "th_result")]
    const before = structuredClone({ threads, transcript, files, runs })
    fake.runs = runs
    renderPage([wait({ status: "done", target_thread_id: "th_result", run_count: 1 })])
    useApp.setState({ activeId: "th_result", threads, transcript, files })
    if (result === "removed") {
      vi.mocked(api.deleteSchedule).mockImplementationOnce(async () => { fake.rows = [] })
      vi.mocked(api.schedule).mockRejectedValueOnce(new ApiError("Gone", 404))
    }
    chooseAction("Delete task")
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete task" }))
    await waitFor(() => expect(screen.queryByTestId("schedule-row")).toBeNull())
    expect(api.deleteSchedule).toHaveBeenCalledExactlyOnceWith("sch_1")
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith("sch_1")
    await act(async () => useApp.getState().refreshSchedules())
    expect(screen.queryByTestId("schedule-row")).toBeNull()
    expect(useApp.getState()).toMatchObject({
      activeId: "th_result", threads: before.threads, transcript: before.transcript, files: before.files,
    })
    expect(fake.runs).toEqual(before.runs)
  })

  it("disables deletion for completed conversation waits so history cleanup cannot revoke wait permission", () => {
    renderPage([wait({ kind: "thread", thread_id: "th_bound", status: "done" })])
    openActions()
    const item = screen.getByRole("menuitem", { name: "Delete task" })
    expect(item).toHaveAttribute("aria-disabled", "true")
    expect(item).toHaveAttribute("title", expect.stringMatching(/revokes wait permission/i))
    fireEvent.click(item)
    expect(screen.queryByRole("dialog")).toBeNull()
    expect(api.deleteSchedule).not.toHaveBeenCalled()
  })

  it("explains wake-permission revocation before deleting a live conversation wait", async () => {
    renderPage([wait({ kind: "thread", thread_id: "th_bound", status: "active" })])
    chooseAction("Delete task")
    const dialog = within(screen.getByRole("dialog"))
    expect(dialog.getByText(/prevents the manager from scheduling another wait there/i)).toBeVisible()
    fireEvent.click(dialog.getByRole("button", { name: "Delete task" }))
    await waitFor(() => expect(screen.queryByTestId("schedule-row")).toBeNull())
    expect(api.deleteSchedule).toHaveBeenCalledExactlyOnceWith("sch_1")
  })

  it("requires confirmation before hiding the deleted row across refresh", async () => {
    renderPage()
    chooseAction("Delete task")
    let dialog = within(screen.getByRole("dialog"))
    expect(dialog.getByText(/historical results, and files are kept/)).toBeVisible()
    fireEvent.click(dialog.getByRole("button", { name: "Cancel" }))
    expect(api.deleteSchedule).not.toHaveBeenCalled()
    chooseAction("Delete task")
    dialog = within(screen.getByRole("dialog"))
    fireEvent.click(dialog.getByRole("button", { name: "Delete task" }))
    await waitFor(() => expect(screen.queryByTestId("schedule-row")).toBeNull())
    expect(api.deleteSchedule).toHaveBeenCalledExactlyOnceWith("sch_1")
    await act(async () => useApp.getState().refreshSchedules())
    expect(screen.getByText("No scheduled tasks yet.")).toBeVisible()
  })
})
