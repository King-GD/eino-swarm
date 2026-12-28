import { Loader2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import type { GatewayAccountController } from "@/components/gateway-account-shell"
import { t } from "@/lib/i18n"

export type GatewaySignInState = ReturnType<typeof gatewaySignInState>

export function gatewaySignInState({ status, session, error, busy, login, cancelLogin, logout, refresh }: GatewayAccountController) {
  return { status, hasSession: Boolean(session), error, busy, login, cancelLogin, logout, refresh }
}

export function gatewaySignInWaiting({ status, hasSession }: GatewaySignInState) {
  return ["checking", "authorization_pending", "account_pending", "account_rejected"].includes(status)
    || (hasSession && status === "access_denied")
}

export function GatewayAccountActions({ account, onRefresh = account.refresh }: {
  account: GatewaySignInState
  onRefresh?: () => Promise<void>
}) {
  const { status, hasSession, busy } = account
  const authorized = status === "authorized" && hasSession
  const waiting = gatewaySignInWaiting(account)
  const canRefresh = status !== "checking" && (authorized || waiting || (status === "error" && hasSession))
  return <>
    {canRefresh ? <Button variant="outline" disabled={busy} onClick={() => void onRefresh()}>{t("account.retry")}</Button> : null}
    {waiting && !hasSession ? <Button variant="ghost" onClick={account.cancelLogin}>{t("account.cancelLogin")}</Button> : null}
    {authorized ? <Button variant="ghost" onClick={() => void account.logout()}>{t("account.logout")}</Button> : null}
  </>
}

export function GatewaySignIn({ account, welcome = false }: { account: GatewaySignInState; welcome?: boolean }) {
  const { status, hasSession, error, busy } = account
  const waiting = gatewaySignInWaiting(account)
  const statusText = status === "account_pending" ? t("account.pending")
    : status === "account_rejected" ? t("account.rejected")
    : status === "authorization_pending" ? t("account.browser")
    : status === "checking" ? t("account.checking")
    : status === "access_denied" ? t(hasSession ? "account.accessDenied" : "account.denied")
    : status === "expired" ? t("account.expired") : ""
  const errorText = error ? t(error === "browser_unavailable" ? "account.browserFailed"
    : error === "invalid_account_profile" ? "account.invalidProfile"
    : error === "gateway_timeout" ? "account.timeout"
    : error === "pc_upgrade_failed" ? "account.upgradeFailed" : "chat.failed") : ""
  return <>
    {statusText ? <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
      {status === "checking" ? <Loader2 aria-hidden className="size-4 motion-safe:animate-spin" /> : null}
      {statusText}
    </p> : null}
    {errorText ? <p role="alert" className="text-sm text-destructive">{errorText}</p> : null}
    {status !== "authorized" && status !== "checking" && (!waiting || hasSession) ? <>
      {welcome ? null : <p className="text-sm leading-relaxed text-muted-foreground">{t("account.hint")}</p>}
      <Button disabled={busy} onClick={() => void account.login()}>{t("account.login")}</Button>
    </> : null}
    {welcome ? <GatewayAccountActions account={account} /> : null}
  </>
}
