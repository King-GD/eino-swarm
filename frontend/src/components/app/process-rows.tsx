import { memo, useLayoutEffect, useRef, useState, type ReactNode } from "react"

const collapsed = { gridTemplateRows: "0fr", opacity: 0, transform: "translateY(-8px)" }
const expanded = { gridTemplateRows: "1fr", opacity: 1, transform: "translateY(0)" }

const ProcessContent = memo(function ProcessContent({ children }: { open: boolean; children: ReactNode }) {
  return <div data-slot="process-content" className="flex min-w-0 flex-col gap-1">{children}</div>
}, (_, next) => !next.open)

/** Animate contiguous rows together. Rows between them that need a response
 * stay available, and closing never initiates another history request. */
export function ProcessRows({ open, children }: { open: boolean; children: ReactNode }) {
  const root = useRef<HTMLDivElement>(null)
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
      motion.current?.cancel()
      motion.current = null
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
    animation.onfinish = () => {
      motion.current = null
      retain(open)
    }
    const finish = () => { if (reduced?.matches) animation.finish() }
    reduced?.addEventListener("change", finish)
    return () => {
      animation.onfinish = null
      reduced?.removeEventListener("change", finish)
    }
  }, [open])

  useLayoutEffect(() => () => { motion.current?.cancel() }, [])

  if (!open && !retained) return null
  return <div ref={root} data-slot="process-rows" data-find-ignore={!open ? "" : undefined} inert={!open}>
    <div className="min-h-0 min-w-0">
      <ProcessContent open={open}>{children}</ProcessContent>
    </div>
  </div>
}
