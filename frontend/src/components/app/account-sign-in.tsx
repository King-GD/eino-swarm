import { Loader2 } from "lucide-react"
import { useState } from "react"

import { Button } from "@/components/ui/button"
import { api } from "@/lib/api"
import type { RemoteStatus } from "@/lib/types"
import { useDesktopAccount } from "@/lib/use-remote-status"
import { useT } from "@/lib/use-t"

import { LoginVerificationLink } from "./login-verification-link"
import { loginErrorMessage, loginStateMessage } from "./settings-remote-login"
import { settingsHintClass, settingsLabelClass } from "./settings-field"

const inFlight = ["starting", "authorization_pending", "account_pending", "account_rejected"]

/** Go owns authorization and polling. This view also exposes the validated
 *  public link when the host cannot open a browser. */
export function AccountSignIn({ compact = false, welcome = false }: { compact?: boolean; welcome?: boolean }) {
  const t = useT()
  const connection = useDesktopAccount()
  const { status, unavailable, busy } = connection
  const [failed, setFailed] = useState(false)
  const login = unavailable ? undefined : status?.login
  const state = login?.state ?? "signed_out"
  // Keep the desktop gate in place until account metadata opens the workspace.
  const finishing = welcome && state === "authorized"
  const showCancel = inFlight.includes(state) || finishing
  const waiting = welcome && showCancel
  const canAct = !!status?.login_available && !unavailable && !busy && state !== "signing_out" && !finishing
  const failure = welcome && login?.error_code === "browser_unavailable"
    ? "welcome.browserUnavailable"
    : login?.error_code ? loginErrorMessage[login.error_code] : undefined
  const run = (action: () => Promise<RemoteStatus>) => {
    setFailed(false)
    void connection.perform(action).catch(() => setFailed(true))
  }
  const showState = state !== "signed_out" && state !== "authorized" &&
    (!waiting || state === "account_pending" || state === "account_rejected")
  // Hide an unavailable account entry in the compact banner.
  if (compact && status && !status.login_available) return null

  const feedback = (
    <>
      <div role="status" aria-live="polite" className="flex flex-col gap-1">
        {showState ? <p className={settingsLabelClass}>{t(loginStateMessage[state])}</p> : null}
        {failure ? <p className={settingsHintClass}>{t(failure)}</p> : null}
        {unavailable ? <p className={settingsHintClass}>{t("settings.remote.login.statusUnavailable")}</p> : null}
        {status && !status.login_available
          ? <p className={settingsHintClass}>{t("settings.remote.login.desktopRequired")}</p>
          : null}
      </div>
      {failed ? <p role="alert" className="text-(length:--chrome-font-size) text-destructive">{t("desktopAccount.actionFailed")}</p> : null}
    </>
  )
  const actions = !welcome && state === "authorized" ? null : (
    <div className={welcome ? "flex max-w-full flex-wrap justify-center gap-3" : "flex flex-wrap gap-2"}>
      {showCancel ? (
        <Button
          type="button" variant="outline" size={welcome ? "default" : "sm"}
          className={welcome ? "h-11 rounded-lg px-5 font-semibold" : undefined}
          disabled={!canAct} onClick={() => run(api.cancelRemoteLogin)}
        >
          {t("settings.remote.login.cancel")}
        </Button>
      ) : (
        <Button
          type="button" size={welcome ? "lg" : "sm"}
          className={welcome ? "h-12.5 w-63 max-w-full rounded-lg text-[1.08rem] font-semibold" : undefined}
          disabled={!canAct} onClick={() => run(() => api.startRemoteLogin(false, true))}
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
            className={waiting ? "text-2xl font-semibold" : "text-[2.5rem] leading-tight font-bold tracking-tight"}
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
