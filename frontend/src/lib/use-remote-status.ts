import { useCallback, useSyncExternalStore } from "react"

import { useApp } from "@/store/app"
import { desktopAccount as owner } from "@/store/app-models"

import { showLoginGate } from "./account-models"
import { remoteAuthorityKey } from "./remote-status-owner"
import type { RemoteSettings, RemoteStatus } from "./types"

export { REMOTE_STATUS_WATCH_MS } from "./remote-status-owner"

// Startup, sidebar and recovery can all publish a usable catalog first.
useApp.subscribe(({ meta }, previous) => {
  if (meta !== previous.meta && !showLoginGate(meta)) owner.finishAttempt()
})

export function remoteStatusMatches(status: RemoteStatus, remote: RemoteSettings) {
  return remoteAuthorityKey(status) === remoteAuthorityKey(remote)
}

/** The rail and account dialog subscribe outside App's transcript state. */
export function useDesktopAccount(authority?: string) {
  const subscribe = useCallback((listener: () => void) => {
    if (authority !== undefined) owner.configurationChanged(authority)
    return owner.subscribe(listener)
  }, [authority])
  const snapshot = useSyncExternalStore(subscribe, owner.getSnapshot)
  const isCurrent = () => owner.getSnapshot().status === snapshot.status
  return { ...snapshot, refresh: owner.refresh, perform: owner.perform, isCurrent }
}

/** Phone drafts can lead the saved configuration. Only its exact status echo
 * enables actions, while all surfaces share read and mutation ownership. */
export function useRemoteStatus(remote: RemoteSettings) {
  const key = remoteAuthorityKey(remote)
  const connection = useDesktopAccount(key)
  const status = connection.status && remoteStatusMatches(connection.status, remote)
    ? connection.status : undefined
  return { ...connection, status }
}
