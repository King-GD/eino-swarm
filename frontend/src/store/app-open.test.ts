import { beforeEach, describe, expect, it, vi } from "vitest"
import { api } from "@/lib/api"
import type { SwarmEvent, Thread, ThreadStatus } from "@/lib/types"
import type { GoalVerificationProgress } from "@/lib/goal-verification-progress"
import { emptyTranscript } from "@/lib/transcript"
import { collectionDecision, stoppedCollectionEvents } from "@/test/worker-collection-events"
import { useApp } from "./app"
import { closeSettings, openSettings } from "./settings-sheet"

const fake = vi.hoisted(() => ({ subscriptions: [] as Array<{ id: string; since: number; viewing: boolean; stop: () => void; handlers: {
  onEvent: (event: SwarmEvent) => void
  onReady: (ready: { seq?: number; status?: ThreadStatus }) => void
  onGoalVerification: (progress: GoalVerificationProgress | null) => void
  onClose: (reason: string) => void
} }> }))
vi.mock("@/lib/api", async (importOriginal) => ({
  ApiError: (await importOriginal<typeof import("@/lib/api")>()).ApiError,
  api: {
    thread: vi.fn(), patchThread: vi.fn(), turns: vi.fn(), followups: vi.fn(), threadLog: vi.fn(), startTurn: vi.fn(),
    files: vi.fn(async () => ({ workspace: "", files: [] })),
    schedules: vi.fn(async () => ({ schedules: [], unread: 0 })), threads: vi.fn(async () => []),
  },
}))
vi.mock("@/lib/stream", () => ({ subscribeEvents: (id: string, handlers: typeof fake.subscriptions[number]["handlers"], since = 0, viewing = false) => {
  const stop = vi.fn(() => handlers.onClose("closed"))
  fake.subscriptions.push({ id, handlers, since, viewing, stop })
  return stop
} }))
vi.mock("./projects", () => ({ useProjects: { getState: () => ({
  restoreReview: async () => undefined, select: () => undefined, loadMemory: async () => undefined,
}) } }))
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: Error) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}
const thread = (id: string, extra: Partial<Thread> = {}): Thread => ({
  id, title: id, project_id: "", provider_id: "offline", reasoning_effort: "",
  archived: false, running: false, created_at: "", last_active_at: "", ...extra,
})
const event = (id: string, seq = 10, kind = "user_message", text = "Visible tail"): SwarmEvent => ({
  thread_id: id, turn_id: "turn-1", seq, kind, text, agent_id: "manager", created_at: "",
})
const tick = () => new Promise((resolve) => setTimeout(resolve, 0))
type Detail = Awaited<ReturnType<typeof api.thread>>

beforeEach(() => {
  vi.resetAllMocks()
  fake.subscriptions.length = 0
  vi.mocked(api.files).mockResolvedValue({ workspace: "", files: [] })
  vi.mocked(api.schedules).mockResolvedValue({ schedules: [], unread: 0 })
  vi.mocked(api.thread).mockImplementation(async (id) => ({ thread: thread(id), status: { running: false } }))
  vi.mocked(api.threads).mockImplementation(async () => useApp.getState().threads)
  vi.mocked(api.turns).mockResolvedValue([])
  vi.mocked(api.followups).mockResolvedValue([])
  vi.mocked(api.threadLog).mockImplementation(async (id) => ({ events: [event(id)], has_more: false }))
  useApp.setState({ activeId: undefined, threads: [thread("a"), thread("b")], transcript: emptyTranscript(),
    threadPins: useApp.getInitialState().threadPins,
    status: { running: false }, turns: [], followups: [], loaded: false, usage: undefined, error: undefined,
    scheduleInboxOpen: false,
  })
})

