import { describe, expect, it } from "vitest"

import type { RemoteEvent, RemoteResponse, ThreadDetail, WatchStatus } from "./rpc"
import { OpEvent, OpReady } from "./rpc"
import { hasPhoneHistoryContent } from "./phone-history"
import { quietScheduleTurns, scheduleHistoryWork } from "./schedule"
import { applyOpenDetail, applyPush, emptyView, markRunning, openView, prependOlder } from "./session"
import { managerBlocks, phoneAgents } from "./transcript"

function detail(partial?: Partial<ThreadDetail>): ThreadDetail {
  return { id: "t1", title: "one", ...partial }
}

function ev(partial: Partial<RemoteEvent> & Pick<RemoteEvent, "kind" | "seq">): RemoteEvent {
  return {
    thread_id: "t1",
    text: "",
    created_at: "2026-01-01T00:00:00Z",
    ...partial,
  }
}

function push(event: RemoteEvent, thread_id = "t1"): RemoteResponse {
  return {
    v: 1,
    id: "",
    ok: true,
    op: OpEvent,
    thread_id,
    seq: event.seq,
    event,
  }
}

function ready(partial?: Partial<RemoteResponse>): RemoteResponse {
  return {
    v: 1,
    id: "",
    ok: true,
    op: OpReady,
    thread_id: "t1",
    seq: 0,
    status: { running: false },
    ...partial,
  }
}

