import { useContext, useLayoutEffect, useRef, useState, type ReactNode } from "react"

import { TranscriptViewport } from "@/lib/follow-scroll"

const collapsed = { gridTemplateRows: "0fr", opacity: 0, transform: "translateY(-8px)" }
const expanded = { gridTemplateRows: "1fr", opacity: 1, transform: "translateY(0)" }

// Interleaved slices share a hold for the lifetime of a reading session.
// Key by viewport and turn, since the folded items change as tokens arrive.
type TurnHold = { held: boolean; listeners: Set<(held: boolean) => void> }
const turnHolds = new WeakMap<HTMLElement, Map<string, TurnHold>>()

/** Only a step already on screen can acquire a reading hold. A finished
 *  disclosure further up the log must stay closed when the reader wheels. */
export function useReadingHold(active: boolean, slot: "thought-collapse" | "process-rows", turnId?: string) {
  const viewport = useContext(TranscriptViewport)
  const root = useRef<HTMLDivElement>(null)
  const [held, setHeld] = useState(false)
  const reading = viewport?.pinned === false
  const group = useRef<TurnHold | null>(null)
  useLayoutEffect(() => {
    const scroller = viewport?.scrollerRef.current
    if (!reading || !scroller || turnId === undefined) return
    const turns = turnHolds.get(scroller) ?? new Map<string, TurnHold>()
    turnHolds.set(scroller, turns)
    const hold = turns.get(turnId) ?? { held: false, listeners: new Set() }
    turns.set(turnId, hold)
    hold.listeners.add(setHeld)
    group.current = hold
    setHeld(hold.held)
    return () => {
      group.current = null
      hold.listeners.delete(setHeld)
      if (!hold.listeners.size) turns.delete(turnId)
    }
  }, [reading, turnId, viewport?.scrollerRef])

  useLayoutEffect(() => {
    const scroller = viewport?.scrollerRef.current
    if (!reading || !scroller) {
      setHeld(false)
      return
    }
    const bounds = scroller.getBoundingClientRect()
    const visible = Array.from(root.current?.querySelectorAll<HTMLElement>(`[data-slot=${slot}]`) ?? []).find(row => {
      const rect = row.getBoundingClientRect()
      return rect.height > 0 && rect.bottom > bounds.top && rect.top < bounds.bottom
    })
    if (visible) {
      viewport.holdReading?.(visible)
      const hold = group.current
      if (hold) {
        hold.held = true
        hold.listeners.forEach(update => update(true))
      } else {
        setHeld(true)
      }
    }
  }, [reading, active, slot, turnId, viewport?.scrollerRef, viewport?.holdReading])
  return { root, held }
}

/** Animate contiguous rows together. Rows between them that need a response
 * stay available, and closing never initiates another history request. */
export function ProcessRows({ open, children, split = false, slot = "process-rows" }: {
  open: boolean
  children: ReactNode
  split?: boolean
  slot?: "thought-collapse" | "process-rows"
}) {
  const root = useRef<HTMLDivElement>(null)
  const trackFold = useContext(TranscriptViewport)?.trackFold
  const previous = useRef(open)
  const motion = useRef<Animation | null>(null)
  const [retained, retain] = useState(open)

  useLayoutEffect(() => {
    const el = root.current
    if (!el || previous.current === open) return
    previous.current = open
    retain(true)
    const reduced = window.matchMedia?.("(prefers-reduced-motion: reduce)")
    if (!el.animate || reduced?.matches) {
      if (split) el.inert = !open
      motion.current?.cancel()
      motion.current = null
      // The inert grid has already reached zero. Its child still has the
      // natural height needed for an instantaneous fold above the reader.
      if (!open) trackFold?.(el, el.firstElementChild?.scrollHeight)()
      retain(open)
      return
    }

    let animation = motion.current
    if (animation && animation.playState !== "finished") {
      animation.reverse()
    } else {
      // Give the content a short head start fading out before its space closes.
      const frames = open ? [collapsed, expanded] : [
        expanded, { offset: 0.25, gridTemplateRows: "1fr" },
        { offset: 0.75, opacity: 0, transform: collapsed.transform }, collapsed,
      ]
      animation = el.animate(frames, { duration: open ? 220 : 200, easing: open ? "ease-out" : "ease-in" })
      motion.current = animation
    }
    // Inert grids have zero height. For a split turn, start each animation
    // before releasing its space so measuring one slice cannot clamp the
    // viewport while the other slices are still waiting for their effects.
    if (split) el.inert = !open
    const release = trackFold?.(el)
    animation.onfinish = () => {
      release?.()
      motion.current = null
      retain(open)
    }
    const finish = () => { if (reduced?.matches) animation.finish() }
    reduced?.addEventListener("change", finish)
    return () => {
      animation.onfinish = null
      reduced?.removeEventListener("change", finish)
      release?.()
    }
  }, [open, split, trackFold])

  useLayoutEffect(() => () => { motion.current?.cancel() }, [])

  if (!open && !retained) return null
  return <div ref={root} data-slot={slot} data-find-ignore={!open ? "" : undefined} inert={split ? undefined : !open}>
    <div className="min-h-0 min-w-0">
      {slot === "thought-collapse" ? children :
        <div data-slot="process-content" className="flex min-w-0 flex-col gap-1">{children}</div>}
    </div>
  </div>
}