describe("opening a conversation without waiting for context replay", () => {
  it("only observes scheduled results while the current conversation is visible", async () => {
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible")
    try {
      await useApp.getState().openThread("a")
      const initial = fake.subscriptions.at(-1)!
      expect(initial).toMatchObject({ id: "a", since: 10, viewing: true })
      useApp.setState({ scheduleInboxOpen: true })
      expect(initial.stop).toHaveBeenCalledTimes(1)
      expect(fake.subscriptions.at(-1)).toMatchObject({ id: "a", since: 10, viewing: false })
      visibility.mockReturnValue("hidden")
      document.dispatchEvent(new Event("visibilitychange"))
      useApp.setState({ scheduleInboxOpen: false })
      expect(fake.subscriptions).toHaveLength(2)
      visibility.mockReturnValue("visible")
      document.dispatchEvent(new Event("visibilitychange"))
      expect(fake.subscriptions.at(-1)).toMatchObject({ id: "a", since: 10, viewing: true })

      openSettings()
      expect(fake.subscriptions.at(-1)).toMatchObject({ id: "a", since: 10, viewing: false })
      closeSettings()
      expect(fake.subscriptions.at(-1)).toMatchObject({ id: "a", since: 10, viewing: true })

      const previous = fake.subscriptions.at(-1)!
      await useApp.getState().openThread("b")
      expect(previous.stop).toHaveBeenCalledTimes(1)
      useApp.setState({ scheduleInboxOpen: true })
      expect(fake.subscriptions.slice(5).map(({ id, viewing }) => [id, viewing])).toEqual([
        ["b", true], ["b", false],
      ])
    } finally {
      closeSettings()
      visibility.mockRestore()
    }
  })

  it("accepts opened metadata while rejecting a pin snapshot from before an ABA write", async () => {
    const unpinned = thread("a", { pinned: false })
    const pinned = thread("a", { pinned: true, pinned_at: "2026-12-22T07:00:00.000Z" })
    const detail = deferred<Detail>()
    vi.mocked(api.thread).mockReturnValueOnce(detail.promise)
    vi.mocked(api.patchThread).mockResolvedValueOnce(pinned).mockResolvedValueOnce(unpinned)
    useApp.setState({ threads: [unpinned] })

    const opening = useApp.getState().openThread("a")
    expect(api.thread).toHaveBeenCalledWith("a")
    await useApp.getState().pinThread("a", true)
    await useApp.getState().pinThread("a", false)
    detail.resolve({ thread: { ...pinned, provider_id: "from-detail" }, status: { running: false } })
    await opening
    expect(useApp.getState().threads[0]).toMatchObject({
      pinned: false, pinned_at: undefined, provider_id: "from-detail",
    })
  })

  it("starts all reads together and paints the tail while other reads are pending", async () => {
    const detail = deferred<Detail>()
    const turns = deferred<Awaited<ReturnType<typeof api.turns>>>()
    const followups = deferred<Awaited<ReturnType<typeof api.followups>>>()
    vi.mocked(api.thread).mockReturnValue(detail.promise)
    vi.mocked(api.turns).mockReturnValue(turns.promise)
    vi.mocked(api.followups).mockReturnValue(followups.promise)
    const opening = useApp.getState().openThread("a")
    await tick()
    expect(api.threadLog).toHaveBeenCalledWith("a", { limit: 80, view: "messages" })
    expect(useApp.getState().loaded).toBe(true)
    expect(useApp.getState().transcript.agents.manager.blocks[0].text).toBe("Visible tail")
    expect(fake.subscriptions.at(-1)?.since).toBe(10)
    detail.resolve({ thread: thread("a", { context_chars: 3124, context_budget: 8000 }), status: { running: true } })
    await tick()
    expect(useApp.getState().threads[0].context_chars).toBe(3124)
    expect(useApp.getState().status.running).toBe(true)
    expect(useApp.getState().transcript.agents.manager.blocks[0].text).toBe("Visible tail")
    turns.resolve([])
    followups.resolve([])
    await opening
  })

  it("joins concurrent history reads and uses the scanned bounds rather than roster or work rows", async () => {
    const older = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
    vi.mocked(api.threadLog).mockResolvedValueOnce({
      events: [event("a", 40, "agent_message", "Current answer")],
      roster: [{ ...event("a", 8, "spawned", "Worker"), agent_id: "worker" }],
      before: 30, seq: 44, has_more: true,
    }).mockReturnValueOnce(older.promise)
    await useApp.getState().openThread("a")
    expect(fake.subscriptions.at(-1)?.since).toBe(44)

    const scroll = useApp.getState().loadOlder()
    const intersect = useApp.getState().loadOlder()
    expect(api.threadLog).toHaveBeenCalledTimes(2)
    expect(api.threadLog).toHaveBeenLastCalledWith("a", { before: 30, limit: 80, view: "messages" })
    older.resolve({
      events: [event("a", 15, "user_message", "Earlier prompt")], before: 15, seq: 29, has_more: false,
      history_work: [{
        from: 16, through: 29, agent_ids: ["manager"], turn_id: "turn-1",
        created_at: "2026-01-01T00:00:00Z", tools: 6, thinking: true,
      }],
    })
    await Promise.all([scroll, intersect])
    expect(api.threadLog).toHaveBeenCalledTimes(2)
    expect(useApp.getState().transcript.agents.manager.blocks.map((block) => block.kind))
      .toEqual(["user", "history_work", "answer"])
  })

  it("keeps newer SSE terminal and title when opening detail lands late", async () => {
    const detail = deferred<Detail>()
    vi.mocked(api.thread).mockReturnValue(detail.promise)
    const opening = useApp.getState().openThread("a")
    await tick()
    expect(fake.subscriptions).toHaveLength(1)
    fake.subscriptions[0].handlers.onReady({ status: { running: true, turn_id: "turn-1" } })
    fake.subscriptions[0].handlers.onEvent(event("a", 11, "title", "Live title"))
    fake.subscriptions[0].handlers.onEvent(event("a", 12, "done", "Final result"))
    const transcript = useApp.getState().transcript
    detail.resolve({ thread: thread("a", { context_chars: 123 }), status: { running: true, turn_id: "old-turn" } })
    await opening
    expect(useApp.getState().status).toMatchObject({ running: false, turn_id: "turn-1" })
    expect(useApp.getState().threads.find((t) => t.id === "a")?.title).toBe("Live title")
    expect(useApp.getState().transcript).toBe(transcript)
  })

  it("does not restore an opening snapshot's wait after a live Stop decision", async () => {
    const detail = deferred<Detail>()
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.thread).mockReturnValue(detail.promise)
    vi.mocked(api.threadLog).mockResolvedValue({ events: events.slice(0, 5), has_more: false })
    const opening = useApp.getState().openThread("a")
    await tick()
    // The tail and its live subscription are ready before the stale detail.
    // Do not send onReady: that separate status witness would hide this race.
    fake.subscriptions.at(-1)!.handlers.onEvent(events[5])
    detail.resolve({ thread: thread("a"), status: { running: false, turn_id: "turn", awaiting_continue: true } })
    await opening
    expect(useApp.getState().status.running).toBe(false)
    expect(useApp.getState().status.awaiting_continue).not.toBe(true)
    expect(useApp.getState().transcript.agents.manager.blocks.find((block) => block.confirm)?.confirm).toMatchObject({ pending: false, continued: false })
  })

  it.each([
    { name: "a different wait", text: '{"wait_id":"other-wait"}', declined: false },
    { name: "a different turn", turn_id: "another-turn", text: collectionDecision, declined: false },
    { name: "a worker actor", agent_id: "worker-1", text: collectionDecision, declined: false },
    { name: "malformed metadata", text: "{", declined: false },
    { name: "the current wait", text: collectionDecision, declined: true },
  ])("preserves the opening detail's running state after a decline for $name", async ({ name: _name, declined, ...extra }) => {
    const detail = deferred<Detail>()
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.thread).mockReturnValue(detail.promise)
    vi.mocked(api.threadLog).mockResolvedValue({ events: events.slice(0, 5), has_more: false })
    const opening = useApp.getState().openThread("a")
    await tick()
    fake.subscriptions.at(-1)!.handlers.onEvent({ ...events[5], ...extra })
    detail.resolve({ thread: thread("a"), status: { running: true, turn_id: "turn", awaiting_continue: true, started_at: "2026-01-01T00:00:00Z" } })
    await opening
    expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "turn", awaiting_continue: !declined, started_at: "2026-01-01T00:00:00Z" })
    expect(useApp.getState().transcript.running).toBe(true)
    expect(useApp.getState().threads.find((thread) => thread.id === "a")?.running).toBe(true)
    expect(useApp.getState().transcript.agents.manager.blocks.find((block) => block.confirm)?.confirm?.pending).toBe(!declined)
  })

  it.each([13, 14])("does not restore a declined wait from a late ready snapshot at seq %s", async (seq) => {
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.threadLog).mockResolvedValue({ events: events.slice(0, 5), has_more: false })
    await useApp.getState().openThread("a")
    const handlers = fake.subscriptions.at(-1)!.handlers
    handlers.onEvent(events[5])
    handlers.onReady({ seq, status: { running: true, turn_id: "turn", awaiting_continue: true, workers: 1 } })
    expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "turn", awaiting_continue: false, workers: 1 })
    expect(useApp.getState().transcript.running).toBe(true)
    expect(useApp.getState().transcript.agents.manager.blocks.find((block) => block.confirm)?.confirm?.pending).toBe(false)
  })

  it.each([15, undefined])("keeps a later or unknown ready watermark authoritative: %s", async (seq) => {
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.threadLog).mockResolvedValue({ events: events.slice(0, 5), has_more: false })
    await useApp.getState().openThread("a")
    const handlers = fake.subscriptions.at(-1)!.handlers
    handlers.onEvent(events[5])
    handlers.onReady({ seq, status: { running: true, turn_id: "turn", awaiting_continue: true } })
    expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "turn", awaiting_continue: true })
  })

  it.each([13, 15, undefined])("keeps ready at seq %s authoritative when opening detail arrives afterwards", async (seq) => {
    const detail = deferred<Detail>()
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.thread).mockReturnValue(detail.promise)
    vi.mocked(api.threadLog).mockResolvedValue({ events: events.slice(0, 5), has_more: false })
    const opening = useApp.getState().openThread("a")
    await tick()
    const handlers = fake.subscriptions.at(-1)!.handlers
    handlers.onEvent(events[5])
    handlers.onReady({ seq, status: { running: true, turn_id: "turn", awaiting_continue: true, workers: 1 } })
    detail.resolve({ thread: thread("a"), status: { running: false, turn_id: "turn", awaiting_continue: true, workers: 0 } })
    await opening
    expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "turn", awaiting_continue: seq !== 13, workers: 1 })
  })

  it.each(["next-turn", undefined])("does not apply a prior decline to opening detail with a different or unknown turn: %s", async (turn_id) => {
    const detail = deferred<Detail>()
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.thread).mockReturnValue(detail.promise)
    vi.mocked(api.threadLog).mockResolvedValue({ events: events.slice(0, 5), has_more: false })
    const opening = useApp.getState().openThread("a")
    await tick()
    fake.subscriptions.at(-1)!.handlers.onEvent(events[5])
    detail.resolve({ thread: thread("a"), status: { running: true, turn_id, awaiting_continue: true } })
    await opening
    expect(useApp.getState().status).toMatchObject({ running: true, turn_id, awaiting_continue: true })
  })

  it("merges the declined waiting flag already present in the opening tail", async () => {
    const detail = deferred<Detail>()
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.thread).mockReturnValue(detail.promise)
    vi.mocked(api.threadLog).mockResolvedValue({ events: events.slice(0, 6), has_more: false })
    const opening = useApp.getState().openThread("a")
    await tick()
    expect(fake.subscriptions.at(-1)?.since).toBe(14)
    detail.resolve({ thread: thread("a"), status: { running: true, turn_id: "turn", awaiting_continue: true } })
    await opening
    expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "turn", awaiting_continue: false })
  })

  it.each([13, 15])("keeps a newer wait pending when ready at seq %s follows an older decline", async (seq) => {
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.threadLog).mockResolvedValue({ events: events.slice(0, 5), has_more: false })
    await useApp.getState().openThread("a")
    const handlers = fake.subscriptions.at(-1)!.handlers
    handlers.onEvent(events[5])
    handlers.onEvent({ ...events[4], seq: 15, text: events[4].text!.replace("wait-1", "wait-2") })
    handlers.onReady({ seq, status: { running: true, turn_id: "turn", awaiting_continue: true } })
    expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "turn", awaiting_continue: true })
    expect(useApp.getState().transcript.agents.manager.blocks.filter((block) => block.confirm).at(-1)?.confirm)
      .toMatchObject({ waitId: "wait-2", pending: true })
  })

  it("continues paging past a tail containing only an internal Stop decision", async () => {
    const older = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
    const events = stoppedCollectionEvents().map((event) => ({ ...event, thread_id: "a" }))
    vi.mocked(api.threadLog)
      .mockResolvedValueOnce({ events: [events[5]], has_more: true })
      .mockReturnValueOnce(older.promise)
    const opening = useApp.getState().openThread("a")
    await tick()
    expect(api.threadLog).toHaveBeenLastCalledWith("a", { before: 14, limit: 80, view: "messages" })
    expect(useApp.getState().transcript.agents.manager?.blocks ?? []).toHaveLength(0)
    older.resolve({ events: [events[0]], has_more: false })
    await opening
    expect(useApp.getState().transcript.agents.manager.blocks.map((block) => block.text)).toEqual([events[0].text])
  })

  it("discards first visit responses after A to B to A", async () => {
    const detail = deferred<Detail>()
    const tail = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
    vi.mocked(api.thread).mockImplementationOnce(() => detail.promise)
    vi.mocked(api.threadLog).mockImplementationOnce(() => tail.promise)
    const first = useApp.getState().openThread("a")
    await useApp.getState().openThread("b")
    const oldSubscription = fake.subscriptions.at(-1)!
    await useApp.getState().openThread("a")
    const transcript = useApp.getState().transcript
    detail.resolve({ thread: thread("a", { context_chars: 999 }), status: { running: true } })
    tail.resolve({ events: [event("a", 99, "user_message", "Obsolete tail")], has_more: false })
    await first
    oldSubscription.handlers.onReady({ status: { running: true } })
    oldSubscription.handlers.onEvent(event("b", 20, "user_message", "Wrong conversation"))
    expect(useApp.getState().transcript).toBe(transcript)
    expect(useApp.getState().threads.find((t) => t.id === "a")?.context_chars).toBeUndefined()
    expect(useApp.getState().status.running).toBe(false)
  })

  it("does not replace rewound state, newer turns or followups with opening responses", async () => {
    const detail = deferred<Detail>()
    const turns = deferred<Awaited<ReturnType<typeof api.turns>>>()
    const followups = deferred<Awaited<ReturnType<typeof api.followups>>>()
    vi.mocked(api.thread).mockReturnValue(detail.promise)
    vi.mocked(api.turns).mockReturnValue(turns.promise)
    vi.mocked(api.followups).mockReturnValue(followups.promise)
    const opening = useApp.getState().openThread("a")
    await tick()
    expect(fake.subscriptions).toHaveLength(1)
    fake.subscriptions[0].handlers.onEvent(event("a", 11, "rewound", "10"))
    const transcript = useApp.getState().transcript
    const currentTurns = [{ id: "new-turn" }] as ReturnType<typeof useApp.getState>["turns"]
    const currentQueue = [{ id: "new-queue" }] as ReturnType<typeof useApp.getState>["followups"]
    useApp.setState({ turns: currentTurns, followups: currentQueue })
    detail.resolve({ thread: thread("a", { context_chars: 999 }), status: { running: true } })
    turns.resolve([{ id: "old-turn" }] as typeof currentTurns)
    followups.resolve([{ id: "old-queue" }] as typeof currentQueue)
    await opening
    expect(useApp.getState().transcript).toBe(transcript)
    expect(useApp.getState().turns).toBe(currentTurns)
    expect(useApp.getState().followups).toBe(currentQueue)
    expect(useApp.getState().status.running).toBe(false)
  })

  it("replays from zero if tail fails and ignores an abandoned detail failure", async () => {
    vi.mocked(api.threadLog).mockRejectedValueOnce(new Error("tail failed"))
    await useApp.getState().openThread("a")
    expect(fake.subscriptions.at(-1)?.since).toBe(0)
    fake.subscriptions.at(-1)!.handlers.onReady({ status: { running: false } })
    expect(useApp.getState().loaded).toBe(true)
    const detail = deferred<Detail>()
    vi.mocked(api.thread).mockReturnValueOnce(detail.promise)
    const opening = useApp.getState().openThread("b")
    await tick()
    await useApp.getState().openThread("a")
    detail.reject(new Error("abandoned request"))
    await opening
    expect(useApp.getState().error).toBeUndefined()
  })
})

