import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { createElement } from "react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { PendingAskDock } from "@/components/app/ask-card"
import { emptyTranscript } from "@/lib/transcript"
import { ApiError } from "@/lib/api"
import type { SwarmEvent, ThreadStatus, Turn } from "@/lib/types"
import { useApp } from "@/store/app"
import { useProjects } from "@/store/projects"
import { clearAskSubmissions } from "./thread-history"

const fake = vi.hoisted(() => ({
  onEvent: undefined as ((ev: SwarmEvent) => void) | undefined,
  patches: [] as Array<Record<string, unknown>>,
  answers: [] as Array<Record<string, unknown>>,
  implements: [] as string[],
  approvedDrafts: [] as string[],
  steers: [] as Array<{ id: string; text: string }>,
  starts: [] as Array<{ id: string; text: string }>,
  deletedFollowups: [] as string[],
  queued: [] as string[],
  answerGate: undefined as Promise<void> | undefined,
  askHistory: [] as SwarmEvent[],
  readyStatus: undefined as ThreadStatus | undefined,
  planMode: false,
  planMarkdown: "",
  startFailure: undefined as Error | undefined,
  patchFailure: undefined as Error | undefined,
  approvalFailure: undefined as Error | undefined,
  readFailure: undefined as Error | undefined,
  acknowledgement: undefined as Promise<Turn> | undefined,
  implementationAck: undefined as Promise<void> | undefined,
  threadGate: undefined as Promise<void> | undefined,
  patchGate: undefined as Promise<void> | undefined,
  probedThreads: [] as string[],
  threadStatuses: [] as ThreadStatus[],
}))

function askReady(callId: string, seq: number, threadId = "th_old"): SwarmEvent {
  return {
    kind: "ask_ready", seq, thread_id: threadId, turn_id: "ask-turn",
    agent_id: "manager", tool_call_id: callId, created_at: "2026-12-03T05:00:00Z",
    text: JSON.stringify({ questions: [{ id: "path", prompt: "Which path?", options: [
      { id: "first", label: "First" }, { id: "second", label: "Second" },
    ] }] }),
  }
}

async function openAsk() {
  await useApp.getState().boot()
  await useApp.getState().openThread("th_old")
  useApp.setState({ status: { running: true, turn_id: "ask-turn" } })
  const ask = askReady("question-a", 1)
  fake.onEvent?.(ask)
  expect(useApp.getState().status.awaiting_answer).toBe(true)
  return ask
}

const firstAnswer = { path: { answers: ["First"] } }

function startedPlan(): Turn {
  return {
    id: "tn_plan", thread_id: "th_old", seq: 1, status: "running", user_text: "",
    final: "", provider_id: "default", model: "offline", duration_ms: 0,
    started_at: "2026-01-01T00:00:00.000Z",
  }
}

vi.mock("@/lib/api", async (importOriginal) => {
  const { ApiError } = await importOriginal<typeof import("@/lib/api")>()
  const thread = (id: string) => ({
    id,
    title: "New conversation",
    provider_id: "default",
    archived: false,
    created_at: new Date().toISOString(),
    last_active_at: new Date().toISOString(),
    running: false,
    plan_mode: fake.planMode,
    plan_markdown: fake.planMarkdown,
  })
  return {
    ApiError,
    api: {
      meta: async () => ({ mode: "web", configured: true, capabilities: {} }),
      models: async () => ({ models: [], default: "default", mock: true }),
      threads: async () => [thread("th_old")],
      projects: async () => [],
      thread: async (id: string) => {
        fake.probedThreads.push(id)
        await fake.threadGate
        if (fake.readFailure) throw fake.readFailure
        return { thread: thread(id), status: fake.threadStatuses.shift() ?? { running: false } }
      },
      turns: async () => [],
      threadLog: async (id: string) => ({ events: id === "th_old" ? fake.askHistory : [], has_more: false }),
      agentLog: async () => ({ events: [] }),
      files: async () => ({ workspace: "/tmp/ws", files: [] }),
      followups: async () => [],
      schedules: async () => ({ schedules: [], unread: 0 }),
      patchThread: async (id: string, patch: Record<string, unknown>) => {
        fake.patches.push({ id, ...patch })
        if (fake.patchFailure) throw fake.patchFailure
        if (patch.plan_mode !== undefined) fake.planMode = Boolean(patch.plan_mode)
        if (typeof patch.plan_markdown === "string") fake.planMarkdown = patch.plan_markdown
        const receipt = { ...thread(id), ...patch }
        if (fake.patchGate) await fake.patchGate
        return receipt
      },
      steer: async (id: string, text: string) => {
        fake.steers.push({ id, text })
        return { steered: true }
      },
      startTurn: async (id: string, text: string) => {
        fake.starts.push({ id, text })
        if (fake.startFailure) throw fake.startFailure
        return fake.acknowledgement ?? startedPlan()
      },
      deleteFollowup: async (_id: string, followup: string) => { fake.deletedFollowups.push(followup) },
      enqueueFollowup: async (id: string, text: string) => {
        fake.queued.push(text)
        return { id: "fu_new", thread_id: id, seq: 1, text, created_at: "" }
      },
      answerTurn: async (id: string, body: Record<string, unknown>) => {
        fake.answers.push({ id, ...body })
        await fake.answerGate
        return { answered: true }
      },
      implementPlan: async (id: string, markdown: string) => {
        fake.implements.push(id)
        fake.approvedDrafts.push(markdown)
        if (fake.approvalFailure) throw fake.approvalFailure
        fake.planMode = false
        await fake.implementationAck
        return {
          turn: {
            id: "tn_imp",
            thread_id: id,
            seq: 1,
            status: "running",
            user_text: "The human accepted the plan. Execute it.",
            final: "",
            provider_id: "default",
            model: "m",
            started_at: new Date().toISOString(),
            duration_ms: 0,
          },
        }
      },
    },
  }
})

