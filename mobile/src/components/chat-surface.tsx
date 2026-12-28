import { usePhoneAccount } from "@/components/gateway-account-shell"
import type { ReactNode } from "react"

import { DirectChatScreen } from "@/components/direct-chat-screen"
import type { DirectProvider } from "@/lib/direct-provider"
import type { SavedLink } from "@/lib/store"

/** The no-PC chat shell. Split out so the inbox file stays under the line cap. */
export function ChatSurface({
  hosts,
  activeFingerprint,
  path,
  connected,
  reconnecting,
  providers,
  banner,
  sheet,
  modelSheet,
  onSelectHost,
  onAddHost,
  onUnlink,
  onOpenChange,
  onBindClose,
}: {
  hosts: SavedLink[]
  activeFingerprint: string
  path: string
  connected: boolean
  reconnecting: boolean
  providers: DirectProvider[]
  banner: ReactNode
  sheet: ReactNode
  modelSheet: ReactNode
  onSelectHost: (fingerprint: string) => void
  onAddHost: () => void
  onUnlink: () => void
  onOpenChange: (open: boolean) => void
  onBindClose: (close: () => void) => void
}) {
  const account = usePhoneAccount()
  return (
    <div className="flex h-full min-w-0 flex-col overflow-hidden">
      {banner}
      <div className="min-h-0 flex-1">
        <DirectChatScreen
          hosts={hosts}
          activeFingerprint={activeFingerprint}
          path={path}
          connected={connected}
          reconnecting={reconnecting}
          providers={providers}
          gatewaySourceID={account.gatewaySourceID}
          gatewaySourceIDs={account.gatewaySourceIDs}
          onSelectHost={onSelectHost}
          onAddHost={onAddHost}
          onUnlink={onUnlink}
          onOpenAccount={account.openAccount}
          onOpenChange={onOpenChange}
          onBindClose={onBindClose}
        />
      </div>
      {sheet}
      {modelSheet}
    </div>
  )
}