it("retains detail's running flag when the tail arrives later", async () => {
  const tail = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
  vi.mocked(api.threadLog).mockReturnValueOnce(tail.promise)
  vi.mocked(api.thread).mockResolvedValueOnce({ thread: thread("a"), status: { running: true } })
  const opening = useApp.getState().openThread("a")
  await tick()
  expect(useApp.getState().loaded).toBe(false)
  expect(useApp.getState().status.running).toBe(true)
  tail.resolve({ events: [event("a")], has_more: false })
  await opening
  expect(useApp.getState().transcript.running).toBe(true)
  expect(fake.subscriptions.at(-1)?.since).toBe(10)
})

it("paints a tool-only tail and attaches SSE before its older manager page arrives", async () => {
  const older = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
  vi.mocked(api.threadLog)
    .mockResolvedValueOnce({ events: [{ ...event("a", 40, "tool_call", "exec({})"), agent_id: "worker-1" }], has_more: true })
    .mockReturnValueOnce(older.promise)
  const opening = useApp.getState().openThread("a")
  await tick()
  expect(useApp.getState().loaded).toBe(true)
  expect(fake.subscriptions.at(-1)?.since).toBe(40)
  expect(api.threadLog).toHaveBeenLastCalledWith("a", { before: 40, limit: 80, view: "messages" })
  older.resolve({ events: [event("a", 2, "user_message", "Earlier manager input")], has_more: false })
  await opening
  expect(useApp.getState().transcript.agents.manager.blocks.some((block) => block.text === "Earlier manager input")).toBe(true)
})

