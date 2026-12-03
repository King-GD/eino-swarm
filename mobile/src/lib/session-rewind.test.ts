import { describe, expect, it } from "vitest"

import type { RemoteEvent, RemoteResponse } from "./rpc"
import { OpEvent, OpReady } from "./rpc"
import { applyPush, openView, prependOlder, type PhoneView } from "./session"

function ev(seq: number, kind: string, text = "", extra: Partial<RemoteEvent> = {}): RemoteEvent {
  return { thread_id: "t1", agent_id: "manager", seq, kind, text, created_at: "2026-01-01T00:00:00Z", ...extra }
}

function push(event: RemoteEvent): RemoteResponse {
  return { v: 1, id: "", ok: true, op: OpEvent, thread_id: "t1", seq: event.seq, event }
}

function ready(events: RemoteEvent[], more = false): RemoteResponse {
  return { v: 1, id: "", ok: true, op: OpReady, thread_id: "t1", seq: events.at(-1)?.seq ?? 0, more, events, status: { running: false } }
}

function opened(events: RemoteEvent[], more = false): PhoneView {
  return applyPush(openView({ id: "t1", title: "one" }), ready(events, more))
}

const texts = (view: PhoneView) => view.blocks.map((b) => b.text)

// Another client resent an earlier message. The phone has to drop what the
// host removed, or it keeps showing a conversation that no longer exists
// until the user leaves and reopens it.
describe("phone rewind", () => {
  it("drops the removed rows and the streaming answer when the host cuts", () => {
    let view = opened([ev(1, "user_message", "kept"), ev(2, "agent_message", "kept answer"), ev(3, "user_message", "removed")])
    view = applyPush(view, push(ev(0, "delta", "removed partial")))
    view = applyPush(view, push(ev(6, "rewound", "3")))
    expect(texts(view)).toEqual(["kept", "kept answer"])
    view = applyPush(view, push(ev(7, "user_message", "replacement")))
    view = applyPush(view, push(ev(6, "rewound", "3")))
    expect(texts(view)).toEqual(["kept", "kept answer", "replacement"])
    expect(view.lastSeq).toBe(7)
  })

  it("removes recalled turns from the navigation rail with their transcript", () => {
    const view = opened([
      ev(1, "user_message", "retained", { turn_id: "keep" }),
      ev(3, "user_message", "original", { turn_id: "old" }),
      ev(5, "user_message", "later", { turn_id: "later" }),
    ])
    const withPreviews = { ...view, detail: { ...view.detail!, turns: [
      { id: "keep", status: "done", user_text: "retained" },
      { id: "old", status: "done", user_text: "original" },
      { id: "later", status: "done", user_text: "later" },
    ] } }
    const after = applyPush(withPreviews, push(ev(8, "rewound", "3")))
    expect(after.detail?.turns?.map((turn) => turn.id)).toEqual(["keep"])
    expect(texts(after)).toEqual(["retained"])
  })

  it("still cuts when the host could not store the marker", () => {
    let view = opened([ev(1, "user_message", "kept"), ev(3, "user_message", "removed")])
    view = applyPush(view, push(ev(0, "rewound", "3")))
    expect(texts(view)).toEqual(["kept"])
  })

  it("pages the rows under a cut that removed everything loaded", () => {
    let view = opened([ev(5, "user_message", "removed")], true)
    view = applyPush(view, push(ev(9, "rewound", "4")))
    expect(texts(view)).toEqual([])
    expect(view.oldestSeq).toBe(4)
    expect(view.hasMore).toBe(true)
    view = prependOlder(view, [ev(2, "user_message", "older")], false)
    expect(texts(view)).toEqual(["older"])
  })

  it("applies a marker that arrives with a later snapshot to rows already loaded", () => {
    let view = opened([ev(1, "user_message", "kept"), ev(3, "user_message", "removed")])
    view = applyPush(view, ready([ev(6, "rewound", "3"), ev(7, "user_message", "replacement")]))
    expect(texts(view)).toEqual(["kept", "replacement"])
  })

  it("leaves newer rows alone when an older page carries an old marker", () => {
    let view = opened([ev(7, "user_message", "replacement")], true)
    view = prependOlder(view, [ev(1, "user_message", "kept"), ev(6, "rewound", "3")], false)
    expect(texts(view)).toEqual(["kept", "replacement"])
  })

  it.each([false, true])("keeps pre-input work of retained turns only (marker from ready: %s)", (viaReady) => {
    const removed = ev(2, "reasoning", "Discarded preparation", { turn_id: "removed" })
    const kept = ev(3, "reasoning", "Retained worker update", { turn_id: "keep" })
    const original = ev(4, "user_message", "Replaced input", { turn_id: "removed" })
    const marker = ev(6, "rewound", "4", { rewind_turns: ["removed"] })
    const replacement = ev(7, "user_message", "Replacement", { turn_id: "replacement" })
    const before = opened([removed, kept, original], true)
    let view: PhoneView = { ...before, detail: { ...before.detail!, turns: [
      { id: "keep", status: "done" }, { id: "removed", status: "done" },
    ] }, historyWork: [
      { from: 3, through: 3, agent_ids: ["manager"] },
      { from: 4, through: 5, agent_ids: ["manager"] },
    ] }
    view = viaReady ? applyPush(view, ready([marker, replacement])) : applyPush(applyPush(view, push(marker)), push(replacement))
    expect(texts(view)).toEqual(["Retained worker update", "Replacement"])
    expect(view.detail?.turns?.map(({ id }) => id)).toEqual(["keep"])
    expect(view.historyWork.map(({ from }) => from)).toEqual([3])
    expect(applyPush(view, push(removed))).toBe(view)
    view = prependOlder(view, [removed, ev(1, "user_message", "Earlier", { turn_id: "keep" })], false)
    expect(texts(view)).toEqual(["Earlier", "Retained worker update", "Replacement"])
  })

  it.each([false, true])("drops sparse old previews while keeping an already loaded replacement (marker from ready: %s)", (viaReady) => {
    const item = (id: string, seq: number) => ({ id, seq, status: "done" })
    const detail = { id: "t1", title: "one", turns: [item("kept", 1), item("removed-later", 3), item("replacement", 4)] }
    const replacement = ev(7, "user_message", "Replacement", { turn_id: "replacement" })
    const before = applyPush(openView(detail), ready([replacement]))
    const marker = ev(6, "rewound", "4", {
      rewind_from_turn: "removed-first", rewind_from_turn_seq: 2, rewind_through_turn_seq: 3,
    })
    const after = viaReady ? applyPush(before, ready([marker, replacement])) : applyPush(before, push(marker))
    expect(texts(after)).toEqual(["Replacement"])
    expect(after.detail?.turns?.map(({ id }) => id)).toEqual(["kept", "replacement"])
  })
})
