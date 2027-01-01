import {
  useCallback,
  useLayoutEffect,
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

export type FollowState =
  | { mode: "follow" }
  | { mode: "read"; unread: boolean }
  | { mode: "return" }

export const INITIAL_FOLLOW: FollowState = { mode: "follow" }

export type FollowEvent =
  | { type: "reset" | "turn" | "jump" | "content" | "user-up" }
  | { type: "arrive" }
  | { type: "user-scroll"; atBottom: boolean }

export function isFollowBottom(
  scrollHeight: number,
  scrollTop: number,
  clientHeight: number,
  slack = FOLLOW_BOTTOM_PX,
): boolean {
  return scrollHeight - scrollTop - clientHeight <= slack
}

export function shouldShowJump(state: FollowState): boolean {
  return state.mode === "read" && state.unread
}

export function reduceFollow(state: FollowState, event: FollowEvent): FollowState {
  switch (event.type) {
    case "reset": return INITIAL_FOLLOW
    case "turn": return state.mode === "read" ? state : INITIAL_FOLLOW
    case "jump": return { mode: "return" }
    case "arrive": return state.mode === "return" ? INITIAL_FOLLOW : state
    case "user-scroll":
    case "user-up":
      if (event.type === "user-scroll" && event.atBottom) return INITIAL_FOLLOW
      return state.mode === "read" ? state : { mode: "read", unread: state.mode === "return" }
    case "content":
      return state.mode === "read" && !state.unread ? { mode: "read", unread: true } : state
  }
}

function closingCollapseHeight(el: HTMLElement): number {
  let height = 0
  for (const node of Array.from(el.querySelectorAll<HTMLElement>("[data-slot=process-rows][inert], [data-slot=thought-collapse][inert]"))) {
    if (node.parentElement?.closest("[data-slot=process-rows][inert], [data-slot=thought-collapse][inert]")) continue
    height += node.getBoundingClientRect().height
  }
  return height
}

function isClampedAtBottom(el: HTMLElement): boolean {
  const settledHeight = el.scrollHeight - closingCollapseHeight(el)
  return (
    isFollowBottom(el.scrollHeight, el.scrollTop, el.clientHeight, 1) ||
    Math.abs(settledHeight - el.scrollTop - el.clientHeight) <= 1
  )
}

function hasSelectionIn(el: HTMLElement): boolean {
  const sel = window.getSelection?.()
  if (!sel || sel.isCollapsed || sel.rangeCount === 0) return false
  const range = sel.getRangeAt(0)
  return el.contains(range.startContainer) || el.contains(range.endContainer)
}

/** True when a wheel/scroll started inside a nested overflow box (a live
 *  thought, a tool payload). Those gestures must not unpin the transcript. */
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
    if (node.scrollHeight - node.clientHeight > 1) return true
    node = node.parentElement
  }
  return false
}

/** Own the live edge: follow while the reader is there, freeze the moment
 *  they wheel up, and only then offer a jump once new tokens have landed.
 *  The listener has to re-bind when `loaded` flips — the first paint is a
 *  skeleton with no scroller, and an empty-deps effect would never see it. */