it("ignores callbacks from an earlier visit to the same conversation", async () => {
  await useApp.getState().openThread("a")
  const old = fake.subscriptions.at(-1)!
  await useApp.getState().openThread("b")
  await useApp.getState().openThread("a")
  const transcript = useApp.getState().transcript
  old.handlers.onReady({ status: { running: true, turn_id: "obsolete" } })
  old.handlers.onEvent(event("a", 20, "user_message", "Obsolete revisit"))
  old.handlers.onClose("error")
  expect(useApp.getState().status.running).toBe(false)
  expect(useApp.getState().transcript).toBe(transcript)
  expect(useApp.getState().connected).toBe(true)
})

it("preserves an updated usage snapshot while filling unrelated detail", async () => {
  const detail = deferred<Detail>()
  vi.mocked(api.thread).mockReturnValueOnce(detail.promise)
  const opening = useApp.getState().openThread("a")
  await tick()
  const usage = { context_tokens: 400, context_window: 1000,
    turn: { prompt_tokens: 400, completion_tokens: 30, cached_tokens: 0, reasoning_tokens: 0, total_tokens: 430, calls: 1 },
    thread: { prompt_tokens: 400, completion_tokens: 30, cached_tokens: 0, reasoning_tokens: 0, total_tokens: 430, calls: 1 } }
  fake.subscriptions.at(-1)!.handlers.onEvent(event("a", 11, "usage", JSON.stringify(usage)))
  fake.subscriptions.at(-1)!.handlers.onEvent(event("a", 12, "title", "Updated title"))
  detail.resolve({ thread: thread("a", { context_budget: 8000, context_chars: 123 }), status: { running: false } })
  await opening
  expect(useApp.getState().usage).toEqual(usage)
  expect(useApp.getState().threads.find((row) => row.id === "a")).toMatchObject({ title: "Updated title", context_budget: 8000 })
})

