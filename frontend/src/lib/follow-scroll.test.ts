import { describe, expect, it } from "vitest"

import {
  FOLLOW_BOTTOM_PX,
  INITIAL_FOLLOW,
  eventIsFromNestedScroller,
  isFollowBottom,
  reduceFollow,
  sameAnswerIdentity,
  shouldShowJump,
  type FollowState,
} from "./follow-scroll"

describe("isFollowBottom", () => {
  it("treats the live edge as the bottom", () => {
    expect(isFollowBottom(400, 160, 240)).toBe(true)
    expect(isFollowBottom(400, 160 - FOLLOW_BOTTOM_PX, 240)).toBe(true)
    expect(isFollowBottom(400, 159 - FOLLOW_BOTTOM_PX, 240)).toBe(false)
  })
})

describe("reduceFollow", () => {
  it("starts pinned with no jump button", () => {
    expect(INITIAL_FOLLOW).toEqual({ mode: "follow", target: "bottom" })
    expect(shouldShowJump(INITIAL_FOLLOW)).toBe(false)
  })

  // A wheel-up is the reader leaving, even if they are still inside the
  // slack that used to re-pin them on every token.
  it("unpins on user-up without showing a jump yet", () => {
    const next = reduceFollow(INITIAL_FOLLOW, { type: "user-up" })
    expect(next.mode).toBe("read")
    expect(shouldShowJump(next)).toBe(false)
  })

  it("shows the jump only after content arrives while unpinned", () => {
    const away = reduceFollow(INITIAL_FOLLOW, { type: "user-up" })
    const next = reduceFollow(away, { type: "content" })
    expect(next).toEqual({ mode: "read", unread: true })
    expect(shouldShowJump(next)).toBe(true)
  })

  it("ignores content while still pinned", () => {
    expect(reduceFollow(INITIAL_FOLLOW, { type: "content" })).toBe(INITIAL_FOLLOW)
  })

  it("jump hides the button until arrival or interruption", () => {
    const unread: FollowState = { mode: "read", unread: true }
    expect(reduceFollow(unread, { type: "jump" })).toEqual({
      mode: "return",
    })
    expect(shouldShowJump(reduceFollow(unread, { type: "jump" }))).toBe(false)
  })

  it("scrolling back to the bottom re-pins", () => {
    const unread: FollowState = { mode: "read", unread: true }
    expect(reduceFollow(unread, { type: "user-scroll", atBottom: true })).toEqual({
      mode: "follow", target: "latest",
    })
    expect(reduceFollow(unread, { type: "user-scroll", atBottom: true, latest: false })).toEqual(INITIAL_FOLLOW)
    expect(reduceFollow({ mode: "return" }, { type: "arrive", latest: false })).toEqual(INITIAL_FOLLOW)
  })

  it("a scroll that leaves the bottom unpins without a jump yet", () => {
    const next = reduceFollow(INITIAL_FOLLOW, {
      type: "user-scroll",
      atBottom: false,
    })
    expect(next.mode).toBe("read")
    expect(shouldShowJump(next)).toBe(false)
  })

  it("gives the reader priority over a pending return and a stale arrival", () => {
    const opening = reduceFollow(INITIAL_FOLLOW, { type: "opening" })
    expect(shouldShowJump(opening)).toBe(true)
    const returning = reduceFollow(opening, { type: "jump" })
    expect(reduceFollow(returning, { type: "opening" })).toBe(returning)
    expect(reduceFollow(returning, { type: "turn" })).toBe(INITIAL_FOLLOW)
    const interrupted = reduceFollow(returning, { type: "user-up" })
    expect(interrupted).toEqual({ mode: "read", unread: true })
    expect(reduceFollow(interrupted, { type: "arrive" })).toBe(interrupted)
    expect(reduceFollow(interrupted, { type: "turn" })).toBe(interrupted)
    const edge = reduceFollow(returning, { type: "arrive" })
    expect(edge).toEqual({ mode: "follow", target: "latest" })
    expect(reduceFollow(edge, { type: "opening" })).toBe(edge)
    expect(reduceFollow(edge, { type: "turn" })).toBe(INITIAL_FOLLOW)
  })

  it("reset restores the initial pin", () => {
    const unread: FollowState = { mode: "read", unread: true }
    expect(reduceFollow(unread, { type: "reset" })).toEqual(INITIAL_FOLLOW)
  })
})

describe("eventIsFromNestedScroller", () => {
  it("ignores a wheel that started inside an inner overflow box", () => {
    const root = document.createElement("div")
    const nested = document.createElement("div")
    Object.defineProperty(nested, "scrollHeight", { value: 200 })
    Object.defineProperty(nested, "clientHeight", { value: 40 })
    const inner = document.createElement("span")
    nested.appendChild(inner)
    root.appendChild(nested)
    expect(eventIsFromNestedScroller(inner, root)).toBe(true)
    expect(eventIsFromNestedScroller(root, root)).toBe(false)
  })
})

describe("sameAnswerIdentity", () => {
  it("matches rebuilt answers by stable output identity without conflating distinct or unidentified answers", () => {
    expect(sameAnswerIdentity(
      { id: "t1:manager:answer:d1:10", messageId: "m1", seq: 41, turnId: "t1" },
      { id: "t1:manager:answer:41:500", messageId: "m1", seq: 41, turnId: "t1" },
    )).toBe(true)
    expect(sameAnswerIdentity(
      { id: "t1:manager:answer:d1:10", messageId: "m1", seq: 0, turnId: "t1" },
      { id: "t1:manager:answer:41:500", messageId: "m1", seq: 41, turnId: "t1" },
    )).toBe(true)
    expect(sameAnswerIdentity(
      { id: "t1:manager:answer:open:1", seq: 41, turnId: "t1" },
      { id: "t1:manager:answer:41:500", seq: 41, turnId: "t1" },
    )).toBe(true)
    expect(sameAnswerIdentity(
      { id: "t1:manager:answer:open:1", seq: 0, turnId: "t1" },
      { id: "t1:manager:answer:open:1", seq: 41, turnId: "t1" },
    )).toBe(true)
    // Distinct answers, mixed identified/unidentified, seq=0 streams, and other turns must not match.
    expect(sameAnswerIdentity(
      { id: "a", messageId: "m1", seq: 41, turnId: "t1" },
      { id: "b", messageId: "m2", seq: 45, turnId: "t1" },
    )).toBe(false)
    expect(sameAnswerIdentity(
      { id: "a", messageId: "m1", seq: 41, turnId: "t1" },
      { id: "b", seq: 41, turnId: "t1" },
    )).toBe(false)
    expect(sameAnswerIdentity(
      { id: "a", seq: 41, turnId: "t1" },
      { id: "b", seq: 45, turnId: "t1" },
    )).toBe(false)
    expect(sameAnswerIdentity(
      { id: "open:1", seq: 0, turnId: "t1" },
      { id: "open:2", seq: 0, turnId: "t1" },
    )).toBe(false)
    expect(sameAnswerIdentity(
      { id: "a", messageId: "m1", seq: 41, turnId: "t1" },
      { id: "b", messageId: "m1", seq: 41, turnId: "t2" },
    )).toBe(false)
  })
})
