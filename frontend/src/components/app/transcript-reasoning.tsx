import { Brain, ChevronRight } from "lucide-react"
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react"

import { MarqueeText } from "@/components/app/marquee"
import { Disclosure } from "@/components/ui/collapsible"
import {
  thoughtExpanded,
  thoughtFollowsStream,
  thoughtHasHiddenPrefix,
} from "@/lib/thought-scroll"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

const collapsedThought = { gridTemplateRows: "0fr", opacity: 0, transform: "translateY(-4px)" }
const expandedThought = { gridTemplateRows: "1fr", opacity: 1, transform: "translateY(0)" }

export function Reasoning({ block, reveal, elapsed }: {
  block: Block
  reveal?: boolean
  elapsed?: ReactNode
  defaultCollapsed?: boolean
}) {
  const t = useT()
  const [choice, setChoice] = useState<boolean | null>(null)
  const [readingScrolled, setReadingScrolled] = useState(false)
  const [hovering, setHovering] = useState(false)
  const streaming = Boolean(block.streaming)
  // Live thoughts stream open and collapse smoothly once finished unless the
  // reader scrolled up or is hovering the body; a manual click always wins,
  // and Find still reveals matching text.
  const expanded = thoughtExpanded(streaming, choice, readingScrolled || hovering) || Boolean(reveal)
  const handleToggle = (next: boolean) => {
    setChoice(next)
    if (!next) {
      setReadingScrolled(false)
      setHovering(false)
    }
  }
  return (
    <div className="min-w-0">
      <Disclosure
        open={expanded}
        onOpenChange={handleToggle}
        testId="thought-toggle"
        summary={
          <>
            <Brain className="size-3.5 shrink-0" />
            {streaming ? (
              <MarqueeText text={t("transcript.thinking")} active className="flex-none w-fit text-(length:--chrome-font-size)" />
            ) : (
              <span className="text-(length:--chrome-font-size)">{t("transcript.thought")}</span>
            )}
            {elapsed}
            <ChevronRight
              aria-hidden
              className={cn("size-3.5 opacity-60 motion-safe:transition-transform", expanded && "rotate-90")}
            />
          </>
        }
      />
      <ThoughtCollapse open={expanded}>
        <div
          className="mt-1 pl-2"
          onPointerEnter={() => { if (streaming) setHovering(true) }}
          onPointerLeave={() => setHovering(false)}
        >
          <ThoughtBody
            text={block.text}
            streaming={streaming}
            onReadingScrollChange={setReadingScrolled}
          />
        </div>
      </ThoughtCollapse>
    </div>
  )
}

/** Smoothly expand and collapse a thought body using the same WAAPI grid-row
 *  transition as ProcessRows, while keeping closed thoughts unmounted. */
function ThoughtCollapse({ open, children }: { open: boolean; children: ReactNode }) {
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
      const frames = open ? [collapsedThought, expandedThought] : [
        expandedThought, { offset: 0.25, gridTemplateRows: "1fr" },
        { offset: 0.75, opacity: 0, transform: collapsedThought.transform }, collapsedThought,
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
  return (
    <div ref={root} data-slot="thought-collapse" data-find-ignore={!open ? "" : undefined} inert={!open}>
      <div className="min-h-0 min-w-0">{children}</div>
    </div>
  )
}

/** Live thoughts follow the newest tokens inside a 10-line window. A finished
 *  thought that the user opens starts at the top, because they came back to
 *  read it, not to watch it grow. */
function ThoughtBody({ text, streaming, onReadingScrollChange }: {
  text: string
  streaming?: boolean
  onReadingScrollChange: (reading: boolean) => void
}) {
  const t = useT()
  const scrollerRef = useRef<HTMLDivElement>(null)
  const pinnedRef = useRef(Boolean(streaming))
  const streamingRef = useRef(Boolean(streaming))
  const followRaf = useRef(0)
  const [fadeTop, setFadeTop] = useState(false)

  streamingRef.current = Boolean(streaming)

  const sync = useCallback(() => {
    const el = scrollerRef.current
    if (!el) return
    setFadeTop(thoughtHasHiddenPrefix(el.scrollTop))
    const follows = thoughtFollowsStream(el.scrollHeight, el.scrollTop, el.clientHeight)
    pinnedRef.current = follows
    if (streamingRef.current) {
      onReadingScrollChange(!follows)
    } else if (follows) {
      onReadingScrollChange(false)
    }
  }, [onReadingScrollChange])

  useEffect(() => {
    const el = scrollerRef.current
    if (!el) return
    el.addEventListener("scroll", sync, { passive: true })
    setFadeTop(thoughtHasHiddenPrefix(el.scrollTop))
    return () => el.removeEventListener("scroll", sync)
  }, [sync])

  useEffect(() => {
    if (streaming) pinnedRef.current = true
  }, [streaming])

  useEffect(() => {
    if (!pinnedRef.current) return
    const el = scrollerRef.current
    if (!el) return
    followRaf.current = window.requestAnimationFrame(() => {
      if (!pinnedRef.current) return
      el.scrollTop = el.scrollHeight
      setFadeTop(thoughtHasHiddenPrefix(el.scrollTop))
    })
    return () => window.cancelAnimationFrame(followRaf.current)
  }, [text, streaming])

  return (
    <div className="relative isolate">
      {fadeTop ? (
        <div
          aria-hidden
          data-testid="thought-fade"
          className="thought-fade pointer-events-none absolute inset-x-0 top-0 z-1 h-10"
        />
      ) : null}
      <div
        ref={scrollerRef}
        data-testid="thought-scroll"
        data-overflow-top={fadeTop ? "true" : undefined}
        role="region"
        aria-label={streaming ? t("transcript.thinking") : t("transcript.thought")}
        className="thought-scroll thin-scrollbar border-l-2 border-border pl-3"
      >
        <p className="stream-text text-[13px] leading-6 text-muted-foreground">{text}</p>
      </div>
    </div>
  )
}