it("still fills context characters after a progress delta that changes no replay content", async () => {
  const detail = deferred<Detail>()
  vi.mocked(api.thread).mockReturnValueOnce(detail.promise)
  const opening = useApp.getState().openThread("a")
  await tick()
  fake.subscriptions.at(-1)!.handlers.onEvent(event("a", 0, "progress", "Processing"))
  detail.resolve({ thread: thread("a", { context_chars: 2000, context_budget: 8000 }), status: { running: false } })
  await opening
  expect(useApp.getState().threads.find((row) => row.id === "a")?.context_chars).toBe(2000)
})

it("keeps a local rewind before its SSE receipt when detail and turns arrive", async () => {
  const detail = deferred<Detail>()
  const turns = deferred<Awaited<ReturnType<typeof api.turns>>>()
  const sendReceipt = deferred<Awaited<ReturnType<typeof api.startTurn>>>()
  vi.mocked(api.thread).mockReturnValueOnce(detail.promise)
  vi.mocked(api.turns).mockReturnValueOnce(turns.promise)
  vi.mocked(api.startTurn).mockReturnValueOnce(sendReceipt.promise)
  const opening = useApp.getState().openThread("a")
  await tick()
  const sending = useApp.getState().send("Revised input", undefined, { fromEventSeq: 10 })
  const transcript = useApp.getState().transcript
  expect(transcript.rewindCut).toBeDefined()
  detail.resolve({ thread: thread("a", { context_chars: 9999 }), status: { running: false } })
  turns.resolve([{ id: "deleted-turn" }] as ReturnType<typeof useApp.getState>["turns"])
  await opening
  expect(useApp.getState().transcript).toBe(transcript)
  expect(useApp.getState().status.running).toBe(true)
  expect(useApp.getState().turns).toEqual([])
  expect(useApp.getState().threads.find((row) => row.id === "a")?.context_chars).toBeUndefined()
  sendReceipt.resolve({} as Awaited<ReturnType<typeof api.startTurn>>)
  await sending
})

