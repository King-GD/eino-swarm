import { openSaved, type RPCOptions } from "./client"
import { mockPCLink } from "./mock-pc-unread"
import { wantsMock } from "./mock-link"
import { withMockHostUpdate } from "./mock-host-update"
import type { RemoteRequest, RemoteResponse } from "./rpc"
import type { SavedLink } from "./store"
import { gatewayLinkForReconnect } from "./gateway-account"
import { gatewayUpgradePending } from "./gateway-link-upgrade"

/** Everything the app asks of a PC over direct or relayed Pairlink. */
export type RemoteLink = {
  path: string
  systemUpdateRequiresRelay?: boolean
  webExecutionSupported?: boolean
  alive(): boolean
  rpc(
    req: Omit<RemoteRequest, "v" | "id"> & { id?: string },
    opts?: RPCOptions,
  ): Promise<RemoteResponse>
  close(): void
  announceDevice(label?: string): Promise<RemoteResponse | undefined>
  onPush?: (resp: RemoteResponse) => void
  onDisconnect?: (err: Error) => void
  onPathChange?: (path: string) => void
  onRouteRecovered?: () => void
  onWriteUnconfirmed?: (request: RemoteRequest) => void
}

export async function openLink(saved: SavedLink): Promise<RemoteLink> {
  if (wantsMock()) return withMockHostUpdate(mockPCLink(saved), saved)
  if (gatewayUpgradePending(saved)) throw new Error("pc_upgrade_pending")
  return openSaved(saved.gatewayOwnerID ? gatewayLinkForReconnect(saved) : saved)
}
