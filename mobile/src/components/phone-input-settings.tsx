import * as Switch from "@radix-ui/react-switch"
import { t } from "@/lib/i18n"
import { savePhoneInput, usePhoneInput } from "@/lib/phone-speech"

export function inputServiceName(state: ReturnType<typeof usePhoneInput>) {
  switch (state.target?.owner) {
    case "gateway": return t("speech.inputGateway")
    case "phone": return t("speech.inputPersonal")
    case "pc": return state.computer ?? t("speech.local")
    default: return t("speech.inputUnavailable")
  }
}

export function inputUnavailable(state: ReturnType<typeof usePhoneInput>) {
  if (state.manual && state.computer) return t(state.connected ? "speech.inputPCFailed" : "speech.inputReconnect", { name: state.computer })
  if (state.speech?.input.reason === "invalid_audio_parameter") return t("speech.audioInvalid")
  return t(state.signedIn ? "speech.inputGrant" : "speech.inputLogin")
}

export function PhoneInputSettings({ onFailure }: { onFailure: (failed: boolean) => void }) {
  const state = usePhoneInput()
  const update = (change: Parameters<typeof savePhoneInput>[0]) => onFailure(!savePhoneInput(change))
  return <section className="space-y-3 border-t border-border py-4">
    <div className="flex items-center justify-between">
      <label className="text-sm font-medium" htmlFor="device-input">{t("speech.input")}</label>
      <Switch.Root id="device-input" checked={state.enabled} onCheckedChange={enabled => update({ enabled })}
        className="h-7 w-12 shrink-0 rounded-full bg-muted-foreground/50 p-1 transition-colors data-[state=checked]:bg-primary">
        <Switch.Thumb className="block size-5 rounded-full bg-background shadow transition-transform data-[state=checked]:translate-x-5" />
      </Switch.Root>
    </div>
    {state.enabled && <>
      {state.computer && <fieldset className="space-y-2 text-sm">
        <legend className="text-muted-foreground">{t("speech.inputService")}</legend>
        <label className="flex items-center gap-2">
          <input type="radio" name="input-service" checked={!state.manual} onChange={() => update({ manual: false })} />
          {t("speech.inputAuto")}
        </label>
        <label className="flex items-center gap-2 break-all">
          <input type="radio" name="input-service" checked={state.manual} disabled={!state.pcAvailable && !state.manual}
            onChange={() => update({ manual: true })} />
          {t("speech.inputComputer", { name: state.computer })}
        </label>
      </fieldset>}
      <p className="text-xs text-muted-foreground">{state.target
        ? t("speech.inputCurrent", { name: inputServiceName(state) }) : inputUnavailable(state)}</p>
    </>}
  </section>
}
