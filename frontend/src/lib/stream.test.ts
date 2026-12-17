import { beforeEach, describe, expect, it, vi } from "vitest"

import { KINDS, subscribeEvents } from "./stream"
import { GRAPH_ENRICHMENT_TRACE_KINDS } from "./transcript-trace"
import type { EventKind } from "./types"
import { subscribeTaskPanelEvents } from "./task-panel-events"
import { subscribeGraphEvents } from "./graph/events"

/** A stand-in for the browser's EventSource that records what was subscribed
 *  to and can deliver a named event. */
class FakeEventSource {
  static last: FakeEventSource
  static readonly CLOSED = 2
  readyState = 1
  onopen: (() => void) | null = null
  onerror: ((event?: Event) => void) | null = null
  closed = false
  listeners = new Map<string, (e: MessageEvent) => void>()

  constructor(readonly url: string) {
    FakeEventSource.last = this
  }

  addEventListener(kind: string, fn: (e: MessageEvent) => void) {
    this.listeners.set(kind, fn)
  }

  close() {
    this.closed = true
  }

  deliver(kind: string, data: unknown) {
    const event = new MessageEvent(kind, { data: JSON.stringify(data) })
    this.listeners.get(kind)?.(event)
    if (kind === "error") this.onerror?.(event)
  }
}

beforeEach(() => {
  vi.stubGlobal("EventSource", FakeEventSource)
})

// The wire contract, kept beside the Go test that freezes the same strings.
// A kind the app renders but does not subscribe to is the worst kind of bug:
// everything is stored, the trace shows it, and the screen never moves.
const wireKinds: EventKind[] = [
  "user_message",
  "agent_message",
  "reasoning",
  "reasoning_delta",
  "generation_started",
  "generation_completed",
  "generation_interrupted",
  "generation_recovered",
  "desktop_recovery",
  "engine_restore",
  "delta",
  "turn",
  "spawned",
  "finished",
  "tool_call",
  "builtin_tool",
  "tool_result",
  "ask_recovered",
  "tool_delta",
  "tool_call_delta",
  "steer",
  "task_message",
  "steer_retracted",
  "steer_revised",
  "steer_preempted",
  "cleanup",
  "workers_retained",
  "progress",
  "memory_review",
  "max_iterations",
  "max_iterations_continued",
  "workers_collection_resumed",
  "worker_progress",
  "workers_collection_declined",
  "model_retry",
  "model_backoff",
  "title",
  "decision",
  "composer_prediction",
  "session_memory",
  "done",
  "error",
  "resumed",
  "goal",
  "goal_progress",
  "goal_complete",
  "goal_continued",
  "goal_capped",
  "goal_idle",
  "goal_blocked",
  "goal_edited",
  "goal_resumed",
  "goal_session",
  "plan",
  "plan_updated",
  "plan_implemented",
  "plan_cancelled",
  "compacted",
  "usage",
  "rewound",
  "schedule",
  "schedule_fired",
  "schedule_skipped",
  "schedule_report",
  "schedule_cancelled",
]

