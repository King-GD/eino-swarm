import { useEffect, useRef, useState } from "react"
import { AlertCircle, ArrowDownToLine, CheckCircle2, Info, X } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { api } from "@/lib/api"
import {
  DesktopUpdateController,
  dismissDesktopVersion,
  dismissedDesktopVersion,
  watchDesktopUpdates,
  type DesktopUpdatePhase,
} from "@/lib/desktop-update"
import { desktopShell } from "@/lib/shell"
import { useT, type Translate } from "@/lib/use-t"
import { cn } from "@/lib/utils"

const RING_RADIUS = 10
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS

let ask: (() => void) | null = null

/** The app menu calls this. The rail update control owns the request. */
export function requestDesktopUpdateCheck() {
  ask?.()
}

export function DesktopUpdateControl() {
  const t = useT()
  const [phase, setPhase] = useState<DesktopUpdatePhase>({ kind: "hidden" })
  const [open, setOpen] = useState(false)
  const container = useRef<HTMLDivElement>(null)
  const autoOpened = useRef(false)
  const restoreFocus = useRef(true)
  const controller = useRef<DesktopUpdateController | null>(null)

  useEffect(() => {
    if (!desktopShell()) return
    const updater = new DesktopUpdateController({
      check: api.desktopUpdate,
      install: api.installDesktopUpdate,
      progress: api.desktopUpdateProgress,
      dismissedVersion: dismissedDesktopVersion,
      dismissVersion: dismissDesktopVersion,
      onChange: (next) => {
        setPhase(next)
        if (next.kind === "hidden") setOpen(false)
        else if ((next.kind === "error" || next.kind === "unsupported" || next.kind === "restartPending") && !hasBlockingOverlay(container.current)) {
          autoOpened.current = true
          setOpen(true)
        }
      },
    })
    controller.current = updater
    const manual = () => {
      autoOpened.current = false
      setOpen(true)
      void updater.checkManually()
    }
    ask = manual
    const stop = watchDesktopUpdates(updater)
    return () => {
      stop()
      if (ask === manual) ask = null
      controller.current = null
    }
  }, [])

  if (phase.kind === "hidden") return null

  const statusText = phaseText(phase, t)
  const manualDownload = phase.kind === "available" && !!phase.downloadURL
  const pillText = phase.kind === "available" && !phase.downloadURL
    ? t("update.pillAvailable", { version: phase.version })
    : statusText
  const closable = phase.kind === "error" || phase.kind === "unsupported" || phase.kind === "current"
  const working = phase.kind === "working"
  const stage = working ? phase.progress?.stage : undefined
  const downloading = working && (!stage || stage === "downloading")
  const preparing = phase.kind === "checking" || (working && stage === "checking")
  const completed = phase.kind === "restarting" || (working && (stage === "installing" || stage === "restarting"))
  const ringed = downloading || preparing || completed
  const percent = working && phase.progress && phase.progress.total_bytes > 0
    ? Math.min(100, Math.floor(phase.progress.downloaded_bytes / phase.progress.total_bytes * 100))
    : undefined
  const mayWrap = phase.kind === "error" || phase.kind === "unsupported" || phase.kind === "restartPending" || manualDownload

  return (
    <div
      ref={container}
      data-testid="desktop-update"
      className={cn("relative shrink-0", phase.kind === "error" && "text-destructive")}
    >
      {!open && phase.kind !== "error" ? (
        <span className="sr-only" role="status">{statusText}</span>
      ) : null}
      <Popover
        open={open}
        onOpenChange={(next) => {
          if (next) {
            autoOpened.current = false
            void controller.current?.observeRestart()
          }
          setOpen(next)
        }}
      >
        <PopoverTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            data-testid="desktop-update-trigger"
            data-tone={phase.kind === "error" ? "danger" : undefined}
            aria-label={statusText}
            title={statusText}
            style={{
              width: "var(--sidebar-row-height)",
              height: "var(--sidebar-row-height)",
            }}
            className={cn(
              "relative",
              ringed && "rounded-full [&_svg]:size-6 text-primary hover:bg-primary/10 hover:text-primary",
              phase.kind === "available" && "bg-primary/10 text-primary hover:bg-primary/15 hover:text-primary",
              phase.kind === "error" && "bg-destructive/10 text-destructive hover:bg-destructive/15 hover:text-destructive",
              (phase.kind === "current" || phase.kind === "unsupported") && "text-sidebar-foreground hover:bg-sidebar-accent",
            )}
          >
            {downloading ? (
              <IconProgressRing label={t("update.progressLabel")} percent={percent} />
            ) : completed ? (
              <IconCompleteRing />
            ) : preparing ? (
              <IconCheckingRing />
            ) : phase.kind === "error" ? (
              <AlertCircle className="size-4" aria-hidden />
            ) : phase.kind === "current" ? (
              <CheckCircle2 className="size-4" aria-hidden />
            ) : phase.kind === "unsupported" ? (
              <Info className="size-4" aria-hidden />
            ) : (
              <>
                <ArrowDownToLine className="size-4" aria-hidden />
                <span aria-hidden className="absolute top-1 right-1 size-1.5 rounded-full bg-primary" />
              </>
            )}
          </Button>
        </PopoverTrigger>

        <PopoverContent
          data-testid="desktop-update-popover"
          side="top"
          align="start"
          sideOffset={6}
          collisionPadding={8}
          aria-label={statusText}
          onOpenAutoFocus={(event) => {
            if (autoOpened.current) {
              event.preventDefault()
              autoOpened.current = false
            }
          }}
          onFocusOutside={(event) => {
            // The composer can restore focus after the pending restart notice mounts.
            // Keep the instructions visible without moving focus back to the update.
            if (phase.kind === "restartPending" && event.target instanceof HTMLElement &&
              event.target.matches('[data-slot="composer-input"]')) {
              event.preventDefault()
            }
          }}
          onEscapeKeyDown={() => { restoreFocus.current = true }}
          onPointerDownOutside={() => { restoreFocus.current = false }}
          onCloseAutoFocus={(event) => {
            if (!restoreFocus.current) event.preventDefault()
            restoreFocus.current = true
          }}
          className={cn(
            "flex w-max max-w-[min(20rem,calc(100vw-16px))] items-center gap-2",
            mayWrap
              ? "rounded-2xl py-1.5 pr-1.5 pl-3"
              : "rounded-full py-1 pr-1.5 pl-3",
            !closable && phase.kind !== "available" && "pr-3",
            phase.kind === "error" && "border-destructive/40",
            manualDownload && "relative max-w-[min(23rem,calc(100vw-16px))] flex-col items-start gap-2.5 p-3",
          )}
        >
          {phase.kind === "error" ? (
            <AlertCircle className="size-3.5 shrink-0 text-destructive" aria-hidden />
          ) : null}
          <span
            className={cn(
              "text-(length:--chrome-font-size)",
              mayWrap ? "min-w-0 wrap-break-word" : "truncate",
              mayWrap && !manualDownload && "flex-1",
              phase.kind === "available" && "font-medium",
              phase.kind === "error" && "text-destructive",
            )}
            role={phase.kind === "error" ? "alert" : "status"}
          >
            {manualDownload ? (
              <>
                <span className="block pr-6 font-semibold">{pillText}</span>
                <span className="mt-1 block text-xs leading-relaxed font-normal text-muted-foreground">{t("update.windowsReplace")}</span>
              </>
            ) : pillText}
          </span>
          {phase.kind === "available" ? (
            <>
              {phase.downloadURL ? (
                <Button asChild size="sm" className="h-7 rounded-full px-3 text-xs">
                  <a href={phase.downloadURL} target="_blank" rel="noopener noreferrer">
                    <ArrowDownToLine className="size-3.5" aria-hidden />
                    {t("update.downloadZip")}
                  </a>
                </Button>
              ) : (
                <Button
                  type="button"
                  size="sm"
                  className="h-6 shrink-0 rounded-full px-2.5 text-xs"
                  aria-label={t("update.upgrade")}
                  onClick={(event) => {
                    restoreFocus.current = event.detail === 0
                    setOpen(false)
                    controller.current?.install()
                  }}
                >
                  {t("update.upgrade")}
                </Button>
              )}
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                className={cn(
                  "size-6 shrink-0 rounded-full text-muted-foreground hover:text-foreground",
                  manualDownload && "absolute top-2 right-2",
                )}
                aria-label={t("update.later")}
                title={t("update.later")}
                onClick={() => controller.current?.dismiss()}
              >
                <X className="size-3.5" aria-hidden />
              </Button>
            </>
          ) : null}
          {phase.kind === "error" ? (
            <Button
              type="button"
              variant="destructive"
              size="sm"
              className="h-6 shrink-0 rounded-full px-2.5 text-xs"
              aria-label={t(phase.version ? "update.retryInstallLabel" : "update.retryLabel")}
              onClick={(event) => {
                if (phase.version) {
                  restoreFocus.current = event.detail === 0
                  setOpen(false)
                }
                controller.current?.retry()
              }}
            >
              {t("update.retry")}
            </Button>
          ) : null}
          {closable ? (
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              className="size-6 shrink-0 rounded-full text-muted-foreground hover:text-foreground"
              aria-label={t("update.closeLabel")}
              title={t("update.close")}
              onClick={() => controller.current?.close()}
            >
              <X className="size-3.5" aria-hidden />
            </Button>
          ) : null}
        </PopoverContent>
      </Popover>
    </div>
  )
}