export function useTranscriptFollow({
  scrollerRef,
  loaded,
  threadId,
  growthKey,
  lastUserId,
  turnId,
  smooth = false,
  onUserScroll,
}: {
  scrollerRef: RefObject<HTMLDivElement | null>
  loaded: boolean
  threadId?: string
  growthKey: string
  lastUserId?: string
  turnId?: string
  smooth?: boolean
  onUserScroll?: (el: HTMLElement, state: { atBottom: boolean; fromPinned: boolean }) => void
}) {
  const [follow, setFollow] = useState(INITIAL_FOLLOW)
  const followRef = useRef(follow)
  const writtenTop = useRef<number | undefined>(undefined)
  const smoothScroll = useRef<{ start: number; target: number; onLand?: () => void } | undefined>(undefined)
  const userActing = useRef(false)
  const gestureTop = useRef<number | undefined>(undefined)
  const missedFollow = useRef(false)
  const onUserScrollRef = useRef(onUserScroll)
  onUserScrollRef.current = onUserScroll
  const followRaf = useRef(0)
  const resumeRaf = useRef(0)
  const openingRaf = useRef(0)
  const openingRef = useRef(true)
  const seenTurn = useRef<string | undefined>(undefined)
  const seenUser = useRef<string | undefined>(undefined)

  const dispatchFollow = useCallback((event: FollowEvent) => {
    const next = reduceFollow(followRef.current, event)
    if (next === followRef.current) return
    followRef.current = next
    setFollow(next)
  }, [])

  const cancelResume = useCallback(() => {
    window.cancelAnimationFrame(resumeRaf.current)
    resumeRaf.current = 0
  }, [])

  const stop = useCallback(() => {
    window.cancelAnimationFrame(followRaf.current)
    followRaf.current = 0
    cancelResume()
  }, [cancelResume])

  // A single animation chases the moving bottom. Restarting a native smooth
  // scroll on every token can prevent it from ever leaving its first frame.
  const scrollToLatest = useCallback(() => {
    const el = scrollerRef.current
    if (!el || followRef.current.mode === "read") return
    if (userActing.current || resumeRaf.current) {
      missedFollow.current = true
      return
    }
    missedFollow.current = false
    const write = (top: number) => {
      el.scrollTop = top
      writtenTop.current = el.scrollTop
    }
    const finish = () => {
      write(el.scrollHeight)
      dispatchFollow({ type: "arrive" })
    }
    // A layout shrink (composer resizing or swapping a live row) can clamp
    // scrollTop downward before later growth and before the async scroll event
    // fires. Sync writtenTop so that queued clamp is not mistaken for user input.
    if (writtenTop.current !== undefined && el.scrollTop < writtenTop.current) {
      writtenTop.current = el.scrollTop
    }
    if (!smooth || openingRef.current || window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches) {
      stop()
      finish()
      return
    }
    if (followRaf.current) return
    let last = performance.now()
    const tick = (now: number) => {
      followRaf.current = 0
      if (followRef.current.mode === "read") return
      if (userActing.current) {
        missedFollow.current = true
        return
      }
      const closing = closingCollapseHeight(el)
      const target = Math.max(0, el.scrollHeight - closing - el.clientHeight)
      const gap = target - el.scrollTop
      if (gap <= 1) {
        if (closing <= 0) finish()
        return
      }
      const fraction = 1 - Math.exp(-Math.max(0, now - last) / 48)
      last = now
      write(el.scrollTop + Math.max(1, gap * fraction))
      followRaf.current = window.requestAnimationFrame(tick)
    }
    followRaf.current = window.requestAnimationFrame(tick)
  }, [dispatchFollow, scrollerRef, smooth, stop])

  const clearSmooth = useCallback(() => {
    smoothScroll.current = undefined
  }, [])

  const markProgrammaticScroll = useCallback((before: number, smoothTarget?: number, onLand?: () => void) => {
    const el = scrollerRef.current
    if (!el) return
    clearSmooth()
    // Record only actual landed displacement so a no-op write never masks
    // an already-queued user scroll.
    if (el.scrollTop !== before) {
      writtenTop.current = el.scrollTop
      onLand?.()
      return
    }
    if (smoothTarget !== undefined && Math.abs(smoothTarget - before) > 1) {
      smoothScroll.current = { start: before, target: smoothTarget, onLand }
      return
    }
    onLand?.()
  }, [clearSmooth, scrollerRef])

  const unpin = useCallback(() => {
    stop()
    clearSmooth()
    gestureTop.current = undefined
    missedFollow.current = false
    dispatchFollow({ type: "user-up" })
  }, [clearSmooth, dispatchFollow, stop])

  const jumpToLatest = useCallback(() => {
    cancelResume()
    clearSmooth()
    missedFollow.current = false
    dispatchFollow({ type: "jump" })
    scrollToLatest()
  }, [cancelResume, clearSmooth, dispatchFollow, scrollToLatest])

  useLayoutEffect(() => {
    stop()
    clearSmooth()
    dispatchFollow({ type: "reset" })
    openingRef.current = true
    seenTurn.current = undefined
    seenUser.current = undefined
    writtenTop.current = undefined
    gestureTop.current = undefined
    missedFollow.current = false
  }, [threadId, clearSmooth, dispatchFollow, stop])

  useLayoutEffect(() => {
    const onQuote = () => unpin()
    document.addEventListener(QUOTE_SELECTION_EVENT, onQuote)
    return () => document.removeEventListener(QUOTE_SELECTION_EVENT, onQuote)
  }, [unpin])

  useLayoutEffect(() => {
    const prevTurn = seenTurn.current
    const prevUser = seenUser.current
    const turnChanged = prevTurn !== undefined && turnId !== undefined && prevTurn !== turnId
    const userChanged = Boolean(lastUserId) && prevUser !== lastUserId
    const newSend = userChanged && (prevUser !== undefined || turnChanged)
    if (turnId !== undefined) seenTurn.current = turnId
    if (lastUserId !== undefined) seenUser.current = lastUserId
    if (!turnChanged && !newSend) return
    // A continuation preserves reading. Only a new send re-pins the reader.
    dispatchFollow({ type: "turn" })
    if (!newSend) return
    if (scrollerRef.current) writtenTop.current = scrollerRef.current.scrollTop
    dispatchFollow({ type: "reset" })
  }, [turnId, lastUserId, dispatchFollow, scrollerRef])

  useLayoutEffect(() => {
    const el = scrollerRef.current
    if (!el) return
    openingRef.current = true
    const deferFollow = () => {
      if (gestureTop.current === undefined) gestureTop.current = writtenTop.current ?? el.scrollTop
      cancelResume()
      resumeRaf.current = window.requestAnimationFrame(() => {
        resumeRaf.current = 0
        const startTop = gestureTop.current
        gestureTop.current = undefined
        if (userActing.current || !missedFollow.current || followRef.current.mode === "read") return
        if (hasSelectionIn(el)) {
          missedFollow.current = false
          return
        }
        const userMoved = startTop !== undefined && (
          el.scrollTop > startTop ||
          (el.scrollTop < startTop && !isClampedAtBottom(el))
        )
        if (userMoved) {
          missedFollow.current = false
          return
        }
        scrollToLatest()
      })
    }
    const onScroll = () => {
      // A freshly mounted overflow box fires scroll at 0 when it first
      // lays out. Treating that as the reader leaving pins the history
      // at the top and never offers Jump to latest — no unread landed.
      if (openingRef.current || writtenTop.current === el.scrollTop) return
      const smoothNav = smoothScroll.current
      if (smoothNav && !userActing.current) {
        const lo = Math.min(smoothNav.start, smoothNav.target) - 1
        const hi = Math.max(smoothNav.start, smoothNav.target) + 1
        if (el.scrollTop >= lo && el.scrollTop <= hi) {
          writtenTop.current = el.scrollTop
          if (Math.abs(el.scrollTop - smoothNav.target) <= 1) {
            smoothScroll.current = undefined
            smoothNav.onLand?.()
          }
          return
        }
        smoothScroll.current = undefined
      }
      // Shrinking content clamps the viewport upwards. Moving down to
      // exactly the same boundary is a reader returning to the live edge.
      const upward = el.scrollTop < (writtenTop.current ?? 0)
      if (upward && isClampedAtBottom(el)) {
        writtenTop.current = el.scrollTop
        gestureTop.current = userActing.current ? el.scrollTop : undefined
        return
      }
      const wasPinned = followRef.current.mode !== "read"
      stop()
      gestureTop.current = undefined
      missedFollow.current = false
      writtenTop.current = el.scrollTop
      const atBottom = isFollowBottom(el.scrollHeight, el.scrollTop, el.clientHeight, upward ? 1 : FOLLOW_BOTTOM_PX)
      if (atBottom) {
        dispatchFollow({ type: "user-scroll", atBottom: true })
        onUserScrollRef.current?.(el, { atBottom: true, fromPinned: wasPinned })
        return
      }
      dispatchFollow({ type: "user-scroll", atBottom: false })
      onUserScrollRef.current?.(el, { atBottom: false, fromPinned: wasPinned })
    }
    const onScrollEnd = () => {
      const smoothNav = smoothScroll.current
      if (!smoothNav) return
      smoothScroll.current = undefined
      writtenTop.current = el.scrollTop
      smoothNav.onLand?.()
    }
    const onWheel = (e: WheelEvent) => {
      if (eventIsFromNestedScroller(e.target, el)) return
      clearSmooth()
      if (e.deltaY < 0) {
        const wasPinned = followRef.current.mode !== "read"
        unpin()
        // A wheel can already be at zero before the queued scroll event.
        gestureTop.current = el.scrollTop
        onUserScrollRef.current?.(el, { atBottom: false, fromPinned: wasPinned })
        return
      }
      if (e.deltaY > 0 && followRef.current.mode === "read" && isFollowBottom(el.scrollHeight, el.scrollTop, el.clientHeight, 1)) {
        jumpToLatest()
      }
    }
    const beginUser = () => {
      cancelResume()
      clearSmooth()
      if (!userActing.current) gestureTop.current = el.scrollTop
      userActing.current = true
    }
    const endUser = () => {
      if (!userActing.current) return
      userActing.current = false
      // A key or touch can move the pane before its queued scroll event.
      // Classify that displacement now, before another batch can overwrite it.
      if (gestureTop.current !== undefined && gestureTop.current !== el.scrollTop) {
        onScroll()
      }
      if (!missedFollow.current || followRef.current.mode === "read") {
        gestureTop.current = undefined
        return
      }
      // Defer one frame so click (reading toggle/selection) and queued scroll
      // events from the same gesture run before replaying a missed follow.
      deferFollow()
    }
    const scrollKeys = new Set(["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "])
    const onKeyDown = (e: KeyboardEvent) => {
      if (!scrollKeys.has(e.key)) return
      const target = e.target as HTMLElement | null
      if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)) return
      beginUser()
    }
    el.addEventListener("scroll", onScroll, { passive: true })
    el.addEventListener("scrollend", onScrollEnd, { passive: true })
    el.addEventListener("wheel", onWheel, { passive: true })
    el.addEventListener("pointerdown", beginUser, { passive: true })
    el.addEventListener("touchstart", beginUser, { passive: true })
    window.addEventListener("pointerup", endUser, { passive: true })
    window.addEventListener("pointercancel", endUser, { passive: true })
    window.addEventListener("touchend", endUser, { passive: true })
    window.addEventListener("touchcancel", endUser, { passive: true })
    window.addEventListener("keydown", onKeyDown, { passive: true })
    window.addEventListener("keyup", endUser, { passive: true })
    window.addEventListener("blur", endUser, { passive: true })
    let ro: ResizeObserver | undefined
    const inner = el.firstElementChild
    if (typeof ResizeObserver !== "undefined") {
      ro = new ResizeObserver(() => scrollToLatest())
      // The viewport shrinking (flex settling) does not resize the inner
      // column, so observe both or a switch lands at the top of a now-scrollable box.
      ro.observe(el)
      if (inner) ro.observe(inner)
    }
    scrollToLatest()
    openingRaf.current = window.requestAnimationFrame(() => {
      openingRaf.current = 0
      scrollToLatest()
      openingRef.current = false
    })
    return () => {
      el.removeEventListener("scroll", onScroll)
      el.removeEventListener("scrollend", onScrollEnd)
      el.removeEventListener("wheel", onWheel)
      el.removeEventListener("pointerdown", beginUser)
      el.removeEventListener("touchstart", beginUser)
      window.removeEventListener("pointerup", endUser)
      window.removeEventListener("pointercancel", endUser)
      window.removeEventListener("touchend", endUser)
      window.removeEventListener("touchcancel", endUser)
      window.removeEventListener("keydown", onKeyDown)
      window.removeEventListener("keyup", endUser)
      window.removeEventListener("blur", endUser)
      userActing.current = false
      gestureTop.current = undefined
      missedFollow.current = false
      clearSmooth()
      stop()
      ro?.disconnect()
      if (openingRaf.current) window.cancelAnimationFrame(openingRaf.current)
    }
  }, [loaded, threadId, cancelResume, clearSmooth, dispatchFollow, jumpToLatest, unpin, scrollToLatest, scrollerRef, stop])

  useLayoutEffect(() => {
    const el = scrollerRef.current
    // WebKit can clamp when a row moves into the process, before its
    // replacement is mounted. Restore only the reachable reading position.
    if (el && followRef.current.mode === "read" && writtenTop.current !== undefined &&
      el.scrollTop < writtenTop.current && gestureTop.current === undefined &&
      !userActing.current && !smoothScroll.current) {
      el.scrollTop = writtenTop.current
      writtenTop.current = el.scrollTop
    }
    dispatchFollow({ type: "content" })
    scrollToLatest()
  }, [turnId, growthKey, loaded, dispatchFollow, scrollerRef, scrollToLatest])

  return {
    showJump: shouldShowJump(follow),
    jumpToLatest,
    unpin,
    pinned: follow.mode !== "read",
    markProgrammaticScroll,
  }
}
