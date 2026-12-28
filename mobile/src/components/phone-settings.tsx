import * as Dialog from "@radix-ui/react-dialog"
import * as Switch from "@radix-ui/react-switch"
import { ChevronRight, X } from "lucide-react"
import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react"
import { installAndroidBack } from "@/lib/android-back"
import type { DirectProvider } from "@/lib/direct-provider"
import { getLocale, setLocale, t } from "@/lib/i18n"
import { gatewaySignInWaiting, type GatewaySignInState } from "./gateway-sign-in"
import { LocalSpeechSettings } from "./local-speech-settings"
import type { PcWebSnapshot } from "./pc-web-execution-status"
import { SpeechStatus } from "./speech-status"
import { PhoneInputSettings } from "./phone-input-settings"
import { Button } from "./ui/button"
import { WebExecutionSettings } from "./web-execution-settings"

const chatTabKey = "zwai.phone.showChatTab"

function loadChatTab() {
  try { return localStorage.getItem(chatTabKey) === "true" }
  catch { return false }
}

type Settings = {
  showChatTab: boolean
  setShowChatTab?: (value: boolean) => void
  open: boolean
  openSettings?: () => void
  closeSettings?: () => void
}
const PhoneSettings = createContext<Settings>({ showChatTab: false, open: false })
export const usePhoneSettings = () => useContext(PhoneSettings)

// Both User center and the underlying PC or Chat surface open the same sheet.
export function PhoneSettingsProvider({ children }: { children: ReactNode }) {
  const [showChatTab, setShowChatTab] = useState(loadChatTab)
  const [open, setOpen] = useState(false)
  const closeSettings = useCallback(() => setOpen(false), [])
  return <PhoneSettings.Provider value={{ showChatTab, setShowChatTab, open,
    openSettings: () => setOpen(true), closeSettings }}>
    {children}
  </PhoneSettings.Provider>
}

export function PhoneSettingsButton({ onLeave }: { onLeave?: () => void }) {
  const { openSettings } = usePhoneSettings()
  return openSettings ? <Button type="button" variant="ghost" onClick={() => {
    onLeave?.()
    openSettings()
  }}>{t("device.title")}</Button> : null
}

export function PhoneSettingsSheet({ local, signIn, providers, onModels, pcWeb }: {
  local: boolean
  signIn?: GatewaySignInState
  providers: DirectProvider[]
  onModels: () => void
  pcWeb: PcWebSnapshot
}) {
  const { showChatTab, setShowChatTab, closeSettings } = usePhoneSettings()
  const [failed, setFailed] = useState(false)
  const authorized = signIn?.status === "authorized"
  const showSpeech = local ? signIn && !gatewaySignInWaiting(signIn) : authorized
  useEffect(() => installAndroidBack(() => { closeSettings?.(); return true }), [closeSettings])
  const updateChatTab = (checked: boolean) => {
    try {
      localStorage.setItem(chatTabKey, String(checked))
      setShowChatTab?.(checked)
      setFailed(false)
    } catch { setFailed(true) }
  }
  return <Dialog.Root open onOpenChange={open => { if (!open) closeSettings?.() }}>
    <Dialog.Portal>
      <Dialog.Overlay className="fixed inset-0 z-50 bg-foreground/40" />
      <Dialog.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto flex max-h-[85%] max-w-lg flex-col rounded-t-2xl bg-background pb-[env(safe-area-inset-bottom)]">
        <div className="shrink-0 border-b border-border px-5 pt-3 pb-4">
          <div className="flex items-center justify-between">
            <Dialog.Title className="text-lg font-semibold">{t("device.title")}</Dialog.Title>
            <Dialog.Close asChild>
              <Button variant="ghost" className="size-10 px-0" aria-label={t("home.close")}><X className="size-5" aria-hidden /></Button>
            </Dialog.Close>
          </div>
          <Dialog.Description className="text-sm text-muted-foreground">{t("device.scope")}</Dialog.Description>
          {failed ? <p role="alert" className="mt-2 text-sm text-destructive">{t("device.failed")}</p> : null}
        </div>
        <div className="min-h-0 overflow-y-auto overscroll-contain px-5 pb-5">
          <label className="flex items-center justify-between gap-3 py-3 text-sm font-medium">
            {t("device.language")}
            <select aria-label={t("device.language")} className="h-10 rounded-lg border border-input bg-background px-3 text-base"
              value={getLocale()} onChange={e => setFailed(!setLocale(e.target.value === "zh" ? "zh" : "en"))}>
              <option value="zh" lang="zh">中文</option>
              <option value="en" lang="en">English</option>
            </select>
          </label>
          <div className="flex items-center gap-4 border-t border-border py-4">
            <div className="min-w-0 flex-1">
              <label htmlFor="device-chat-tab" className="text-sm font-medium">{t("device.chatTab")}</label>
              <p id="device-chat-hint" className="mt-1 text-sm text-muted-foreground">{t("device.chatHint")}</p>
            </div>
            <Switch.Root id="device-chat-tab" aria-describedby="device-chat-hint" checked={showChatTab} onCheckedChange={updateChatTab}
              className="h-7 w-12 shrink-0 rounded-full bg-muted-foreground/50 p-1 transition-colors data-[state=checked]:bg-primary">
              <Switch.Thumb className="block size-5 rounded-full bg-background shadow transition-transform data-[state=checked]:translate-x-5" />
            </Switch.Root>
          </div>
          <PhoneInputSettings onFailure={setFailed} />
          {local ? <>
            <button type="button" className="flex w-full items-center justify-between border-t border-border py-4 text-sm font-medium" onClick={onModels}>
              {t("chat.models")}<ChevronRight className="size-4 text-muted-foreground" aria-hidden />
            </button>
            <details className="group border-t border-border">
              <summary className="flex cursor-pointer list-none items-center justify-between py-4 text-sm font-medium [&::-webkit-details-marker]:hidden">
                {t("device.personalSpeech")}
                <ChevronRight className="size-4 text-muted-foreground group-open:rotate-90" aria-hidden />
              </summary>
              <LocalSpeechSettings providers={providers} />
            </details>
            {authorized ? <div className="border-t border-border py-4"><WebExecutionSettings pcWeb={pcWeb} /></div> : null}
          </> : null}
          {showSpeech ? <SpeechStatus gatewayOnly={!local} /> : null}
        </div>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>
}