describe("phone watch session", () => {
  it("keeps the current verification state across ready, live, and history", () => {
    const initial = detail({ goal: "Confirm the result" })
    const update = (seq: number, goal_verification: WatchStatus["goal_verification"]) => ({
      ...push(ev({ seq, kind: "tool_result", turn_id: "turn" })),
      status: { goal_verification },
    })
    const snapshot: WatchStatus = { running: true, goal_verification: { state: "pending" } }
    let view = openView(initial)
    view = applyPush(view, update(9, { state: "failed", exit_code: 5 }))
    view = applyPush(view, ready({ seq: 10, status: snapshot }))
    expect(view.detail?.goal_verification).toEqual({ state: "pending" })
    view = applyPush(view, update(12, { state: "failed", exit_code: 3 }))
    expect(view.detail?.goal_verification).toEqual({ state: "failed", exit_code: 3 })
    view = applyPush(view, update(11, { state: "passed" }))
    expect(view.detail?.goal_verification).toEqual({ state: "failed", exit_code: 3 })
    view = prependOlder(view, [ev({ seq: 1, kind: "goal", text: "older goal" })], false)
    expect(view.detail?.goal_verification).toEqual({ state: "failed", exit_code: 3 })
    view = applyPush(view, { ...push(ev({ seq: 13, kind: "done", turn_id: "turn" })), status: { running: false } })
    expect(view.detail?.goal_verification).toEqual({ state: "failed", exit_code: 3 })
    view = applyPush(view, update(14, null))
    expect(view.detail?.goal_verification).toBeNull()
  })

  it("keeps both completion times when an earlier scheduled turn is paged in", () => {
    let view = applyPush(openView(detail()), ready({ seq: 6, more: true, events: [
      ev({ seq: 5, kind: "agent_message", turn_id: "second", text: "newer result" }),
      ev({ seq: 6, kind: "done", turn_id: "second", created_at: "2026-10-08T02:03:04Z" }),
    ] }))
    view = prependOlder(view, [
      ev({ seq: 1, kind: "user_message", turn_id: "first", text: "This turn is a scheduled check." }),
      ev({ seq: 2, kind: "agent_message", turn_id: "first", text: "older result" }),
      ev({ seq: 3, kind: "done", turn_id: "first", created_at: "2026-10-08T01:01:02Z" }),
    ], false)
    expect(managerBlocks(view.blocks).map((b) => [b.kind, b.text])).toEqual([
      ["answer", "older result"], ["turn_end", "2026-10-08T01:01:02Z"],
      ["answer", "newer result"], ["turn_end", "2026-10-08T02:03:04Z"],
    ])
  })

  it("rebuilds worker identity and separate log after older pages load", () => {
    let view = applyPush(openView(detail()), ready({
      seq: 5, more: true,
      events: [
        ev({ seq: 4, kind: "agent_message", agent_id: "manager", text: "manager answer" }),
        ev({ seq: 5, kind: "finished", agent_id: "w1", text: "done" }),
      ],
    }))
    view = prependOlder(view, [
      ev({ seq: 1, kind: "spawned", agent_id: "w1", role: "reader", text: "" }),
      ev({ seq: 2, kind: "reasoning", agent_id: "w1", text: "read evidence" }),
      ev({ seq: 3, kind: "agent_message", agent_id: "w1", text: "worker answer" }),
    ], false)
    expect(managerBlocks(view.blocks).map((b) => b.text)).toEqual(["manager answer"])
    expect(phoneAgents(view.blocks)).toMatchObject([{
      id: "w1", role: "reader", status: "done",
      blocks: [{ kind: "spawn" }, { kind: "reasoning" }, { kind: "answer", text: "worker answer" }],
    }])
  })

  it("keeps simultaneous manager and worker live text while paging older history", () => {
    let view = applyPush(openView(detail()), ready({ seq: 2, more: true,
      events: [ev({ seq: 2, kind: "spawned", agent_id: "w1", role: "reader" })],
    }))
    view = applyPush(view, push(ev({ seq: 0, kind: "delta", agent_id: "manager", text: "manager live" })))
    view = applyPush(view, push(ev({ seq: 0, kind: "delta", agent_id: "w1", text: "worker live" })))
    const liveIds = view.blocks.filter((block) => block.streaming).map((block) => block.id)
    view = prependOlder(view, [ev({ seq: 1, kind: "user_message", text: "request" })], false)
    expect(managerBlocks(view.blocks).find((b) => b.kind === "answer"))
      .toMatchObject({ text: "manager live", streaming: true })
    expect(phoneAgents(view.blocks)[0].blocks.find((b) => b.kind === "answer"))
      .toMatchObject({ text: "worker live", streaming: true })
    expect(view.blocks.filter((block) => block.streaming).map((block) => block.id)).toEqual(liveIds)
    view = applyPush(view, push(ev({ seq: 0, kind: "delta", agent_id: "manager", text: "manager live, continued" })))
    view = applyPush(view, push(ev({ seq: 0, kind: "delta", agent_id: "w1", text: "worker live, continued" })))
    expect(view.blocks.filter((block) => block.streaming).map((block) => block.id)).toEqual(liveIds)
    expect(new Set(view.blocks.map((block) => block.id)).size).toBe(view.blocks.length)
    view = applyPush(view, ready({ seq: 4, events: [
      ev({ seq: 3, kind: "agent_message", agent_id: "manager", text: "manager live, continued" }),
      ev({ seq: 4, kind: "agent_message", agent_id: "w1", text: "worker live, continued" }),
    ] }))
    expect(managerBlocks(view.blocks).filter((block) => block.kind === "answer").map((block) => block.text))
      .toEqual(["manager live, continued"])
    expect(phoneAgents(view.blocks)[0].blocks.filter((block) => block.kind === "answer").map((block) => block.text))
      .toEqual(["worker live, continued"])
    expect(new Set(view.blocks.map((block) => block.id)).size).toBe(view.blocks.length)
  })
  it("does not paint catch-up until ready, then folds it in one shot", () => {
    let view = openView(detail())
    view = applyPush(view, push(ev({ seq: 1, kind: "user_message", text: "hi" })))
    expect(view.blocks).toEqual([])
    expect(view.queued).toHaveLength(1)
    view = applyPush(view, ready({ seq: 1 }))
    expect(view.blocks).toHaveLength(1)
    expect(view.lastSeq).toBe(1)
    expect(view.caughtUp).toBe(true)
    expect(view.queued).toEqual([])
    expect(applyPush(emptyView(), push(ev({ seq: 1, kind: "user_message", text: "hi" }))).blocks).toEqual([])
  })

  it("only applies the newer queue from a duplicated or already covered watch event", () => {
    const terminal = ev({ seq: 5, kind: "done", turn_id: "ended" })
    const before = { followups: [{ id: "queued", seq: 1, text: "waiting" }], followup_snapshot: { epoch: "pc", seq: 1 } }
    const newer = { running: true, turn_id: "unrelated", followups: [], followup_snapshot: { epoch: "pc", seq: 2 } }
    const setup = ready({ seq: 5, events: [terminal], status: before })
    const delivered = applyPush(openView(detail()), setup)
    const update = { ...push(terminal), status: newer }
    const duplicate = applyPush(delivered, update)
    const buffered = applyPush(openView(detail()), update)
    const covered = applyPush(buffered, setup)

    expect(duplicate.events).toBe(delivered.events)
    expect(duplicate.blocks).toBe(delivered.blocks)
    expect(duplicate.detail).toBe(delivered.detail)
    expect(duplicate.followups).toEqual([])
    expect(covered.events).toEqual(delivered.events)
    expect(covered.blocks).toEqual(delivered.blocks)
    expect(covered.detail?.running).toBeUndefined()
    expect(covered.followups).toEqual([])
    expect(applyPush(delivered, { ...update, status: { followups: [] } })).toBe(delivered)
  })

  it("keeps a listing stub until watch ready so a tap is not a freeze", () => {
    const stub = openView(detail({ title: "parked", waiting: true }))
    expect(stub.caughtUp).toBe(false)
    const opened = applyOpenDetail(stub, detail({ title: "parked", waiting: true, goal: "keep going" }))
    expect(opened.detail?.goal).toBe("keep going")
    expect(opened.caughtUp).toBe(false)
    expect(opened.blocks).toEqual([])
    const other = applyOpenDetail(opened, detail({ id: "t2", title: "other" }))
    expect(other.threadId).toBe("t2")
    expect(other.detail?.title).toBe("other")
    expect(applyOpenDetail(emptyView(), detail()).threadId).toBe("t1")
  })

  it("paints ready.events in one shot without a replay", () => {
    const view = applyPush(
      openView(detail()),
      ready({
        seq: 3,
        more: true,
        events: [
          ev({ seq: 2, kind: "user_message", text: "mid" }),
          ev({ seq: 3, kind: "agent_message", text: "tail" }),
        ],
      }),
    )
    expect(view.blocks.map((b) => b.text)).toEqual(["mid", "tail"])
    expect(view.oldestSeq).toBe(2)
    expect(view.lastSeq).toBe(3)
    expect(view.hasMore).toBe(true)
    expect(view.caughtUp).toBe(true)
  })

  it("pages when the live-edge snapshot is not seq 1 even if ready omits more", () => {
    const view = applyPush(
      openView(detail()),
      ready({
        seq: 24,
        events: [
          ev({ seq: 20, kind: "user_message", text: "mid" }),
          ev({ seq: 24, kind: "agent_message", text: "tail" }),
        ],
      }),
    )
    expect(view.hasMore).toBe(true)
    expect(view.oldestSeq).toBe(20)
  })

  it("ignores another thread and duplicate seq", () => {
    let view = applyPush(openView(detail()), ready({ seq: 0 }))
    view = applyPush(view, push(ev({ seq: 2, kind: "user_message", text: "a" })))
    view = applyPush(view, push(ev({ seq: 2, kind: "user_message", text: "a" })))
    view = applyPush(view, push(ev({ seq: 3, kind: "delta", text: "nope" }), "other"))
    expect(view.blocks).toHaveLength(1)
    expect(view.lastSeq).toBe(2)
  })

  it("tracks running, title, goal and plan from the same kinds as desktop", () => {
    let view = openView(detail())
    view = applyPush(view, {
      v: 1,
      id: "",
      ok: true,
      op: OpReady,
      thread_id: "t1",
      seq: 4,
      status: { running: true, turn_id: "tu", awaiting_answer: false },
    })
    expect(view.detail?.running?.turn_id).toBe("tu")
    view = applyPush(view, push(ev({ seq: 5, kind: "title", text: "named" })))
    expect(view.detail?.title).toBe("named")
    view = applyPush(view, push(ev({ seq: 6, kind: "goal", text: "objective" })))
    expect(view.detail?.goal_on).toBe(true)
    view = applyPush(view, push(ev({ seq: 7, kind: "plan", text: "steps" })))
    expect(view.detail?.plan_on).toBe(true)
    view = applyPush(view, push(ev({ seq: 8, kind: "done" })))
    expect(view.detail?.running).toBeUndefined()
    view = markRunning(view)
    expect(view.detail?.running?.thread_id).toBe("t1")
  })

  it("keeps a parked wait and a standing goal after done so the phone is not idle", () => {
    let view = applyPush(
      openView(detail({ goal: "keep going", goal_on: true })),
      ready({
        seq: 1,
        status: {
          running: false,
          waiting: true,
          wake: { id: "sch_1", title: "wake", next_run_at: "2026-09-21T02:00:00Z" },
        },
      }),
    )
    expect(view.detail?.waiting).toBe(true)
    expect(view.detail?.wake?.id).toBe("sch_1")
    view = applyPush(
      view,
      push(
        ev({
          seq: 2,
          kind: "schedule",
          text: JSON.stringify({
            id: "sch_1",
            kind: "thread",
            status: "active",
            next_run_at: "2026-09-21T04:00:00Z",
          }),
        }),
      ),
    )
    expect(view.detail?.wake?.next_run_at).toBe("2026-09-21T04:00:00Z")
    view = applyPush(view, push(ev({ seq: 3, kind: "goal_complete", text: "done" })))
    expect(view.detail?.goal_on).toBe(true)
    expect(view.detail?.goal_complete).toBe(true)
    view = applyPush(view, push(ev({ seq: 4, kind: "done" })))
    expect(view.detail?.running).toBeUndefined()
    expect(view.detail?.waiting).toBe(true)
    expect(view.detail?.wake?.id).toBe("sch_1")
    view = applyPush(view, {
      v: 1,
      id: "",
      ok: true,
      op: OpEvent,
      thread_id: "t1",
      seq: 6,
      event: ev({ seq: 6, kind: "schedule_fired", text: "sch_1" }),
      status: { running: true, waiting: false, turn_id: "tu2" },
    })
    expect(view.detail?.waiting).toBe(false)
    expect(view.detail?.running?.turn_id).toBe("tu2")
  })

  it("updates both check times when a live check ends and when its watch reconnects", () => {
    const wake = { id: "sch_1", next_run_at: "2026-09-21T02:00:00Z" }
    let view = applyPush(openView(detail()), ready({
      status: { waiting: true, wake },
    }))
    expect(view.detail?.wake?.last_run_at).toBeUndefined()
    view = applyPush(view, push(ev({ seq: 1, kind: "schedule_fired", turn_id: "run", text: wake.id })))
    view = applyPush(view, push(ev({ seq: 2, kind: "schedule_report", turn_id: "run", text: `{"findings":"","quiet":true}` })))
    const checked = { ...wake, last_run_at: "2026-09-21T02:00:00Z", next_run_at: "2026-09-21T02:05:00Z" }
    view = applyPush(view, {
      ...push(ev({ seq: 3, kind: "done", turn_id: "run" })),
      status: { waiting: true, wake: checked },
    })
    expect(view.detail?.wake).toMatchObject(checked)

    const reconnected = { ...checked, last_run_at: "2026-09-21T02:03:00Z", next_run_at: "2026-09-21T02:08:00Z" }
    view = applyPush(view, ready({ seq: 7, status: { waiting: true, wake: reconnected } }))
    expect(view.detail?.wake).toMatchObject(reconnected)

    // An arm notice has no last_run_at. It must preserve the currently displayed check for the same wait.
    const rearmed = { ...wake, next_run_at: "2026-09-21T02:10:00Z" }
    view = applyPush(view, push(ev({ seq: 8, kind: "schedule", text: JSON.stringify(rearmed) })))
    expect(view.detail?.wake).toMatchObject({ ...rearmed, last_run_at: reconnected.last_run_at })

    // The active wait can change to one that has never run.
    const fresh = { id: "sch_2", next_run_at: "2026-09-21T02:09:00Z" }
    view = applyPush(view, ready({ seq: 9, status: { waiting: true, wake: fresh } }))
    expect(view.detail?.wake).toMatchObject(fresh)
    expect(view.detail?.wake?.last_run_at).toBeUndefined()
  })

  it("keeps quiet scheduled work out of the phone conversation on live and reopened watches", () => {
    const findings = [
      ev({ seq: 1, kind: "schedule_fired", turn_id: "findings", text: "Scheduled check." }),
      ev({ seq: 2, kind: "tool_call", turn_id: "findings", text: 'report_schedule({"findings":"The export changed."})' }),
      ev({ seq: 3, kind: "schedule_report", turn_id: "findings", text: '{"findings":"The export changed.","quiet":false}' }),
      ev({ seq: 4, kind: "done", turn_id: "findings" }),
    ]
    const silent = [
      ev({ seq: 5, kind: "schedule_fired", turn_id: "quiet", text: "Scheduled check." }),
      ev({ seq: 6, kind: "tool_call", turn_id: "quiet", tool_call_id: "exec", text: "exec({})" }),
      ev({ seq: 7, kind: "tool_result", turn_id: "quiet", tool_call_id: "exec", text: "exit code 0" }),
      ev({ seq: 8, kind: "tool_call", turn_id: "quiet", tool_call_id: "report", text: 'report_schedule({"findings":""})' }),
      ev({ seq: 9, kind: "schedule_report", turn_id: "quiet", text: '{"findings":"","quiet":true}' }),
      ev({ seq: 10, kind: "done", turn_id: "quiet" }),
    ]
    let live = applyPush(openView(detail()), ready({ seq: 4, events: findings }))
    for (const event of silent) live = applyPush(live, push(event))
    live = applyPush(live, push(ev({ seq: 0, kind: "delta", turn_id: "quiet", text: "Not a new finding." })))
    const quietWork = { from: 6, through: 7, agent_ids: ["manager"] }
    const tail = applyPush(openView(detail()), ready({
      seq: 10,
      more: true,
      events: silent.filter((event) => event.seq < quietWork.from || event.seq > quietWork.through),
      history_work: [quietWork],
    }))
    expect(hasPhoneHistoryContent(tail.blocks)).toBe(false)
    expect(scheduleHistoryWork(tail.historyWork, tail.blocks, quietScheduleTurns(tail.blocks))).toEqual([])
    const reopened = prependOlder(tail, findings, false)

    for (const view of [live, reopened]) {
      expect(managerBlocks(view.blocks).filter((block) => block.turnId === "quiet")).toEqual([])
      expect(managerBlocks(view.blocks)).toEqual(expect.arrayContaining([expect.objectContaining({ text: "The export changed." })]))
      expect(view.events.some((event) => event.turn_id === "quiet" && event.kind === "schedule_report")).toBe(true)
    }
  })

  it("keeps findings when a later report changes the outcome of the same scheduled check", () => {
    const turn_id = "scheduled"
    let view = applyPush(openView(detail()), ready())
    for (const event of [
      ev({ seq: 1, turn_id, kind: "schedule_fired", text: "Scheduled check." }),
      ev({ seq: 2, turn_id, kind: "schedule_report", text: '{"findings":"","quiet":true}' }),
      ev({ seq: 3, turn_id, kind: "tool_call", text: 'report_schedule({"findings":"The status changed."})' }),
      ev({ seq: 4, turn_id, kind: "schedule_report", text: '{"findings":"The status changed.","quiet":false}' }),
      ev({ seq: 5, turn_id, kind: "done" }),
    ]) view = applyPush(view, push(event))

    expect(managerBlocks(view.blocks).map((block) => block.text).filter(Boolean)).toContain("The status changed.")
  })

  it("keeps a seen scheduled result through empty reports, completion and reopening", () => {
    const turn_id = "scheduled"
    const reported = [
      ev({ seq: 1, turn_id, kind: "schedule_fired", text: "Scheduled check." }),
      ev({ seq: 2, turn_id, kind: "reasoning", text: "Compare the last two runs." }),
      ev({ seq: 3, turn_id, kind: "agent_message", text: "Both runs finished successfully." }),
      ev({ seq: 4, turn_id, kind: "schedule_report", text: '{"findings":"","quiet":true}' }),
      ev({ seq: 5, turn_id, kind: "schedule_report", text: '{"findings":"","quiet":true}' }),
    ]
    let live = applyPush(openView(detail()), ready())
    for (const event of reported) live = applyPush(live, push(event))
    const text = (view: typeof live) => managerBlocks(view.blocks).map((row) => row.text)
    const expected = expect.arrayContaining(["Compare the last two runs.", "Both runs finished successfully."])
    expect(text(live)).toEqual(expected)

    const terminal = { ...ev({ seq: 6, turn_id, kind: "done" }), schedule_quiet: false }
    expect(text(applyPush(live, push(terminal)))).toEqual(expected)
    const reopened = applyPush(openView(detail()), ready({ seq: 6, events: [terminal], more: true }))
    expect(text(prependOlder(reopened, reported, false))).toEqual(expected)
  })

  it("preserves a failed check with an earlier empty report and hides an unwatched success", () => {
    const turn_id = "scheduled"
    const reported = [
      ev({ seq: 1, turn_id, kind: "schedule_fired", text: "Scheduled check." }),
      ev({ seq: 2, turn_id, kind: "agent_message", text: "The first probe passed." }),
      ev({ seq: 3, turn_id, kind: "schedule_report", text: '{"findings":"","quiet":true}' }),
    ]
    const replay = (terminal: RemoteEvent) => managerBlocks(applyPush(openView(detail()),
      ready({ seq: terminal.seq, events: [...reported, terminal] })).blocks).map((row) => row.text)
    expect(replay(ev({ seq: 4, turn_id, kind: "error", err: "The next probe timed out." })))
      .toEqual(expect.arrayContaining(["The first probe passed.", "The next probe timed out."]))
    const silent = { ...ev({ seq: 4, turn_id, kind: "done", text: "The first probe passed." }), schedule_quiet: true }
    expect(replay(silent)).toEqual([])
  })

  it("opens hasMore from ready and prepends older events above the viewport", () => {
    let view = applyPush(
      openView(detail()),
      ready({
        seq: 4,
        more: true,
        events: [ev({ seq: 4, kind: "user_message", text: "now" })],
      }),
    )
    expect(view.hasMore).toBe(true)
    expect(view.oldestSeq).toBe(4)
    view = prependOlder(
      view,
      [ev({ seq: 2, kind: "user_message", text: "old" }), ev({ seq: 4, kind: "user_message", text: "dup" })],
      false,
    )
    expect(view.hasMore).toBe(false)
    expect(view.oldestSeq).toBe(2)
    expect(view.blocks.map((b) => b.text)).toEqual(["old", "now"])
    view = prependOlder(view, [ev({ seq: 2, kind: "user_message", text: "old" })], true)
    expect(view.hasMore).toBe(false)
    view = { ...view, hasMore: true, oldestSeq: 8 }
    view = prependOlder(view, [], true, 3)
    expect(view.hasMore).toBe(true)
    expect(view.oldestSeq).toBe(3)
    view = applyPush(view, ready({ seq: 8, status: { running: false } }))
    expect(view.hasMore).toBe(true)
    expect(view.oldestSeq).toBe(2)
  })

  it("does not walk a log cursor forward on a later empty ready", () => {
    let view = applyPush(openView(detail()), ready({ seq: 4, more: true, events: [] }))
    expect(view.oldestSeq).toBe(5)
    view = prependOlder(view, [], true, 3)
    expect(view.oldestSeq).toBe(3)
    view = applyPush(view, ready({ seq: 8, more: true, events: [] }))
    expect(view.hasMore).toBe(true)
    expect(view.oldestSeq).toBe(3)
  })

  it("keeps a log cursor when ready has more but no last-turn rows", () => {
    const view = applyPush(openView(detail()), ready({ seq: 4, more: true, events: [] }))
    expect(view.caughtUp).toBe(true)
    expect(view.hasMore).toBe(true)
    expect(view.oldestSeq).toBe(5)
    expect(view.blocks).toEqual([])
  })

  it("keeps a live streaming answer when older rows are prepended", () => {
    let view = applyPush(openView(detail()), ready({ seq: 0 }))
    view = applyPush(view, push(ev({ seq: 3, kind: "user_message", text: "q" })))
    view = applyPush(view, push(ev({ seq: 0, kind: "delta", text: "partial" })))
    view = prependOlder(view, [ev({ seq: 1, kind: "user_message", text: "prev" })], true)
    expect(view.blocks.map((b) => b.text)).toEqual(["prev", "q", "partial"])
    expect(view.blocks[2]?.streaming).toBe(true)
  })

  it("drops another thread's older page", () => {
    let view = applyPush(
      openView(detail()),
      ready({ seq: 4, events: [ev({ seq: 4, kind: "user_message", text: "now" })] }),
    )
    view = prependOlder(
      view,
      [ev({ seq: 1, kind: "user_message", text: "nope", thread_id: "other" })],
      true,
      1,
    )
    expect(view.blocks.map((b) => b.text)).toEqual(["now"])
    expect(view.hasMore).toBe(true)
    expect(view.oldestSeq).toBe(1)
  })
})

