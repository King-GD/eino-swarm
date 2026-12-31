import { Brain, ChevronRight } from "lucide-react"
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react"

import { MarqueeText } from "@/components/app/marquee"
import { Disclosure } from "@/components/ui/collapsible"
import { thoughtExpanded, thoughtFollowsStream, thoughtHasHiddenPrefix } from "@/lib/thought-scroll"
import { ProcessRows, useReadingHold } from "./process-rows"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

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
  const reading = useReadingHold(streaming, "thought-collapse")
  const expanded = thoughtExpanded(streaming, choice, reading.held || readingScrolled || hovering) || Boolean(reveal)
  const handleToggle = (next: boolean) => {
    setChoice(next)
    if (!next) {
      setReadingScrolled(false)
      setHovering(false)
    }
  }
  return (
    <div ref={reading.root} className="min-w-0">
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
      <ProcessRows open={expanded} slot="thought-collapse">
        <div
          className="mt-1 ml-2 min-w-0"
          onPointerEnter={() => { if (streaming) setHovering(true) }}
          onPointerLeave={() => setHovering(false)}
        >
          <ThoughtBody
            text={block.text}
            streaming={streaming}
            open={expanded}
            follow={streaming && choice === null}
            onReadingScrollChange={setReadingScrolled}
          />
        </div>
      </ProcessRows>
    </div>
  )
}

/** Follow tokens inside the thought until the reader scrolls up. Reopening
 *  starts at the top even when the previous collapse is still animating. */
function ThoughtBody({ text, streaming, open, follow, onReadingScrollChange }: {
  text: string
  streaming: boolean
  open: boolean
  follow: boolean
  onReadingScrollChange: (reading: boolean) => void
}) {
  const t = useT()
  const scrollerRef = useRef<HTMLDivElement>(null)
  const pinnedRef = useRef(follow)
  const openRef = useRef(open)
  const [fadeTop, setFadeTop] = useState(false)

  useLayoutEffect(() => {
    if (open && !openRef.current) {
      scrollerRef.current!.scrollTop = 0
      pinnedRef.current = false
      setFadeTop(false)
    }
    openRef.current = open
  }, [open])

  const sync = useCallback(() => {
    const el = scrollerRef.current
    if (!el || !openRef.current) return
    setFadeTop(thoughtHasHiddenPrefix(el.scrollTop))
    pinnedRef.current = thoughtFollowsStream(el.scrollHeight, el.scrollTop, el.clientHeight)
    onReadingScrollChange(!pinnedRef.current)
  }, [onReadingScrollChange])

  useEffect(() => {
    const el = scrollerRef.current
    if (!el) return
    el.addEventListener("scroll", sync, { passive: true })
    return () => el.removeEventListener("scroll", sync)
  }, [sync])

  useEffect(() => {
    if (follow) pinnedRef.current = true
  }, [follow])

  useEffect(() => {
    const el = scrollerRef.current
    if (!el || !open || !pinnedRef.current) return
    const frame = window.requestAnimationFrame(() => {
      if (!pinnedRef.current) return
      el.scrollTop = el.scrollHeight
      setFadeTop(thoughtHasHiddenPrefix(el.scrollTop))
    })
    return () => window.cancelAnimationFrame(frame)
  }, [text, streaming, open])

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
        <p className="stream-text text-(length:--chrome-font-size) leading-6 text-muted-foreground">{text}</p>
      </div>
    </div>
  )
}