function IconProgressRing({ label, percent }: { label: string; percent?: number }) {
  return (
    <span
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={percent}
      data-ring="progress"
      className="relative inline-flex size-6 items-center justify-center"
    >
      <svg className="size-6" viewBox="0 0 24 24" aria-hidden="true">
        <circle
          cx="12"
          cy="12"
          r={RING_RADIUS}
          fill="none"
          stroke="currentColor"
          strokeOpacity="0.2"
          strokeWidth="2"
          className={percent === undefined ? "motion-safe:animate-pulse" : undefined}
        />
        {percent !== undefined ? (
          <circle
            cx="12"
            cy="12"
            r={RING_RADIUS}
            fill="none"
            stroke="currentColor"
            strokeWidth="2.2"
            strokeLinecap="round"
            className="transition-[stroke-dashoffset] duration-300 ease-out"
            strokeDasharray={RING_CIRCUMFERENCE}
            strokeDashoffset={RING_CIRCUMFERENCE * (1 - percent / 100)}
            transform="rotate(-90 12 12)"
          />
        ) : null}
        <path
          d="M12 8.2v6.6M9.3 12.2 12 14.9l2.7-2.7"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
    </span>
  )
}

function IconCompleteRing() {
  return (
    <svg data-ring="complete" className="size-6 motion-safe:animate-pulse" viewBox="0 0 24 24" aria-hidden="true">
      <circle
        cx="12"
        cy="12"
        r={RING_RADIUS}
        fill="none"
        stroke="currentColor"
        strokeWidth="2.2"
      />
      <path
        d="M12 8.2v6.6M9.3 12.2 12 14.9l2.7-2.7"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}

function IconCheckingRing() {
  return (
    <svg data-ring="checking" className="size-6" viewBox="0 0 24 24" aria-hidden="true">
      <circle
        cx="12"
        cy="12"
        r={RING_RADIUS}
        fill="none"
        stroke="currentColor"
        strokeOpacity="0.2"
        strokeWidth="2"
        className="motion-safe:animate-pulse"
      />
      <path
        d="M12 8.2v6.6M9.3 12.2 12 14.9l2.7-2.7"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}

function phaseText(phase: DesktopUpdatePhase, t: Translate): string {
  switch (phase.kind) {
    case "hidden": return ""
    case "checking": return t("update.checking")
    case "current": return t("update.current")
    case "available": return t(phase.downloadURL ? "update.windows" : "update.available", { version: phase.version })
    case "working": {
      const progress = phase.progress
      if (progress?.stage === "checking") return t("update.preparing")
      if (progress?.stage === "installing") return t("update.installing")
      if (progress?.stage === "restarting") return t("update.restarting")
      if (!progress) return t("update.working")
      const downloaded = formatBytes(progress.downloaded_bytes)
      if (progress.total_bytes <= 0) return t("update.downloaded", { downloaded })
      return t("update.downloadProgress", {
        downloaded,
        total: formatBytes(progress.total_bytes),
        percent: Math.min(100, Math.floor(progress.downloaded_bytes / progress.total_bytes * 100)),
      })
    }
    case "restarting": return t("update.restarting")
    case "restartPending": return phase.message || t("update.restartPending")
    case "unsupported":
      if (phase.reason === "development") return t("update.unsupportedDev")
      if (phase.reason === "temporary_mac_app") return t("update.temporaryMacApp")
      return phase.message || t("update.unsupported")
    case "error": return phase.message || t("update.failed")
  }
}

function hasBlockingOverlay(root: HTMLElement | null): boolean {
  if (root?.closest("[inert]")) return true
  for (const node of document.querySelectorAll('[data-settings-workbench], [role="dialog"][data-state="open"]')) {
    if (node.getAttribute("data-testid") !== "desktop-update-popover") return true
  }
  return false
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}
