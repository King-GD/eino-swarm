import { afterEach, expect, it } from "vitest"
import { MockHost, MockLink } from "./mock-link"
import { OpOpen, OpWatch, type RemoteResponse } from "./rpc"

const originalURL = location.href
const target = { expected_turn_id: "iteration-turn", continue_pause_id: "iteration-pause" }
afterEach(() => history.replaceState(null, "", originalURL))

for (const proceed of [true, false]) {
  it(`keeps the original paused turn when the phone chooses continue=${proceed}`, async () => {
    history.replaceState(null, "", "/?mock=1&tick=0&history=iteration-limit")
    const host = new MockHost(0)
    const link = new MockLink(host)
    const frames: RemoteResponse[] = []
    link.onPush = (frame) => frames.push(frame)
    try {
      const ready = await link.rpc({ op: OpWatch, thread_id: "t-live", include_detail: true })
      expect(ready.status).toMatchObject({ running: true, awaiting_continue: true, continue_pause_id: target.continue_pause_id })
      expect(ready.detail?.running?.awaiting_continue).toBe(true)
      const pause = ready.events?.find((event) => event.kind === "max_iterations")
      expect(pause?.turn_id).toBe(target.expected_turn_id)
      expect(JSON.parse(pause!.text)).toEqual({ limit: 6, extend_by: 24, continue_pause_id: target.continue_pause_id })
      expect(await link.rpc({ op: "continue", thread_id: "t-live", continue: proceed, ...target })).toMatchObject({ ok: true })
      expect(frames.flatMap((frame) => frame.event ? [frame.event] : []).every((event) => event.turn_id === "iteration-turn")).toBe(true)
      expect(frames.some((frame) => frame.event?.kind === "user_message")).toBe(false)
      expect(frames.some((frame) => frame.event?.kind === "max_iterations_continued")).toBe(proceed)
      expect(frames.at(-1)?.event).toMatchObject(proceed ? { kind: "done" } : { kind: "error", err: "interrupted" })
      expect((await link.rpc({ op: OpOpen, thread_id: "t-live" })).detail?.running).toBeUndefined()
      expect((await link.rpc({ op: "continue", thread_id: "t-live", continue: true })).ok).toBe(false)
    } finally { link.close(); host.stop() }
  })
}

it("keeps a rejected continuation paused and accepts a later explicit choice", async () => {
  history.replaceState(null, "", "/?mock=1&tick=0&history=iteration-limit&continuefail=1")
  const host = new MockHost(0)
  const link = new MockLink(host)
  try {
    expect(await link.rpc({ op: "continue", thread_id: "t-live" })).toMatchObject({ ok: false, code: "bad_request" })
    expect(await link.rpc({ op: "continue", thread_id: "missing", continue: false })).toMatchObject({ ok: false, code: "not_found" })
    expect(await link.rpc({ op: "continue", thread_id: "t-live", continue: false, ...target, continue_pause_id: "previous-pause" }))
      .toMatchObject({ ok: false, code: "idle" })
    expect(await link.rpc({ op: "continue", thread_id: "t-live", continue: true, ...target })).toMatchObject({ ok: false, error: "PC rejected continuation" })
    expect((await link.rpc({ op: OpOpen, thread_id: "t-live" })).detail?.running?.awaiting_continue).toBe(true)
    expect(await link.rpc({ op: "continue", thread_id: "t-live", continue: false, ...target })).toMatchObject({ ok: true })
  } finally { link.close(); host.stop() }
})

it("keeps the live pause status when the snapshot contains no cap event", async () => {
  history.replaceState(null, "", "/?mock=1&tick=0&history=iteration-limit&cap_snapshot=1")
  const host = new MockHost(0)
  const link = new MockLink(host)
  try {
    const ready = await link.rpc({ op: OpWatch, thread_id: "t-live", include_detail: true })
    expect(ready.events).toEqual([])
    expect(ready.status).toMatchObject({ running: true, awaiting_continue: true, turn_id: target.expected_turn_id, continue_pause_id: target.continue_pause_id })
    expect(await link.rpc({ op: "continue", thread_id: "t-live", continue: true, ...target })).toMatchObject({ ok: true })
  } finally { link.close(); host.stop() }
})
