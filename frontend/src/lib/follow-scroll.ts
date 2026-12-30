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
  | { mode: "follow"; target: "bottom" | "opening" | "latest" }
  | { mode: "read"; unread: boolean }
  | { mode: "return" }

export const INITIAL_FOLLOW: FollowState = { mode: "follow", target: "bottom" }

export type FollowEvent =
  | { type: "reset" | "turn" | "jump" | "opening" | "content" | "user-up" }
  | { type: "arrive"; latest?: boolean }
  | { type: "user-scroll"; atBottom: boolean; latest?: boolean }

export function isFollowBottom(
  scrollHeight: number,
  scrollTop: number,
  clientHeight: number,
  slack = FOLLOW_BOTTOM_PX,
): boolean {
  return scrollHeight - scrollTop - clientHeight <= slack
}

export function shouldShowJump(state: FollowState): boolean {
  return state.mode === "read" ? state.unread : state.mode === "follow" && state.target === "opening"
}

export function reduceFollow(state: FollowState, event: FollowEvent): FollowState {
  switch (event.type) {
    case "reset": return INITIAL_FOLLOW
    case "turn": return state.mode === "read" ? state : INITIAL_FOLLOW
    case "jump": return { mode: "return" }
    case "arrive":
      if (state.mode === "read") return state
      if (state.mode === "return") return event.latest === false ? INITIAL_FOLLOW : { mode: "follow", target: "latest" }
      return state.target === "opening" ? INITIAL_FOLLOW : state
    case "opening":
      return state.mode === "follow" && state.target === "bottom" ? { mode: "follow", target: "opening" } : state
    case "user-scroll":
    case "user-up":
      if (event.type === "user-scroll" && event.atBottom) {
        return event.latest === false ? INITIAL_FOLLOW : { mode: "follow", target: "latest" }
      }
      return state.mode === "read" ? state : { mode: "read", unread: state.mode === "return" || shouldShowJump(state) }
    case "content":
      return state.mode === "read" && !state.unread ? { mode: "read", unread: true } : state
  }
}

function findAnswerRow(el: HTMLElement, answerId?: string): HTMLElement | null {
  if (!answerId) return null
  const rows = el.querySelectorAll<HTMLElement>("[data-history-message]")
  return Array.from(rows).find((row) => row.dataset.historyMessage === answerId) ?? null
}

