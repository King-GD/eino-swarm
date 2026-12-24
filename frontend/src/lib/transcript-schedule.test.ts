import { describe, expect, it } from "vitest"

import {
  MANAGER_ID,
  emptyTranscript,
  reduceEvents,
  type TranscriptState,
} from "./transcript"
import { applyScheduleEvent } from "./transcript-schedule"
import type { SwarmEvent } from "./types"

let seq = 0
function ev(partial: Partial<SwarmEvent> & { kind: string }): SwarmEvent {
  const stored = partial.kind !== "delta" && partial.kind !== "reasoning_delta"
  return {
    thread_id: "th_1",
    turn_id: partial.turn_id ?? "tn_1",
    seq: partial.seq ?? (stored ? ++seq : 0),
    kind: partial.kind,
    agent_id: partial.agent_id ?? MANAGER_ID,
    role: partial.role,
    text: partial.text,
    schedule_quiet: partial.schedule_quiet,
    schedule_prompt: partial.schedule_prompt,
    tool_call_id: partial.tool_call_id,
    err: partial.err,
    images: partial.images,
    created_at: partial.created_at ?? new Date(1700000000000 + seq * 1000).toISOString(),
  }
}

function fold(events: SwarmEvent[], from?: TranscriptState) {
  return reduceEvents(from ?? emptyTranscript(), events)
}

function manager(state: TranscriptState) {
  return state.agents[MANAGER_ID]
}

function chatKinds(state: TranscriptState, turnId: string) {
  return Object.values(state.agents).flatMap((agent) =>
    agent.blocks.filter((b) => b.turnId === turnId),
  )
}

it("keeps a human message that resembles a different turn's schedule cue", () => {
  const text = "This turn is a scheduled check. Please compare the results."
  const state = fold([
    ev({ kind: "user_message", turn_id: "tn_human", text }),
    ev({ kind: "schedule_fired", turn_id: "tn_schedule" }),
    ev({ kind: "user_message", turn_id: "tn_schedule", text: "This turn is a scheduled check. Synthetic input." }),
  ])
  expect(chatKinds(state, "tn_human")).toContainEqual(expect.objectContaining({ kind: "user", text }))
  expect(chatKinds(state, "tn_schedule").some((row) => row.kind === "user")).toBe(false)
})

