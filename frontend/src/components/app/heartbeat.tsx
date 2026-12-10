import { Loader2 } from "lucide-react"
import { useEffect, useState } from "react"

import { MarqueeText } from "./marquee"
import type { Pulse } from "@/lib/transcript"
import { useT } from "@/lib/use-t"

import { cn } from "@/lib/utils"

export interface TurnActivity {
  pulse?: Pulse
  // Capture receipt at the transcript, so moving the clock to another row
  // between pulses does not restart the elapsed time.
  receivedAt: number
  workers: number
}

export function Heartbeat({ pulse, receivedAt, workers, inline = false, separated = false }: TurnActivity & { inline?: boolean; separated?: boolean }) {
  const t = useT()
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!pulse) return
    setNow(Date.now())
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [pulse, receivedAt])
  const seconds = Math.max(0, Math.round(((pulse?.elapsedMs ?? 0) + Math.max(0, now - receivedAt)) / 1000))
  const duration = seconds < 60
    ? t("transcript.durationSeconds", { n: seconds })
    : t("transcript.durationMinutesSeconds", { m: Math.floor(seconds / 60), s: seconds % 60 })
  const label = !pulse ? t("transcript.workingEllipsis") : workers > 0
    ? t("transcript.workingAgents", { duration, n: workers, s: workers === 1 ? "" : "s" })
    : t("transcript.workingFor", { duration })
  if (inline) return pulse ? (
    <span data-testid="live-elapsed" data-find-ignore="" className="max-w-[55%] shrink-0 truncate whitespace-nowrap text-muted-foreground tabular-nums">
      · {label}
    </span>
  ) : null
  return (
    <p data-testid="heartbeat" data-generic={!pulse || undefined} data-find-ignore=""
      className={cn(
        "wb-heartbeat mt-2 flex items-center gap-2 px-2 text-xs text-muted-foreground",
        separated && "w-full border-t border-border/60 pt-2",
      )}>
      <Loader2 className="size-3 shrink-0 animate-spin" />
      <MarqueeText active className="text-(length:--chrome-font-size)" text={label} />
    </p>
  )
}
