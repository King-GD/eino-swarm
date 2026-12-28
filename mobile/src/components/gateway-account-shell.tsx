import { createContext, useCallback, useContext, useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from "react"
import { GatewayAccountScreen } from "@/components/gateway-account-screen"
import { gatewaySignInState, type GatewaySignInState } from "@/components/gateway-sign-in"
import { PhoneSettingsProvider } from "./phone-settings"
import { loadPhoneMode, savePhoneMode, type PhoneMode } from "@/lib/phone-mode"
import { installAndroidBack } from "@/lib/android-back"
import { type AccountPresentation } from "@/lib/account-presentation"
import type { DirectProvider } from "@/lib/direct-provider"
import { gatewayUserDisplayName } from "@/lib/gateway-names"
import { getLocale, subscribeLocale, t } from "@/lib/i18n"
import type { GatewayHost } from "@/lib/gateway-account"
import { type SavedLink } from "@/lib/store"
import { useAutoGatewayPCs } from "@/lib/use-auto-gateway-pcs"
import { useGatewayModelSources } from "@/lib/use-gateway-model-sources"
import { useGatewayAccount } from "@/lib/use-gateway-account"
import { PcModeSwitchError, type BindPcModeSwitch } from "@/lib/use-pc-mode-switch"

type Account = ReturnType<typeof useGatewayAccount>
type PhoneAccount = {
  bindPcModeSwitch?: BindPcModeSwitch
  allowsLink?: (link: SavedLink) => boolean
  mode?: PhoneMode
  user?: { name: string; avatar?: string }
  providers: DirectProvider[]
  openAccount?: () => void
  accountDialogOpen?: boolean
  welcomeSignIn?: GatewaySignInState
  gatewaySourceID?: string
  gatewaySourceIDs?: string[]
  refreshModels?: () => void | Promise<void>
  modelsBusy?: boolean
  modelsError?: boolean
  empty?: ReactNode
  /** The signed-in account's computers, for the Add a PC sheet to list first. */
  pcs?: { hosts: GatewayHost[]; origin?: string; connect: (id: string) => Promise<void> }
  hasProfile?: boolean
  officialOnly?: boolean
  presentation?: AccountPresentation
  setPresentation?: (value: AccountPresentation) => void
}
export const PhoneAccountContext = createContext<PhoneAccount>({ providers: [], presentation: "official" })
export const usePhoneAccount = () => useContext(PhoneAccountContext)

export function GatewayAccountShell({ children }: { children: ReactNode }) {
  const account = useGatewayAccount()
  useAutoGatewayPCs(account)
  const [mode, setMode] = useState(loadPhoneMode)
  useSyncExternalStore(subscribeLocale, getLocale)
  const [open, setDialog] = useState(false)
  const pcSwitch = useRef<((mode: PhoneMode) => Promise<void>) | null>(null)
  const bindPcModeSwitch: BindPcModeSwitch = useCallback(switcher => {
    pcSwitch.current = switcher
    return () => { if (pcSwitch.current === switcher) pcSwitch.current = null }
  }, [])
  const switching = useRef(false)
  const [modeBusy, setModeBusy] = useState(false)
  const [modeError, setModeError] = useState("")
  const authority = `${account.session?.origin}:${account.session?.user.id}:${account.session?.device.id}:${account.session?.token}`
  const currentAuthority = useRef(authority)
  currentAuthority.current = authority
  const toggleMode = () => {
    if (switching.current) return
    const next = mode === "account" ? "local" : "account"
    const commit = () => {
      if (currentAuthority.current !== authority) return
      savePhoneMode(next)
      setMode(next)
      setModeError("")
      // The embedded sign-in or waiting screen can disappear after switching.
      // Keep it as an overlay so the user still decides when to leave.
      setDialog(true)
    }
    if (!pcSwitch.current) { commit(); return }
    switching.current = true
    setModeBusy(true)
    setModeError("")
    void pcSwitch.current(next).then(commit).catch(error => {
      if (currentAuthority.current === authority) setModeError(t(error instanceof PcModeSwitchError
        ? `account.mode.${error.reason}` : "account.mode.failed"))
    }).finally(() => { switching.current = false; setModeBusy(false) })
  }
  const gatewayModels = useGatewayModelSources(account.status, account.session, account.bootstrap)
  const providers = gatewayModels.providers
  const modelBusy = gatewayModels.busy, modelError = gatewayModels.error
  const presentation = "official" as const
  const officialOnly = mode === "account"
  const restricted = mode === "account" && account.status !== "authorized"
  useEffect(() => {
    if (restricted) return installAndroidBack(() => false, "root")
    if (!open) return
    return installAndroidBack(() => { setDialog(false); return true })
  }, [open, restricted])
  const refresh = async () => { await account.refresh(); gatewayModels.refresh() }
  const connect = async (id: string) => {
    const saved = await account.connectHost(id)
    setDialog(false)
    window.dispatchEvent(new CustomEvent("zwai.gateway.connect", { detail: saved.fingerprint }))
  }
  useEffect(() => { if (open && !restricted) void account.refresh() }, [open, restricted])
  const otherWays = {
    scan: () => window.dispatchEvent(new Event("zwai.gateway.scan")),
    addModel: () => window.dispatchEvent(new Event("zwai.gateway.models")),
  }
  useEffect(() => { window.dispatchEvent(new Event("zwai.gateway.account")) }, [account.hosts])
  const screen = <GatewayAccountScreen account={account} onToggleMode={toggleMode} modeBusy={modeBusy} modeError={modeError} providers={providers} modelBusy={modelBusy}
    modelError={modelError} pcRequired={mode === "account"} onClose={restricted ? undefined : () => setDialog(false)} onConnect={connect} onRefresh={refresh} />
  return (
    <PhoneAccountContext.Provider value={{
      bindPcModeSwitch,
      allowsLink: (link) => mode === "local" || Boolean(account.session
        && link.gatewayOrigin === account.session.origin
        && link.gatewayOwnerID === account.session.user.id
        && link.gatewayMobileID === account.session.device.id),
      mode,
      user: account.session ? { name: gatewayUserDisplayName(account.session.user), avatar: account.session.user.avatar_url } : undefined,
      providers, hasProfile: false, officialOnly, presentation,
      gatewaySourceID: account.status === "authorized" ? account.bootstrap?.models.source_id : "",
      gatewaySourceIDs: account.status === "authorized" ? [account.bootstrap?.models.source_id, account.bootstrap?.gateway_models?.source_id].filter((id): id is string => Boolean(id)) : [],
      refreshModels: refresh, modelsBusy: modelBusy, modelsError: modelError,
      openAccount: () => setDialog(true),
      accountDialogOpen: open,
      welcomeSignIn: gatewaySignInState(account),
      empty: account.status === "authorized" ? <GatewayAccountScreen account={account} onToggleMode={toggleMode}
        modeBusy={modeBusy} modeError={modeError}
        providers={providers} modelBusy={modelBusy} modelError={modelError} pcRequired={mode === "account"} onConnect={connect}
        onRefresh={refresh} onOtherWays={mode === "local" ? otherWays : undefined} /> : undefined,
      pcs: account.status === "authorized" ? { hosts: account.hosts, origin: account.session?.origin, connect } : undefined,
    }}>
      <PhoneSettingsProvider key={`${account.session?.origin ?? ""}:${account.session?.user.id ?? ""}:${account.session?.device.id ?? ""}`}>
        <div className="relative h-full min-h-0">
          {restricted ? screen : <div key={mode} className="h-full min-h-0" inert={open || undefined} aria-hidden={open || undefined}>{children}</div>}
          {open && !restricted ? <div role="dialog" aria-label={t("account.title")} className="absolute inset-0 z-50 bg-background">{screen}</div> : null}
        </div>
      </PhoneSettingsProvider>
    </PhoneAccountContext.Provider>
  )
}

export type GatewayAccountController = Account