it("does not paint a stale tail over a local rewind while the tail request is pending", async () => {
  const tail = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
  const sendReceipt = deferred<Awaited<ReturnType<typeof api.startTurn>>>()
  vi.mocked(api.threadLog).mockReturnValueOnce(tail.promise)
  vi.mocked(api.startTurn).mockReturnValueOnce(sendReceipt.promise)
  const opening = useApp.getState().openThread("a")
  await tick()
  const sending = useApp.getState().send("Revised before tail", undefined, { fromEventSeq: 10 })
  const transcript = useApp.getState().transcript
  tail.resolve({ events: [event("a", 10, "user_message", "Obsolete input")], has_more: false })
  await opening
  expect(useApp.getState().transcript).toBe(transcript)
  expect(fake.subscriptions.at(-1)?.since).toBe(0)
  sendReceipt.resolve({} as Awaited<ReturnType<typeof api.startTurn>>)
  await sending
})

it.each([false, true])("drops a removed preview even when its input is outside the open tail (turns first: %s)", async (turnsFirst) => {
  const turns = deferred<Awaited<ReturnType<typeof api.turns>>>()
  const tail = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
  vi.mocked(api.turns).mockReturnValueOnce(turns.promise)
  vi.mocked(api.threadLog).mockReturnValueOnce(tail.promise)
  const opening = useApp.getState().openThread("a")
  const previews = [{ id: "retained", seq: 1 }, { id: "removed-later", seq: 3 }, { id: "replacement", seq: 4 }] as Awaited<ReturnType<typeof api.turns>>
  const log = { events: [
    { ...event("a", 10, "rewound", "4"), rewind_from_turn: "removed-first", rewind_from_turn_seq: 2, rewind_through_turn_seq: 3 },
    { ...event("a", 11), turn_id: "replacement" },
  ], has_more: false }
  if (turnsFirst) {
    turns.resolve(previews)
    await tick()
    tail.resolve(log)
  } else {
    tail.resolve(log)
    await tick()
    turns.resolve(previews)
  }
  await opening
  expect(useApp.getState().turns.map((turn) => turn.id)).toEqual(["retained", "replacement"])
})

