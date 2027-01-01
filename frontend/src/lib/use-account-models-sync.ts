import { refreshCapabilities } from "./refresh-capabilities"
import { useEffect, useRef } from "react"

import { refreshMetaAndModels } from "@/store/app-models"
import { useApp } from "@/store/app"

import { accountModelsStale } from "./account-models"
import { useDesktopAccount } from "./use-remote-status"

export const ACCOUNT_MODELS_POLL_MS = 1500
// Go retries a failed refresh on its own schedule; looking forever from here
// would only keep a quiet window busy.
export const ACCOUNT_MODELS_POLL_MAX = 20

/** Keeps meta and the model list in step with sign-in. Go refreshes the
 *  server's models after sign-in and sign-out finish, a moment after the
 *  account status changes, so look again until the two agree. */
export function useAccountModelsSync(): void {
  const { status, unavailable, attempt } = useDesktopAccount()
  const account = useApp((s) => s.meta?.account_models)
  const login = unavailable ? undefined : status?.login?.state
  const stale = accountModelsStale(login, account)
  useEffect(() => {
    if (login !== "authorized") return
    const refresh = () => { void refreshCapabilities().catch(() => undefined) }
    refresh()
    window.addEventListener("focus", refresh)
    window.addEventListener("zwai.capabilities.rejected", refresh)
    return () => { window.removeEventListener("focus", refresh); window.removeEventListener("zwai.capabilities.rejected", refresh) }
  }, [login])
  // Leaving the sign-in gate can clear the attempt before the catalog
  // is ready. Keep this poll's schedule and budget, even when exhausted.
  const stopPoll = useRef<(() => void) | undefined>(undefined)
  useEffect(() => () => {
    stopPoll.current?.()
    stopPoll.current = undefined
  }, [])
  useEffect(() => {
    if (stale && !attempt && stopPoll.current) {
      if (useApp.getState().meta?.account_models?.reason === "rejected") stopPoll.current()
      return
    }
    // A new, directly approved sign-in can arrive without a stale transition.
    stopPoll.current?.()
    stopPoll.current = stale ? startPoll() : undefined
  }, [stale, attempt])
}

function startPoll() {
  let attempts = 0
  let timer: number | undefined
  const stop = () => {
    window.clearInterval(timer)
    timer = undefined
  }
  const look = () => {
    attempts += 1
    void refreshMetaAndModels().catch(() => undefined)
    if (attempts >= ACCOUNT_MODELS_POLL_MAX) stop()
  }
  timer = window.setInterval(look, ACCOUNT_MODELS_POLL_MS)
  look()
  return stop
}