vi.mock("@/lib/stream", () => ({
  subscribeEvents: (
    _id: string,
    handlers: {
      onEvent?: (ev: SwarmEvent) => void
      onReady?: (p: unknown) => void
    },
  ) => {
    fake.onEvent = handlers.onEvent
    handlers.onReady?.({ status: fake.readyStatus ?? { running: false } })
    return () => undefined
  },
}))

beforeEach(() => {
  clearAskSubmissions()
  fake.onEvent = undefined
  fake.patches.length = 0
  fake.answers.length = 0
  fake.implements.length = 0
  fake.approvedDrafts.length = 0
  fake.approvalFailure = undefined
  fake.readFailure = undefined
  fake.steers.length = 0
  fake.starts.length = 0
  fake.deletedFollowups.length = 0
  fake.queued.length = 0
  fake.answerGate = undefined
  fake.askHistory = []
  fake.readyStatus = undefined
  fake.planMode = false
  fake.planMarkdown = ""
  fake.startFailure = undefined
  fake.patchFailure = undefined
  fake.acknowledgement = undefined
  fake.implementationAck = undefined
  fake.threadGate = undefined
  fake.patchGate = undefined
  fake.probedThreads.length = 0
  fake.threadStatuses.length = 0
  useApp.setState({
    threads: [],
    activeId: undefined,
    status: { running: false },
    transcript: emptyTranscript(),
    followups: [],
    error: undefined,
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

describe("plan and ask store", () => {
  it("enters plan mode and starts the task when idle", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    expect(await useApp.getState().setPlan("inspect then change")).toBe(true)
    expect(fake.patches).toEqual([])
    expect(fake.starts).toEqual([{ id: "th_old", text: "/plan inspect then change" }])
    expect(fake.steers).toEqual([])
    fake.onEvent?.({
      kind: "plan", seq: 1, thread_id: "th_old", turn_id: "tn_1",
      agent_id: "manager", created_at: new Date().toISOString(),
    })
    expect(useApp.getState().threads[0]?.plan_mode).toBe(true)
  })

  it.each(["Inspect assigned /goal", "/goal Inspect assigned", "  检查目标\n保留 /goal  "])("keeps command literals inside a single plan command: %s", async (text) => {
    // Re-sending only the argument lets goal dispatch steal a planning request.
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    expect(await useApp.getState().setPlan(text)).toBe(true)
    expect(fake.patches).toEqual([])
    expect(fake.starts).toEqual([{ id: "th_old", text: `/plan ${text.trim()}` }])
    expect(fake.steers).toEqual([])
  })

  it("keeps an explicitly captured plan target after another conversation is selected", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_other")
    expect(await useApp.getState().setPlan("Inspect assigned /goal", "th_old")).toBe(true)
    expect(fake.starts).toEqual([{ id: "th_old", text: "/plan Inspect assigned /goal" }])
    expect(fake.steers).toEqual([])
    expect(fake.patches).toEqual([])
    expect(useApp.getState().activeId).toBe("th_other")
    expect(useApp.getState().status.running).toBe(false)
  })

  it("waits for plan acceptance without marking a later selected conversation running", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    let acknowledge!: (reply: Turn) => void
    fake.acknowledgement = new Promise((resolve) => { acknowledge = resolve })
    let accepted = false
    const sending = useApp.getState().setPlan("Inspect acknowledged /goal").then((result) => { accepted = result })
    await vi.waitFor(() => expect(fake.starts).toHaveLength(1))
    expect(accepted).toBe(false)
    await useApp.getState().openThread("th_other")
    acknowledge(startedPlan())
    await sending
    expect(accepted).toBe(true)
    expect(fake.patches).toEqual([])
    expect(useApp.getState().activeId).toBe("th_other")
    expect(useApp.getState().status.running).toBe(false)
  })

  it("returns false without partially entering plan mode when send acknowledgement fails", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    fake.startFailure = new Error("plan send was not acknowledged")
    expect(await useApp.getState().setPlan("Inspect rejected /goal")).toBe(false)
    expect(fake.patches).toEqual([])
    expect(useApp.getState().threads[0]?.plan_mode).toBe(false)
    expect(useApp.getState().status.running).toBe(false)
    expect(useApp.getState().error).toBe("plan send was not acknowledged")
  })

  it("refuses a plan when a turn starts during metadata lookup without consuming a matching follow-up", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_other")
    let releaseProbe!: () => void
    fake.threadGate = new Promise((resolve) => { releaseProbe = resolve })
    fake.startFailure = new ApiError("conversation is running", 409, "busy")
    const sending = useApp.getState().setPlan("Inspect raced /goal", "th_old")
    await vi.waitFor(() => expect(fake.probedThreads.at(-1)).toBe("th_old"))
    const followups = [{ id: "fu_kept", thread_id: "th_old", seq: 1, text: "/plan Inspect raced /goal", created_at: "" }]
    useApp.setState({ activeId: "th_old", status: { running: true }, followups })
    releaseProbe()
    expect(await sending).toBe(false)
    expect(fake.starts).toEqual([{ id: "th_old", text: "/plan Inspect raced /goal" }])
    expect(fake.steers).toEqual([])
    expect(fake.answers).toEqual([])
    expect(fake.queued).toEqual([])
    expect(fake.deletedFollowups).toEqual([])
    expect(useApp.getState().followups).toEqual(followups)
    expect(useApp.getState().error).toBe("conversation is running")
  })

  it("refuses the plan without answering an ask in the target's second metadata snapshot", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_other")
    fake.probedThreads.length = 0
    fake.threadStatuses.push({ running: false }, { running: true, awaiting_answer: true })
    fake.startFailure = new ApiError("conversation is running", 409, "busy")
    expect(await useApp.getState().setPlan("Inspect pending /goal", "th_old")).toBe(false)
    expect(fake.answers).toEqual([])
    expect(fake.steers).toEqual([])
    expect(fake.starts).toEqual([{ id: "th_old", text: "/plan Inspect pending /goal" }])
    expect(fake.probedThreads).toEqual(["th_old", "th_old"])
    expect(useApp.getState().activeId).toBe("th_other")
    expect(useApp.getState().status.running).toBe(false)
  })

  it("keeps the plan idle when its terminal stream event beats the normalized start acknowledgement", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    let acknowledge!: (reply: Turn) => void
    fake.acknowledgement = new Promise((resolve) => { acknowledge = resolve })
    const sending = useApp.getState().setPlan("Inspect completed /goal")
    await vi.waitFor(() => expect(fake.starts).toHaveLength(1))
    const at = "2026-01-01T00:00:00.010Z"
    fake.onEvent?.({ kind: "user_message", seq: 1, thread_id: "th_old", turn_id: "tn_plan", agent_id: "manager", text: "Inspect completed /goal", created_at: at })
    fake.onEvent?.({ kind: "done", seq: 2, thread_id: "th_old", turn_id: "tn_plan", agent_id: "manager", created_at: at })
    expect(useApp.getState().status.running).toBe(false)
    acknowledge(startedPlan())
    expect(await sending).toBe(true)
    expect(useApp.getState().status).toMatchObject({ running: false, turn_id: "tn_plan" })
    expect(useApp.getState().transcript.turns.map((turn) => turn.status)).toEqual(["done"])
    expect(fake.steers).toEqual([])
  })

  it.each(["", " \n"])("keeps a bare plan command as an idle mode patch: %j", async (text) => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    expect(await useApp.getState().setPlan(text)).toBe(true)
    expect(fake.patches).toEqual([{ id: "th_old", plan_mode: true }])
    expect(fake.steers).toEqual([])
    expect(useApp.getState().threads[0]?.plan_mode).toBe(true)
    expect(useApp.getState().status.running).toBe(false)
  })

  it("keeps the existing plan mode refusal when a turn is already running", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    useApp.setState({ status: { running: true } })
    fake.patchFailure = new Error("conversation is running")
    expect(await useApp.getState().setPlan("Inspect busy /goal")).toBe(false)
    expect(fake.patches).toEqual([{ id: "th_old", plan_mode: true }])
    expect(fake.steers).toEqual([])
    expect(useApp.getState().error).toBe("conversation is running")
    expect(useApp.getState().status.running).toBe(true)
  })

  it("saves an edited plan body", async () => {
    fake.planMode = true
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    expect(await useApp.getState().savePlan("# Plan\n\nDo the work.\n", "th_old", "")).toBe(true)
    expect(fake.patches[0]).toMatchObject({
      id: "th_old",
      plan_markdown: "# Plan\n\nDo the work.\n",
      expected_plan_markdown: "",
    })
  })

  it("does not roll back a newer live draft when a successful edit returns late", async () => {
    fake.planMode = true
    fake.planMarkdown = "# One"
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    let release!: () => void
    fake.patchGate = new Promise<void>((resolve) => { release = resolve })
    const pending = useApp.getState().savePlan("# Two", "th_old", "# One")
    await waitFor(() => expect(fake.planMarkdown).toBe("# Two"))
    useApp.setState((s) => ({ threads: s.threads.map((row) => ({ ...row, plan_markdown: "# Three" })) }))
    release()
    expect(await pending).toBe(true)
    expect(useApp.getState().threads[0]?.plan_markdown).toBe("# Three")
  })

  it("refreshes a conflicting plan without silently retrying the rejected edit", async () => {
    fake.planMode = true
    fake.planMarkdown = "# Original"
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    fake.planMarkdown = "# New"
    fake.patchFailure = new ApiError("stale", 409, "plan_changed")
    expect(await useApp.getState().savePlan("# Edit", "th_old", "# Original")).toBe(false)
    expect(fake.patches).toEqual([{ id: "th_old", plan_markdown: "# Edit", expected_plan_markdown: "# Original" }])
    expect(useApp.getState().threads[0]?.plan_markdown).toBe("# New")
    expect(fake.implements).toHaveLength(0)
  })

  it("reports the server's length limit while keeping the full draft available", async () => {
    fake.planMode = true
    fake.planMarkdown = "# Pending"
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    fake.patchFailure = new ApiError("too long", 400, "plan_too_long", { limit: 850 })
    expect(await useApp.getState().savePlan("x".repeat(851), "th_old", "# Pending")).toBe(false)
    expect(useApp.getState().error).toContain("850")
    expect(useApp.getState().threads[0]?.plan_markdown).toBe("# Pending")
    fake.approvalFailure = fake.patchFailure
    useApp.setState({ locale: "zh", error: undefined })
    await useApp.getState().implementPlan({ id: "th_old", plan_markdown: fake.planMarkdown })
    expect(useApp.getState().error).toContain("850 个字符")
    expect(useApp.getState().status.running).toBe(false)
  })

  it("leaves planning without starting a turn", async () => {
    fake.planMode = true
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    await useApp.getState().leavePlan()
    expect(fake.patches).toEqual([{ id: "th_old", plan_mode: false }])
    expect(fake.steers).toEqual([])
  })

  it("does not save or implement a draft from a different conversation or an empty approval", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    const { savePlan, implementPlan } = useApp.getState()
    expect(await savePlan("# Edit", "th_other", "")).toBe(false)
    await implementPlan({ id: "th_other", plan_markdown: "# Draft" })
    await implementPlan({ id: "th_old", plan_markdown: "  " })
    expect(fake.implements).toHaveLength(0)
    expect(fake.patches).toHaveLength(0)
    fake.patchFailure = new Error("save failed")
    expect(await savePlan("# Edit", "th_old", "")).toBe(false)
    expect(useApp.getState().error).toContain("save failed")
  })

  it.each([true, false])("refreshes a replaced draft without approving it (read succeeds=%s)", async (readOK) => {
    fake.planMode = true
    fake.planMarkdown = "# Before"
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    const reviewed = useApp.getState().threads.find((thread) => thread.id === "th_old")!
    fake.approvalFailure = new ApiError("stale", 409, "plan_changed")
    fake.planMarkdown = "# After"
    if (!readOK) fake.readFailure = new Error("read failed")
    await useApp.getState().implementPlan(reviewed)
    expect(fake.approvedDrafts).toEqual(["# Before"])
    expect(useApp.getState().threads.find((row) => row.id === "th_old")).toMatchObject({
      plan_mode: true, plan_markdown: readOK ? "# After" : "# Before",
    })
    expect(useApp.getState().error).toBeTruthy()
    expect(useApp.getState().status.running).toBe(false)
  })

  it("does not overwrite an even newer plan when conflict refresh returns late", async () => {
    fake.planMode = true
    fake.planMarkdown = "# One"
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    fake.approvalFailure = new ApiError("stale", 409, "plan_changed")
    fake.planMarkdown = "# Two"
    let release!: () => void
    fake.threadGate = new Promise<void>((resolve) => { release = resolve })
    const n = fake.probedThreads.length
    const pending = useApp.getState().implementPlan({ id: "th_old", plan_markdown: "# One" })
    await waitFor(() => expect(fake.probedThreads.length).toBeGreaterThan(n))
    useApp.setState((s) => ({ threads: s.threads.map((row) => ({ ...row, plan_markdown: "# Three" })) }))
    release()
    await pending
    expect(useApp.getState().threads[0]?.plan_markdown).toBe("# Three")
    expect(fake.approvedDrafts).toEqual(["# One"])
  })

  it("implements the current plan", async () => {
    fake.planMode = true
    fake.planMarkdown = "# Plan"
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    await useApp.getState().implementPlan({ id: "th_old", plan_markdown: fake.planMarkdown })
    expect(fake.approvedDrafts).toEqual(["# Plan"])
    expect(fake.implements).toEqual(["th_old"])
    expect(useApp.getState().threads[0]?.plan_mode).toBe(false)
    expect(useApp.getState().threads[0]?.running).toBe(true)
    expect(useApp.getState().status.running).toBe(true)
  })

  it("keeps the current conversation's live turn when another plan is acknowledged", async () => {
    fake.planMode = true
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    let release!: () => void
    fake.implementationAck = new Promise<void>((resolve) => { release = resolve })
    const implementation = useApp.getState().implementPlan({ id: "th_old", plan_markdown: "# Saved" })

    fake.readyStatus = { running: true, turn_id: "turn-other" }
    await useApp.getState().openThread("th_other")
    release()
    await implementation

    expect(useApp.getState().activeId).toBe("th_other")
    expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "turn-other" })
  })

  it("keeps a finished plan idle when the implementation acknowledgement is late", async () => {
    fake.planMode = true
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    let release!: () => void
    fake.implementationAck = new Promise<void>((resolve) => { release = resolve })
    const implementation = useApp.getState().implementPlan({ id: "th_old", plan_markdown: "# Saved" })
    const event = { thread_id: "th_old", turn_id: "tn_imp", agent_id: "manager", created_at: "2026-12-01T00:00:00Z" }
    fake.onEvent?.({ ...event, kind: "plan_implemented", seq: 1 })
    fake.onEvent?.({ ...event, kind: "done", seq: 2 })
    expect(useApp.getState().status).toMatchObject({ running: false, turn_id: "tn_imp" })

    release()
    await implementation

    expect(useApp.getState().status).toMatchObject({ running: false, turn_id: "tn_imp" })
  })

  it("posts structured answers for the card's exact turn", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    await useApp.getState().answerAsk("tc_1", {
      approach: { answers: ["Prefer the safer path"] },
    }, "question-owner")
    expect(fake.answers).toEqual([
      {
        id: "th_old",
        expected_turn_id: "question-owner",
        call_id: "tc_1",
        answers: { approach: { answers: ["Prefer the safer path"] } },
      },
    ])
  })

  it("keeps the next question open when a previous answer is acknowledged late", async () => {
    const firstAsk = await openAsk()
    useApp.setState({ error: "Previous answer failed" })
    let release!: () => void
    fake.answerGate = new Promise<void>(resolve => { release = resolve })
    const first = useApp.getState().answerAsk("question-a", firstAnswer)
    fake.onEvent?.({ ...firstAsk, kind: "tool_result", seq: 2, text: JSON.stringify({ answers: firstAnswer }) })
    fake.onEvent?.(askReady("question-b", 3))
    release()
    await first
    expect(useApp.getState().status.awaiting_answer).toBe(true)
    expect(useApp.getState().transcript.agents.manager.blocks.find((b) => b.question?.callId === "question-b")?.question?.pending).toBe(true)
    expect(useApp.getState().error).toBeUndefined()
  })

  it("does not change the newer turn's status when an earlier answer is acknowledged", async () => {
    const firstAsk = await openAsk()
    let release!: () => void
    fake.answerGate = new Promise<void>(resolve => { release = resolve })
    const first = useApp.getState().answerAsk("question-a", firstAnswer, firstAsk.turn_id)
    fake.onEvent?.({ ...firstAsk, kind: "user_message", seq: 2, turn_id: "next-turn", text: "Continue the follow-up" })
    fake.onEvent?.({ ...firstAsk, seq: 3, turn_id: "next-turn" })
    const status = useApp.getState().status
    release()
    await first
    expect(useApp.getState().status).toBe(status)
    expect(status).toMatchObject({ turn_id: "next-turn", awaiting_answer: true })
    const blocks = useApp.getState().transcript.agents.manager.blocks
    expect(blocks.find((b) => b.question && b.turnId === "ask-turn")?.question?.answers).toEqual({ path: "First" })
    expect(blocks.find((b) => b.question && b.turnId === "next-turn")?.question?.pending).toBe(true)
  })

  it.each(["worker-first", "ack-first"])("keeps an accepted question closed with %s delivery", async (ordering) => {
    const ask = await openAsk()
    let release!: () => void
    fake.answerGate = new Promise<void>(resolve => { release = resolve })
    const workerTool = {
      ...ask, seq: 2, kind: "tool_call", agent_id: "worker-a", role: "worker",
      tool_call_id: "worker-tool", text: 'read({"path":"notes.md"})',
    }
    render(createElement(PendingAskDock))
    fireEvent.click(screen.getByTestId("ask-option-first"))
    fireEvent.click(screen.getByTestId("ask-submit"))
    expect(fake.answers).toEqual([{ id: "th_old", expected_turn_id: "ask-turn", call_id: "question-a", answers: firstAnswer }])
    if (ordering === "worker-first") act(() => fake.onEvent?.(workerTool))
    await act(async () => release())
    expect(screen.queryByTestId("pending-asks")).toBeNull()
    expect(useApp.getState().status.awaiting_answer).toBe(false)
    if (ordering === "ack-first") act(() => fake.onEvent?.(workerTool))
    expect(screen.queryByTestId("pending-asks")).toBeNull()
    expect(useApp.getState().threads[0]?.awaiting_answer).toBe(false)

    const result = (seq: number, text: string) => act(() => fake.onEvent?.({ ...ask, kind: "tool_result", seq, text }))
    result(3, '{"outcome":"unknown"}')
    expect(screen.queryByTestId("pending-asks")).toBeNull()
    result(5, '{"answers":{"path":{"answers":["Second"]}}}')
    result(4, JSON.stringify({ answers: firstAnswer }))
    const settled = useApp.getState().transcript.agents.manager.blocks.find((b) => b.question)?.question
    expect(settled?.result?.seq).toBe(5)
    expect(settled?.answers).toEqual({ path: "Second" })
  })

  it("keeps the selected answer available after a rejection", async () => {
    await openAsk()
    let reject!: (error: Error) => void
    fake.answerGate = new Promise((_resolve, fail) => { reject = fail })
    render(createElement(PendingAskDock))
    fireEvent.click(screen.getByTestId("ask-option-first"))
    fireEvent.click(screen.getByTestId("ask-submit"))
    expect(screen.getByTestId("ask-submit")).toBeDisabled()
    await act(async () => reject(new Error("Answer could not be accepted")))
    await waitFor(() => expect(screen.getByTestId("ask-submit")).toBeEnabled())
    expect(screen.getByTestId("ask-option-first")).toHaveAttribute("aria-checked", "true")
    expect(useApp.getState().status.awaiting_answer).toBe(true)
    expect(useApp.getState().error).toBe("Answer could not be accepted")
  })

  it("attributes an accepted answer to its conversation across navigation and stale history", async () => {
    const ask = await openAsk()
    let release!: () => void
    fake.answerGate = new Promise<void>(resolve => { release = resolve })
    const sent = useApp.getState().answerAsk("question-a", firstAnswer)
    await useApp.getState().openThread("th_new")
    const waiting = { running: true, turn_id: "ask-turn", awaiting_answer: true }
    useApp.setState({ status: waiting })
    fake.onEvent?.(askReady("question-a", 1, "th_new"))
    release()
    await sent
    expect(useApp.getState().activeId).toBe("th_new")
    expect(useApp.getState().status.awaiting_answer).toBe(true)

    fake.askHistory = [ask]
    fake.threadStatuses.push(waiting)
    fake.readyStatus = waiting
    await useApp.getState().openThread("th_old")
    expect(useApp.getState().status.awaiting_answer).toBe(false)
    expect(useApp.getState().transcript.agents.manager.blocks.find((b) => b.question)?.question?.answers).toEqual({ path: "First" })
  })

  it.each([
    ["ask_ready", "ack-first"], ["ask_ready", "wait-first"],
    ["ask_recovered", "ack-first"], ["ask_recovered", "wait-first"],
  ])("keeps a newer %s independently answerable with %s delivery", async (kind, order) => {
    const ask = await openAsk()
    let release!: () => void
    fake.answerGate = new Promise<void>(resolve => { release = resolve })
    render(createElement(PendingAskDock))
    fireEvent.click(screen.getByTestId("ask-option-first"))
    fireEvent.click(screen.getByTestId("ask-submit"))
    const resolveOldRequest = () => act(async () => release())
    if (order === "ack-first") {
      await resolveOldRequest()
      expect(screen.queryByTestId("pending-asks")).toBeNull()
    }

    const unknown = { ...ask, kind: "tool_result", seq: 3, text: '{"code":"outcome_unknown"}' }
    act(() => {
      fake.onEvent?.({ ...ask, kind: "resumed", seq: 2 })
      if (kind === "ask_recovered" && order === "ack-first") fake.onEvent?.(unknown)
      fake.onEvent?.({ ...ask, kind, seq: 4 })
      if (kind === "ask_recovered" && order === "wait-first") fake.onEvent?.(unknown)
    })
    expect(useApp.getState().status.awaiting_answer).toBe(true)
    expect(screen.getByTestId("ask-option-first")).toHaveAttribute("aria-checked", "false")
    fireEvent.click(screen.getByTestId("ask-option-second"))
    expect(screen.getByTestId("ask-submit")).toBeEnabled()
    if (order === "wait-first") await resolveOldRequest()
    expect(screen.getByTestId("ask-option-second")).toHaveAttribute("aria-checked", "true")
    fireEvent.click(screen.getByTestId("ask-submit"))
    await waitFor(() => expect(screen.queryByTestId("pending-asks")).toBeNull())
    expect(fake.answers).toEqual([
      { id: "th_old", expected_turn_id: "ask-turn", call_id: "question-a", answers: firstAnswer },
      { id: "th_old", expected_turn_id: "ask-turn", call_id: "question-a", answers: { path: { answers: ["Second"] } } },
    ])
  })

  it("keeps a renewed wait pending when history is rebuilt with an older receipt", async () => {
    const ask = await openAsk()
    await useApp.getState().answerAsk("question-a", firstAnswer)
    expect(useApp.getState().status.awaiting_answer).toBe(false)
    await useApp.getState().openThread("th_new")

    fake.askHistory = [ask, { ...ask, kind: "tool_result", seq: 2, text: '{"code":"outcome_unknown"}' },
      { ...ask, kind: "ask_recovered", seq: 3 }]
    const waiting = { running: true, turn_id: "ask-turn", awaiting_answer: true }
    fake.threadStatuses.push(waiting)
    fake.readyStatus = waiting
    await useApp.getState().openThread("th_old")
    render(createElement(PendingAskDock))
    expect(useApp.getState().status.awaiting_answer).toBe(true)
    expect(screen.getByTestId("pending-asks")).toBeVisible()
    expect(useApp.getState().transcript.agents.manager.blocks.find((b) => b.question)?.question)
      .toMatchObject({ callId: "question-a", waitSeq: 3, pending: true })
  })

  it.each(["result-first", "wait-first"])("trusts the stored answer with %s recovery delivery", async (order) => {
    const ask = await openAsk()
    await useApp.getState().answerAsk("question-a", firstAnswer)
    const result = { ...ask, kind: "tool_result", seq: 2, text: '{"answers":{"path":{"answers":["Second"]}}}' }
    const renewed = { ...ask, kind: "ask_recovered", seq: 3 }
    for (const event of order === "result-first" ? [result, renewed] : [renewed, result]) {
      fake.onEvent?.(event)
    }
    expect(useApp.getState().status.awaiting_answer).toBe(false)
    expect(useApp.getState().transcript.agents.manager.blocks.find((b) => b.question)?.question)
      .toMatchObject({ pending: false, result, answers: { path: "Second" } })
  })

  it.each(["before", "after"])("does not apply an acknowledgement that arrives %s a rewind to the replacement question", async (order) => {
    const ask = await openAsk()
    let release!: () => void
    fake.answerGate = new Promise<void>(resolve => { release = resolve })
    const sent = useApp.getState().answerAsk("question-a", firstAnswer)
    if (order === "before") {
      release()
      await sent
    }
    fake.onEvent?.({ ...ask, kind: "rewound", seq: 2, text: "1" })
    fake.onEvent?.(askReady("question-a", 3))
    if (order === "after") {
      release()
      await sent
    }
    expect(useApp.getState().status.awaiting_answer).toBe(true)
    const replacement = useApp.getState().transcript.agents.manager.blocks.find((b) => b.question)?.question
    expect(replacement?.waitSeq).toBe(3)
    expect(replacement?.pending).toBe(true)
  })

  it.each(["another conversation", "the next question", "a stopped turn"])(
    "leaves %s in place when an earlier answer response arrives",
    async (next) => {
      await useApp.getState().boot()
      await useApp.getState().openThread("th_old")
      useApp.setState({ status: { running: true, awaiting_answer: true, turn_id: "answered" } })
      let respond!: () => void
      fake.answerGate = new Promise<void>((resolve) => { respond = resolve })
      const pending = useApp.getState().answerAsk("original", { decision: { answers: ["first"] } })
      const activeId = next === "another conversation" ? "th_next" : "th_old"
      const status = next === "a stopped turn"
        ? { running: false, turn_id: "answered" }
        : { running: true, awaiting_answer: true, turn_id: "subsequent" }
      useApp.setState({ activeId, status })
      const threads = useApp.getState().threads
      respond()
      await pending
      expect(useApp.getState().status).toEqual(status)
      expect(useApp.getState().threads).toBe(threads)
    },
  )

  it("treats composer text as Other while a question is waiting", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    useApp.setState({ status: { running: true, awaiting_answer: true } })
    await useApp.getState().send("do it the other way")
    expect(fake.answers).toEqual([{ id: "th_old", text: "do it the other way" }])
    expect(fake.steers).toEqual([])
  })

  it("binds the composer answer to the visible question when the turn and call are known", async () => {
    await openAsk()
    await useApp.getState().send("use the other path")
    expect(fake.answers).toEqual([
      { id: "th_old", text: "use the other path", expected_turn_id: "ask-turn", call_id: "question-a" },
    ])
  })

  it("updates the banner from plan events", async () => {
    await useApp.getState().boot()
    await useApp.getState().openThread("th_old")
    const at = new Date().toISOString()
    fake.onEvent?.({
      kind: "plan",
      seq: 1,
      thread_id: "th_old",
      turn_id: "tn_1",
      agent_id: "manager",
      created_at: at,
    })
    expect(useApp.getState().threads[0]?.plan_mode).toBe(true)
    fake.onEvent?.({
      kind: "plan_updated",
      seq: 2,
      thread_id: "th_old",
      turn_id: "tn_1",
      agent_id: "manager",
      text: "# Plan\n\nSteps.\n",
      created_at: at,
    })
    expect(useApp.getState().threads[0]?.plan_markdown).toBe("# Plan\n\nSteps.\n")
    fake.onEvent?.({
      kind: "plan_implemented",
      seq: 3,
      thread_id: "th_old",
      turn_id: "tn_imp",
      agent_id: "manager",
      created_at: at,
    })
    expect(useApp.getState().status.running).toBe(true)
  })
})
