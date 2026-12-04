import { App } from "@capacitor/app"
import { Capacitor } from "@capacitor/core"
import { useEffect } from "react"
import type { RemoteLink } from "./link"
import { OpWatchVisibility } from "./rpc"

const viewRenewalMs = 15_000

export type TranscriptWatch = { target: RemoteLink; threadId: string; watchId: string }

/** Pairlink can keep streaming while the transcript is covered or backgrounded. */
export function useTranscriptVisibility(watch: TranscriptWatch | undefined, enabled: boolean) {
  useEffect(() => {
    if (!watch || !enabled) return
    const { target, threadId, watchId } = watch
    const native = Capacitor.isNativePlatform()
    let active = !native
    let pageShown = true
    let viewing = false
    let disposed = false
    let receivedNativeState = false
    const send = (state: boolean) => {
      if (!target.alive()) return
      void target.rpc({ op: OpWatchVisibility, thread_id: threadId, watch_id: watchId, viewing: state }, { dropOnTimeout: false }).catch(() => undefined)
    }
    const publish = (next: boolean) => {
      if (viewing === next) return
      viewing = next
      send(next)
    }
    const canView = () => !disposed && active && pageShown && !document.hidden
    const sync = () => publish(canView())
    const hide = () => { pageShown = false; sync() }
    const show = () => { pageShown = true; sync() }
    document.addEventListener("visibilitychange", sync)
    window.addEventListener("pagehide", hide)
    window.addEventListener("pageshow", show)
    // The PC's link can survive a silent phone disconnect. Renew only while
    // the manager transcript is visible, independently of transport liveness.
    const renewal = window.setInterval(() => {
      if (viewing && canView()) send(true)
    }, viewRenewalMs)
    const nativeListener = native ? App.addListener("appStateChange", ({ isActive }) => {
      receivedNativeState = true
      active = isActive
      sync()
    }) : undefined
    if (nativeListener) {
      void nativeListener.then(() => App.getState()).then(({ isActive }) => {
        if (!receivedNativeState) { active = isActive; sync() }
      }).catch(() => undefined)
    } else sync()
    return () => {
      disposed = true
      document.removeEventListener("visibilitychange", sync)
      window.removeEventListener("pagehide", hide)
      window.removeEventListener("pageshow", show)
      window.clearInterval(renewal)
      void nativeListener?.then((listener) => listener.remove()).catch(() => undefined)
      publish(false)
    }
  }, [watch, enabled])
}
