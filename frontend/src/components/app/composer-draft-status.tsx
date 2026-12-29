import { Button } from "@/components/ui/button"
import type { ComposerDraftSession, ComposerDraftSnapshot } from "@/lib/composer-draft"
import { useT } from "@/lib/use-t"

interface DraftStatusProps {
  session: ComposerDraftSession
  snapshot: ComposerDraftSnapshot
  disabled?: boolean
  requiresPlanning?: boolean
  onReturnToPlanning?: () => void
}

export function ComposerDraftStatus({ session, snapshot, disabled = false, requiresPlanning, onReturnToPlanning }: DraftStatusProps) {
  const t = useT()
  const uncertain = snapshot.draft.state === "uncertain"
  const showPlanning = requiresPlanning && snapshot.draft.state === "editing" && !snapshot.error && !snapshot.conflict
  if (!snapshot.error && !snapshot.conflict && !uncertain && !showPlanning) return null
  const hasDraft = Boolean(snapshot.draft.planning_only || snapshot.draft.text || snapshot.draft.uploads?.length || snapshot.draft.quotes.length || snapshot.draft.files.length)
  return <div data-testid="composer-draft-status" className="pointer-events-auto px-4 py-1 text-(length:--chrome-font-size) text-muted-foreground" aria-live="polite">
    <p role="alert">
      {uncertain ? t("draft.uncertain") : snapshot.conflict ? t("draft.conflict") : showPlanning ? t("draft.planningOnly") : t("draft.failed")}
    </p>
    {snapshot.error ? <p className="wrap-break-word text-destructive">{snapshot.error}</p> : null}
    {showPlanning && snapshot.draft.key.startsWith("thread:") && onReturnToPlanning ? <Button type="button" variant="link" size="sm" disabled={disabled || snapshot.busy}
      onClick={onReturnToPlanning}>{t("draft.returnToPlanning")}</Button> : null}
    {snapshot.conflict ? <>
      <Button type="button" variant="link" size="sm" disabled={disabled || snapshot.saving} onClick={() => void session.useStoredDraft().catch(() => undefined)}>{t("draft.useStored")}</Button>
      <Button type="button" variant="link" size="sm" disabled={disabled || snapshot.saving} onClick={() => void session.saveCurrentDraft().catch(() => undefined)}>{t("draft.useCurrent")}</Button>
    </> : null}
    {snapshot.error && !snapshot.conflict ? <Button type="button" variant="link" size="sm" disabled={disabled || snapshot.saving || snapshot.loading}
      onClick={() => void (snapshot.loaded ? session.flush() : session.load()).catch(() => undefined)}>
      {t(snapshot.loaded ? "draft.retry" : "draft.retryLoad")}
    </Button> : null}
    {uncertain ? <Button type="button" variant="link" size="sm" disabled={disabled || snapshot.saving}
      onClick={() => void session.resumeEditing().catch(() => undefined)}>{t("draft.resume")}</Button> : null}
    {hasDraft ? <Button type="button" variant="link" size="sm" disabled={disabled || snapshot.saving || snapshot.loading || snapshot.draft.state === "sending"}
      onClick={() => void session.discard().catch(() => undefined)}>{t("draft.discard")}</Button> : null}
  </div>
}
