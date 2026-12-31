import { Brain, ChevronRight } from "lucide-react"
import { useState, type ReactNode } from "react"

import { MarqueeText } from "@/components/app/marquee"
import { Disclosure } from "@/components/ui/collapsible"
import { thoughtExpanded } from "@/lib/thought-scroll"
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
  const [hovering, setHovering] = useState(false)
  const streaming = Boolean(block.streaming)
  const reading = useReadingHold(streaming, "thought-collapse")
  const expanded = thoughtExpanded(streaming, choice, reading.held || hovering) || Boolean(reveal)
  const handleToggle = (next: boolean) => {
    setChoice(next)
    if (!next) {
      setHovering(false)
    }
  }
  return (
    <div ref={reading.root} className="min-w-0">
      <Disclosure
        open={expanded}
        onOpenChange={handleToggle}
        testId="thought-toggle"
        hint={t(expanded ? "transcript.hideThought" : "transcript.showThought")}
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
          data-testid="thought-scroll"
          role="region"
          aria-label={streaming ? t("transcript.thinking") : t("transcript.thought")}
          className="mt-1 ml-2 min-w-0 border-l-2 border-border pl-3"
          onPointerEnter={() => { if (streaming) setHovering(true) }}
          onPointerLeave={() => setHovering(false)}
        >
          <p className="stream-text text-(length:--chrome-font-size) leading-6 text-muted-foreground">{block.text}</p>
        </div>
      </ProcessRows>
    </div>
  )
}
