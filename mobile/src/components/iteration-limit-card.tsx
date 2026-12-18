import { useRef, useState } from "react"
import { Shield } from "lucide-react"
import { isBlockedVerificationDetail } from "../../../frontend/src/lib/answer-verification"
import { Button } from "./ui/button"
import { t } from "@/lib/i18n"
import { iterationConfirmationText, type ContinuePauseDecision, type ContinuePauseTarget, type IterationConfirmation } from "@/lib/iteration-limit"

export function IterationLimitCard({ pause, target, onContinue, disabled }: {
  pause?: IterationConfirmation
  target?: ContinuePauseTarget
  onContinue?: ContinuePauseDecision
  disabled?: boolean
}) {
  const pending = useRef(false)
  const [submitted, setSubmitted] = useState(false)
  const [error, setError] = useState("")
  const decide = async (proceed: boolean) => {
    if (!onContinue || disabled || pending.current) return
    pending.current = true
    setSubmitted(true)
    setError("")
    try {
      if (target) await onContinue(proceed, target)
      else await onContinue(proceed)
    } catch (err) {
      pending.current = false
      setSubmitted(false)
      setError(err instanceof Error ? err.message : t("thread.limitFailed"))
    }
  }
  const blocked = pause?.reason === "classification_deferred" && isBlockedVerificationDetail(pause.detail)
  return (
    <div data-testid="iteration-limit" className="my-2 rounded-lg border border-border bg-muted/50 px-3 py-3 text-sm">
      <div className={blocked ? "flex min-w-0 items-start gap-2" : undefined}>
        {blocked ? <Shield aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" /> : null}
        <p className={blocked ? "text-foreground" : "text-muted-foreground"}>{pause ? iterationConfirmationText(pause) : t("thread.limitPaused")}</p>
      </div>
      {onContinue ? <div className="mt-3 flex gap-2">
        <Button aria-label={t(pause?.reason === "classification_deferred" ? "thread.deferredContinueAria" : pause ? "thread.limitContinueAria" : "thread.pausedContinueAria")} disabled={disabled || submitted} onClick={() => void decide(true)}>
          {t("thread.limitContinue")}
        </Button>
        <Button variant="outline" aria-label={t(pause?.reason === "classification_deferred" ? "thread.deferredStopAria" : pause ? "thread.limitStopAria" : "thread.pausedStopAria")} disabled={disabled || submitted} onClick={() => void decide(false)}>
          {t("thread.stop")}
        </Button>
      </div> : null}
      {pause && !pause.continued && pause.reason !== "classification_deferred" ? (
        <p className="mt-2 text-[13px] text-muted-foreground">
          {t(pause.pending ? "thread.limitSettingsHint" : "thread.limitSettingsStopped")}
        </p>
      ) : null}
      {error ? <p role="alert" className="mt-2 text-sm text-destructive">{error}</p> : null}
    </div>
  )
}
