import { Button } from "@/components/ui/button"
import { api } from "@/lib/api"
import { handleLinkClick } from "@/lib/external-links"
import { desktopShell, openLinksNatively } from "@/lib/shell"
import type { RemoteLoginStatus } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { toastError } from "@/store/toasts"

import { settingsHintClass } from "./settings-field"

/** Only pending, server-validated public authorization URLs reach this view. */
export function LoginVerificationLink({ login, reopen = false }: { login?: RemoteLoginStatus; reopen?: boolean }) {
  const t = useT()
  const reopenClass = "h-11 rounded-lg px-5 font-semibold"
  if (!login?.verification_uri || !["authorization_pending", "account_pending", "account_rejected"].includes(login.state)) {
    return reopen ? <Button type="button" disabled className={reopenClass}>{t("welcome.reopen")}</Button> : null
  }
  // The global failure toast prints the URL. Keep this address in the link only.
  const onReopen = reopen ? (event: React.MouseEvent<HTMLAnchorElement>) => {
    if (!openLinksNatively(useApp.getState().meta?.capabilities?.open_url, desktopShell())) return
    handleLinkClick(event.nativeEvent, {
      openNative: api.openURL,
      onOpenFailed: login.error_code === "browser_unavailable" ? undefined
        : () => toastError(t("welcome.browserUnavailable"), { id: "login-reopen" }),
    })
  } : undefined
  const action = (
    <Button
      asChild variant={reopen ? "default" : "outline"} size={reopen ? "default" : "sm"}
      className={reopen ? reopenClass : undefined}
    >
      <a href={login.verification_uri} target="_blank" rel="noopener noreferrer" onClick={onReopen} onAuxClick={onReopen}>
        {t(reopen ? "welcome.reopen" : "settings.remote.login.openVerification")}
      </a>
    </Button>
  )
  if (reopen) return action
  return (
    <div className="flex flex-col items-start gap-2">
      <p className={settingsHintClass}>{t("settings.remote.login.manualHint")}</p>
      {action}
      <a className="select-all break-all text-sm text-primary underline" href={login.verification_uri} target="_blank" rel="noopener noreferrer">
        {login.verification_uri}
      </a>
    </div>
  )
}
