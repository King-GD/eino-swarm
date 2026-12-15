import { Loader2 } from "lucide-react"
import { useEffect, useState } from "react"

import { MarqueeText } from "./marquee"
import type { Pulse } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"

export interface TurnActivity {
  pulse?: Pulse
  receivedAt: number
  workers: number
}

export function Heartbeat({ pulse, receivedAt, workers, inline = false }: TurnActivity & { inline?: boolean }) {
  const t = useT()
  const developer = useApp((s) => s.transcriptMode === "developer")
  const timedPulse = developer ? pulse : undefined
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!timedPulse) return
    setNow(Date.now())
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [timedPulse, receivedAt])
  let label = pulse && workers > 0 ? t("transcript.workingAgents", { n: workers, s: workers === 1 ? "" : "s" }) : ""
  if (timedPulse) {
    const seconds = Math.max(0, Math.round((timedPulse.elapsedMs + Math.max(0, now - receivedAt)) / 1000))
    const duration = seconds < 60
      ? t("transcript.durationSeconds", { n: seconds })
      : t("transcript.durationMinutesSeconds", { m: Math.floor(seconds / 60), s: seconds % 60 })
    label = [t("transcript.workingFor", { duration }), label].filter(Boolean).join(" · ")
  }
  if (inline) return label ? (
    <span data-find-ignore="" className="max-w-[55%] shrink-0 truncate whitespace-nowrap text-muted-foreground tabular-nums">
      · {label}
    </span>
  ) : null
  return (
    <p data-testid="heartbeat" data-generic={!pulse || undefined} data-find-ignore=""
      className="wb-heartbeat mt-2 flex items-center gap-2 px-2 text-xs text-muted-foreground">
      <Loader2 className="size-3 shrink-0 animate-spin" />
      <MarqueeText active className="text-(length:--chrome-font-size)" text={label || t("transcript.workingEllipsis")} />
    </p>
  )
}
