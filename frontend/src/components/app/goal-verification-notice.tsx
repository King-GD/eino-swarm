import { useState } from "react"

import { ToolResultBody } from "@/components/app/tool-result"
import { api } from "@/lib/api"
import type { GoalVerification } from "@/lib/goal-verification"
import { MANAGER_ID } from "@/lib/transcript"
import { useT } from "@/lib/use-t"

type Source = { args: string; result: string } | "loading" | "unavailable"

export function GoalVerificationNotice({ turnId, proof }: { turnId: string; proof: GoalVerification }) {
  const t = useT()
  const [source, setSource] = useState<Source>()

  async function loadSource() {
    if (source && source !== "unavailable") return
    setSource("loading")
    try {
      const trace = await api.trace(turnId)
      const result = trace.events.find((event) => event.kind === "tool_result" && event.seq === proof.resultSeq &&
        event.turn_id === turnId && event.agent_id === MANAGER_ID && event.tool_call_id === proof.callId && !event.err)
      if (trace.turn.id === turnId && result?.text) {
        const run = JSON.parse(result.text) as { full_command?: unknown; exit_code?: unknown; failed?: unknown } | null
        if (typeof run?.full_command === "string" && run.full_command && run.exit_code === 0 && run.failed === false) {
          setSource({ args: JSON.stringify({ command: run.full_command }), result: result.text })
          return
        }
      }
    } catch {
      // Closing and reopening the evidence row retries the historical read.
    }
    setSource("unavailable")
  }

  return (
    <div className="my-2 min-w-0 rounded-lg border border-border bg-muted/50 px-3 py-2 text-(length:--chrome-font-size) text-muted-foreground">
      <p>{t("notice.goalCompleted")}</p>
      <details data-testid="goal-verification-details" className="mt-1" onToggle={(event) => {
        if (event.currentTarget.open) void loadSource()
      }}>
        <summary className="w-fit cursor-pointer text-foreground">{t("notice.goalVerification")}</summary>
        <div className="mt-2 space-y-2">
          <p>{t("notice.goalVerificationPassed", { seq: proof.resultSeq })}</p>
          {source === "loading" ? <p role="status">{t("notice.goalVerificationLoading")}</p> : null}
          {source === "unavailable" ? <p role="status">{t("notice.goalVerificationUnavailable")}</p> : null}
          {source && typeof source === "object" ? <ToolResultBody name="exec" args={source.args} result={source.result} /> : null}
        </div>
      </details>
    </div>
  )
}
