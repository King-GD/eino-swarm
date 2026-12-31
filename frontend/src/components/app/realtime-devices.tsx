import { useEffect, useState } from "react"
import type { CallState } from "../../lib/realtime-call"
import { callLabels } from "../../lib/realtime-labels"

export type DeviceSelection = { microphone: string; camera: string }

export function CallDevices({ locale, value, state, disabled, onChange }: {
  locale: keyof typeof callLabels
  value: DeviceSelection
  state: CallState
  disabled: boolean
  onChange: (kind: keyof DeviceSelection, id: string) => void
}) {
  const t = callLabels[locale]
  const [devices, setDevices] = useState<MediaDeviceInfo[]>([])
  useEffect(() => {
    const media = navigator.mediaDevices
    if (!media?.enumerateDevices) return
    // A permission grant can reveal previously hidden device IDs and labels.
    let revision = 0
    const refresh = () => {
      const current = ++revision
      void media.enumerateDevices().then(list => {
        if (revision === current) setDevices(list)
      }).catch(() => undefined)
    }
    refresh()
    media.addEventListener?.("devicechange", refresh)
    return () => { revision++; media.removeEventListener?.("devicechange", refresh) }
  }, [state.phase, state.camera, state.microphoneLabel, state.cameraLabel])

  function picker(kind: keyof DeviceSelection, label: string, active?: string) {
    const selected = value[kind]
    const inputs = devices.filter(d => d.kind === (kind === "microphone" ? "audioinput" : "videoinput")
      && d.deviceId && d.deviceId !== "default" && d.deviceId !== "communications")
    const hidden = selected && !inputs.some(device => device.deviceId === selected)
    const system = !selected && active ? t.system + " · " + active : t.system
    return <label className="rt-choices">
      {label}
      <select aria-label={label} value={selected} disabled={disabled} title={active}
        onChange={e => onChange(kind, e.currentTarget.value)}>
        <option value="">{system}</option>
        {hidden && <option value={selected}>{active || t.saved}</option>}
        {inputs.map(({ deviceId, label: name }, index) =>
          <option key={deviceId} value={deviceId}>{(selected === deviceId && active) || name || label + " " + (index + 1)}</option>)}
      </select>
    </label>
  }

  return <div className="rt-devices">
    {picker("microphone", t.micInput, state.microphoneLabel)}
    {picker("camera", t.videoInput, state.cameraLabel)}
  </div>
}