it.each([true, false])("retains a generation receipt through live/history overlap and paging (history first: %s)", (historyFirst) => {
  const thought = ev({ seq: 2, kind: "reasoning", agent_id: "worker", message_id: "old", text: "unfinished" })
  const stop = ev({ seq: 3, kind: "generation_interrupted", agent_id: "worker", message_id: "old", text: JSON.stringify({ reason: "engine_restart", recovery: "pending" }) })
  const resume = ev({ seq: 4, kind: "generation_recovered", agent_id: "worker", message_id: "old", text: JSON.stringify({ reason: "engine_restart", recovery: "recovered" }) })
  let view = applyPush(openView(detail()), ready({ seq: historyFirst ? 4 : 1, more: true, events: historyFirst ? [thought, stop, resume] : [ev({ seq: 1, kind: "spawned", agent_id: "worker" })], status: { running: true } }))
  for (const row of [thought, stop, resume]) view = applyPush(view, push(row))
  view = applyPush(view, push(ev({ seq: 0, kind: "reasoning_delta", agent_id: "worker", message_id: "new", text: "new output" })))
  view = prependOlder(view, [ev({ seq: 1, kind: "spawned", agent_id: "worker" })], false)
  expect(view.blocks.filter((b) => b.kind === "reasoning").map((b) => [b.messageId, Boolean(b.streaming)])).toEqual([["old", false], ["new", true]])
  expect(view.blocks.filter((b) => b.generation)).toHaveLength(1)
  expect(view.blocks.find((b) => b.generation)?.generation?.recovery).toBe("recovered")
  expect(phoneAgents(view.blocks)[0].status).toBe("running")
})

