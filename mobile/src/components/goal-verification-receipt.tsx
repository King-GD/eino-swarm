import { useEffect, useState } from "react"

import { Button } from "@/components/ui/button"
import { t } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { readGoalVerificationReceipt, type GoalReceiptReference } from "@/lib/remote-files"
import type { GoalVerification } from "../../../frontend/src/lib/goal-verification"

type ReceiptRequest = GoalReceiptReference & { link: RemoteLink }
type ReceiptResult = Awaited<ReturnType<typeof readGoalVerificationReceipt>> | "unavailable"

export function GoalVerificationReceipt({ text, proof, turnId, completionSeq, owner }: {
  text: string
  proof: GoalVerification
  turnId: string
  completionSeq: number
  owner?: { link: RemoteLink; threadId: string }
}) {
  const [request, setRequest] = useState<ReceiptRequest>()
  const [result, setResult] = useState<ReceiptResult>()
  if (request && (request.link !== owner?.link || request.threadId !== owner?.threadId || request.turnId !== turnId ||
    request.completionSeq !== completionSeq || request.callId !== proof.callId || request.resultSeq !== proof.resultSeq)) {
    setRequest(undefined)
    setResult(undefined)
  }

  useEffect(() => {
    if (!request) return
    const controller = new AbortController()
    void readGoalVerificationReceipt(request.link, request, controller.signal).then(receipt => {
      if (!controller.signal.aborted) setResult(receipt)
    }).catch(() => {
      if (!controller.signal.aborted) setResult("unavailable")
    })
    return () => controller.abort()
  }, [request])

  function load() {
    if (!owner?.link.alive()) {
      setResult("unavailable")
      return
    }
    setResult(undefined)
    setRequest({ ...owner, ...proof, turnId, completionSeq })
  }

  return (
    <div className="space-y-1 text-[11px] text-muted-foreground">
      <p>{text}</p>
      <details data-testid="goal-verification-details" onToggle={(event) => {
        if (event.currentTarget.open && !request && !result) load()
      }}>
        <summary className="w-fit cursor-pointer py-1 text-foreground">{t("notice.goalVerification")}</summary>
        <div className="space-y-2">
          <p>{t("notice.goalVerificationPassed", { seq: proof.resultSeq })}</p>
          {request && !result ? <p role="status">{t("notice.goalVerificationLoading")}</p> : null}
          {result === "unavailable" || (!request && !result) ? (
            <>
              {result === "unavailable" ? <p role="alert">{t("notice.goalVerificationUnavailable")}</p> : null}
              <Button type="button" variant="ghost" className="h-auto px-1.5 py-1" onClick={load}>
                {t("files.retry")}
              </Button>
            </>
          ) : null}
          {result && typeof result === "object" ? (
            <div className="space-y-2 text-foreground">
              <ReceiptText label={t("notice.goalVerificationCommand")} text={result.command} />
              {result.stdout ? <ReceiptText label={t("notice.goalVerificationStdout")} text={result.stdout} /> : null}
              {result.stderr ? <ReceiptText label={t("notice.goalVerificationStderr")} text={result.stderr} /> : null}
              {result.truncated ? <p>{t("notice.goalVerificationTruncated")}</p> : null}
            </div>
          ) : null}
        </div>
      </details>
    </div>
  )
}

function ReceiptText({ label, text }: { label: string; text: string }) {
  return (
    <div className="space-y-1">
      <p>{label}</p>
      <pre className="max-h-56 overflow-auto whitespace-pre-wrap wrap-break-word rounded-md bg-muted px-2 py-1.5">{text}</pre>
    </div>
  )
}
