import { Brain, ChevronDown, ChevronRight, Loader2 } from "lucide-react"
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react"

import { MarqueeText } from "@/components/app/marquee"
import { Disclosure } from "@/components/ui/collapsible"
import {
  latestThoughtPreview,
  thoughtExpanded,
  thoughtFollowsStream,
  thoughtHasHiddenPrefix,
} from "@/lib/thought-scroll"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

export function Reasoning({ block, reveal, activitySuffix, defaultCollapsed = false }: {
  block: Block
  reveal?: boolean
  activitySuffix?: ReactNode
  defaultCollapsed?: boolean
}) {
  const t = useT()
  const [choice, setChoice] = useState<boolean | null>(null)
  // User view keeps process detail folded; inspection views can watch it live.
  // A reader's choice survives tokens, and Find still reveals matching text.
  const expanded = thoughtExpanded(Boolean(block.streaming) && !defaultCollapsed, choice) || Boolean(reveal)
  const preview = block.streaming && !expanded ? latestThoughtPreview(block.text) : ""
  return (
    <Disclosure
      open={expanded}
      onOpenChange={(next) => setChoice(next)}
      testId="thought-toggle"
      summary={
        <>
          {block.streaming ? (
            <Loader2 className="size-3.5 shrink-0 animate-spin" />
          ) : (
            <Brain className="size-3.5 shrink-0" />
          )}
          {block.streaming ? (
            <MarqueeText text={t("transcript.thinking")} active className="flex-none w-fit text-(length:--chrome-font-size)" />
          ) : (
            <span className="shrink-0 text-(length:--chrome-font-size)">{t("transcript.thought")}</span>
          )}
          {preview ? <ThoughtLivePreview text={preview} /> : null}
          {activitySuffix}
          {expanded ? (
            <ChevronDown className="size-3.5 shrink-0 opacity-60" />
          ) : (
            <ChevronRight className="size-3.5 shrink-0 opacity-60" />
          )}
        </>
      }
    >
      <ThoughtBody text={block.text} streaming={block.streaming} />
    </Disclosure>
  )
}

/** Single-line streaming preview beside "Thinking": grows naturally from
 *  left to right and keeps the newest words pinned at the right edge once
 *  the line overflows, fading earlier words softly on the left. */
function ThoughtLivePreview({ text }: { text: string }) {
  const scrollerRef = useRef<HTMLSpanElement>(null)
  const [fadeLeft, setFadeLeft] = useState(false)

  useLayoutEffect(() => {
    const el = scrollerRef.current
    if (!el) return
    const overflow = el.scrollWidth > el.clientWidth + 1
    el.scrollLeft = overflow ? el.scrollWidth : 0
    setFadeLeft(overflow)
  }, [text])

  return (
    <span
      ref={scrollerRef}
      data-testid="thought-live-preview"
      className={cn(
        "min-w-0 flex-1 overflow-hidden whitespace-nowrap text-(length:--chrome-font-size) text-muted-foreground/80",
        fadeLeft && "thought-preview-fade",
      )}
    >
      {text}
    </span>
  )
}

/** Live thoughts follow the newest tokens inside a 10-line window. A finished
 *  thought that the user opens starts at the top, because they came back to
 *  read it, not to watch it grow. */
function ThoughtBody({ text, streaming }: { text: string; streaming?: boolean }) {
  const t = useT()
  const scrollerRef = useRef<HTMLDivElement>(null)
  const pinnedRef = useRef(Boolean(streaming))
  const followRaf = useRef(0)
  const [fadeTop, setFadeTop] = useState(false)

  const sync = useCallback(() => {
    const el = scrollerRef.current
    if (!el) return
    setFadeTop(thoughtHasHiddenPrefix(el.scrollTop))
    pinnedRef.current = thoughtFollowsStream(el.scrollHeight, el.scrollTop, el.clientHeight)
  }, [])

  useEffect(() => {
    const el = scrollerRef.current
    if (!el) return
    el.addEventListener("scroll", sync, { passive: true })
    sync()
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
      sync()
    })
    return () => window.cancelAnimationFrame(followRaf.current)
  }, [text, streaming, sync])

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