it("replaces an opening running stamp with the newer idle SSE ready status", async () => {
  vi.mocked(api.thread).mockResolvedValueOnce({ thread: thread("a"), status: { running: true } })
  await useApp.getState().openThread("a")
  expect(useApp.getState().transcript.running).toBe(true)
  fake.subscriptions.at(-1)!.handlers.onReady({ status: { running: false } })
  expect(useApp.getState().status.running).toBe(false)
  expect(useApp.getState().transcript.running).toBe(false)
})

it("keeps the newest verification through detail, ready, a terminal event, and navigation", async () => {
  const slow = deferred<Detail>()
  vi.mocked(api.thread).mockReturnValueOnce(slow.promise)
  const opening = useApp.getState().openThread("a")
  await vi.waitFor(() => expect(fake.subscriptions).toHaveLength(1))
  const handlers = fake.subscriptions[0].handlers
  const pending = { running: true, goal_verification: { state: "pending" as const } }
  handlers.onReady({ status: pending })
  expect(useApp.getState().status).toMatchObject(pending)
  handlers.onGoalVerification({ state: "failed", exit_code: 3 })
  slow.resolve({ thread: thread("a", { goal: "Confirm the result" }), status: pending })
  await opening
  expect(useApp.getState().status).toMatchObject({ goal_verification: { state: "failed", exit_code: 3 } })
  handlers.onEvent(event("a", 11, "done"))
  expect(useApp.getState().status).toMatchObject({ running: false, goal_verification: { state: "failed", exit_code: 3 } })
  handlers.onGoalVerification(null)
  expect(useApp.getState().status).toMatchObject({ goal_verification: null })
  await useApp.getState().openThread("b")
  handlers.onGoalVerification({ state: "passed" })
  expect(useApp.getState().status).not.toHaveProperty("goal_verification")
})

it("does not install an earlier visit's terminal refresh into the newly selected conversation", async () => {
  const turns = deferred<Awaited<ReturnType<typeof api.turns>>>()
  await useApp.getState().openThread("a")
  vi.mocked(api.turns).mockReturnValueOnce(turns.promise)
  fake.subscriptions.at(-1)!.handlers.onEvent(event("a", 11, "done", "Complete"))
  await useApp.getState().openThread("b")
  await useApp.getState().openThread("a")
  const currentTurns = useApp.getState().turns
  turns.resolve([{ id: "obsolete-refresh" }] as typeof currentTurns)
  await tick()
  expect(useApp.getState().turns).toBe(currentTurns)
})

for (const initialFirst of [true, false]) {
  it(`keeps the terminal turn snapshot when opening rows arrive ${initialFirst ? "before" : "after"} it`, async () => {
    const initial = deferred<Awaited<ReturnType<typeof api.turns>>>()
    const terminal = deferred<Awaited<ReturnType<typeof api.turns>>>()
    vi.mocked(api.turns).mockReturnValueOnce(initial.promise).mockReturnValueOnce(terminal.promise)
    const opening = useApp.getState().openThread("a")
    await tick()
    fake.subscriptions.at(-1)!.handlers.onEvent(event("a", 11, "done", "Complete"))
    const running = [{ id: "turn-1", status: "running" }] as ReturnType<typeof useApp.getState>["turns"]
    const done = [{ id: "turn-1", status: "done" }] as typeof running
    if (initialFirst) {
      initial.resolve(running)
      await tick()
      expect(useApp.getState().turns).toEqual([])
      terminal.resolve(done)
    } else {
      terminal.resolve(done)
      await tick()
      expect(useApp.getState().turns).toEqual(done)
      initial.resolve(running)
    }
    await opening
    await tick()
    expect(useApp.getState().turns).toEqual(done)
  })
}

it("keeps the terminal turns refresh when opening the already active conversation", async () => {
  const terminal = deferred<Awaited<ReturnType<typeof api.turns>>>()
  await useApp.getState().openThread("a")
  vi.mocked(api.turns).mockReturnValueOnce(terminal.promise)
  fake.subscriptions.at(-1)!.handlers.onEvent(event("a", 11, "done", "Complete"))
  await useApp.getState().openThread("a")
  const done = [{ id: "turn-1", status: "done" }] as ReturnType<typeof useApp.getState>["turns"]
  terminal.resolve(done)
  await tick()
  expect(useApp.getState().turns).toEqual(done)
})