describe("the event stream", () => {
  it("delivers verification status outside transcript replay and ignores malformed frames", () => {
    const onEvent = vi.fn()
    const onGoalVerification = vi.fn()
    const handlers = { onEvent, onGoalVerification }
    const stop = subscribeEvents("verified-task", handlers)
    const source = FakeEventSource.last
    source.deliver("goal_verification", { goal_verification: { state: "failed", exit_code: 3 } })
    source.deliver("goal_verification", { goal_verification: { state: "unrecognized" } })
    source.deliver("goal_verification", { goal_verification: null })
    stop()
    source.deliver("goal_verification", { goal_verification: { state: "passed" } })
    expect(onGoalVerification.mock.calls).toEqual([[{ state: "failed", exit_code: 3 }], [null]])
    expect(onEvent).not.toHaveBeenCalled()
  })

  it("delivers the named durable checklist event before completion", () => {
    const onEvent = vi.fn()
    const stop = subscribeEvents("goal-review", { onEvent })
    const payload = { thread_id: "goal-review", turn_id: "t", kind: "goal_progress", seq: 3, text: '{"items":[]}' }
    FakeEventSource.last.deliver("goal_progress", payload)
    expect(onEvent).toHaveBeenCalledWith(expect.objectContaining(payload))
    stop()
  })

  it.each([
    "graph_enrichment_retry",
    "graph_enrichment_review",
    "graph_enrichment_call",
    "graph_enrichment_parse",
    "model_attempt_rejected",
    "scheduled_tool_prose_rejected",
  ])("delivers the named desktop Trace diagnostic %s without adding a phone push kind", (kind) => {
    const onEvent = vi.fn()
    const onGraph = vi.fn()
    const stopGraph = subscribeGraphEvents("graph-trace", onGraph)
    const stop = subscribeEvents("graph-trace", { onEvent })
    const source = FakeEventSource.last
    const payload = { thread_id: "graph-trace", turn_id: "t", kind, seq: 3, text: '{"stage":"review"}' }
    onGraph.mockClear()
    try {
      source.deliver(kind, payload)
      expect(onEvent).toHaveBeenCalledExactlyOnceWith(payload)
      expect(onGraph).not.toHaveBeenCalled()
      expect(KINDS).not.toContain(kind)
    } finally {
      stop()
      stopGraph()
    }
  })

  it("keeps panel transport connected on a named model error but disconnects on network error", () => {
    const onEvent = vi.fn(), panelEvent = vi.fn()
    const stopPanel = subscribeTaskPanelEvents("model-error", panelEvent)
    const stop = subscribeEvents("model-error", { onEvent })
    const source = FakeEventSource.last
    source.onopen?.()
    source.deliver("error", { kind: "error", seq: 4, err: "model failure" })
    expect(onEvent).toHaveBeenCalledWith(expect.objectContaining({ kind: "error", seq: 4 }))
    expect(panelEvent).toHaveBeenLastCalledWith({ kind: "connection", connected: true })
    source.onerror?.(new Event("error"))
    expect(panelEvent).toHaveBeenLastCalledWith({ kind: "connection", connected: false })
    stop(); stopPanel()
  })
  it("shares panel updates without consuming transcript events or another connection", () => {
    const onEvent = vi.fn(), panelEvent = vi.fn()
    const stopPanel = subscribeTaskPanelEvents("multiplex", panelEvent)
    const stop = subscribeEvents("multiplex", { onEvent })
    const source = FakeEventSource.last
    source.onopen?.()
    source.deliver("panel_ready", { panels: [], cursor: 17 })
    source.deliver("panel_update", { thread_id: "multiplex", panel_id: "p", cursor: 18, revision: 2, kind: "snapshot", state: { count: 3 }, seq: 999 })
    source.deliver("panel_error", { error: "private failure body" })
    expect(source.url).toBe("/api/threads/multiplex/events?panels=1&graph=1")
    expect(onEvent).not.toHaveBeenCalled()
    expect(panelEvent).toHaveBeenCalledWith({ kind: "ready", panels: [], cursor: 17 })
    expect(panelEvent).toHaveBeenCalledWith(expect.objectContaining({ kind: "update" }))
    expect(panelEvent).toHaveBeenCalledWith({ kind: "error", error: "Panel state unavailable" })
    stop()
    const count = panelEvent.mock.calls.length
    source.deliver("panel_ready", { panels: [], cursor: 99 })
    expect(panelEvent).toHaveBeenCalledTimes(count)
    stopPanel()
  })
  it("delivers valid graph revisions independently of the transcript", () => {
    const onEvent = vi.fn(), graphEvent = vi.fn()
    const unsubscribe = subscribeGraphEvents("ledger", graphEvent)
    const close = subscribeEvents("ledger", { onEvent })
    const source = FakeEventSource.last
    expect(source.url).toContain("graph=1")
    source.onopen?.()
    source.deliver("graph_updated", { thread_id: "foreign", revision: 4 })
    source.deliver("graph_updated", { thread_id: "ledger", revision: -1 })
    source.deliver("graph_updated", { thread_id: "ledger", revision: 0, owner_id: 5 })
    source.deliver("graph_updated", { thread_id: "ledger", revision: 4 })
    source.deliver("graph_updated", { thread_id: "ledger", revision: 4, preview: true })
    source.deliver("graph_updated", { thread_id: "ledger", revision: 0, owner_id: "moved" })
    expect(graphEvent.mock.calls).toEqual([
      [{ kind: "connection", connected: false }],
      [{ kind: "connection", connected: true }],
      [{ kind: "revision", revision: 4 }],
      [{ kind: "preview", revision: 4 }],
      [{ kind: "revision", revision: 0, ownerId: "moved" }],
    ])
    expect(onEvent).not.toHaveBeenCalled()
    close()
    source.deliver("graph_updated", { thread_id: "ledger", revision: 5 })
    expect(graphEvent).toHaveBeenLastCalledWith({ kind: "connection", connected: false })
    unsubscribe()
  })
  it("subscribes to every kind the server sends", () => {
    subscribeEvents("th_1", { onEvent: vi.fn() })
    expect([...FakeEventSource.last.listeners.keys()]).toEqual([
      ...KINDS, ...GRAPH_ENRICHMENT_TRACE_KINDS, "model_attempt_rejected", "scheduled_tool_prose_rejected", "ready", "goal_verification", "panel_ready", "panel_update", "panel_error", "graph_updated",
    ])
    for (const kind of wireKinds) {
      expect(KINDS).toContain(kind)
      expect(FakeEventSource.last.listeners.has(kind)).toBe(true)
    }
  })

  it("delivers a review that lands after the turn has finished", () => {
    const onEvent = vi.fn()
    subscribeEvents("th_1", { onEvent })
    FakeEventSource.last.deliver("done", { kind: "done", seq: 27 })
    FakeEventSource.last.deliver("memory_review", {
      kind: "memory_review",
      seq: 28,
      text: '{"changed":true}',
    })
    expect(onEvent.mock.calls.map(([ev]) => ev.kind)).toEqual([
      "done",
      "memory_review",
    ])
  })

  it("delivers a generated title after the turn has finished", () => {
    const onEvent = vi.fn()
    subscribeEvents("th_1", { onEvent })
    FakeEventSource.last.deliver("done", { kind: "done", seq: 40 })
    FakeEventSource.last.deliver("title", {
      kind: "title",
      seq: 41,
      agent_id: "title-namer",
      text: "Weekly status",
    })
    expect(onEvent.mock.calls.map(([ev]) => ev.kind)).toEqual(["done", "title"])
  })

  it("delivers native interface diagnostics live after the task finishes", () => {
    const onEvent = vi.fn()
    subscribeEvents("th_1", { onEvent })
    FakeEventSource.last.deliver("done", { kind: "done", seq: 12 })
    FakeEventSource.last.deliver("desktop_recovery", {
      kind: "desktop_recovery", seq: 13, agent_id: "", text: '{"phase":"recovered"}',
    })
    expect(onEvent.mock.calls.map(([event]) => event.kind)).toEqual(["done", "desktop_recovery"])
    expect(onEvent.mock.calls[1][0]).toMatchObject({ seq: 13, agent_id: "", text: '{"phase":"recovered"}' })
  })

  it("delivers engine restoration metadata by its actual named SSE listener", () => {
    const onEvent = vi.fn()
    subscribeEvents("th_1", { onEvent })
    FakeEventSource.last.deliver("engine_restore", { kind: "engine_restore", seq: 13, turn_id: "turn", text: '{"phase":"restored","duration_ms":8,"scanned_events":50,"checkpoint_reads":1}' })
    expect(onEvent).toHaveBeenCalledOnce()
    expect(onEvent.mock.calls[0][0]).toMatchObject({ kind: "engine_restore", seq: 13, turn_id: "turn" })
  })

  it("delivers a worker collection Stop decision by its actual named SSE listener", () => {
    const onEvent = vi.fn()
    subscribeEvents("thread", { onEvent })
    expect(KINDS).toContain("workers_collection_declined")
    expect(FakeEventSource.last.listeners.has("workers_collection_declined")).toBe(true)
    FakeEventSource.last.deliver("workers_collection_declined", {
      seq: 14, turn_id: "turn", agent_id: "manager", text: '{"wait_id":"wait-1"}',
    })
    expect(onEvent).toHaveBeenCalledOnce()
    expect(onEvent.mock.calls[0][0]).toMatchObject({ kind: "workers_collection_declined", seq: 14, turn_id: "turn" })
  })

  // The event name is the authority: a payload whose kind disagrees with the
  // name it arrived under would be folded in as the wrong thing.
  it("trusts the event name over the payload", () => {
    const onEvent = vi.fn()
    subscribeEvents("th_1", { onEvent })
    FakeEventSource.last.deliver("cleanup", { kind: "done", seq: 5 })
    expect(onEvent.mock.calls[0][0].kind).toBe("cleanup")
  })

  it("resumes from where the app left off", () => {
    subscribeEvents("th_1", { onEvent: vi.fn() }, 12)
    expect(FakeEventSource.last.url).toBe("/api/threads/th_1/events?since=12&panels=1&graph=1")
  })

  it("closes the connection when the caller unsubscribes", () => {
    const onClose = vi.fn()
    const onEvent = vi.fn()
    const onReady = vi.fn()
    const stop = subscribeEvents("th_1", { onEvent, onReady, onClose })
    const old = FakeEventSource.last
    stop()
    expect(old.closed).toBe(true)
    expect(onClose).toHaveBeenCalledWith("closed")
    old.deliver("error", { kind: "error", seq: 13 })
    old.deliver("ready", { seq: 13, status: { running: true } })
    expect(onEvent).not.toHaveBeenCalled()
    expect(onReady).not.toHaveBeenCalled()
  })

  // A connection that dropped on its own is retried by the browser; only a
  // connection that is closed for good is worth telling the UI about.
  it("reports only a terminal failure, and not after a deliberate close", () => {
    const onClose = vi.fn()
    const stop = subscribeEvents("th_1", { onEvent: vi.fn(), onClose })
    FakeEventSource.last.readyState = 1
    FakeEventSource.last.onerror?.()
    expect(onClose).not.toHaveBeenCalled()

    FakeEventSource.last.readyState = FakeEventSource.CLOSED
    FakeEventSource.last.onerror?.()
    expect(onClose).toHaveBeenCalledWith("error")

    onClose.mockClear()
    stop()
    FakeEventSource.last.onerror?.()
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})

it("delivers interrupted and recovered generations through the actual named SSE subscription", () => {
  const onEvent = vi.fn()
  subscribeEvents("thread", { onEvent })
  for (const kind of ["generation_interrupted", "generation_recovered"]) {
    FakeEventSource.last.deliver(kind, { kind, message_id: "output", seq: kind === "generation_interrupted" ? 2 : 3 })
  }
  expect(onEvent.mock.calls.map(([event]) => [event.kind, event.message_id])).toEqual([
    ["generation_interrupted", "output"], ["generation_recovered", "output"],
  ])
})

it("delivers checkpoint-verified ask recovery through its actual named SSE listener", () => {
  const onEvent = vi.fn()
  subscribeEvents("thread", { onEvent })
  const recovery = { kind: "ask_recovered", seq: 5, thread_id: "thread", turn_id: "turn", agent_id: "manager", tool_call_id: "original", text: '{"questions":[]}' }
  FakeEventSource.last.deliver("ask_recovered", recovery)
  expect(onEvent).toHaveBeenCalledTimes(1)
  expect(onEvent).toHaveBeenCalledWith(recovery)
})
