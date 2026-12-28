import * as Dialog from "@radix-ui/react-dialog"
import * as Switch from "@radix-ui/react-switch"
import { X } from "lucide-react"
import { createContext, useContext, useEffect, useState, type ReactNode } from "react"
import { installAndroidBack } from "@/lib/android-back"
import { t } from "@/lib/i18n"
import { Button } from "./ui/button"

const chatTabKey = "zwai.phone.showChatTab"

function loadChatTab() {
  try { return localStorage.getItem(chatTabKey) === "true" }
  catch { return false }
}

const PhoneSettings = createContext<{ showChatTab: boolean; openSettings?: () => void }>({ showChatTab: false })
export const usePhoneSettings = () => useContext(PhoneSettings)

// Keep the sheet above navigation so changing the active surface cannot dismiss it.
export function PhoneSettingsProvider({ children }: { children: ReactNode }) {
  const [showChatTab, setShowChatTab] = useState(loadChatTab)
  const [open, setOpen] = useState(false)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    if (open) return installAndroidBack(() => { setOpen(false); return true })
  }, [open])
  const updateChatTab = (checked: boolean) => {
    try {
      localStorage.setItem(chatTabKey, String(checked))
      setShowChatTab(checked)
      setFailed(false)
    } catch { setFailed(true) }
  }
  return <PhoneSettings.Provider value={{ showChatTab, openSettings: () => { setFailed(false); setOpen(true) } }}>
    {children}
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-50 bg-foreground/40" />
        <Dialog.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto max-h-[85%] max-w-lg overflow-y-auto rounded-t-2xl bg-background px-5 pt-3 pb-[calc(env(safe-area-inset-bottom)+1.25rem)]">
          <div className="flex items-center justify-between">
            <Dialog.Title className="text-lg font-semibold">{t("device.title")}</Dialog.Title>
            <Dialog.Close asChild>
              <Button variant="ghost" className="size-10 px-0" aria-label={t("home.close")}><X className="size-5" aria-hidden /></Button>
            </Dialog.Close>
          </div>
          <Dialog.Description className="text-sm text-muted-foreground">{t("device.scope")}</Dialog.Description>
          <div className="mt-4 flex items-center gap-4 border-t border-border pt-4">
            <div className="min-w-0 flex-1">
              <label htmlFor="device-chat-tab" className="text-sm font-medium">{t("device.chatTab")}</label>
              <p id="device-chat-hint" className="mt-1 text-sm text-muted-foreground">{t("device.chatHint")}</p>
            </div>
            <Switch.Root id="device-chat-tab" aria-describedby="device-chat-hint" checked={showChatTab} onCheckedChange={updateChatTab}
              className="h-7 w-12 shrink-0 rounded-full bg-muted-foreground/50 p-1 transition-colors data-[state=checked]:bg-primary">
              <Switch.Thumb className="block size-5 rounded-full bg-background shadow transition-transform data-[state=checked]:translate-x-5" />
            </Switch.Root>
          </div>
          {failed ? <p role="alert" className="mt-3 text-sm text-destructive">{t("device.failed")}</p> : null}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  </PhoneSettings.Provider>
}

export function PhoneSettingsButton() {
  const { openSettings } = usePhoneSettings()
  return openSettings ? <Button type="button" variant="ghost" onClick={openSettings}>{t("device.title")}</Button> : null
}
