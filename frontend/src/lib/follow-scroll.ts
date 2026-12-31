import {
  createContext,
  useCallback,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type RefObject,
} from "react"

import { QUOTE_SELECTION_EVENT } from "./selection"

/** How close to the live edge still counts as "at the bottom".
 *  A generous slack plus a token-by-token follow traps the reader:
 *  they can never get far enough away before the next token yanks
 *  them back. Keep this tight; wheel-up unpins even inside it. */
export const FOLLOW_BOTTOM_PX = 24

export type FollowState = {
  pinned: boolean
  /** New content arrived while the reader was away from the live edge. */
  unread: boolean
}

export const INITIAL_FOLLOW: FollowState = { pinned: true, unread: false }

export type FollowEvent =
  | { type: "reset" }
  | { type: "jump" }
  | { type: "user-up" }
  | { type: "user-scroll"; atBottom: boolean }
  | { type: "content" }

export function isFollowBottom(
  scrollHeight: number,
  scrollTop: number,
  clientHeight: number,
  slack = FOLLOW_BOTTOM_PX,
): boolean {
  return scrollHeight - scrollTop - clientHeight <= slack
}

export function shouldShowJump(state: FollowState): boolean {
  return !state.pinned && state.unread
}

export function reduceFollow(state: FollowState, event: FollowEvent): FollowState {
  switch (event.type) {
    case "reset":
    case "jump":
      if (state.pinned && !state.unread) return state
      return { pinned: true, unread: false }
    case "user-up":
      if (!state.pinned) return state
      return { pinned: false, unread: state.unread }
    case "user-scroll":
      if (event.atBottom) {
        if (state.pinned && !state.unread) return state
        return { pinned: true, unread: false }
      }
      if (!state.pinned) return state
      return { pinned: false, unread: state.unread }
    case "content":
      if (state.pinned || state.unread) return state
      return { pinned: false, unread: true }
  }
}

/** A nested tool payload owns its own gestures. The clipped grid around a
 *  collapsing thought is not a scroll container. */
export function eventIsFromNestedScroller(
  target: EventTarget | null,
  root: HTMLElement,
): boolean {
  let node: HTMLElement | null =
    target instanceof HTMLElement
      ? target
      : target instanceof Node
        ? target.parentElement
        : null
  while (node && node !== root) {
    if (node.scrollHeight - node.clientHeight > 1) {
      const overflow = getComputedStyle(node).overflowY
      if (!overflow || overflow === "auto" || overflow === "scroll") return true
    }
    node = node.parentElement
  }
  return false
}

type Viewport = {
  scrollerRef: RefObject<HTMLDivElement | null>
  pinned: boolean
  trackFold: (row: HTMLElement, before?: number) => () => void
  holdReading?: (row: HTMLElement) => void
}

export const TranscriptViewport = createContext<Viewport | null>(null)

