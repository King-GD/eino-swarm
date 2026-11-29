import { useEffect, useRef, useState } from "react"
import { createPortal } from "react-dom"

import { installError, useAppUpdate } from "@/components/app-update-provider"
import { Button } from "@/components/ui/button"
import { checkAppVersionNow, downloadStatus, type VersionCheckResult } from "@/lib/app-update"
import { t } from "@/lib/i18n"

type Phase = VersionCheckResult | { status: "checking" }

export function VersionCheck({ onClose }: { onClose: () => void }) {
  const { download, failure, upgrade } = useAppUpdate()
  const [phase, setPhase] = useState<Phase>(() => download
    ? { status: "available", offer: download.offer }
    : { status: "checking" })
  const checkOnOpen = useRef(!download)
  const live = useRef(false)
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose

  useEffect(() => {
    live.current = true
    let checking = true
    if (checkOnOpen.current) {
      void checkAppVersionNow().then((result) => {
        if (checking) setPhase(result)
      })
    }
    return () => {
      checking = false
      live.current = false
    }
  }, [])

  // The dialog sits above Add a PC. Android back must close it, not the screen under it.
  useEffect(() => {
    const prev = window.__zwaiAndroidBack
    const hook = () => {
      onCloseRef.current()
      return true
    }
    window.__zwaiAndroidBack = hook
    return () => {
      if (window.__zwaiAndroidBack !== hook) return
      if (prev) window.__zwaiAndroidBack = prev
      else delete window.__zwaiAndroidBack
    }
  }, [])

  const offer = download?.offer ?? (phase.status === "available" ? phase.offer : null)
  const progress = download ? downloadStatus(download.progress) : null
  const checking = !download && phase.status === "checking"
  const statusText = progress
    ? progress.text
    : checking
      ? t("update.checking")
      : phase.status === "current"
        ? t("update.current")
        : offer
          ? t("update.ask", { version: offer.version })
          : ""
  const failed = !download && (phase.status === "error" ? phase.message : installError(failure, offer))

  const onUpgrade = () => {
    if (!offer) return
    void upgrade(offer).then((result) => {
      if (live.current && result === "installed") onCloseRef.current()
    })
  }

  // Home scrolls inside overflow-hidden. A fixed sheet kept there gets clipped.
  return createPortal(
    <div className="fixed inset-0 z-50 flex flex-col justify-end">
      <button
        type="button"
        className="absolute inset-0 bg-foreground/40"
        aria-label={t("home.close")}
        onClick={onClose}
      />
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="version-check-title"
        aria-busy={checking || Boolean(download)}
        className="relative z-10 rounded-t-2xl border border-border bg-background px-5 pb-[env(safe-area-inset-bottom)] pt-4"
      >
        <h2 id="version-check-title" className="text-lg font-semibold tracking-tight">
          {t("update.check")}
        </h2>
        {statusText ? (
          <p className="mt-2 text-sm" role="status">
            {statusText}
          </p>
        ) : null}
        {failed ? (
          <p className="mt-2 text-sm text-destructive" role="alert">
            {failed}
          </p>
        ) : null}
        {checking || (progress && progress.percent == null) ? (
          <div
            role="progressbar"
            aria-label={statusText || t("update.checking")}
            className="mt-3 h-1 overflow-hidden rounded-full bg-muted"
          >
            <div className="h-full w-1/3 animate-pulse bg-primary" />
          </div>
        ) : null}
        {progress?.percent != null ? (
          <div
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={progress.percent}
            aria-label={progress.text}
            className="mt-3 h-1 overflow-hidden rounded-full bg-muted"
          >
            <div className="h-full bg-primary" style={{ width: `${progress.percent}%` }} />
          </div>
        ) : null}
        <div className="mt-4 flex justify-end gap-2 pb-4">
          {offer ? (
            <>
              <Button
                type="button"
                variant="ghost"
                disabled={Boolean(download)}
                aria-label={t("update.later")}
                onClick={onClose}
              >
                {t("update.later")}
              </Button>
              <Button
                type="button"
                disabled={Boolean(download)}
                aria-label={t("update.upgrade")}
                onClick={onUpgrade}
              >
                {t("update.upgrade")}
              </Button>
            </>
          ) : (
            <Button type="button" variant="outline" aria-label={t("home.close")} onClick={onClose}>
              {t("home.close")}
            </Button>
          )}
        </div>
      </div>
    </div>,
    document.body,
  )
}
