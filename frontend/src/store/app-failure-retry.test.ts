import { beforeEach, expect, it } from "vitest"

import { fake } from "./app-test-fixture"
import { emptyTranscript, reduceEvents } from "@/lib/transcript"
import type { SwarmEvent, Thread } from "@/lib/types"
import { useApp } from "@/store/app"
import { queueEvent } from "./app-stream"
import { resetThreadHistory } from "./thread-history"

const thread: Thread = {
  id: "thread", title: "A conversation", project_id: "", provider_id: "", reasoning_effort: "",
  archived: false, created_at: "", last_active_at: "", running: false,
}

function failed() {
  return reduceEvents(emptyTranscript(), [
    { thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 2, kind: "user_message", text: "Inspect the assigned work.", created_at: "2026-01-01T00:00:01Z" },
    { thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 3, kind: "tool_call", tool_call_id: "call-1", text: "exec({\"command\":\"printf ok\"})", created_at: "2026-01-01T00:00:02Z" },
    { thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 4, kind: "tool_result", tool_call_id: "call-1", text: "committed receipt", created_at: "2026-01-01T00:00:03Z" },
    { thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 5, kind: "error", err: "The service refused the request.", created_at: "2026-01-01T00:00:04Z" },
  ])
}

beforeEach(() => {
  resetThreadHistory()
  fake.retries.length = 0
  fake.started.length = 0
  fake.retryImpl = undefined
  useApp.setState({
    activeId: "thread",
    loaded: true,
    threads: [thread],
    turns: [{ id: "turn", thread_id: "thread", seq: 1, status: "error", user_text: "Inspect the assigned work.", final: "", provider_id: "", model: "", started_at: "2026-01-01T00:00:00Z", duration_ms: 4000 }],
    transcript: failed(),
    status: { running: false },
    error: undefined,
    meta: undefined,
  })
})

function stream(kind: string, seq: number, update?: Partial<SwarmEvent>) {
  queueEvent(useApp.setState, useApp.getState, "thread", {
    thread_id: "thread", turn_id: "turn", agent_id: "manager", seq, kind,
    created_at: "2026-01-01T00:00:06Z", ...update,
  })
}

it("keeps the post-retry human pause actionable when the admission reply is late", async () => {
  let release!: () => void
  fake.retryImpl = () => new Promise((resolve) => { release = resolve })
  const pending = useApp.getState().continueFailed("turn")
  stream("failure_continued", 6, { text: "Continuing from the failed step." })
  stream("max_iterations", 7)
  expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "turn", awaiting_continue: true })

  release()
  expect(await pending).toBe(true)
  const state = useApp.getState()
  expect(state.status).toMatchObject({ running: true, turn_id: "turn", awaiting_continue: true })
  expect(state.transcript.agents.manager.blocks.some((block) => block.confirm?.pending)).toBe(true)
})

it("keeps the replacement turn when the retry reply follows a rewind", async () => {
  let release!: () => void
  fake.retryImpl = () => new Promise((resolve) => { release = resolve })
  const pending = useApp.getState().continueFailed("turn")
  stream("failure_continued", 6)
  stream("done", 7)
  stream("rewound", 8, { text: "2", rewind_turns: ["turn"] })
  stream("user_message", 9, { turn_id: "replacement", text: "A revised request." })
  expect(useApp.getState().status).toMatchObject({ running: true, turn_id: "replacement" })
  expect(useApp.getState().transcript.turns.some((row) => row.id === "turn")).toBe(false)

  release()
  expect(await pending).toBe(true)
  const state = useApp.getState()
  expect(state.status).toMatchObject({ running: true, turn_id: "replacement" })
  expect(state.transcript.turns.some((row) => row.id === "turn")).toBe(false)
})

it("continues the failed turn after its acknowledgement without erasing a live continuation", async () => {
  fake.retryImpl = async () => {
    useApp.setState((state) => ({
      transcript: reduceEvents(state.transcript, [{
        thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 6, kind: "failure_continued",
        text: "Continuing from the failed step.", created_at: "2026-01-01T00:00:05Z",
      }]),
      status: { running: true, turn_id: "turn", started_at: "2026-01-01T00:00:01Z" },
    }))
  }
  expect(await useApp.getState().continueFailed("turn")).toBe(true)
  const state = useApp.getState()
  const blocks = state.transcript.agents.manager.blocks
  expect(fake.retries).toEqual([{ id: "thread", turnId: "turn" }])
  expect(fake.started).toEqual([])
  expect(blocks.filter((block) => block.kind === "notice")).toHaveLength(1)
  expect(blocks.some((block) => block.kind === "error")).toBe(false)
  expect(blocks.some((block) => block.kind === "tool" && block.tool?.result === "committed receipt")).toBe(true)
  expect(state.status.started_at).toBe("2026-01-01T00:00:01Z")
  expect(state.threads.find((row) => row.id === "thread")?.running).toBe(true)
})