it("applies an unseen lower-sequence interruption once after newer work and never reopens it while paging", () => {
  let view = applyPush(openView(detail()), ready({ seq: 5, events: [ev({ seq: 5, kind: "spawned", agent_id: "worker" })], status: { running: true } }))
  view = applyPush(view, push(ev({ seq: 0, kind: "reasoning_delta", agent_id: "worker", message_id: "old", text: "unfinished" })))
  const stop = ev({ seq: 3, kind: "generation_interrupted", agent_id: "worker", message_id: "old", text: JSON.stringify({ reason: "unknown", recovery: "pending" }) })
  view = applyPush(view, push(stop))
  view = applyPush(view, push(stop))
  view = prependOlder(view, [ev({ seq: 1, kind: "user_message", text: "request" })], false)
  expect(view.blocks.find((b) => b.messageId === "old" && b.kind === "reasoning")?.streaming).toBe(false)
  expect(view.blocks.filter((b) => b.generation)).toHaveLength(1)
})

it("orders an unseen lower-sequence finish before the replacement spawn and live output", () => {
  let view = applyPush(openView(detail()), ready({ seq: 8, events: [ev({ seq: 8, kind: "spawned", agent_id: "worker" })], status: { running: true } }))
  view = applyPush(view, push(ev({ seq: 0, kind: "reasoning_delta", agent_id: "worker", message_id: "replacement", text: "running" })))
  view = applyPush(view, push(ev({ seq: 7, kind: "finished", agent_id: "worker", text: "older finished attempt" })))
  expect(phoneAgents(view.blocks)[0].status).toBe("running")
  expect(view.blocks.find((b) => b.messageId === "replacement")?.streaming).toBe(true)
})