// A scroll event can arrive before or after ResizeObserver. Compare the
// actual position with the last write, clamped to today's reachable range.
function attachViewport(
  el: HTMLDivElement,
  isPinned: () => boolean,
  dispatch: (event: FollowEvent) => void,
) {
  const reduced = window.matchMedia?.("(prefers-reduced-motion: reduce)")
  const bottom = () => Math.max(0, el.scrollHeight - el.clientHeight)
  let top = el.scrollTop
  let limit = bottom()
  let frame = 0
  let lastTime = 0
  let opening = true
  let upward = false
  let touchY: number | undefined
  let anchor: { node: HTMLElement; y: number } | undefined
  const folds = new Map<HTMLElement, number>()
  let remainder = 0

  function write(next: number) {
    el.scrollTop = next
    top = el.scrollTop
    limit = bottom()
    remainder = 0
  }

  function stop() {
    cancelAnimationFrame(frame)
    frame = 0
    opening = false
    dispatch({ type: "user-up" })
  }

  function step(now: number) {
    frame = 0
    if (!isPinned()) return
    const gap = bottom() - el.scrollTop
    if (opening || reduced?.matches || gap <= 1) {
      opening = false
      write(el.scrollHeight)
      return
    }
    // Retarget the same motion as tokens arrive. A new animation per token
    // stalls on a busy stream and leaves an uncancellable native scroll.
    const elapsed = lastTime ? Math.min(32, now - lastTime) : 16
    lastTime = now
    write(el.scrollTop + Math.max(1, gap * (1 - Math.exp(-elapsed / 55))))
    frame = requestAnimationFrame(step)
  }

  function follow() {
    if (!isPinned() || frame) return
    lastTime = 0
    if (reduced?.matches) step(0)
    else frame = requestAnimationFrame(step)
  }

  function jump() {
    upward = false
    anchor = undefined
    dispatch({ type: "jump" })
    follow()
  }

  function scroll() {
    const current = el.scrollTop
    const edge = bottom()
    if (opening || Math.abs(current - Math.min(top, edge)) < 1) return
    // WebKit can move scrollTop in either direction when a live row changes
    // size. A real upward gesture has already stopped the animation.
    if (isPinned() && edge !== limit) {
      top = current
      limit = edge
      follow()
      return
    }
    const returning = current > top && !upward && isFollowBottom(el.scrollHeight, current, el.clientHeight)
    upward = false
    top = current
    limit = edge
    remainder = 0
    if (returning) jump()
    else {
      stop()
      if (anchor) anchor.y = anchor.node.getBoundingClientRect().top
    }
  }

  function gesture(up: boolean) {
    upward = up
    if (anchor?.node.matches("button")) anchor = undefined
    if (up || !isFollowBottom(el.scrollHeight, el.scrollTop, el.clientHeight)) stop()
    else jump()
  }

  function wheel(event: WheelEvent) {
    if (event.deltaY && !event.ctrlKey && !eventIsFromNestedScroller(event.target, el)) {
      gesture(event.deltaY < 0)
    }
  }

  function touchStart(event: TouchEvent) {
    touchY = event.touches.length === 1 && !eventIsFromNestedScroller(event.target, el)
      ? event.touches[0].clientY : undefined
  }

  function touchMove(event: TouchEvent) {
    if (touchY === undefined || event.touches.length !== 1) return
    const y = event.touches[0].clientY
    if (y !== touchY) gesture(y > touchY)
    touchY = y
  }

  function keydown(event: KeyboardEvent) {
    if (event.defaultPrevented || event.altKey || event.metaKey || event.ctrlKey) return
    const target = event.target as HTMLElement
    if (target.closest("input, textarea, select, [contenteditable=true]") || eventIsFromNestedScroller(target, el)) return
    if (event.key === " " && target.closest("button, [role=button]")) return
    if (event.key === "End" && target === el) {
      event.preventDefault()
      jump()
      return
    }
    if (["ArrowUp", "PageUp", "Home"].includes(event.key) || (event.key === " " && event.shiftKey)) gesture(true)
    else if (["ArrowDown", "PageDown", "End", " "].includes(event.key)) gesture(false)
  }

  function click(event: MouseEvent) {
    const node = (event.target as Element).closest<HTMLElement>("button[aria-expanded]")
    if (!node) return
    stop()
    anchor = { node, y: node.getBoundingClientRect().top }
  }

  function resize() {
    const current = el.scrollTop
    const edge = bottom()
    const clamped = Math.abs(current - Math.min(top, edge)) < 1
    if (!clamped) scroll()
    // Account for the height actually lost above the reading position, even
    // when a new block grows in the same frame. A parent already includes
    // the height of a nested thought.
    let shift = 0
    const viewportTop = folds.size ? el.getBoundingClientRect().top : 0
    for (const [row, before] of folds) {
      const rect = row.getBoundingClientRect()
      folds.set(row, rect.height)
      if (rect.top >= viewportTop || rect.height >= before) continue
      const parent = row.parentElement?.closest<HTMLElement>("[data-slot=process-rows]")
      if (parent && folds.has(parent)) continue
      shift += rect.height - before
    }
    if (anchor?.node.isConnected) {
      const delta = anchor.node.getBoundingClientRect().top - anchor.y
      if (delta) {
        const next = current + delta
        write(next)
        if (next < 0 || next > limit) anchor.y = anchor.node.getBoundingClientRect().top
      }
    } else if (shift) {
      // scrollTop can truncate fractional pixels. Carry the loss forward
      // instead of accumulating a pixel of drift on every animation frame.
      const next = (clamped ? top : current) + shift + remainder
      write(next)
      if (next >= 0 && next <= limit) remainder = next - top
    } else if (clamped) {
      top = current
    }
    limit = bottom()
    follow()
  }

  const observer = new ResizeObserver(resize)
  observer.observe(el)
  if (el.firstElementChild) observer.observe(el.firstElementChild)
  function trackFold(row: HTMLElement, before = row.getBoundingClientRect().height) {
    folds.set(row, before)
    observer.observe(row)
    return () => {
      if (!folds.has(row)) return
      resize()
      observer.unobserve(row)
      folds.delete(row)
      if (!folds.size) remainder = 0
    }
  }

  function holdReading(row: HTMLElement) {
    if (anchor?.node.isConnected) return
    anchor = { node: row, y: row.getBoundingClientRect().top }
  }

  el.addEventListener("scroll", scroll, { passive: true })
  el.addEventListener("wheel", wheel, { passive: true })
  el.addEventListener("touchstart", touchStart, { passive: true })
  el.addEventListener("touchmove", touchMove, { passive: true })
  el.addEventListener("keydown", keydown)
  el.addEventListener("click", click, true)
  if (isPinned()) {
    write(el.scrollHeight)
    follow()
  }

  return {
    stop, jump, follow, trackFold, holdReading,
    recordPosition() {
      anchor = undefined
      upward = false
      top = el.scrollTop
      limit = bottom()
      remainder = 0
    },
    dispose() {
      cancelAnimationFrame(frame)
      observer.disconnect()
      el.removeEventListener("scroll", scroll)
      el.removeEventListener("wheel", wheel)
      el.removeEventListener("touchstart", touchStart)
      el.removeEventListener("touchmove", touchMove)
      el.removeEventListener("keydown", keydown)
      el.removeEventListener("click", click, true)
    },
  }
}