function answerMetrics(el: HTMLElement, row: HTMLElement) {
  const message = row.querySelector("[data-slot=assistant-message]") ?? row
  const style = getComputedStyle(el)
  const viewport = el.clientHeight - (parseFloat(style.paddingBottom) || 0)
  const topPadding = parseFloat(style.paddingTop) || 0
  const bounds = message.getBoundingClientRect()
  const answerTop = bounds.top - el.getBoundingClientRect().top + el.scrollTop
  const overflows = viewport > 0 && bounds.height > viewport - topPadding && el.scrollHeight - el.clientHeight > answerTop - topPadding
  return { topPadding, answerTop, overflows }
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
  answerId,
  answerStreaming = false,
}: {
  scrollerRef: RefObject<HTMLDivElement | null>
  loaded: boolean
  threadId?: string
  growthKey: string
  lastUserId?: string
  turnId?: string
  smooth?: boolean
  answerId?: string
  answerStreaming?: boolean
}) {
  const [follow, setFollow] = useState(INITIAL_FOLLOW)
  const followRef = useRef(follow)
  const writtenTop = useRef<number | undefined>(undefined)
  const userActing = useRef(false)
  const gestureTop = useRef<number | undefined>(undefined)
  const missedFollow = useRef(false)
  const answer = useRef<HTMLElement | null>(null)
  const answerIdRef = useRef(answerId)
  answerIdRef.current = answerId
  const answerStreamingRef = useRef(answerStreaming)
  answerStreamingRef.current = answerStreaming
  // Answers ineligible to start a fresh opening-anchor: either already settled
  // when the thread opened, or explicitly skipped by returning to the bottom.
  const settledAnswer = useRef<string | undefined>(undefined)
  const followRaf = useRef(0)
  const resumeRaf = useRef(0)
  const openingRaf = useRef(0)
  const openingRef = useRef(true)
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
    if (userActing.current) {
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
      if (followRef.current.mode === "return") {
        const currentAnswerId = answerIdRef.current
        const skip = Boolean(currentAnswerId && settledAnswer.current === currentAnswerId)
        dispatchFollow({ type: "arrive", latest: skip })
        return
      }
      dispatchFollow({ type: "arrive" })
    }
    const start = answer.current
    if (start?.isConnected) {
      const { topPadding, answerTop, overflows } = answerMetrics(el, start)
      if (overflows) {
        stop()
        write(Math.max(0, answerTop - topPadding))
        if (followRef.current.mode === "return") {
          dispatchFollow({ type: "arrive", latest: false })
        }
        dispatchFollow({ type: "opening" })
        return
      }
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

  const unpin = useCallback(() => {
    stop()
    // Keep the last programmatic scrollTop so an already-queued scroll echo
    // from an in-flight followRaf write cannot re-pin the transcript.
    writtenTop.current = scrollerRef.current?.scrollTop
    missedFollow.current = false
    answer.current = null
    settledAnswer.current = undefined
    dispatchFollow({ type: "user-up" })
  }, [dispatchFollow, scrollerRef, stop])

  useLayoutEffect(() => {
    if (follow.mode === "read" && scrollerRef.current) {
      writtenTop.current = scrollerRef.current.scrollTop
    }
  }, [follow.mode, scrollerRef])

  const markSkippedIfOverflowing = useCallback((el: HTMLElement | null): boolean => {
    const currentAnswerId = answerIdRef.current
    const fromOpening = followRef.current.mode === "follow" && followRef.current.target === "opening"
    const row = el ? findAnswerRow(el, currentAnswerId) : null
    const skip = fromOpening || Boolean(el && row && answerMetrics(el, row).overflows)
    settledAnswer.current = skip && currentAnswerId ? currentAnswerId : undefined
    return skip
  }, [])

  const jumpToLatest = useCallback(() => {
    cancelResume()
    missedFollow.current = false
    answer.current = null
    markSkippedIfOverflowing(scrollerRef.current)
    dispatchFollow({ type: "jump" })
    scrollToLatest()
  }, [cancelResume, dispatchFollow, markSkippedIfOverflowing, scrollerRef, scrollToLatest])

  useLayoutEffect(() => {
    stop()
    dispatchFollow({ type: "reset" })
    openingRef.current = true
    seenUser.current = undefined
    answer.current = null
    settledAnswer.current = undefined
    writtenTop.current = undefined
    gestureTop.current = undefined
    missedFollow.current = false
  }, [threadId, dispatchFollow, stop])

  useLayoutEffect(() => {
    const onQuote = () => unpin()
    document.addEventListener(QUOTE_SELECTION_EVENT, onQuote)
    return () => document.removeEventListener(QUOTE_SELECTION_EVENT, onQuote)
  }, [unpin])

  useLayoutEffect(() => {
    // A continuation starts a new turn without a send. Release the previous
    // live-edge override, but only an actual send re-pins a reader in history.
    settledAnswer.current = undefined
    dispatchFollow({ type: "turn" })
    if (seenUser.current === lastUserId) return
    const first = seenUser.current === undefined
    seenUser.current = lastUserId
    if (!lastUserId || first) return
    answer.current = null
    if (scrollerRef.current) writtenTop.current = scrollerRef.current.scrollTop
    dispatchFollow({ type: "reset" })
  }, [turnId, lastUserId, dispatchFollow, scrollerRef])

  useLayoutEffect(() => {
    const el = scrollerRef.current
    if (!el) return
    openingRef.current = true
    const onScroll = () => {
      // A freshly mounted overflow box fires scroll at 0 when it first
      // lays out. Treating that as the reader leaving pins the history
      // at the top and never offers Jump to latest — no unread landed.
      if (openingRef.current || writtenTop.current === el.scrollTop) return
      // Shrinking content clamps the viewport upwards. Moving down to
      // exactly the same boundary is a reader returning to the live edge.
      const upward = el.scrollTop < (writtenTop.current ?? 0)
      if (upward && isClampedAtBottom(el)) {
        writtenTop.current = el.scrollTop
        gestureTop.current = el.scrollTop
        return
      }
      stop()
      missedFollow.current = false
      answer.current = null
      writtenTop.current = el.scrollTop
      const atBottom = isFollowBottom(el.scrollHeight, el.scrollTop, el.clientHeight, upward ? 1 : FOLLOW_BOTTOM_PX)
      if (atBottom) {
        dispatchFollow({ type: "user-scroll", atBottom: true, latest: markSkippedIfOverflowing(el) })
        return
      }
      settledAnswer.current = undefined
      dispatchFollow({ type: "user-scroll", atBottom: false })
    }
    const onWheel = (e: WheelEvent) => {
      if (e.deltaY >= 0) return
      if (eventIsFromNestedScroller(e.target, el)) return
      unpin()
    }
    const beginUser = () => {
      cancelResume()
      if (!userActing.current) gestureTop.current = el.scrollTop
      userActing.current = true
    }
    const endUser = () => {
      if (!userActing.current) return
      userActing.current = false
      if (!missedFollow.current || followRef.current.mode === "read") {
        gestureTop.current = undefined
        return
      }
      // Defer one frame so click (reading toggle/selection) and queued scroll
      // events from the same gesture run before replaying a missed follow.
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
    const scrollKeys = new Set(["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "])
    const onKeyDown = (e: KeyboardEvent) => {
      if (!scrollKeys.has(e.key)) return
      const target = e.target as HTMLElement | null
      if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)) return
      beginUser()
    }
    el.addEventListener("scroll", onScroll, { passive: true })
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
      const initialId = answerIdRef.current
      const initialRow = initialId ? findAnswerRow(el, initialId) : null
      if (initialId && (!answerStreamingRef.current || Boolean(initialRow && answerMetrics(el, initialRow).overflows))) {
        settledAnswer.current = initialId
      }
      openingRef.current = false
    })
    return () => {
      el.removeEventListener("scroll", onScroll)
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
      stop()
      ro?.disconnect()
      if (openingRaf.current) window.cancelAnimationFrame(openingRaf.current)
    }
  }, [loaded, threadId, cancelResume, dispatchFollow, markSkippedIfOverflowing, unpin, scrollToLatest, scrollerRef, stop])

  useLayoutEffect(() => {
    // Folding can remount the same message outside the process. Resolve
    // its row again before following growth, including a terminal batch.
    let current = followRef.current
    if (answerId && !openingRef.current && settledAnswer.current && answerId !== settledAnswer.current) {
      settledAnswer.current = undefined
      if (current.mode === "follow" && current.target === "latest") {
        dispatchFollow({ type: "turn" })
        current = followRef.current
      }
    }
    const settled = Boolean(answerId && settledAnswer.current === answerId)
    const returningForNewAnswer = current.mode === "return" && Boolean(answerId && !settled)
    if (!answerId || openingRef.current || settled || (current.mode === "follow" && current.target === "latest") ||
      (current.mode !== "follow" && !returningForNewAnswer)) {
      answer.current = null
      if (!answerId && !openingRef.current && current.mode === "follow" && current.target === "opening") {
        dispatchFollow({ type: "arrive" })
      }
    } else if (!answer.current?.isConnected || answer.current.dataset.historyMessage !== answerId) {
      answer.current = scrollerRef.current ? findAnswerRow(scrollerRef.current, answerId) : null
    }
    dispatchFollow({ type: "content" })
    scrollToLatest()
  }, [answerId, turnId, growthKey, loaded, dispatchFollow, scrollerRef, scrollToLatest])

  return { showJump: shouldShowJump(follow), jumpToLatest, unpin, pinned: follow.mode !== "read" }
}