it("keeps the current turn running when an older unseen terminal arrives with its generation history", () => {
  let view = applyPush(openView(detail()), ready({ seq: 8, events: [ev({ seq: 8, kind: "turn", agent_id: "manager", turn_id: "new-turn" })], status: { running: true, turn_id: "new-turn" } }))
  view = applyPush(view, push(ev({ seq: 7, kind: "done", agent_id: "manager", turn_id: "old-turn" })))
  expect(view.detail?.running?.turn_id).toBe("new-turn")
  expect(view.events.filter((row) => row.seq === 7)).toHaveLength(1)
})

it("folds an unseen earlier watch event without applying its old running controls", () => {
  const initial = applyPush(openView(detail()), ready({
    seq: 8,
    events: [ev({ seq: 8, kind: "turn", agent_id: "manager", turn_id: "current" })],
    status: { running: true, turn_id: "current", awaiting_continue: true },
  }))
  const late = ev({ seq: 7, kind: "done", agent_id: "manager", turn_id: "prior" })
  const changed = applyPush(initial, { ...push(late), status: { running: false } })

  expect(changed.events.map((row) => row.seq)).toEqual([7, 8])
  expect(changed.detail?.running).toMatchObject({ turn_id: "current", awaiting_continue: true })
  expect(changed.lastSeq).toBe(8)
})

