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
  useApp.setState({ activeId: id, loaded: true, error: undefined })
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

  it("opens unread findings in a previous conversation after retargeting, then opens the new target", async () => {
    useApp.setState({ threads: [{ id: "old", archived: false } as Thread, { id: "current", archived: false } as Thread] })
    fake.runs = [run("unread-old", "old", { status: "findings", unread: true })]
    fake.marked.mockImplementationOnce(async (rid: string) => {
      fake.runs = fake.runs.map((item) => item.id === rid ? { ...item, unread: false } : item)
    })
    renderPage([wait({ kind: "thread", thread_id: "current", target_thread_id: "current", run_count: 1 })])

    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("old"))
    expect(fake.marked).toHaveBeenCalledExactlyOnceWith("unread-old")

    openThread.mockClear()
    act(() => useApp.setState({ scheduleInboxOpen: true }))
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("current"))
  })

  it("waits for openThread to load and skips read receipts when navigation moves away or fails", async () => {
    useApp.setState({ threads: [{ id: "res", archived: false } as Thread] })
    fake.runs = [run("unread-1", "res", { status: "findings", unread: true })]

    // Case 1: user switches to another conversation before openThread settles.
    let finishOpen!: () => void
    openThread.mockImplementationOnce(() => new Promise<void>((resolve) => { finishOpen = resolve }))
    renderPage([wait({ target_thread_id: "res", run_count: 1 })])
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("res"))
    expect(fake.marked).not.toHaveBeenCalled()
    act(() => useApp.setState({ activeId: "other", scheduleInboxOpen: false, loaded: true }))
    await act(async () => finishOpen())
    expect(fake.marked).not.toHaveBeenCalled()

    // Case 2: openThread finishes with a load failure (loaded=false / error set).
    openThread.mockClear()
    openThread.mockImplementationOnce(async (id: string) => {
      useApp.getState().closeScheduleInbox()
      useApp.setState({ activeId: id, loaded: false, error: "Could not load conversation" })
    })
    act(() => useApp.setState({ scheduleInboxOpen: true, error: undefined }))
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("res"))
    expect(fake.marked).not.toHaveBeenCalled()

    // Case 3: openThread falls back to SSE replay and marks read once loaded flips true.
    openThread.mockClear()
    openThread.mockImplementationOnce(async (id: string) => {
      useApp.getState().closeScheduleInbox()
      useApp.setState({ activeId: id, loaded: false, error: undefined })
    })
    act(() => useApp.setState({ scheduleInboxOpen: true, error: undefined }))
    fireEvent.click(screen.getByRole("button", { name: "Periodic check" }))
    await waitFor(() => expect(openThread).toHaveBeenCalledExactlyOnceWith("res"))
    expect(fake.marked).not.toHaveBeenCalled()
    act(() => useApp.setState({ loaded: true }))
    await waitFor(() => expect(fake.marked).toHaveBeenCalledExactlyOnceWith("unread-1"))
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

  it("releases a manual launch lock once a newer list reports the schedule idle", async () => {
    const running = wait({ running: true })
    const idle = wait({ running: false })
    renderPage([idle])
    vi.mocked(api.runSchedule).mockResolvedValueOnce({ id: "new-turn", thread_id: "result", status: "running" } as Turn)
    vi.mocked(api.schedules).mockResolvedValueOnce({ schedules: [running], unread: 0 })

    await act(async () => { await useApp.getState().runScheduleNow("sch_1") })
    expect(screen.getByTestId("schedule-next-run")).toHaveTextContent("Running")
    expect(screen.getByRole("switch")).toBeDisabled()

    vi.mocked(api.schedules).mockResolvedValueOnce({ schedules: [idle], unread: 0 })
    await act(async () => useApp.getState().refreshSchedules())
    expect(screen.getByRole("switch")).toBeEnabled()
    expect(screen.getByTestId("schedule-next-run")).not.toHaveTextContent("Running")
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
    [{ running: true, status: "done" }, undefined],
    [{}, { startup: "restoring" } as Meta],
  ] as const)("blocks run and pause while unavailable (%j)", (partial, meta) => {
    useApp.setState({ meta })
    renderPage([wait(partial)])
    if ("running" in partial && partial.running) expect(screen.getByTestId("schedule-next-run")).toHaveTextContent("Running")
    expect(screen.getByRole("switch")).toBeDisabled()
    openActions()
    expect(screen.getByRole("menuitem", { name: "Run now" })).toHaveAttribute("aria-disabled", "true")
  })

  it("trusts server running projection rather than guessing from unrelated running threads", () => {
    renderPage([wait({ status: "paused", target_thread_id: "th_res" })])
    act(() => useApp.setState({ threads: [{ id: "th_res", running: true } as Thread] }))
    expect(screen.getByTestId("schedule-next-run")).toHaveTextContent("Paused")
    expect(screen.getByRole("switch")).toBeEnabled()
    expect(api.schedule).not.toHaveBeenCalled()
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

  it("surfaces conflict and refreshes when the server reports the task changed before deletion", async () => {
    renderPage([wait({ kind: "standalone" })])
    chooseAction("Delete task")
    fake.rows = [wait({ kind: "thread", thread_id: "th_retargeted" })]
    vi.mocked(api.deleteSchedule).mockRejectedValueOnce(new ApiError("schedule changed", 409, "schedule_changed"))
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete task" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("This task changed before deletion. Review it and try again.")
    expect(screen.getByTestId("schedule-row")).toBeVisible()
    expect(api.deleteSchedule).toHaveBeenCalledExactlyOnceWith("sch_1", { kind: "standalone", thread_id: "", project_id: "", require_live: false })
    await waitFor(() => expect(useApp.getState().schedules[0]?.kind).toBe("thread"))
  })

  it("disables confirmation immediately if a standalone task changes project while the dialog is open", () => {
    renderPage([wait({ kind: "standalone", project_id: "proj_a" })])
    chooseAction("Delete task")
    const dialog = within(screen.getByRole("dialog"))
    expect(dialog.getByRole("button", { name: "Delete task" })).toBeEnabled()
    act(() => useApp.setState({ schedules: [wait({ kind: "standalone", project_id: "proj_b" })] }))
    expect(dialog.getByRole("button", { name: "Delete task" })).toBeDisabled()
    expect(dialog.getByText(/changed before deletion/i)).toBeVisible()
  })

  it("disables confirmation immediately if a conversation wait completes while the dialog is open", () => {
    renderPage([wait({ kind: "thread", thread_id: "th_bound", status: "active" })])
    chooseAction("Delete task")
    const dialog = within(screen.getByRole("dialog"))
    expect(dialog.getByRole("button", { name: "Delete task" })).toBeEnabled()
    act(() => useApp.setState({ schedules: [wait({ kind: "thread", thread_id: "th_bound", status: "done" })] }))
    expect(dialog.getByRole("button", { name: "Delete task" })).toBeDisabled()
    expect(dialog.getByText(/revokes wait permission/i)).toBeVisible()
  })

  it("hides a deleted completed standalone task while keeping the conversation, history and files", async () => {
    const threads = [{ id: "th_result", title: "Review results" } as Thread]
    const transcript = { ...emptyTranscript(), turns: [{ id: "turn", agentIds: [], userText: "", status: "done" as const, final: "Review finished." }] }
    const files = [{ path: "report.txt", name: "report.txt", size: 27, dir: false, modified: "" }]
    const runs = [run("saved", "th_result")]
    const before = structuredClone({ threads, transcript, files, runs })
    fake.runs = runs
    renderPage([wait({ status: "done", target_thread_id: "th_result", run_count: 1 })])
    useApp.setState({ activeId: "th_result", threads, transcript, files })
    chooseAction("Delete task")
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete task" }))
    await waitFor(() => expect(screen.queryByTestId("schedule-row")).toBeNull())
    expect(api.deleteSchedule).toHaveBeenCalledExactlyOnceWith("sch_1", { kind: "standalone", thread_id: "", project_id: "", require_live: false })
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
    expect(api.deleteSchedule).toHaveBeenCalledExactlyOnceWith("sch_1", { kind: "thread", thread_id: "th_bound", require_live: true })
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
    expect(api.deleteSchedule).toHaveBeenCalledExactlyOnceWith("sch_1", { kind: "standalone", thread_id: "", project_id: "", require_live: false })
    await act(async () => useApp.getState().refreshSchedules())
    expect(screen.getByText("No scheduled tasks yet.")).toBeVisible()
  })
})
