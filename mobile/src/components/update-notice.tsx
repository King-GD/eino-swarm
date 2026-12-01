import { useSyncExternalStore } from "react"

import { installError, useAppUpdate } from "@/components/app-update-provider"
import { Button } from "@/components/ui/button"
import { downloadStatus } from "@/lib/app-update"
import { getLocale, subscribeLocale, t } from "@/lib/i18n"

export function UpdateNotice() {
  useSyncExternalStore(subscribeLocale, getLocale)
  const { automaticOffer, download, failure, dismiss, upgrade } = useAppUpdate()
  const offer = download?.offer ?? automaticOffer
  if (!offer) return null

  const status = download ? downloadStatus(download.progress) : null
  const error = installError(failure, offer)

  return (
    <div data-testid="app-update" className="flex shrink-0 flex-col gap-2 border-b border-border bg-card px-4 py-2">
      <div className="flex items-center gap-2">
        <p className="min-w-0 flex-1 text-sm" role="status">
          {status
            ? status.text
            : error
              ? error
              : t("update.available", { version: offer.version })}
        </p>
        <Button
          type="button"
          variant="ghost"
          className="h-8 shrink-0 px-3"
          aria-label={t("update.later")}
          disabled={Boolean(download)}
          onClick={() => dismiss(offer)}
        >
          {t("update.later")}
        </Button>
        <Button
          type="button"
          className="h-8 shrink-0 px-3"
          aria-label={t("update.upgrade")}
          disabled={Boolean(download)}
          onClick={() => void upgrade(offer)}
        >
          {t("update.upgrade")}
        </Button>
      </div>
      {status?.percent != null ? (
        <div
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={status.percent}
          aria-label={status.text}
          className="h-1 overflow-hidden rounded-full bg-muted"
        >
          <div className="h-full bg-primary" style={{ width: `${status.percent}%` }} />
        </div>
      ) : null}
    </div>
  )
}