describe("rejected edited sends", () => {
  it("keeps planning on a rejected edit after the conversation is reloaded in execution mode", async () => {
    await useApp.getState().openThread("a")
    vi.mocked(api.startTurn).mockRejectedValueOnce(new Error("Submission unavailable"))
    const pending = useApp.getState().send("Edited input", undefined, {
      fromEventSeq: 10, planningOnly: true, removeImageIds: ["one"],
    })
    expect(await pending).toBe(false)
    expect(useApp.getState().rejectedEdit).toEqual({
      threadId: "a", seq: 10, text: "Edited input", removeImageIds: ["one"], planningOnly: true,
    })
  })

  it("restores the recorded history before retaining the send error", async () => {
    const history = [event("a", 10, "user_message", "Original input"), {
      ...event("a", 11, "error", ""), err: "Recorded model failure",
    }]
    vi.mocked(api.threadLog).mockResolvedValue({ events: history, has_more: false })
    await useApp.getState().openThread("a")
    vi.mocked(api.startTurn).mockRejectedValueOnce(new Error("Edited submission unavailable"))
    expect(await useApp.getState().send("Edited input", undefined, { fromEventSeq: 10 })).toBe(false)
    expect(useApp.getState().activeId).toBe("a")
    expect(useApp.getState().error).toBe("Edited submission unavailable")
    expect(useApp.getState().transcript.agents.manager.blocks.map((block) => block.text)).toEqual([
      "Original input", "Recorded model failure",
    ])
  })

  it.each(["submission", "recovery"])("retains the failure when the same conversation is reopened during %s", async (phase) => {
    await useApp.getState().openThread("a")
    const submitted = deferred<Awaited<ReturnType<typeof api.startTurn>>>()
    const restored = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
    vi.mocked(api.startTurn).mockReturnValueOnce(submitted.promise)
    vi.mocked(api.threadLog).mockReturnValueOnce(restored.promise)
    const sending = useApp.getState().send("Edited input", undefined, { fromEventSeq: 10 })
    if (phase === "submission") await useApp.getState().openThread("a")
    submitted.reject(new Error("Edited submission unavailable"))
    await tick()
    if (phase === "recovery") await useApp.getState().openThread("a")
    restored.resolve({ events: [event("a", 10, "user_message", "Original input"), {
      ...event("a", 11, "error", ""), err: "Recorded model failure",
    }], has_more: false })
    expect(await sending).toBe(false)
    expect(useApp.getState().error).toBe("Edited submission unavailable")
    expect(useApp.getState().transcript.agents.manager.blocks[0].text).toBe("Original input")
    expect(useApp.getState().transcript.running).toBe(false)
  })

  for (const revisit of [false, true]) {
    it(`does not reopen or overwrite a conversation selected before rejection${revisit ? " after returning to the original" : ""}`, async () => {
      await useApp.getState().openThread("a")
      const submitted = deferred<Awaited<ReturnType<typeof api.startTurn>>>()
      vi.mocked(api.startTurn).mockReturnValueOnce(submitted.promise)
      const sending = useApp.getState().send("Edited input", undefined, { fromEventSeq: 10 })
      await useApp.getState().openThread("b")
      if (revisit) await useApp.getState().openThread("a")
      useApp.setState({ error: "Current conversation diagnostic" })
      const transcript = useApp.getState().transcript
      vi.mocked(api.threadLog).mockClear()
      submitted.reject(new Error("Earlier edited submission failed"))
      expect(await sending).toBe(false)
      expect(useApp.getState().activeId).toBe(revisit ? "a" : "b")
      expect(useApp.getState().transcript).toBe(transcript)
      expect(useApp.getState().error).toBe("Current conversation diagnostic")
      expect(api.threadLog).not.toHaveBeenCalled()
    })

    it(`does not install the rejected send error after navigating during history recovery${revisit ? " and returning" : ""}`, async () => {
      await useApp.getState().openThread("a")
      const restored = deferred<Awaited<ReturnType<typeof api.threadLog>>>()
      vi.mocked(api.threadLog).mockReturnValueOnce(restored.promise)
      vi.mocked(api.startTurn).mockRejectedValueOnce(new Error("Earlier edited submission failed"))
      const sending = useApp.getState().send("Edited input", undefined, { fromEventSeq: 10 })
      await tick()
      await useApp.getState().openThread("b")
      if (revisit) await useApp.getState().openThread("a")
      useApp.setState({ error: "Current conversation diagnostic" })
      const transcript = useApp.getState().transcript
      restored.resolve({ events: [event("a", 10, "user_message", "Original input")], has_more: false })
      expect(await sending).toBe(false)
      expect(useApp.getState().activeId).toBe(revisit ? "a" : "b")
      expect(useApp.getState().transcript).toBe(transcript)
      expect(useApp.getState().error).toBe("Current conversation diagnostic")
    })
  }
})
