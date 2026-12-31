import { useEffect, useState } from "react"
import { RealtimePanel } from "../../../frontend/src/components/app/realtime-panel"
import { installAndroidBack } from "@/lib/android-back"
import { GATEWAY_ACCOUNT_EVENT, loadGatewaySession } from "@/lib/gateway-account"
import { GATEWAY_CAPABILITIES_EVENT, GATEWAY_CAPABILITY_REFRESH_EVENT } from "@/lib/gateway-capabilities"
import { phoneCallTicket, phoneRealtimeModels, phoneToolRunner } from "@/lib/gateway-realtime"
import { nativePhone } from "@/lib/realtime-native"
import { getLocale } from "@/lib/i18n"

export function PhoneRealtime({ disabled = false, onOpen, showLabel }: { disabled?: boolean; onOpen?: () => void; showLabel?: boolean }) {
  const [session, setSession] = useState(loadGatewaySession)
  useEffect(() => {
    const update = () => setSession(loadGatewaySession())
    window.addEventListener(GATEWAY_ACCOUNT_EVENT, update)
    window.addEventListener(GATEWAY_CAPABILITIES_EVENT, update)
    update()
    return () => {
      window.removeEventListener(GATEWAY_ACCOUNT_EVENT, update)
      window.removeEventListener(GATEWAY_CAPABILITIES_EVENT, update)
    }
  }, [])
  if (!session) return null
  return <RealtimePanel key={JSON.stringify([session.origin, session.device.id, session.user.id])} phone
    models={phoneRealtimeModels(session)} showLabel={showLabel} disabled={disabled} locale={getLocale()}
    onOpen={() => {
      onOpen?.()
      window.dispatchEvent(new Event(GATEWAY_CAPABILITY_REFRESH_EVENT))
    }}
    createNative={nativePhone} createToolRunner={() => phoneToolRunner(session)} installBack={installAndroidBack} issue={(model, signal) => phoneCallTicket(session, model, signal)} />
}
