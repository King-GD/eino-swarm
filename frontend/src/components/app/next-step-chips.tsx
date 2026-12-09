import { useEffect, useState } from "react"
import { ArrowUpRight } from "lucide-react"

import { Skeleton } from "@/components/ui/skeleton"
import { nextStepView, predictionsEnabled } from "@/lib/composer-prediction"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"
import { useApp } from "@/store/app"

/** The engine settles every request inside its own deadline. A placeholder
 *  that outlives that means the engine went away mid-call, so stop promising a
 *  suggestion rather than spinning forever. */
const SETTLE_DEADLINE_MS = 40_000

/** Next-step suggestions for one finished turn.
 *
 *  They read the store directly, the way WaitProgress and SpawnRow already do.
 *  Threading a send callback through Transcript / BlockView / Answer would add
 *  a prop to three signatures and break their memo chain for a row that is
 *  already subscribed to this state.
 *
 *  The row belongs to the turn that produced it: a newer turn clears
 *  `transcript.prediction`, so an older answer's chips disappear instead of
 *  staying clickable against the wrong context. */
export function NextStepChips({ turnId }: { turnId: string }) {
  const t = useT()
  const prediction = useApp((s) => s.transcript.prediction)
  const predictingTurn = useApp((s) => s.transcript.predictingTurn)
  const enabled = useApp((s) => predictionsEnabled(s.meta?.swarm?.composer_predictions))
  const busy = useApp(
    (s) => s.status.running || s.transcript.running || Boolean(s.status.awaiting_answer),
  )
  const send = useApp((s) => s.send)
  const [expired, setExpired] = useState<string>()
  const [sending, setSending] = useState<string>()

  useEffect(() => { setSending(undefined) }, [turnId])
  useEffect(() => {
    if (predictingTurn !== turnId) return
    const id = window.setTimeout(() => setExpired(turnId), SETTLE_DEADLINE_MS)
    return () => window.clearTimeout(id)
  }, [predictingTurn, turnId])

  // A running turn already owns the composer. Offering the previous answer's
  // suggestions now would invite a message that lands in the wrong place.
  if (busy) return null
  const view = nextStepView({ prediction, predictingTurn }, turnId, enabled)
  if (view.kind === "none") return null
  if (view.kind === "loading") {
    if (expired === turnId) return null
    return (
      <div
        data-testid="next-step-chips-loading"
        role="status"
        className="mt-1 flex min-w-0 flex-wrap items-center gap-1.5"
      >
        <span className="sr-only">{t("composer.suggestionsLoading")}</span>
        <Skeleton className="h-6 w-24 rounded-full" />
        <Skeleton className="h-6 w-32 rounded-full" />
        <Skeleton className="h-6 w-20 rounded-full" />
      </div>
    )
  }
  return (
    <div
      data-testid="next-step-chips"
      role="group"
      aria-label={t("composer.suggestionsLabel")}
      className="mt-1 flex min-w-0 flex-wrap items-center gap-1.5 motion-safe:animate-pop-in"
    >
      {view.items.map((item) => (
        <button
          key={item}
          type="button"
          title={item}
          disabled={Boolean(sending)}
          onClick={() => {
            setSending(item)
            // Pass explicit queued delivery so a concurrent phone/schedule turn
            // cannot turn an idle chip click into steering. A refused send must
            // not leave every chip disabled for good.
            void send(item, undefined, { deliveryMode: "queue" }).then((ok) => {
              if (!ok) setSending(undefined)
            })
          }}
          className={cn(
            "group/chip inline-flex max-w-full min-w-0 items-center gap-1 rounded-full border border-transparent bg-muted/60 px-2.5 py-1 text-left text-(length:--chrome-font-size) text-muted-foreground transition-colors",
            "hover:border-border hover:bg-accent hover:text-accent-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring",
            "disabled:pointer-events-none disabled:opacity-60",
          )}
        >
          <span className="truncate">{item}</span>
          <ArrowUpRight
            aria-hidden
            className="size-3 shrink-0 opacity-0 transition-opacity group-hover/chip:opacity-60"
          />
        </button>
      ))}
    </div>
  )
}