describe("scheduled-task transcript notices", () => {
  it("arms a wait as a manager notice without dumping the payload or a user bubble", () => {
    const payload = JSON.stringify({
      id: "sch_ab12",
      kind: "thread",
      title: "wake",
      next_run_at: "2026-09-19T02:00:00.000Z",
    })
    const handled = emptyTranscript()
    expect(
      applyScheduleEvent(handled, ev({ kind: "schedule", text: payload })),
    ).toBe(true)
    const state = fold([ev({ kind: "schedule", text: payload })])
    const [row] = manager(state).blocks
    expect(row.kind).toBe("notice")
    expect(row.text).toBe("A wait is armed.")
    expect(row.detail).toBe("sch_ab12")
    expect(row.kind).not.toBe("user")
    expect(row.text).not.toMatch(/sch_ab12|next_run_at|"kind"|wake/)
    expect(JSON.stringify(state)).not.toMatch(/CI|deploy|GitHub/)
  })

  it("keeps one armed chip when the same wait is armed twice in one turn", () => {
    const payload = JSON.stringify({ id: "sch_ab12", kind: "thread" })
    const state = fold([
      ev({ kind: "schedule", turn_id: "tn_1", text: payload }),
      ev({ kind: "schedule", turn_id: "tn_1", text: payload }),
    ])
    const armed = manager(state).blocks.filter((b) => b.text === "A wait is armed.")
    expect(armed).toHaveLength(1)
    expect(armed[0]?.detail).toBe("sch_ab12")
  })

  it("arms the same wait again on a later turn", () => {
    const payload = JSON.stringify({ id: "sch_ab12", kind: "thread" })
    const state = fold([
      ev({ kind: "schedule", turn_id: "tn_1", text: payload }),
      ev({ kind: "schedule", turn_id: "tn_2", text: payload }),
    ])
    expect(manager(state).blocks.filter((b) => b.text === "A wait is armed.")).toHaveLength(2)
  })

  it("shows a new armed chip after a cancel in the same turn", () => {
    const payload = JSON.stringify({ id: "sch_ab12", kind: "thread" })
    const state = fold([
      ev({ kind: "schedule", turn_id: "tn_1", text: payload }),
      ev({ kind: "schedule_cancelled", turn_id: "tn_1", text: "sch_ab12" }),
      ev({ kind: "schedule", turn_id: "tn_1", text: payload }),
    ])
    const texts = manager(state).blocks.map((b) => b.text)
    expect(texts).toEqual([
      "A wait is armed.",
      "A wait was cancelled.",
      "A wait is armed.",
    ])
  })

  it("marks the conversation working when a wait fires, without a user bubble", () => {
    const started = "2026-01-01T00:00:00.000Z"
    const handled = emptyTranscript()
    expect(
      applyScheduleEvent(
        handled,
        ev({ kind: "schedule_fired", turn_id: "tn_2", created_at: started, text: "Scheduled check." }),
      ),
    ).toBe(true)
    const state = fold([
      ev({
        kind: "schedule_fired",
        turn_id: "tn_2",
        created_at: started,
        text: "Scheduled check.",
      }),
    ])
    expect(state.running).toBe(true)
    expect(state.turns.at(-1)).toMatchObject({
      id: "tn_2",
      status: "running",
      startedAt: started,
    })
    const [row] = manager(state).blocks
    expect(row.kind).toBe("notice")
    expect(row.text).toBe("Scheduled check.")
    expect(row.kind).not.toBe("user")
    expect(row.text).not.toMatch(/This turn is a scheduled check/)
  })

  it("falls back to the fired chip when the event has no text", () => {
    const state = fold([ev({ kind: "schedule_fired", text: "" })])
    expect(manager(state).blocks[0].text).toBe("Scheduled check.")
  })

  it("keeps schedule_skipped off the chat list", () => {
    const handled = emptyTranscript()
    expect(applyScheduleEvent(handled, ev({ kind: "schedule_skipped", text: "busy" }))).toBe(
      true,
    )
    const state = fold([ev({ kind: "schedule_skipped", text: "busy" })])
    expect(state.agents[MANAGER_ID]?.blocks ?? []).toEqual([])
    expect(state.running).toBe(false)
  })

  it("notices a cancelled wait without showing the raw id", () => {
    const handled = emptyTranscript()
    expect(
      applyScheduleEvent(handled, ev({ kind: "schedule_cancelled", text: "sch_ab12" })),
    ).toBe(true)
    const state = fold([ev({ kind: "schedule_cancelled", text: "sch_ab12" })])
    const [row] = manager(state).blocks
    expect(row.kind).toBe("notice")
    expect(row.kind).not.toBe("user")
    expect(row.text).toBe("A wait was cancelled.")
    expect(row.text).not.toBe("sch_ab12")
    expect(row.detail).toBe("sch_ab12")
  })

  it("keeps an empty report on screen while running, then hides an unattended success", () => {
    const fired = fold([
      ev({ kind: "schedule_fired", turn_id: "tn_q", text: "Scheduled check." }),
      ev({ kind: "reasoning", turn_id: "tn_q", text: "checking" }),
      ev({ kind: "tool_call", turn_id: "tn_q", text: "exec({})", tool_call_id: "c1" }),
      ev({ kind: "tool_result", turn_id: "tn_q", text: "{}", tool_call_id: "c1" }),
      ev({ kind: "agent_message", turn_id: "tn_q", text: "nothing to report" }),
    ])
    expect(chatKinds(fired, "tn_q").some((b) => b.kind === "notice")).toBe(true)
    expect(chatKinds(fired, "tn_q").some((b) => b.kind === "answer")).toBe(true)

    const previousQuiet = fired.quietTurns
    const reported = fold(
      [
        ev({
          kind: "schedule_report",
          turn_id: "tn_q",
          text: JSON.stringify({ findings: "", quiet: true }),
        }),
      ],
      fired,
    )
    expect(reported.running).toBe(true)
    expect(chatKinds(reported, "tn_q")).toEqual(chatKinds(fired, "tn_q"))
    expect(reported.quietTurns ?? []).not.toContain("tn_q")
    const quiet = fold([ev({ kind: "done", turn_id: "tn_q", schedule_quiet: true })], reported)
    expect(applyScheduleEvent(emptyTranscript(), ev({ kind: "schedule_report", text: "{}" }))).toBe(
      true,
    )
    expect(quiet.quietTurns).toContain("tn_q")
    expect(quiet.turns.find((t) => t.id === "tn_q")?.quiet).toBe(true)
    expect(previousQuiet === quiet.quietTurns).toBe(false)
    const leftover = chatKinds(quiet, "tn_q")
    expect(leftover.filter((b) => ["user", "answer", "tool", "reasoning", "notice"].includes(b.kind))).toEqual(
      [],
    )

    const remembered = quiet.quietTurns
    const later = fold(
      [
        ev({ kind: "delta", turn_id: "tn_q", text: "still writing" }),
        ev({ kind: "agent_message", turn_id: "tn_q", text: "still writing" }),
        ev({ kind: "user_message", turn_id: "tn_q", text: "This turn is a scheduled check.\n\nContinue the wait." }),
        ev({ kind: "reasoning", turn_id: "tn_q", text: "more thought" }),
        ev({ kind: "tool_call", turn_id: "tn_q", text: "exec({})", tool_call_id: "c2" }),
        ev({ kind: "memory_review", turn_id: "tn_q", text: '{"err":"review refused"}' }),
      ],
      quiet,
    )
    const grown = chatKinds(later, "tn_q").filter((b) =>
      !b.quiet && ["user", "answer", "tool", "reasoning", "notice"].includes(b.kind),
    )
    expect(grown).toEqual([])
    expect(later.quietTurns).not.toBe(remembered)
    expect(JSON.stringify(later)).not.toMatch(/CI|deploy|GitHub/)
  })

  it.each([
    { terminal: { kind: "done", schedule_quiet: false }, status: "done" },
    { terminal: { kind: "error", err: "HTTP 503" }, status: "error" },
    { terminal: { kind: "error", err: "interrupted" }, status: "cancelled" },
  ])("retains recorded work and late review after an empty report ending in $status", ({ terminal, status }) => {
    const state = fold([
      ev({ kind: "schedule_fired" }),
      ev({ kind: "reasoning", text: "Inspection started" }),
      ev({ kind: "agent_message", text: "Inspection passed" }),
      ev({ kind: "schedule_report", text: '{"findings":"","quiet":true}' }),
      ev({ kind: "schedule_report", text: '{"findings":"","quiet":true}' }),
      ev(terminal),
      ev({ kind: "memory_review", text: '{"err":"review refused"}' }),
    ])
    expect(state.running).toBe(false)
    expect(state.turns.at(-1)).toMatchObject({ status })
    expect(state.quietTurns ?? []).not.toContain("tn_1")
    expect(manager(state).blocks).toEqual(expect.arrayContaining([
      expect.objectContaining({ kind: "reasoning", text: "Inspection started" }),
      expect.objectContaining({ kind: "answer", text: "Inspection passed" }),
      expect.objectContaining({ kind: "notice", review: expect.objectContaining({ err: "review refused" }) }),
    ]))
  })

  it("honors presentation metadata on a terminal-only page", () => {
    const state = fold([ev({ kind: "done", schedule_quiet: true, text: "Final answer" })])
    expect(state.turns.at(-1)).toMatchObject({ quiet: true, status: "done" })
  })

  it("keeps the fired chip and the reply when findings are non-empty", () => {
    const state = fold([
      ev({ kind: "schedule_fired", turn_id: "tn_f", text: "Scheduled check." }),
      ev({ kind: "agent_message", turn_id: "tn_f", text: "one thing changed" }),
      ev({
        kind: "schedule_report",
        turn_id: "tn_f",
        text: JSON.stringify({ findings: "one thing changed", quiet: false }),
      }),
    ])
    const blocks = chatKinds(state, "tn_f")
    expect(blocks.map((b) => b.kind)).toEqual(["notice", "answer"])
    expect(blocks[0].text).toBe("Scheduled check.")
    expect(blocks[1].text).toBe("one thing changed")
    expect(state.quietTurns ?? []).not.toContain("tn_f")
    expect(state.turns.find((t) => t.id === "tn_f")?.quiet).not.toBe(true)
    expect(blocks.some((b) => b.kind === "user")).toBe(false)
    expect(JSON.stringify(state)).not.toMatch(/This turn is a scheduled check/)
  })

  it("does not treat an empty-findings report without quiet as a findings turn", () => {
    const state = fold([
      ev({ kind: "schedule_fired", turn_id: "tn_e", text: "Scheduled check." }),
      ev({ kind: "agent_message", turn_id: "tn_e", text: "noise" }),
      ev({
        kind: "schedule_report",
        turn_id: "tn_e",
        text: JSON.stringify({ findings: "   ", quiet: false }),
      }),
      ev({ kind: "done", turn_id: "tn_e", text: "legacy final" }),
    ])
    expect(state.quietTurns).toContain("tn_e")
    expect(chatKinds(state, "tn_e").filter((b) => b.kind === "answer")).toEqual([])
  })

  it("hides a legacy successful empty report when its fire is on an older page", () => {
    const page = [
      ev({ kind: "agent_message", text: "The check passed" }),
      ev({ kind: "schedule_report", text: '{"findings":"","quiet":true}' }),
    ]
    const active = fold(page)
    expect(manager(active).blocks[0]?.text).toBe("The check passed")
    const finished = fold([ev({ kind: "done", text: "The check passed" })], active)
    expect(finished.quietTurns).toContain("tn_1")
    expect(manager(finished).blocks).toEqual([])
  })

  it("quiets a scheduled turn that finished empty without a report", () => {
    const quiet = fold([
      ev({ kind: "schedule_fired", turn_id: "tn_q", text: "Scheduled check." }),
      ev({ kind: "done", turn_id: "tn_q", text: "" }),
    ])
    expect(quiet.quietTurns ?? []).toContain("tn_q")
    expect(quiet.turns.find((t) => t.id === "tn_q")?.quiet).toBe(true)
    const leftover = (manager(quiet).blocks ?? []).filter((b) => b.turnId === "tn_q")
    expect(
      leftover.filter((b) => ["notice", "user", "answer", "tool", "reasoning"].includes(b.kind)),
    ).toEqual([])

    const later = fold(
      [
        ev({ kind: "delta", turn_id: "tn_q", text: "late" }),
        ev({ kind: "agent_message", turn_id: "tn_q", text: "late" }),
      ],
      quiet,
    )
    expect(
      chatKinds(later, "tn_q").filter((b) =>
        ["notice", "user", "answer", "tool", "reasoning"].includes(b.kind),
      ),
    ).toEqual([])
  })

  it("quiets a scheduled turn whose done text is only whitespace", () => {
    const quiet = fold([
      ev({ kind: "schedule_fired", turn_id: "tn_w", text: "Scheduled check." }),
      ev({ kind: "done", turn_id: "tn_w", text: "  \n" }),
    ])
    expect(quiet.quietTurns ?? []).toContain("tn_w")
    expect(chatKinds(quiet, "tn_w").filter((b) => b.kind === "notice")).toEqual([])
  })

  it("keeps the fired chip when an omitted report still has a final", () => {
    const state = fold([
      ev({ kind: "schedule_fired", turn_id: "tn_f", text: "Scheduled check." }),
      ev({ kind: "done", turn_id: "tn_f", text: "one thing changed" }),
    ])
    const blocks = chatKinds(state, "tn_f")
    expect(blocks.map((b) => b.kind)).toEqual(["notice"])
    expect(blocks[0].text).toBe("Scheduled check.")
    expect(state.quietTurns ?? []).not.toContain("tn_f")
    expect(state.turns.find((t) => t.id === "tn_f")?.quiet).not.toBe(true)
  })

  it("does not quiet an ordinary empty done", () => {
    const state = fold([
      ev({ kind: "user_message", turn_id: "tn_o", text: "hello" }),
      ev({ kind: "done", turn_id: "tn_o", text: "" }),
    ])
    expect(state.quietTurns ?? []).not.toContain("tn_o")
    expect(state.turns.find((t) => t.id === "tn_o")?.quiet).not.toBe(true)
    expect(chatKinds(state, "tn_o").some((b) => b.kind === "user")).toBe(true)
  })

  it("keeps an armed wait when that human turn's done is empty", () => {
    const state = fold([
      ev({
        kind: "schedule",
        turn_id: "tn_a",
        text: JSON.stringify({ id: "sch_ab12", kind: "thread", next_run_at: "2026-09-19T02:00:00.000Z" }),
      }),
      ev({ kind: "done", turn_id: "tn_a", text: "" }),
    ])
    const blocks = chatKinds(state, "tn_a")
    expect(blocks.some((b) => b.kind === "notice" && b.text === "A wait is armed.")).toBe(true)
    expect(state.quietTurns ?? []).not.toContain("tn_a")
    expect(state.turns.find((t) => t.id === "tn_a")?.quiet).not.toBe(true)
  })

  it("keeps the fired chip when findings already reported then done is empty", () => {
    const state = fold([
      ev({ kind: "schedule_fired", turn_id: "tn_f", text: "Scheduled check." }),
      ev({ kind: "agent_message", turn_id: "tn_f", text: "one thing changed" }),
      ev({
        kind: "schedule_report",
        turn_id: "tn_f",
        text: JSON.stringify({ findings: "one thing changed", quiet: false }),
      }),
      ev({ kind: "done", turn_id: "tn_f", text: "" }),
    ])
    const blocks = chatKinds(state, "tn_f")
    expect(blocks.map((b) => b.kind)).toEqual(["notice", "answer"])
    expect(blocks[0].text).toBe("Scheduled check.")
    expect(state.quietTurns ?? []).not.toContain("tn_f")
    expect(state.turns.find((t) => t.id === "tn_f")?.quiet).not.toBe(true)
  })

  it("retains each schedule_fired event's immutable schedule_prompt snapshot on its notice block", () => {
    const state = fold([
      ev({ kind: "schedule_fired", turn_id: "tn_1", text: "Scheduled check.", schedule_prompt: "  Check build queue.  " }),
      ev({ kind: "done", turn_id: "tn_1", text: "Build queue green." }),
      ev({ kind: "schedule_fired", turn_id: "tn_2", text: "Scheduled check.", schedule_prompt: "Check release tags." }),
      ev({ kind: "done", turn_id: "tn_2", text: "No new tags." }),
      ev({ kind: "schedule_fired", turn_id: "tn_3", text: "Scheduled check.", schedule_prompt: "   " }),
    ])
    const fired = manager(state).blocks.filter((b) => b.scheduleFired)
    expect(fired.map((b) => ({ turnId: b.turnId, prompt: b.schedulePrompt }))).toEqual([
      { turnId: "tn_1", prompt: "Check build queue." },
      { turnId: "tn_2", prompt: "Check release tags." },
      { turnId: "tn_3", prompt: undefined },
    ])
  })
})
