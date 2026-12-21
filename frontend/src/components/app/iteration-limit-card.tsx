import { Shield } from "lucide-react"

import { isBlockedVerificationDetail, verificationPauseText } from "@/lib/answer-verification"
import { Button } from "@/components/ui/button"
import { MANAGER_ROUNDS_SETTINGS_KEY } from "@/lib/manager-rounds"
import { useT } from "@/lib/use-t"
import type { Block } from "@/lib/transcript"
import { useApp } from "@/store/app"
import { openSettings } from "@/store/settings-sheet"

export function IterationLimitCard({ block }: { block: Block }) {
  const t = useT()
  const extendTurn = useApp((s) => s.extendTurn)
  // The composer follows this server flag. The folded transcript can be idle
  // while the turn is still owned, and a decline is stored before that flag
  // clears. Either one used to paint the idle sentence over a live turn.
  const status = useApp((s) => s.status)
  const live = status.running
  const { limit = 0, extendBy = 0, continued, reason, automaticResume, waitId, pauseId = waitId } = block.confirm ?? {}
  const collection = reason === "workers_uncollected"
  const deferred = reason === "classification_deferred"
  const blocked = deferred && isBlockedVerificationDetail(block.confirm?.detail)
  const open = Boolean(block.confirm?.pending && live && status.awaiting_continue !== false &&
    (!status.turn_id || status.turn_id === block.turnId) &&
    (!status.continue_pause_id || status.continue_pause_id === pauseId))
  const submit = (proceed: boolean) => pauseId && block.turnId
    ? extendTurn(proceed, { turnId: block.turnId, pauseId })
    : extendTurn(proceed)
  const closing = collection && live && block.confirm?.pending === false && !continued
  // The slice already offered was copied when the pause started. Saving a new
  // cap changes the next pause, so a continued card does not repeat the link.
  // A deferred answer check also pauses here, but its number is rounds already
  // used, so it must not offer the round-cap setting.
  const showSettings = !collection && !deferred && !continued
  return (
    <div data-testid="iteration-limit" className="my-2 rounded-lg border border-border bg-muted/50 px-3 py-3 text-sm">
      <div className={blocked ? "flex items-start gap-2" : undefined}>
        {blocked ? <Shield aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" /> : null}
        <p className="text-foreground">
          {collection
            ? t(open ? automaticResume ? "transcript.collectionWaiting" : "transcript.collectionPaused"
              : continued ? "transcript.collectionContinued"
              : closing ? "transcript.collectionClosing"
              : "transcript.collectionStopped")
            : deferred
              ? verificationPauseText(t, block.confirm!)
              : t("transcript.limitAsk", { limit, extendBy })}
        </p>
      </div>
      {open ? (
        <div className="mt-3 flex gap-2">
          <Button size="sm" aria-label={t(collection ? "transcript.collectionContinue" : deferred ? "transcript.deferredContinueAria" : "transcript.continueAria")}
            onClick={() => void submit(true)}>{t("transcript.continue")}</Button>
          <Button size="sm" variant="outline" aria-label={t(collection ? "transcript.collectionStop" : deferred ? "transcript.deferredStopAria" : "transcript.stopAria")}
            onClick={() => void submit(false)}>{t("transcript.stop")}</Button>
        </div>
      ) : !collection && !deferred ? (
        <p className="mt-2 text-[13px] text-muted-foreground">
          {continued ? t("transcript.limitContinued", { extendBy }) : t("transcript.limitStopped", { limit })}
        </p>
      ) : null}
      {showSettings ? (
        <p className="mt-2 text-[13px] text-muted-foreground">
          {t(open ? "transcript.limitSettingsHint" : "transcript.limitSettingsStopped")}{" "}
          <Button
            type="button"
            variant="link"
            className="h-auto px-0 py-0 text-[13px] underline underline-offset-4"
            onClick={() => openSettings("swarm", MANAGER_ROUNDS_SETTINGS_KEY)}
          >
            {t("settings.swarm.managerRounds")}
          </Button>
        </p>
      ) : null}
    </div>
  )
}
