import { Loader2 } from "lucide-react"
import { useEffect, useState } from "react"
import { create } from "zustand"

import { Button } from "@/components/ui/button"
import { api } from "@/lib/api"
import { cancelDesktopSignIn, remoteAuthorityKey } from "@/lib/remote-status-owner"
import type { RemoteStatus } from "@/lib/types"
import { useDesktopAccount } from "@/lib/use-remote-status"
import { useT } from "@/lib/use-t"
import { refreshMetaAndModels } from "@/store/app-models"
import { useApp } from "@/store/app"

import { LoginVerificationLink } from "./login-verification-link"
import { loginErrorMessage, loginStateMessage } from "./settings-remote-login"
import { settingsHintClass, settingsLabelClass } from "./settings-field"

const inFlight = ["starting", "authorization_pending", "account_pending", "account_rejected"]

// The rail can start the same request as the welcome button. Only the inline
// error is shared here; the remote status owner serializes both actions.
export const useWelcomeFailure = create<false | "start" | "cancel">(() => false)
export const startAccountSignIn = () => api.startRemoteLogin(false, true)

/** Go owns authorization and polling. This view also exposes the validated
 *  public link when the host cannot open a browser. */
export function AccountSignIn({ compact = false, welcome = false }: { compact?: boolean; welcome?: boolean }) {
  const t = useT()
  const connection = useDesktopAccount()
  const { status, unavailable, busy, cancelRequested } = connection
  const [localFailure, setLocalFailure] = useState(false)
  const welcomeFailure = useWelcomeFailure()
  const failed = welcome ? welcomeFailure : localFailure
  useEffect(() => {
    if (welcome) return () => useWelcomeFailure.setState(false)
  }, [welcome])
  const login = unavailable ? undefined : status?.login
  const state = login?.state ?? "signed_out"
  // A failed read revokes actions, but the last receipt still determines the desktop layout.
  const layoutState = (welcome ? status?.login : login)?.state ?? "signed_out"
  const active = inFlight.includes(layoutState)
  const meta = useApp((s) => welcome ? s.meta : undefined)
  const revision = meta?.models_revision
  const rejected = meta?.account_models?.state === "signed_out" && meta.account_models.reason === "rejected"
  // A revoked device can still have a local receipt. Only a fresh attempt
  // can bridge its old rejection while the replacement catalog loads.
  const authority = status && remoteAuthorityKey(status)
  const [attempt, setAttempt] = useState<{ revision?: number; authority: string }>()
  useEffect(() => {
    if (!welcome) return
    if (active && authority) {
      setAttempt((previous) => previous?.authority === authority ? previous : { revision, authority })
    } else if (layoutState !== "authorized" || attempt?.revision !== revision || attempt?.authority !== authority) {
      setAttempt(undefined)
    }
  }, [welcome, active, layoutState, revision, authority, attempt])
  const sameAttempt = !!attempt && authority === attempt.authority && revision === attempt.revision
  const uncertain = welcome && rejected && sameAttempt && !!cancelRequested && layoutState === "authorized"
  const replacing = !uncertain && revision !== undefined && sameAttempt
  const finishing = welcome && layoutState === "authorized" && (!rejected || replacing)
  const needsSignIn = rejected && !active && !finishing
  const showCancel = active || finishing
  const waiting = welcome && showCancel
  const canAct = !!status?.login_available && !unavailable && !busy && state !== "signing_out" && !finishing
  const failure = welcome && login?.error_code === "browser_unavailable"
    ? "welcome.browserUnavailable"
    : login?.error_code ? loginErrorMessage[login.error_code] : undefined
  const run = (action: () => Promise<RemoteStatus>) => {
    if (welcome) useWelcomeFailure.setState(false)
    else setLocalFailure(false)
    const retry = async () => {
      // Approval may already have won while the old rejection was on screen.
      const current = await refreshMetaAndModels()
      if (!connection.isCurrent() || !current || current !== useApp.getState().meta ||
        current.product_mode !== "fofa" ||
        current.account_models?.state !== "signed_out" || current.account_models.reason !== "rejected" ||
        current.models_revision !== revision) return
      return action()
    }
    void connection.perform(uncertain && action === startAccountSignIn ? retry : action, (receipt) => {
      // A fast start can skip pending.
      if (welcome && action === startAccountSignIn && receipt.login?.state === "authorized") {
        setAttempt({ revision, authority: remoteAuthorityKey(receipt) })
      }
    }).catch(() => {
      if (welcome) useWelcomeFailure.setState(action === cancelDesktopSignIn ? "cancel" : "start")
      else setLocalFailure(true)
    })
  }
  const showState = state !== "signed_out" && state !== "authorized" &&
    (!waiting || state === "account_pending" || state === "account_rejected")
  // Hide an unavailable account entry in the compact banner.
  if (compact && status && !status.login_available) return null

  const feedback = (
    <>
      <div role="status" aria-live="polite" className="flex flex-col gap-1">
        {needsSignIn ? <p className={settingsHintClass}>{t(uncertain ? "welcome.signInUncertain" : "accountModels.reason.rejected")}</p> : null}
        {showState ? <p className={settingsLabelClass}>{t(loginStateMessage[state])}</p> : null}
        {failure ? <p className={settingsHintClass}>{t(failure)}</p> : null}
        {unavailable ? <p className={settingsHintClass}>{t("settings.remote.login.statusUnavailable")}</p> : null}
        {status && !status.login_available
          ? <p className={settingsHintClass}>{t("settings.remote.login.desktopRequired")}</p>
          : null}
      </div>
      {failed && (failed !== "cancel" || active) ? <p role="alert" className="text-(length:--chrome-font-size) text-destructive">{t("desktopAccount.actionFailed")}</p> : null}
    </>
  )
  const actions = !welcome && state === "authorized" ? null : (
    <div className={welcome ? "flex max-w-full flex-wrap justify-center gap-3" : "flex flex-wrap gap-2"}>
      {showCancel ? (
        <Button
          type="button" variant="outline" size={welcome ? "default" : "sm"}
          className={welcome ? "h-11 rounded-lg px-5 font-semibold" : undefined}
          disabled={!canAct} onClick={() => run(welcome ? cancelDesktopSignIn : api.cancelRemoteLogin)}
        >
          {t("settings.remote.login.cancel")}
        </Button>
      ) : (
        <Button
          type="button" size={welcome ? "lg" : "sm"}
          className={welcome ? "h-12.5 w-63 max-w-full rounded-lg text-[1.08rem] font-semibold" : undefined}
          disabled={!canAct} onClick={() => run(startAccountSignIn)}
        >
          {welcome && busy ? <Loader2 aria-hidden className="motion-safe:animate-spin" /> : null}
          {t(welcome ? "banner.signIn" : "accountModels.signIn")}
        </Button>
      )}
      {waiting ? <LoginVerificationLink login={login} reopen /> : null}
    </div>
  )
  if (welcome) {
    return (
      <div className="grid h-full grid-cols-1 grid-rows-[1fr_auto_1fr]" data-testid="account-sign-in">
        <div className="row-start-2 flex min-w-0 flex-col items-center gap-5">
          {waiting ? <Loader2 aria-hidden className="size-9 motion-safe:animate-spin" /> : null}
          <h2
            id="login-required-title" aria-live="polite"
            className={waiting ? "text-2xl font-semibold" : "home-title-gradient text-[2.5rem] leading-tight font-bold tracking-tight"}
          >
            {t(waiting ? "welcome.waiting" : "welcome.title")}
          </h2>
          <p className="mb-2 text-[1.08rem] text-muted-foreground">
            {t("welcome.browser")}
          </p>
          {actions}
        </div>
        <div className="row-start-3 flex min-h-0 min-w-0 flex-col gap-3 pt-5">{feedback}</div>
      </div>
    )
  }
  return (
    <div
      className={compact ? "flex flex-wrap items-center gap-2" : "flex flex-col gap-3"}
      data-testid="account-sign-in"
    >
      {feedback}
      {login?.user_code ? (
        <div className={compact ? "flex items-center gap-2" : undefined}>
          <p className={settingsHintClass}>{t("settings.remote.login.code")}</p>
          <code className="select-all font-mono text-(length:--chrome-font-size)">{login.user_code}</code>
        </div>
      ) : null}
      <LoginVerificationLink login={login} />
      {actions}
    </div>
  )
}
