import { MarqueeText } from "./marquee"
import { useEffect, useState } from "react"
import type { Block, TurnState } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { formatDuration } from "@/lib/utils"

function phase(last?: Block) {
  if (last?.kind === "reasoning") return "transcript.thinking"
  if (last?.kind === "answer" && last.streaming) return "transcript.phase.answer"
  if (last?.tool?.pending) {
    switch (last.tool.name) {
      case "read": return "transcript.phase.read"
      case "write":
      case "edit": return "transcript.phase.edit"
      case "wait_agents": return "transcript.phase.wait"
      default: return "transcript.phase.tool"
    }
  }
  return "transcript.thinking"
}

export function Activity({ last, running, turn }: { last?: Block; running: boolean; turn?: TurnState }) {
  const t = useT()
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!running) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [running])
  const elapsed = (running ? now : Date.parse(turn?.endedAt ?? "")) - Date.parse(turn?.startedAt ?? "")
  const action = phase(last)
  const duration = elapsed >= 0 ? elapsed < 1000 ? "0s" : formatDuration(Math.floor(elapsed / 1000) * 1000) : ""
  const detail = action === "transcript.thinking" ? "" : t(action)
  return <span data-testid={running ? "heartbeat" : undefined} data-find-ignore="" className="inline-flex min-w-0 items-center gap-2 text-(length:--chrome-font-size) leading-5 text-muted-foreground">
    {running ? <>
      <MarqueeText active className="flex-none" text={t("transcript.thinking")} />
      {detail && <span className="truncate">{detail}</span>}
    </> : t(duration && turn?.status === "done" ? "transcript.phase.elapsed" : "transcript.phase.details")}
    {duration && <span className="shrink-0 tabular-nums">{duration}</span>}
  </span>
}
