import { act, fireEvent, renderHook } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import {
  FOLLOW_BOTTOM_PX,
  INITIAL_FOLLOW,
  eventIsFromNestedScroller,
  isFollowBottom,
  reduceFollow,
  shouldShowJump,
  useTranscriptFollow,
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
    expect(INITIAL_FOLLOW).toEqual({ pinned: true, unread: false })
    expect(shouldShowJump(INITIAL_FOLLOW)).toBe(false)
  })

  // A wheel-up is the reader leaving, even if they are still inside the
  // slack that used to re-pin them on every token.
  it("unpins on user-up without showing a jump yet", () => {
    const next = reduceFollow(INITIAL_FOLLOW, { type: "user-up" })
    expect(next.pinned).toBe(false)
    expect(shouldShowJump(next)).toBe(false)
  })

  it("shows the jump only after content arrives while unpinned", () => {
    const away = reduceFollow(INITIAL_FOLLOW, { type: "user-up" })
    const next = reduceFollow(away, { type: "content" })
    expect(next).toEqual({ pinned: false, unread: true })
    expect(shouldShowJump(next)).toBe(true)
  })

  it("ignores content while still pinned", () => {
    expect(reduceFollow(INITIAL_FOLLOW, { type: "content" })).toBe(INITIAL_FOLLOW)
  })

  it("jump pins and hides the button", () => {
    const unread: FollowState = { pinned: false, unread: true }
    expect(reduceFollow(unread, { type: "jump" })).toEqual({
      pinned: true,
      unread: false,
    })
    expect(shouldShowJump(reduceFollow(unread, { type: "jump" }))).toBe(false)
  })

  it("scrolling back to the bottom re-pins", () => {
    const unread: FollowState = { pinned: false, unread: true }
    expect(reduceFollow(unread, { type: "user-scroll", atBottom: true })).toEqual({
      pinned: true,
      unread: false,
    })
  })

  it("a scroll that leaves the bottom unpins without a jump yet", () => {
    const next = reduceFollow(INITIAL_FOLLOW, {
      type: "user-scroll",
      atBottom: false,
    })
    expect(next.pinned).toBe(false)
    expect(shouldShowJump(next)).toBe(false)
  })

  it("reset restores the initial pin", () => {
    const unread: FollowState = { pinned: false, unread: true }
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

describe("transcript viewport", () => {
  afterEach(() => vi.unstubAllGlobals())

  function mount() {
    const root = document.createElement("div")
    root.appendChild(document.createElement("div"))
    let height = 900
    let top = 0
    Object.defineProperties(root, {
      clientHeight: { value: 300 },
      scrollHeight: { get: () => height },
      scrollTop: {
        get: () => top,
        set: (next: number) => { top = Math.min(height - 300, Math.max(0, Math.round(next))) },
      },
    })
    let resize!: () => void
    vi.stubGlobal("ResizeObserver", class {
      constructor(callback: () => void) { resize = callback }
      observe() {}
      unobserve() {}
      disconnect() {}
    })
    const frames = new Map<number, FrameRequestCallback>()
    let next = 0
    let time = 0
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      frames.set(++next, callback)
      return next
    })
    vi.stubGlobal("cancelAnimationFrame", (id: number) => frames.delete(id))
    const scrollerRef = { current: root }
    const view = renderHook((growthKey: string) => useTranscriptFollow({
      scrollerRef, loaded: true, threadId: "one", growthKey,
    }), { initialProps: "a" })
    const frame = () => {
      const queued = [...frames.values()]
      frames.clear()
      act(() => queued.forEach(callback => callback(time += 16)))
    }
    frame()
    return {
      root, frame, view,
      resize: () => act(resize),
      change: (value: number) => {
        height = value
        root.scrollTop = top
      },
    }
  }

  it("moves toward the latest height across frames without restarting on every token", () => {
    const { root, frame, change, view } = mount()
    expect(root.scrollTop).toBe(600)
    change(1100)
    view.rerender("b")
    frame()
    expect(root.scrollTop).toBeGreaterThan(600)
    expect(root.scrollTop).toBeLessThan(800)
    fireEvent.scroll(root)
    expect(view.result.current.pinned).toBe(true)
    change(1200)
    view.rerender("c")
    frame()
    expect(root.scrollTop).toBeLessThan(900)
    for (let i = 0; i < 40; i++) frame()
    expect(root.scrollTop).toBe(900)
  })

  it.each(["scroll-first", "resize-first"])("keeps automatic follow through a collapse (%s)", order => {
    const { root, frame, change, view, resize } = mount()
    change(720)
    if (order === "scroll-first") fireEvent.scroll(root)
    resize()
    if (order === "resize-first") fireEvent.scroll(root)
    expect(view.result.current.pinned).toBe(true)
    change(880)
    view.rerender("b")
    for (let i = 0; i < 40; i++) frame()
    expect(root.scrollTop).toBe(580)
  })

  it.each(["scroll-first", "resize-first"])("keeps following when WebKit adjusts the top on growth (%s)", order => {
    const { root, change, view, resize, frame } = mount()
    change(1069)
    view.rerender("b")
    for (let i = 0; i < 40; i++) frame()
    expect(root.scrollTop).toBe(769)
    change(1125)
    root.scrollTop = 734
    if (order === "scroll-first") fireEvent.scroll(root)
    resize()
    if (order === "resize-first") fireEvent.scroll(root)
    expect(view.result.current.pinned).toBe(true)
    for (let i = 0; i < 40; i++) frame()
    expect(root.scrollTop).toBe(825)
  })

  it.each(["scroll-first", "resize-first"])("honors a wheel-up during the same growth (%s)", order => {
    const { root, change, view, resize, frame } = mount()
    fireEvent.wheel(root, { deltaY: -20 })
    change(1100)
    root.scrollTop = 580
    if (order === "scroll-first") fireEvent.scroll(root)
    resize()
    if (order === "resize-first") fireEvent.scroll(root)
    view.rerender("b")
    frame()
    expect(view.result.current.pinned).toBe(false)
    expect(root.scrollTop).toBe(580)
  })

  it.each(["scroll-first", "resize-first"])("does not re-pin a reader on a passive clamp (%s)", order => {
    const { root, frame, change, view, resize } = mount()
    fireEvent.wheel(root, { deltaY: -80 })
    root.scrollTop = 520
    fireEvent.scroll(root)
    change(720)
    if (order === "scroll-first") fireEvent.scroll(root)
    resize()
    if (order === "resize-first") fireEvent.scroll(root)
    expect(view.result.current.pinned).toBe(false)
    change(1000)
    view.rerender("b")
    frame()
    expect(root.scrollTop).toBe(420)
    expect(view.result.current.showJump).toBe(true)
    fireEvent.wheel(root, { deltaY: 300 })
    root.scrollTop = 700
    fireEvent.scroll(root)
    expect(view.result.current.pinned).toBe(true)
  })

  it.each(["scroll-first", "resize-first"])("compensates the actual fold above the reader despite simultaneous growth (%s)", order => {
    const { root, change, view, resize, frame } = mount()
    fireEvent.wheel(root, { deltaY: -80 })
    root.scrollTop = 520
    fireEvent.scroll(root)
    let height = 160
    const row = root.firstElementChild as HTMLElement
    row.getBoundingClientRect = () => new DOMRect(0, 200 - root.scrollTop, 400, height)
    const release = view.result.current.context.trackFold(row)
    height = 80
    change(980)
    if (order === "scroll-first") fireEvent.scroll(root)
    resize()
    if (order === "resize-first") fireEvent.scroll(root)
    expect(root.scrollTop).toBe(440)
    expect(row.getBoundingClientRect().bottom).toBe(-160)
    height = 0
    change(610)
    if (order === "scroll-first") fireEvent.scroll(root)
    resize()
    if (order === "resize-first") fireEvent.scroll(root)
    expect(root.scrollTop).toBe(310)
    release()
    change(1000)
    view.rerender("b")
    frame()
    expect(view.result.current.pinned).toBe(false)
    expect(root.scrollTop).toBe(310)
  })

  it("does not compensate a fold below the reading position", () => {
    const { root, change, view, resize } = mount()
    fireEvent.wheel(root, { deltaY: -300 })
    root.scrollTop = 300
    fireEvent.scroll(root)
    const row = root.firstElementChild as HTMLElement
    let height = 160
    row.getBoundingClientRect = () => new DOMRect(0, 500 - root.scrollTop, 400, height)
    const release = view.result.current.context.trackFold(row)
    height = 0
    change(740)
    resize()
    expect(root.scrollTop).toBe(300)
    release()
  })

  it.each(["scroll-first", "resize-first"])("keeps the wheel movement and the fold compensation (%s)", order => {
    const { root, change, view, resize, frame } = mount()
    const row = root.firstElementChild as HTMLElement
    let height = 160
    row.getBoundingClientRect = () => new DOMRect(0, 200 - root.scrollTop, 400, height)
    const release = view.result.current.context.trackFold(row)
    fireEvent.wheel(root, { deltaY: -60 })
    root.scrollTop = 540
    height = 80
    change(920)
    if (order === "scroll-first") fireEvent.scroll(root)
    resize()
    if (order === "resize-first") fireEvent.scroll(root)
    frame()
    expect(root.scrollTop).toBe(460)
    expect(view.result.current.pinned).toBe(false)
    release()
    root.scrollTop = 620
    fireEvent.scroll(root)
    expect(view.result.current.pinned).toBe(true)
  })

  it("counts a nested fold once and retains fractional height changes", () => {
    const { root, view, resize } = mount()
    const outer = root.firstElementChild as HTMLElement
    outer.dataset.slot = "process-rows"
    const inner = outer.appendChild(document.createElement("div"))
    let height = 160
    outer.getBoundingClientRect = inner.getBoundingClientRect = () => new DOMRect(0, 200 - root.scrollTop, 400, height)
    const releaseOuter = view.result.current.context.trackFold(outer)
    const releaseInner = view.result.current.context.trackFold(inner)
    fireEvent.wheel(root, { deltaY: -80 })
    root.scrollTop = 520
    fireEvent.scroll(root)
    for (let i = 0; i < 10; i++) {
      height -= 4.4
      resize()
    }
    expect(root.scrollTop).toBe(476)
    releaseInner()
    releaseOuter()
  })

  it("preserves the clicked title until a new gesture takes over", () => {
    const { root, change, view, resize, frame } = mount()
    const title = root.appendChild(document.createElement("button"))
    title.setAttribute("aria-expanded", "true")
    let offset = 700
    title.getBoundingClientRect = () => new DOMRect(0, offset - root.scrollTop, 80, 30)
    fireEvent.click(title)
    offset = 650
    change(850)
    resize()
    expect(title.getBoundingClientRect().top).toBe(100)
    fireEvent.scroll(root)
    expect(view.result.current.pinned).toBe(false)
    fireEvent.wheel(root, { deltaY: -50 })
    root.scrollTop -= 50
    fireEvent.scroll(root)
    offset += 100
    change(950)
    resize()
    frame()
    expect(root.scrollTop).toBe(500)
  })

  it("does not treat a history restore as a user return to the bottom", () => {
    const { root, change, view, frame } = mount()
    act(() => view.result.current.unpin())
    change(1100)
    root.scrollTop = 800
    view.result.current.recordPosition()
    fireEvent.scroll(root)
    change(1300)
    view.rerender("b")
    frame()
    expect(root.scrollTop).toBe(800)
    expect(view.result.current.pinned).toBe(false)
  })

  it("allows a new upward gesture to interrupt a jump before the next frame", () => {
    const { root, frame, view } = mount()
    fireEvent.wheel(root, { deltaY: -200 })
    root.scrollTop = 400
    fireEvent.scroll(root)
    act(() => view.result.current.jumpToLatest())
    frame()
    const at = root.scrollTop
    expect(at).toBeGreaterThan(400)
    expect(at).toBeLessThan(600)
    fireEvent.keyDown(root, { key: "ArrowUp" })
    fireEvent.scroll(root)
    frame()
    expect(root.scrollTop).toBe(at)
    expect(view.result.current.pinned).toBe(false)
  })

  it.each(["wheel", "touch", "key"])("cancels motion on %s before the browser reports the scroll", input => {
    const { root, frame, change, view, resize } = mount()
    change(1200)
    view.rerender("b")
    frame()
    if (input === "wheel") fireEvent.wheel(root, { deltaY: -5 })
    if (input === "key") fireEvent.keyDown(root, { key: "PageUp" })
    if (input === "touch") {
      fireEvent.touchStart(root, { touches: [{ clientY: 50 }] })
      fireEvent.touchMove(root, { touches: [{ clientY: 70 }] })
    }
    const before = root.scrollTop
    fireEvent.scroll(root)
    resize()
    frame()
    expect(root.scrollTop).toBe(before)
    root.scrollTop -= 5
    fireEvent.scroll(root)
    change(1300)
    view.rerender("c")
    frame()
    expect(root.scrollTop).toBe(before - 5)
    expect(view.result.current.pinned).toBe(false)
  })
})
