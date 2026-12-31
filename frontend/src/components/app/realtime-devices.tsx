import { useEffect, useRef, useState } from "react"
import { Mic } from "lucide-react"
import type { CallState } from "../../lib/realtime-call"
import { callLabels } from "../../lib/realtime-labels"
import { Button } from "../ui/button"

export type DeviceSelection = { microphone: string; camera: string }

type Directory = {
  list: MediaDeviceInfo[]
  phase: "loading" | "masked" | "asking" | "ready" | "permission" | "microphone" | "device"
  defaultLabel?: string
}
const empty: Directory = { list: [], phase: "loading" }

function choices(list: MediaDeviceInfo[], kind: MediaDeviceKind) {
  return list.filter(d => d.kind === kind && d.deviceId && d.deviceId !== "default" && d.deviceId !== "communications")
}

// Keep the directory for this panel only. Some WebViews hide names again
// as soon as the temporary stream stops, including on devicechange.
export function useCallDevices(enabled: boolean, state: CallState, selected: string) {
  const [directory, setDirectory] = useState<Directory>(empty)
  const request = useRef<() => void>(() => {})
  useEffect(() => {
    if (!enabled) { setDirectory(empty); return }
    const media = navigator.mediaDevices
    if (!media?.getUserMedia) { setDirectory({ list: [], phase: "device" }); return }
    let revision = 0
    let asking = false
    let probe: MediaStream | undefined
    const release = () => {
      probe?.getTracks().forEach(track => track.stop())
      probe = undefined
    }
    const refresh = async (access = false) => {
      if (asking) return
      const current = ++revision
      try {
        if (access) {
          asking = true
          setDirectory({ list: [], phase: "asking" })
          probe = await media.getUserMedia({ audio: true, video: false })
          if (revision !== current) return
        }
        const list = await media.enumerateDevices?.() ?? []
        if (revision !== current) return
        const named = choices(list, "audioinput").some(input => input.label.trim())
        if (access || named || state.phase === "live") {
          setDirectory({ list, phase: "ready", defaultLabel: probe?.getAudioTracks()[0]?.label })
        } else {
          setDirectory(last => last.phase === "ready" && last.defaultLabel
            ? last : { list, phase: "masked" })
        }
      } catch (error) {
        if (revision === current) {
          const denied = (error instanceof DOMException || error instanceof Error) && error.name === "NotAllowedError"
          setDirectory({ list: [], phase: !access ? "masked" : denied ? "permission" : "microphone" })
        }
      } finally {
        if (access) { release(); asking = false }
      }
    }
    request.current = () => void refresh(true)
    const passive = () => void refresh()
    passive()
    media.addEventListener?.("devicechange", passive)
    return () => {
      revision++
      request.current = () => {}
      media.removeEventListener?.("devicechange", passive)
      release()
    }
  }, [enabled, state.phase, state.camera, state.microphoneLabel, state.cameraLabel])

  const microphones = choices(directory.list, "audioinput")
  const missing = directory.phase === "ready" && !!selected && !microphones.some(d => d.deviceId === selected)
    && state.phase !== "live"
  return { ...directory, microphones, missing, request: () => request.current(),
    canStart: !enabled || (directory.phase === "ready" && !missing) }
}

export function CallDevices({ locale, value, state, disabled, onChange, directory }: {
  locale: keyof typeof callLabels
  value: DeviceSelection
  state: CallState
  disabled: boolean
  onChange: (kind: keyof DeviceSelection, id: string) => void
  directory: ReturnType<typeof useCallDevices>
}) {
  const t = callLabels[locale]
  const { phase, missing } = directory
  const access = phase !== "ready" && phase !== "device" && state.phase !== "live"
  const busy = phase === "asking" || phase === "loading"
  const hint = missing ? t.missingMic : phase === "permission" || phase === "microphone" || phase === "device"
    ? t[phase] : access && phase !== "loading" ? t.accessHint : ""

  function picker(kind: keyof DeviceSelection, label: string, active?: string) {
    if (kind === "microphone" && access) return <div className="rt-choices">
      {label}
      <Button variant="outline" type="button" disabled={disabled || busy} onClick={directory.request}>
        <Mic />{busy ? t.checking : t.listMic}
      </Button>
    </div>
    const selected = value[kind]
    const inputs = kind === "microphone" ? directory.microphones : choices(directory.list, "videoinput")
    const hidden = selected && !inputs.some(device => device.deviceId === selected)
    const defaultName = (!selected && active) || (kind === "microphone" && directory.defaultLabel)
    return <label className="rt-choices">
      {label}
      <select aria-label={label} value={selected} disabled={disabled || (kind === "microphone" && phase === "device")} title={active}
        onChange={e => onChange(kind, e.currentTarget.value)}>
        <option value="">{defaultName ? t.system + " · " + defaultName : t.system}</option>
        {hidden && <option disabled value={selected}>{active || t.chooseDevice}</option>}
        {inputs.map(({ deviceId, label: name }, index) =>
          <option key={deviceId} value={deviceId}>{(selected === deviceId && active) || name || label + " " + (index + 1)}</option>)}
      </select>
    </label>
  }

  return <div className="rt-devices">
    {picker("microphone", t.micInput, state.microphoneLabel)}
    {picker("camera", t.videoInput, state.cameraLabel)}
    {hint && <p className="rt-device-hint" role="status">{hint}</p>}
  </div>
}
