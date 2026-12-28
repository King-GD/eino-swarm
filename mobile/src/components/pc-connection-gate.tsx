import type { ReactNode } from "react"
import { usePhoneAccount } from "./gateway-account-shell"
import { InboxSkeleton } from "./inbox-skeleton"
import { PcReadyGate } from "./pc-ready-gate"
import { HostChrome } from "./host-chrome"
import { Button } from "./ui/button"
import { t } from "@/lib/i18n"
import { linkLabel, type SavedLink } from "@/lib/store"

/** Connection transitions stay on the selected PC instead of opening User center. */
export function PcConnectionGate({ hosts, activeFingerprint, connecting, connected, ready, error, onRetry, onSelectHost, onOpenChat, children }: {
  hosts: SavedLink[]
  activeFingerprint: string
  connecting: boolean
  connected: boolean
  ready: boolean
  error?: string
  onRetry: () => void
  onSelectHost: (fingerprint: string) => void
  onOpenChat?: () => void
  children: ReactNode
}) {
  const account = usePhoneAccount()
  if (account.mode !== "account") return children
  const selected = hosts.find(host => host.fingerprint === activeFingerprint)
  const pc = selected ? linkLabel(selected, hosts) : ""
  const pending = connecting || connected
  const failure = pending ? undefined : error
  const status = connected ? "pcWait.restoring" : connecting
    ? (error ? "pcWait.retrying" : "pcWait.connecting")
    : "pcWait.disconnected"
  const notice = selected ? (
    <div data-testid="pc-connection" className="flex h-full min-h-0 flex-col">
      <div className="flex flex-col items-start gap-2 px-4 pt-4">
        <h2 className={failure ? "text-base font-semibold [overflow-wrap:anywhere]" : "sr-only"}>{pc}</h2>
        {failure
          ? <p role="alert" className="text-sm text-destructive [overflow-wrap:anywhere]">{failure}</p>
          : <p role="status" className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{t(status, { pc })}</p>}
        {!pending ? <Button className="mt-2" onClick={onRetry}>{t("pcWait.retryConnection")}</Button> : null}
      </div>
      {pending ? <div aria-hidden="true"><InboxSkeleton pending /></div> : null}
    </div>
  ) : <div className="flex h-full min-h-0 flex-col">
    {error ? <p role="alert" className="px-4 text-sm text-destructive">{error}</p> : null}
    {account.empty}
  </div>
  return <PcReadyGate waiting={!connected || !ready} notice={
    <div className="mx-auto flex h-full max-w-lg flex-col">
      <HostChrome hosts={hosts} activeFingerprint={activeFingerprint} path=""
        connected={connected} reconnecting={connecting && !connected} showChat={Boolean(onOpenChat)}
        onSelect={onSelectHost} onSelectChat={onOpenChat} />
      <div className="min-h-0 flex-1">{notice}</div>
    </div>
  }>{children}</PcReadyGate>
}