it("separates the current Retry attempt from both older errors and later worker receipts", () => {
  let view = applyPush(openView(detail()), ready({ seq: 4 }))
  view = applyPush(view, push(ev({ seq: 8, kind: "failure_continued", agent_id: "manager", turn_id: "same-turn" })))
  view = applyPush(view, push(ev({ seq: 11, kind: "finished", agent_id: "worker", turn_id: "same-turn" })))
  const oldAttempt = ev({ seq: 7, kind: "error", agent_id: "manager", turn_id: "same-turn", err: "Original request failed." })
  view = applyPush(view, { ...push(oldAttempt), status: { running: false, retryable_turn_id: "same-turn" } })
  expect(view.events.map((row) => row.seq)).toEqual([7, 8, 11])
  expect(view.detail?.running?.turn_id).toBe("same-turn")
  expect(view.retryableTurnId).toBeUndefined()

  const currentAttempt = ev({ seq: 10, kind: "error", agent_id: "manager", turn_id: "same-turn", err: "Continued request failed." })
  view = applyPush(view, { ...push(currentAttempt), status: { running: false, retryable_turn_id: "same-turn" } })
  expect(view.events.map((row) => row.seq)).toEqual([7, 8, 10, 11])
  expect(view.detail?.running).toBeUndefined()
  expect(view.retryableTurnId).toBe("same-turn")
})