/** The scroller mounts after the skeleton. Bind a fresh viewport for each
 *  conversation and keep the motion alive across individual token commits. */
export function useTranscriptFollow({
  scrollerRef,
  loaded,
  threadId,
  growthKey,
  lastUserId,
}: {
  scrollerRef: RefObject<HTMLDivElement | null>
  loaded: boolean
  threadId?: string
  growthKey: string
  lastUserId?: string
}) {
  const [follow, setFollow] = useState(INITIAL_FOLLOW)
  const followRef = useRef(follow)
  const viewport = useRef<ReturnType<typeof attachViewport> | null>(null)
  const seenUser = useRef<string | undefined>(undefined)

  const dispatch = useCallback((event: FollowEvent) => {
    const next = reduceFollow(followRef.current, event)
    if (next === followRef.current) return
    followRef.current = next
    setFollow(next)
  }, [])

  const unpin = useCallback(() => viewport.current?.stop(), [])
  const jumpToLatest = useCallback(() => viewport.current?.jump(), [])
  const recordPosition = useCallback(() => viewport.current?.recordPosition(), [])
  const trackFold = useCallback((row: HTMLElement, before?: number) => viewport.current?.trackFold(row, before) ?? (() => {}), [])
  const holdReading = useCallback((row: HTMLElement) => viewport.current?.holdReading(row), [])
  const context = useMemo(() => ({ scrollerRef, pinned: follow.pinned, trackFold, holdReading }), [scrollerRef, follow.pinned, trackFold, holdReading])

  useLayoutEffect(() => {
    dispatch({ type: "reset" })
    seenUser.current = undefined
    const el = scrollerRef.current
    if (!loaded || !el) return
    const current = attachViewport(el, () => followRef.current.pinned, dispatch)
    viewport.current = current
    document.addEventListener(QUOTE_SELECTION_EVENT, unpin)
    return () => {
      document.removeEventListener(QUOTE_SELECTION_EVENT, unpin)
      current.dispose()
      viewport.current = null
    }
  }, [loaded, threadId, dispatch, unpin, scrollerRef])

  useLayoutEffect(() => {
    if (seenUser.current === lastUserId) return
    const first = seenUser.current === undefined
    seenUser.current = lastUserId
    if (lastUserId && !first) jumpToLatest()
  }, [lastUserId, jumpToLatest])

  useLayoutEffect(() => {
    dispatch({ type: "content" })
    viewport.current?.follow()
  }, [growthKey, loaded, dispatch])

  return {
    showJump: shouldShowJump(follow), jumpToLatest, unpin, pinned: follow.pinned,
    recordPosition, context,
  }
}
