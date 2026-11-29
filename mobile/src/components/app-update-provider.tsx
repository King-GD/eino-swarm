import { App } from "@capacitor/app"
import { Capacitor } from "@capacitor/core"
import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react"

import {
  checkForAppUpdate,
  dismissUpdate,
  installUpdate,
  listenDownloadProgress,
  type DownloadProgress,
  type InstallResult,
  type UpdateOffer,
} from "@/lib/app-update"
import { t } from "@/lib/i18n"

type Download = { offer: UpdateOffer; progress: DownloadProgress | null }
type Failure = { version: string; result: Exclude<InstallResult, "installed"> }
type AppUpdateState = {
  automaticOffer: UpdateOffer | null
  download: Download | null
  failure: Failure | null
  dismiss: (offer: UpdateOffer) => void
  upgrade: (offer: UpdateOffer) => Promise<InstallResult | undefined>
}

const AppUpdateContext = createContext<AppUpdateState | null>(null)

export function useAppUpdate() {
  const update = useContext(AppUpdateContext)
  if (!update) throw new Error("AppUpdateProvider is missing")
  return update
}

export function installError(failure: Failure | null, offer: UpdateOffer | null) {
  if (!failure || failure.version !== offer?.version) return undefined
  return t(failure.result === "permission" ? "update.permission" : "update.failed")
}

export function AppUpdateProvider({ children }: { children: ReactNode }) {
  const [automaticOffer, setAutomaticOffer] = useState<UpdateOffer | null>(null)
  const [download, setDownload] = useState<Download | null>(null)
  const [failure, setFailure] = useState<Failure | null>(null)
  const installing = useRef(false)
  const checkRevision = useRef(0)
  const pendingCheck = useRef<{ revision: number; result: Promise<UpdateOffer | null> } | null>(null)

  useEffect(() => {
    let live = true
    const refresh = () => {
      if (!live || installing.current) return
      const check = pendingCheck.current ??= {
        revision: checkRevision.current,
        result: checkForAppUpdate().finally(() => { pendingCheck.current = null }),
      }
      void check.result.then((offer) => {
        if (live && check.revision === checkRevision.current) setAutomaticOffer(offer)
      })
    }
    refresh()
    const listener = Capacitor.getPlatform() === "android"
      ? App.addListener("appStateChange", ({ isActive }) => { if (isActive) refresh() })
      : undefined
    return () => {
      live = false
      void listener?.then((handle) => handle.remove())
    }
  }, [])

  const dismiss = (offer: UpdateOffer) => {
    if (installing.current) return
    checkRevision.current += 1
    dismissUpdate(offer.version)
    setAutomaticOffer(null)
    setFailure(null)
  }

  const upgrade = async (offer: UpdateOffer): Promise<InstallResult | undefined> => {
    // Claim the download before attaching the listener or waiting for a render.
    if (installing.current) return undefined
    installing.current = true
    checkRevision.current += 1
    setDownload({ offer, progress: null })
    setFailure(null)
    const stop = await listenDownloadProgress((progress) => setDownload({ offer, progress }))
    try {
      const result = await installUpdate(offer)
      if (result !== "installed") setFailure({ version: offer.version, result })
      return result
    } finally {
      stop()
      installing.current = false
      setDownload(null)
    }
  }

  return (
    <AppUpdateContext.Provider value={{ automaticOffer, download, failure, dismiss, upgrade }}>
      {children}
    </AppUpdateContext.Provider>
  )
}