it("shows workers that are still running outside the first page without moving Earlier", () => {
  const secret = "launch instruction stays off the phone"
  let view = applyPush(openView(detail()), ready({
    seq: 30,
    more: true,
    history_before: 20,
    events: [
      ev({ seq: 28, kind: "agent_message", text: "latest report" }),
      ev({ seq: 29, kind: "done", created_at: "2026-11-24T02:57:46Z" }),
    ],
    roster: [
      ev({ seq: 4, kind: "spawned", agent_id: "w1", role: "scanner", text: secret }),
      ev({ seq: 5, kind: "spawned", agent_id: "w2", role: "reader", text: secret }),
    ],
  }))
  expect(view.oldestSeq).toBe(20)
  expect(view.lastSeq).toBe(30)
  expect(view.hasMore).toBe(true)
  expect(view.events.map((row) => row.seq)).toEqual([28, 29])
  expect(managerBlocks(view.blocks).map((block) => block.text)).toEqual([
    "latest report",
    "2026-11-24T02:57:46Z",
  ])
  expect(view.blocks.some((block) => block.text.includes(secret))).toBe(false)
  expect(phoneAgents(view.blocks)).toMatchObject([
    { id: "w1", role: "scanner", status: "running" },
    { id: "w2", role: "reader", status: "running" },
  ])

  const cleared = applyPush(view, ready({
    seq: 30, more: true, history_before: 20, roster: [],
    events: [
      ev({ seq: 28, kind: "agent_message", text: "latest report" }),
      ev({ seq: 29, kind: "done", created_at: "2026-11-24T02:57:46Z" }),
    ],
  }))
  expect(phoneAgents(cleared.blocks)).toEqual([])
  expect(cleared.oldestSeq).toBe(20)

  view = applyPush(view, push(ev({ seq: 4, kind: "spawned", agent_id: "w1", role: "scanner", text: secret })))
  expect(view.oldestSeq).toBe(20)
  expect(view.events.some((row) => row.seq === 4)).toBe(false)

  view = applyPush(view, push(ev({ seq: 31, kind: "tool_call", agent_id: "w1", tool_call_id: "c1", text: "read({})" })))
  expect(phoneAgents(view.blocks).find((agent) => agent.id === "w1")?.blocks.some((block) => block.kind === "tool")).toBe(true)
  expect(managerBlocks(view.blocks).some((block) => block.kind === "tool")).toBe(false)
  expect(view.oldestSeq).toBe(20)

  view = applyPush(view, ready({ seq: 31, more: true, history_before: 20 }))
  expect(phoneAgents(view.blocks).map((agent) => agent.status)).toEqual(["running", "running"])

  view = applyPush(view, push(ev({ seq: 32, kind: "finished", agent_id: "w1" })))
  expect(phoneAgents(view.blocks)).toMatchObject([
    { id: "w1", status: "done" },
    { id: "w2", status: "running" },
  ])
  expect(view.oldestSeq).toBe(20)
})

it("appends a live row after a stored rewind without rebuilding the older roster", () => {
  const oldWorker = ev({ seq: 2, kind: "spawned", agent_id: "reader", role: "reader" })
  const deleted = ev({ seq: 6, kind: "agent_message", text: "discarded", turn_id: "removed" })
  const cut = ev({ seq: 7, kind: "rewound", text: "6", rewind_turns: ["removed"] })
  const view = applyPush(openView(detail()), ready({
    seq: 7, events: [deleted, cut], roster: [oldWorker], more: true, history_before: 5,
  }))
  const newRow = ev({ seq: 8, kind: "agent_message", text: "replacement", turn_id: "replacement" })
  const next = applyPush(view, push(newRow))

  expect(view.events).toEqual([cut])
  expect(next.events).toEqual([cut, newRow])
  expect(next.roster).toBe(view.roster)
  expect(next.oldestSeq).toBe(5)
  expect(next.lastSeq).toBe(8)
  expect(managerBlocks(next.blocks).map((block) => block.text)).toEqual(["replacement"])
  expect(phoneAgents(next.blocks)).toMatchObject([{ id: "reader", status: "running" }])
  expect(applyPush(next, push(newRow))).toBe(next)
  expect(applyPush(next, push(deleted))).toBe(next)
})

it("keeps a sparse earlier row while treating a sidecar event as already represented", () => {
  const sidecar = ev({ seq: 10, kind: "spawned", agent_id: "reader", role: "reader" })
  const answer = ev({ seq: 7, kind: "agent_message", text: "answer" })
  const initial = applyPush(openView(detail()), ready({ seq: 9, events: [answer], roster: [sidecar] }))
  expect(applyPush(initial, push(sidecar))).toBe(initial)

  const gap = ev({ seq: 8, kind: "user_message", text: "late input" })
  const filled = applyPush(initial, push(gap))
  expect(filled.events.map((row) => row.seq)).toEqual([7, 8])
  expect(filled.lastSeq).toBe(9)
  expect(filled.roster).toEqual([sidecar])
})

