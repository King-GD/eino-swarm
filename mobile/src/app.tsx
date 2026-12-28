import { Capacitor } from "@capacitor/core"
import { useEffect } from "react"
import { AppUpdateProvider } from "@/components/app-update-provider"
import { GatewayAccountShell } from "@/components/gateway-account-shell"
import { PhoneSettingsProvider } from "@/components/phone-settings"
import { PhoneApp } from "@/components/phone-app"
import { UpdateNotice } from "@/components/update-notice"
import { installIOSContentBack } from "@/lib/ios-content-back"

export function App() {
  useEffect(() => {
    if (Capacitor.getPlatform() === "ios") return installIOSContentBack()
  }, [])
  return (
    <AppUpdateProvider>
      <div className="flex h-full min-h-0 flex-col">
        <UpdateNotice />
        <div className="min-h-0 flex-1">
          <GatewayAccountShell>
            <PhoneSettingsProvider><PhoneApp /></PhoneSettingsProvider>
          </GatewayAccountShell>
        </div>
      </div>
    </AppUpdateProvider>
  )
}
