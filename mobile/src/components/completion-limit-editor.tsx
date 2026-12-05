import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { t } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { useCompletionLimit } from "@/lib/use-completion-limit"

/** Inline host editor used after an output-budget interruption or error. */
export function CompletionLimitEditor({ link }: { link: RemoteLink }) {
  const state = useCompletionLimit(link)
  const busy = state.loading || state.saving
  return (
    <div data-testid="completion-limit-editor" className="mt-2 space-y-2 rounded-lg border border-border bg-muted/40 px-3 py-2 text-sm">
      <p className="text-muted-foreground">{t("completionLimit.hint")}</p>
      {state.loading ? <p role="status">{t("completionLimit.loading")}</p> : null}
      {!state.loading ? (
        <label className="flex flex-col gap-1">
          <span>{t("completionLimit.label")}</span>
          <Input
            aria-label={t("completionLimit.label")}
            type="number"
            min={1}
            step={1}
            value={state.draft}
            disabled={busy || state.unsupported}
            onChange={(event) => state.edit(event.target.value)}
          />
        </label>
      ) : null}
      {state.invalid ? <p role="alert" className="text-destructive">{t("completionLimit.invalid")}</p> : null}
      {state.error ? <p role="alert" className="text-destructive">{state.error}</p> : null}
      {state.saved ? <p role="status">{t("completionLimit.saved")}</p> : null}
      {!state.loading && state.error && !state.unsupported ? (
        <Button type="button" variant="outline" disabled={busy} onClick={() => void state.reload()}>{t("scan.retry")}</Button>
      ) : null}
      <Button type="button" disabled={!state.changed || state.invalid || busy || state.unsupported} onClick={() => void state.save()}>
        {t(state.saving ? "completionLimit.saving" : "completionLimit.save")}
      </Button>
    </div>
  )
}