it("keeps a timed-out worker failed without moving Earlier or reviving it", () => {
  const timeout = "swarm: agent w1 exceeded timeout 1s (1 consecutive watchdog failures): context deadline exceeded"
  let view = applyPush(openView(detail()), ready({
    seq: 30, more: true, history_before: 20,
    events: [ev({ seq: 28, kind: "agent_message", text: "latest report" })],
    roster: [
      ev({ seq: 4, kind: "spawned", agent_id: "w1", role: "scanner" }),
      ev({ seq: 5, kind: "spawned", agent_id: "w2", role: "reader" }),
    ],
  }))
  view = applyPush(view, push(ev({ seq: 31, kind: "finished", agent_id: "w1", err: timeout })))
  expect(phoneAgents(view.blocks)).toMatchObject([
    { id: "w1", status: "failed" },
    { id: "w2", status: "running" },
  ])
  expect(view.oldestSeq).toBe(20)
  expect(view.events.map((row) => row.seq)).toEqual([28, 31])

  view = applyPush(view, push(ev({ seq: 32, kind: "error", agent_id: "manager", text: "scheduled check failed" })))
  expect(phoneAgents(view.blocks).map((agent) => agent.status)).toEqual(["failed", "running"])
  expect(view.oldestSeq).toBe(20)

  view = applyPush(view, ready({
    seq: 30, more: true, history_before: 20,
    events: [ev({ seq: 28, kind: "agent_message", text: "latest report" })],
    roster: [
      ev({ seq: 4, kind: "spawned", agent_id: "w1", role: "scanner" }),
      ev({ seq: 5, kind: "spawned", agent_id: "w2", role: "reader" }),
    ],
  }))
  expect(phoneAgents(view.blocks).map((agent) => agent.status)).toEqual(["failed", "running"])
  expect(view.oldestSeq).toBe(20)
  expect(view.roster.map((row) => row.seq)).toEqual([4, 5])

  view = applyPush(view, ready({
    seq: 32, more: true, history_before: 20,
    events: [
      ev({ seq: 28, kind: "agent_message", text: "latest report" }),
      ev({ seq: 31, kind: "finished", agent_id: "w1", err: timeout }),
    ],
    roster: [ev({ seq: 5, kind: "spawned", agent_id: "w2", role: "reader" })],
  }))
  expect(phoneAgents(view.blocks).find((agent) => agent.id === "w1")?.status).toBe("failed")
  expect(phoneAgents(view.blocks).find((agent) => agent.id === "w2")?.status).toBe("running")
  expect(view.roster.map((row) => row.seq)).toEqual([5])
  expect(view.oldestSeq).toBe(20)
})

it("keeps a later hosted-tool thought on its own segment when older history is prepended", () => {
  let view = applyPush(openView(detail()), ready({
    seq: 3, more: true,
    events: [
      ev({ seq: 2, kind: "reasoning", message_id: "output", reasoning_segment: 0, text: "Need the first lookup." }),
      ev({ seq: 3, kind: "builtin_tool", text: JSON.stringify({ type: "aigateway.tool", request_id: "req", id: "lookup-a", tool_name: "inventory_lookup", status: "started" }) }),
    ],
  }))
  view = applyPush(view, push(ev({ seq: 0, kind: "reasoning_delta", message_id: "output", reasoning_segment: 1, text: "Need a second lookup." })))
  view = prependOlder(view, [ev({ seq: 1, kind: "user_message", text: "look up" })], true)
  expect(view.blocks.filter((block) => block.kind === "reasoning").map((block) => [block.text, block.reasoningSegment])).toEqual([
    ["Need the first lookup.", 0],
    ["Need a second lookup.", 1],
  ])
})

it("drops a rewound running worker and does not duplicate it when Earlier arrives", () => {
  let view = applyPush(openView(detail()), ready({
    seq: 30, more: true, history_before: 20,
    events: [ev({ seq: 28, kind: "agent_message", text: "latest report" })],
    roster: [
      ev({ seq: 4, kind: "spawned", agent_id: "w1", role: "scanner", text: "secret instruction" }),
      ev({ seq: 8, kind: "spawned", agent_id: "w2", role: "reader" }),
    ],
  }))
  view = applyPush(view, push(ev({ seq: 0, kind: "rewound", text: "6" })))
  expect(phoneAgents(view.blocks)).toMatchObject([{ id: "w1", role: "scanner", status: "running" }])
  expect(view.blocks.some((block) => block.text.includes("secret instruction"))).toBe(false)

  view = prependOlder(view, [
    ev({ seq: 4, kind: "spawned", agent_id: "w1", role: "scanner", text: "secret instruction" }),
  ], true, 4)
  expect(view.oldestSeq).toBe(4)
  expect(view.roster).toEqual([])
  expect(phoneAgents(view.blocks).find((agent) => agent.id === "w1")?.blocks.filter((block) => block.kind === "spawn")).toHaveLength(1)
  expect(view.blocks.some((block) => block.text.includes("secret instruction"))).toBe(false)
})
