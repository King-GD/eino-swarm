import { Link2, Loader2, LogIn, LogOut, RefreshCw, Settings2, UserRound } from "lucide-react"
import { useEffect, useId, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel,
  DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { showLoginGate } from "@/lib/account-models"
import { api } from "@/lib/api"
import { errorMessage, toastError, useToasts } from "@/store/toasts"
import { invalidateSignedOutCatalog, refreshMetaAndModels } from "@/store/app-models"
import { accountAvatarURL } from "@/lib/avatar-url"
import type { MessageKey } from "@/lib/i18n"
import { cancelDesktopSignIn } from "@/lib/remote-status-owner"
import { remoteAccountName } from "@/lib/remote-account-name"
import { desktopShell } from "@/lib/shell"
import { defaultRemoteSettings, type RemoteLoginStatus, type RemoteStatus } from "@/lib/types"
import { useDesktopAccount } from "@/lib/use-remote-status"
import { useT, type Translate } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { manageConversationShares } from "@/store/conversation-export"
import { openSettings } from "@/store/settings-sheet"
import { startAccountSignIn, useWelcomeFailure } from "./account-sign-in"
import { RemoteLoginSection } from "./settings-remote-login"

const accountActionError = "desktop-account-action"

const summaries: Record<RemoteLoginStatus["state"], MessageKey> = {
  signed_out: "desktopAccount.local",
  signing_out: "desktopAccount.signingOut",
  starting: "desktopAccount.starting",
  authorization_pending: "desktopAccount.authorizationPending",
  account_pending: "desktopAccount.accountPending",
  account_rejected: "desktopAccount.accountRejected",
  authorized: "desktopAccount.online",
  access_denied: "desktopAccount.accessDenied",
  expired: "desktopAccount.expired",
  error: "desktopAccount.error",
  cancelled: "desktopAccount.cancelled",
}

function summaryKey(status: RemoteStatus | undefined, unavailable: boolean): MessageKey {
  if (unavailable) return "desktopAccount.unavailable"
  if (!status) return "desktopAccount.loading"
  if (status.auth_mode !== "account") return "desktopAccount.local"
  const state = status.login?.state ?? "signed_out"
  if (state === "authorized") {
    // A disabled link never dials. That is not the same as an enabled PC
    // that is still offline, and a recorded failure is not still "waiting".
    if (!status.enabled) return "desktopAccount.linkOff"
    if (status.online) return "desktopAccount.online"
    if (status.error) return "desktopAccount.connectFailed"
    return "desktopAccount.offline"
  }
  return summaries[state] ?? "desktopAccount.error"
}

// A refused debug source switch can still return backup_busy. A body that names
// conversations is shown; a model call, backup, restore or restart has no names.
function modeSwitchNotice(error: unknown, translate: Translate): string | undefined {
  if (!error || typeof error !== "object" || (error as { code?: unknown }).code !== "backup_busy") return
  const active = (error as { details?: { active?: unknown } }).details?.active
  const titles: string[] = []
  if (Array.isArray(active)) {
    for (const item of active) {
      if (!item || typeof item !== "object") continue
      const row = item as { id?: unknown; title?: unknown }
      const title = typeof row.title === "string" ? row.title.trim() : ""
      const id = typeof row.id === "string" ? row.id.trim() : ""
      const label = title || id
      if (label) titles.push(label)
    }
  }
  if (titles.length === 1) return translate("desktopAccount.modeBusyTask", { title: titles[0] })
  if (titles.length > 1) return translate("desktopAccount.modeBusyTasks", { count: titles.length })
  return translate("desktopAccount.modeBusy")
}

/** A local account entry, independent of the transcript and the Phone settings
 * draft. Go owns browser authorization; this component sees safe status only. */
export function DesktopAccountMenu() {
  const t = useT()
  const connection = useDesktopAccount()
  const { status, unavailable, busy } = connection
  const [open, setOpen] = useState(false)
  const [dialog, setDialog] = useState<boolean | "signing-out">(false)
  const [pendingMode, setPendingMode] = useState<"local" | "fofa">()
  useEffect(() => { if (!dialog) setPendingMode(undefined) }, [dialog])
  const [failed, setFailed] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const portrait = useRef<HTMLButtonElement>(null)
  const cancelMode = useRef<HTMLButtonElement>(null)
  const modeTitleId = useId()
  const modeHintId = useId()
  const modeDescriptionIds = `${modeTitleId} ${modeHintId}`
  // The confirmation is revealed content: focus enters it and returns to the
  // portrait that opened it, so a keyboard reader is never left behind.
  useEffect(() => { if (pendingMode) cancelMode.current?.focus() }, [pendingMode])
  const handoff = useRef(false)
  const managed = status?.auth_mode === "account"
  const login = managed ? status.login : undefined
  const models = useApp((s) => s.meta?.account_models)
  const fofa = useApp((s) => s.meta?.product_mode) === "fofa"
  const clicks = useRef(0)
  const clickTimer = useRef<number | undefined>(undefined)
  const unlocking = useRef(false)
  useEffect(() => () => window.clearTimeout(clickTimer.current), [])
  const [pictureFailed, setPictureFailed] = useState(false)
  const authorized = !unavailable && login?.state === "authorized"
  const signingOut = login?.state === "signing_out"
  const accountName = remoteAccountName(unavailable ? undefined : login)
  const initial = (authorized || signingOut) && accountName ? Array.from(accountName)[0]?.toLocaleUpperCase(t.locale) : undefined
  const picture = accountAvatarURL(unavailable ? undefined : login, models)
  useEffect(() => { setPictureFailed(false) }, [picture])
  // A failed revocation retains the previously authorized host and user IDs.
  // A token alone may belong to a login still awaiting approval.
  const retryLogout = !unavailable && login?.state === "error" && status?.has_token && login.host_id && login.user_id
  const logoutLabel = authorized ? t("desktopAccount.signOut") : retryLogout ? t("desktopAccount.retrySignOut") : undefined
  const summary = t(summaryKey(status, unavailable))
  const ready = !!status?.login_available && !busy && !unavailable && !signingOut

  const showDialog = () => {
    handoff.current = true
    setFailed(false)
    setOpen(false)
    setDialog(true)
  }
  const run = (action: () => Promise<RemoteStatus>) => {
    setFailed(false)
    void connection.perform(action).catch(() => setFailed(true))
  }
  const start = (newDevice: boolean) => run(() => api.startRemoteLogin(newDevice, true))
  const setConnection = (enabled: boolean) => run(async () => {
    const current = await api.settings()
    await api.saveSettings({ remote: { ...defaultRemoteSettings(current.remote), enabled } })
    return api.remoteStatus()
  })
  const accountAction = (action: "login" | "logout") => {
    const logout = action === "logout"
    const desktop = desktopShell()
    let meta = useApp.getState().meta
    let panel = !!dialog
    setFailed(false)
    useToasts.getState().dismiss(accountActionError)
    if (logout && dialog && desktop) setDialog("signing-out")
    void connection.perform(async () => {
      // The account can be ready while boot still waits for models or threads.
      if (desktop && !meta) {
        const snapshot = await api.meta()
        if (!connection.isCurrent()) throw new Error("Account changed")
        const current = useApp.getState().meta
        meta = current ?? snapshot
        // Keep recovery write protection even if the account action is refused.
        const restoring = snapshot.product_mode === "fofa" && snapshot.startup === "restoring"
        if (!current && (restoring || (!logout && showLoginGate(snapshot)))) {
          useApp.setState({ meta: snapshot })
        }
      }
      if (desktop && meta?.product_mode === "fofa") {
        if (!logout) useWelcomeFailure.setState(false)
      } else if (!panel) {
        panel = true
        showDialog()
      }
      return logout ? api.logoutRemote() : startAccountSignIn()
    }, (receipt) => {
      if (!logout || !desktop || meta?.product_mode !== "fofa") return
      if (receipt.auth_mode !== "account" || receipt.login?.state !== "signed_out") return
      invalidateSignedOutCatalog(meta)
      // Escape and reopening the panel do not cancel the account operation.
      setDialog((current) => current === "signing-out" ? false : current)
    }, !logout && desktop ? "sign-in" : undefined).catch(() => {
      if (panel) setFailed(true)
      else if (!logout && showLoginGate(useApp.getState().meta)) useWelcomeFailure.setState("start")
      else toastError(t("desktopAccount.actionFailed"), { id: accountActionError })
    })
  }
  const onPortraitClick = () => {
    if (pendingMode) return
    clicks.current += 1
    window.clearTimeout(clickTimer.current)
    clickTimer.current = window.setTimeout(() => { clicks.current = 0 }, 1200)
    if (clicks.current < 3) return
    clicks.current = 0
    window.clearTimeout(clickTimer.current)
    if (unlocking.current) return
    // A debug entry still names the mode it would change to and waits for the
    // reader: a stray third click must not switch the whole app.
    setPendingMode(useApp.getState().meta?.product_mode === "local" ? "fofa" : "local")
  }
  const dismissMode = () => {
    setPendingMode(undefined)
    portrait.current?.focus()
  }
  const confirmMode = () => {
    if (!pendingMode || unlocking.current) return
    const mode = pendingMode
    dismissMode()
    unlocking.current = true
    void api.saveSettings({ product: { mode } })
      .then(() => refreshMetaAndModels())
      .catch((error) => toastError(modeSwitchNotice(error, t) ?? errorMessage(error)))
      .finally(() => { unlocking.current = false })
  }
  const settings = () => {
    handoff.current = true
    setOpen(false)
    setDialog(false)
    openSettings("remote")
  }

  return (
    <div className="shrink-0">
      <DropdownMenu open={open} onOpenChange={setOpen} modal={false}>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            type="button"
            variant="ghost"
            size="icon-sm"
            data-testid="desktop-account-trigger"
            aria-label={t("desktopAccount.title")}
            title={`${t("desktopAccount.title")}: ${summary}`}
            className="rounded-full text-sidebar-foreground hover:bg-sidebar-accent"
            style={{ width: "var(--sidebar-row-height)", height: "var(--sidebar-row-height)" }}
          >
            <span aria-hidden="true" className="flex size-full items-center justify-center overflow-hidden rounded-full">
              {picture && !pictureFailed ? (
                <img src={picture} alt="" referrerPolicy="no-referrer" className="size-full object-cover" onError={() => setPictureFailed(true)} />
              ) : initial ? (
                <span className="flex size-full items-center justify-center bg-sidebar-accent text-(length:--chrome-font-size) font-medium">{initial}</span>
              ) : busy || (!unavailable && login?.state === "starting") ? (
                <Loader2 className="animate-spin" />
              ) : <UserRound />}
            </span>
          </Button>
        </DropdownMenuTrigger>
        {/* Unmount a closed menu before it can refocus during an exit animation.
            Handoffs leave focus to the account dialog or Settings sheet. */}
        {open ? <DropdownMenuContent
          side="top"
          align="start"
          className="wb-menu min-w-48 max-w-72"
          onCloseAutoFocus={(event) => {
            if (handoff.current) { event.preventDefault(); handoff.current = false }
          }}
        >
          <DropdownMenuLabel>
            {accountName ? <p className="truncate text-foreground">{accountName}</p> : null}
            <p role="status" aria-live="polite" className="font-normal">{summary}</p>
          </DropdownMenuLabel>
          <DropdownMenuSeparator />
          {login && login.state !== "signed_out" && login.state !== "cancelled" ? (
            <DropdownMenuItem onSelect={showDialog}>
              <UserRound aria-hidden="true" />{t("desktopAccount.details")}
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem disabled={!ready} onSelect={() => accountAction("login")}>
              <LogIn aria-hidden="true" />{t("settings.remote.login.start")}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem disabled={busy} onSelect={() => { void connection.refresh() }}>
            <RefreshCw aria-hidden="true" />{t("desktopAccount.refresh")}
          </DropdownMenuItem>
          {authorized && (
            <DropdownMenuItem onSelect={() => {
              handoff.current = true
              setOpen(false)
              manageConversationShares()
            }}>
              <Link2 aria-hidden="true" />{t("export.manage")}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onSelect={settings}>
            <Settings2 aria-hidden="true" />{t("desktopAccount.settings")}
          </DropdownMenuItem>
          {logoutLabel ? (
            <DropdownMenuItem data-tone="danger" disabled={busy} onSelect={() => accountAction("logout")}>
              <LogOut aria-hidden="true" />{logoutLabel}
            </DropdownMenuItem>
          ) : null}
        </DropdownMenuContent> : null}
      </DropdownMenu>
      {dialog ? (
        <Dialog open modal={false} onOpenChange={setDialog}>
          <DialogContent
            data-testid="desktop-account-dialog"
            className="wb-account-panel max-h-[90dvh] overflow-y-auto"
            onCloseAutoFocus={(event) => {
              event.preventDefault()
              if (handoff.current) { handoff.current = false; return }
              trigger.current?.focus()
            }}
          >
            <DialogHeader>
              <DialogTitle>{t("desktopAccount.title")}</DialogTitle>
              {/* Once signed in, the identity block below carries what this
                  sentence used to say. */}
              <DialogDescription className={authorized ? "sr-only" : undefined}>{t("desktopAccount.description")}</DialogDescription>
            </DialogHeader>
            <div className="wb-account-identity">
              <button
                ref={portrait}
                type="button"
                data-testid="account-portrait"
                aria-label={accountName || t("desktopAccount.portrait")}
                tabIndex={-1}
                className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-full bg-muted text-foreground"
                onClick={onPortraitClick}
              >
                {picture && !pictureFailed ? (
                  <img src={picture} alt="" referrerPolicy="no-referrer" className="size-full object-cover" onError={() => setPictureFailed(true)} />
                ) : initial ? (
                  <span className="text-xl font-medium">{initial}</span>
                ) : <UserRound aria-hidden="true" className="size-7" />}
              </button>
              <div className="min-w-0">
                {accountName ? <p className="truncate font-semibold" title={accountName}>{accountName}</p> : null}
                <p className="text-sm text-muted-foreground">{summary}</p>
              </div>
            </div>
            {pendingMode ? (
              <div className="wb-account-mode" role="group" aria-labelledby={modeTitleId} aria-describedby={modeHintId}>
                <p id={modeTitleId} className="font-medium">{t(pendingMode === "local" ? "desktopAccount.modeToLocal" : "desktopAccount.modeToFofa")}</p>
                <p id={modeHintId} className="text-sm text-muted-foreground">{t("desktopAccount.modeHint")}</p>
                <div className="wb-account-mode-actions">
                  <Button ref={cancelMode} type="button" variant="outline" aria-describedby={modeDescriptionIds} onClick={dismissMode}>
                    {t("desktopAccount.modeCancel")}
                  </Button>
                  <Button type="button" aria-describedby={modeDescriptionIds} onClick={confirmMode}>{t("desktopAccount.modeConfirm")}</Button>
                </div>
              </div>
            ) : null}
            {fofa && models?.roles && models.roles.length > 0 ? (
              <div className="wb-account-roles" data-testid="account-model-roles">
                <p className="text-(length:--chrome-font-size) font-medium">{t("accountModels.roles")}</p>
                {models.roles.map((role) => (
                  <label key={role.id} className="flex items-center justify-between gap-3 text-(length:--chrome-font-size)">
                    <span>{role.label || role.id}</span>
                    <span className="flex items-center gap-2 text-muted-foreground">
                      {role.enabled ? t("accountModels.roleOn") : t("accountModels.roleOff")}
                      <input type="checkbox" checked={role.enabled} disabled aria-label={role.label || role.id} readOnly />
                    </span>
                  </label>
                ))}
              </div>
            ) : null}
            {fofa ? null : <p className="text-(length:--chrome-font-size) text-muted-foreground">{t("desktopAccount.localHint")}</p>}
            {failed ? <p role="alert" className="text-(length:--chrome-font-size) text-destructive">{t("desktopAccount.actionFailed")}</p> : null}
            <RemoteLoginSection
              accountEntry
              enabled={!!status?.enabled}
              status={status}
              unavailable={unavailable}
              busy={busy}
              onStart={start}
              onCancel={() => run(fofa && desktopShell() ? cancelDesktopSignIn : api.cancelRemoteLogin)}
              onConnectionChange={setConnection}
            />
            <div className="wb-account-actions flex flex-wrap gap-2">
              <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => { void connection.refresh() }}>
                <RefreshCw aria-hidden="true" />{t("desktopAccount.refresh")}
              </Button>
              <Button type="button" variant="ghost" size="sm" onClick={settings}>
                <Settings2 aria-hidden="true" />{t("desktopAccount.settings")}
              </Button>
              {logoutLabel ? (
                <Button type="button" variant="outline" size="sm" data-tone="danger" disabled={busy} onClick={() => accountAction("logout")}>
                  <LogOut aria-hidden="true" />{logoutLabel}
                </Button>
              ) : null}
            </div>
          </DialogContent>
        </Dialog>
      ) : null}
    </div>
  )
}
