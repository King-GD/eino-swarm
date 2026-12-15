import { VoicePreviewButton, voicePreviewKey, type VoicePreviewOptions } from "./voice-preview"
import { useId, useState, type ReactNode } from "react"
import { audioOverridesWithoutControl, playableAudio, resolveAudioParameters, voiceLabel, type AudioOverrides, type AudioParameterView, type AudioRole } from "../../lib/audio-parameters"

export function AudioParameterControls({ title, view, role, value, onChange, preview, labels }: {
  title: string
  view?: AudioParameterView; role: AudioRole; value: AudioOverrides; onChange: (value: AudioOverrides) => void
  preview?: VoicePreviewOptions
  labels: Record<string, string>
}) {
  const id = useId()
  const [open, setOpen] = useState(false)
  const p = view?.version === 1 && view.status === "configured" ? view.parameters : undefined
  const stuck = audioOverridesWithoutControl(p, value)
  const clearStuck = () => {
    const next: AudioOverrides = { ...value }
    for (const key of Object.keys(stuck) as (keyof AudioOverrides)[]) delete next[key]
    onChange(next)
  }
  const details = (children: ReactNode) => <details onToggle={event => setOpen(event.currentTarget.open)}><summary className="text-xs">{title}</summary>{children}</details>
  if (!p) return Object.keys(stuck).length > 0 ? details(<div className="flex flex-col gap-2">
    <p role="status" className="text-xs text-muted-foreground">{labels.unavailable}</p>
    <p className="text-xs">{labels.invalid}</p><p className="text-xs">{Object.entries(value).map(([key,v]) => `${labels[key] ?? key}: ${String(v).slice(0,128)}`).join(" · ")}</p><button type="button" className="self-start text-xs underline" onClick={clearStuck}>{labels.follow}</button>
  </div>) : null
  let valid = true
  try { valid = playableAudio(resolveAudioParameters(view!, value).effective, role) } catch { valid = false }
  const hasOverrides = Object.keys(value).length > 0
  if (valid && !hasOverrides && !Object.values(p).some(option => typeof option === "object" && option.configurable)) return null
  const previewKey = preview ? voicePreviewKey(view, value) : undefined
  const change = (key: keyof AudioOverrides, v: string | number | undefined) => {
    const next = { ...value, [key]: v }; if (v === undefined) delete next[key]; onChange(next)
  }
  return details(<div className="flex flex-col gap-3" data-testid={`audio-parameters-${role}`}>
    {!valid ? <p role="alert" className="text-sm text-destructive">{labels.invalid}</p> : null}
    {(["voice", "voice_zh", "voice_en", "response_format", "stream_format", "language"] as const).map(key => {
      const localizedVoice = key === "voice_zh" || key === "voice_en"
      if (localizedVoice && role !== "speech") return null
      const option = localizedVoice ? p.voice : p[key]
      if (!option?.configurable) return null
      const values = option.values.filter(v => key !== "response_format" || (role === "speech" ? ["mp3", "wav", "pcm"] : ["json", "verbose_json"]).includes(v))
      const invalid = value[key] !== undefined && !values.includes(value[key]!)
      const fallback = localizedVoice ? value.voice ?? option.default : option.default
      const isVoice = key === "voice" || key === "voice_zh" || key === "voice_en"
      const display = (id: string) => isVoice ? voiceLabel(option, id, labels) : id
      const sample = isVoice && open && preview ? <VoicePreviewButton
        key={previewKey}
        row={key} options={{ ...preview, ready: valid && preview.ready }} /> : null
      return <div key={key} className="flex min-w-0 flex-col gap-1 text-sm">
        <div className="flex flex-wrap items-center justify-between gap-x-2">
          <label htmlFor={`${id}-${key}`}>{labels[key]}</label>
          {sample}
        </div>
        <select id={`${id}-${key}`} className="rounded-md border border-input bg-background p-2" value={value[key] === undefined ? "default:" : `value:${value[key]}`} onChange={e => change(key, e.target.value === "default:" ? undefined : e.target.value.slice(6))}>
          <option value="default:">{localizedVoice ? labels.followVoice : labels.follow}{fallback !== undefined ? ` (${display(fallback)})` : ""}</option>
          {invalid ? <option value={`value:${value[key]}`}>{value[key]} · {labels.invalid}</option> : null}
          {values.map(v => <option key={v} value={`value:${v}`}>{display(v)}</option>)}
        </select>
      </div>
    })}
    {p.speed?.configurable ? <label htmlFor={`${id}-speed`} className="flex flex-col gap-1 text-sm">{labels.speed} ({p.speed.min}–{p.speed.max})
      <input id={`${id}-speed`} className="rounded-md border border-input bg-background p-2" type="number" step="any" min={p.speed.min} max={p.speed.max} value={value.speed ?? ""} placeholder={`${labels.follow} (${p.speed.default})`} onChange={e => change("speed", e.target.value === "" ? undefined : Number(e.target.value))} />
    </label> : null}
    {(["instructions", "prompt"] as const).map(key => {
      const option = p[key]; if (!option?.configurable) return null
      return <label key={key} htmlFor={`${id}-${key}`} className="flex flex-col gap-1 text-sm">{labels[key]} (≤{option.max_characters})
        <textarea id={`${id}-${key}`} className="rounded-md border border-input bg-background p-2" value={value[key] ?? ""} placeholder={`${labels.follow}${option.default ? ` (${option.default})` : ""}`} onChange={e => change(key, e.target.value)} />
        {value[key] !== undefined ? <button type="button" className="text-left text-xs underline" onClick={() => change(key, undefined)}>{labels.follow}</button> : null}
      </label>
    })}
    {Object.keys(stuck).length > 0 ? <button type="button" className="self-start text-xs underline" onClick={clearStuck}>{labels.follow}</button> : null}
  </div>)
}