it("clears stacked failure traces as soon as Retry is acknowledged", async () => {
  const stacked = reduceEvents(failed(), [
    {
      thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 6, kind: "generation_interrupted",
      message_id: "attempt-1", created_at: "2026-01-01T00:00:05Z",
      text: JSON.stringify({ reason: "model_error", detail: "Gateway request logging is temporarily unavailable.", recovery: "recovered" }),
    },
    {
      thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 7, kind: "failure_continued",
      text: "Continuing from the failed step.", created_at: "2026-01-01T00:00:06Z",
    },
    {
      thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 8, kind: "generation_interrupted",
      message_id: "attempt-2", created_at: "2026-01-01T00:00:07Z",
      text: JSON.stringify({ reason: "model_error", detail: "Gateway request logging is temporarily unavailable.", recovery: "recovered" }),
    },
    {
      thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 9, kind: "error",
      err: "Gateway request logging is temporarily unavailable. The request outcome is unknown.",
      created_at: "2026-01-01T00:00:08Z",
    },
  ])
  useApp.setState({
    transcript: stacked,
    turns: [{ id: "turn", thread_id: "thread", seq: 1, status: "error", user_text: "Inspect the assigned work.", final: "", provider_id: "", model: "", started_at: "2026-01-01T00:00:00Z", duration_ms: 8000 }],
  })
  expect(await useApp.getState().continueFailed("turn")).toBe(true)
  const blocks = useApp.getState().transcript.agents.manager.blocks
  expect(blocks.some((block) => block.kind === "error")).toBe(false)
  expect(blocks.some((block) => block.generation)).toBe(false)
  expect(blocks.filter((block) => block.text === "Continuing from the failed step.")).toHaveLength(0)
  expect(blocks.some((block) => block.kind === "tool" && block.tool?.result === "committed receipt")).toBe(true)
})

it.each(["done", "error"])("retains the new %s event when Retry is acknowledged after it", async (kind) => {
  fake.retryImpl = async () => {
    useApp.setState((state) => ({
      transcript: reduceEvents(state.transcript, [
        {
          thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 6, kind: "failure_continued",
          text: "Continuing from the failed step.", created_at: "2026-01-01T00:00:05Z",
        },
        {
          thread_id: "thread", turn_id: "turn", agent_id: "manager", seq: 7, kind,
          ...(kind === "error" ? { err: "The retry failed for a new reason." } : { text: "The retry finished." }),
          created_at: "2026-01-01T00:00:06Z",
        },
      ]),
      status: { running: false, turn_id: "turn" },
    }))
  }

  expect(await useApp.getState().continueFailed("turn")).toBe(true)
  const state = useApp.getState()
  expect(state.status).toEqual({ running: false, turn_id: "turn" })
  expect(state.threads.find((row) => row.id === "thread")?.running).toBe(false)
  expect(state.transcript.turns[0]).toMatchObject({ status: kind, completedSeq: 7 })
  expect(state.transcript.agents.manager.blocks).toContainEqual(expect.objectContaining({ kind: "notice", seq: 6 }))
  expect(state.transcript.agents.manager.blocks.filter((block) => block.kind === "error").map((block) => block.seq))
    .toEqual(kind === "error" ? [7] : [])
})

it("keeps the error card when continuation is refused", async () => {
  fake.retryImpl = async () => { throw new Error("unavailable") }
  expect(await useApp.getState().continueFailed("turn")).toBe(false)
  const blocks = useApp.getState().transcript.agents.manager.blocks
  expect(blocks.some((block) => block.kind === "error")).toBe(true)
  expect(blocks.some((block) => block.kind === "tool" && block.tool?.result === "committed receipt")).toBe(true)
  expect(useApp.getState().error).toBe("unavailable")
  expect(useApp.getState().status.running).toBe(false)
  expect(fake.started).toEqual([])
})

it("does not mark the conversation now on screen when the acknowledgement is late", async () => {
  let release!: () => void
  fake.retryImpl = () => new Promise((resolve) => { release = resolve })
  const pending = useApp.getState().continueFailed("turn")
  useApp.setState({ activeId: "other", status: { running: false } })
  release()
  expect(await pending).toBe(true)
  expect(useApp.getState().status.running).toBe(false)
  expect(useApp.getState().activeId).toBe("other")
  expect(useApp.getState().threads.find((row) => row.id === "thread")?.running).toBe(true)
})
