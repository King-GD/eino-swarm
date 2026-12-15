import { useEffect, useId, useState, useSyncExternalStore } from "react"
import { Loader2, Square, Volume2 } from "lucide-react"
import { speechPlayback, type SpeechPlaybackOptions } from "../../lib/speech-media"
import type { AudioOverrides, AudioParameterView } from "../../lib/audio-parameters"
import type { SpeechLanguage } from "../../lib/speech-types"

type VoiceRow = "voice" | "voice_zh" | "voice_en"
export type VoicePreviewOptions = SpeechPlaybackOptions & {
  locale: SpeechLanguage
  ready: boolean
  message: (error: unknown) => string | undefined
}

export const voiceCopy = {
  en: {
    male: "Male", female: "Female", neutral: "Neutral",
    voice: "Default voice", voice_zh: "Chinese voice", voice_en: "English voice",
    preview: "Preview", preview_voice: "Preview default voice", preview_voice_zh: "Preview Chinese voice", preview_voice_en: "Preview English voice",
    stop: "Stop", stopPreview: "Stop preview",
    sample: "Hello. Here is how this voice sounds when reading in English.",
  },
  zh: {
    male: "男声", female: "女声", neutral: "中性声",
    voice: "默认音色", voice_zh: "中文音色", voice_en: "英文音色",
    preview: "试听", preview_voice: "试听默认音色", preview_voice_zh: "试听中文音色", preview_voice_en: "试听英文音色",
    stop: "停止", stopPreview: "停止试听",
    sample: "你好，欢迎试听。这是中文朗读的声音。",
  },
} as const

// Replacing settings with their saved copy may reorder its fields. Only a
// real preference or route change should interrupt playback during a save.
export function voicePreviewKey(view: AudioParameterView | undefined, value: AudioOverrides) {
  const entries = Object.entries(value).sort(([a], [b]) => a.localeCompare(b))
  return JSON.stringify([view?.scope, view?.revision, entries])
}

/** The default row previews the base voice even when a localized override
 * exists for the language of its sample. Never change preferences to preview. */
export function VoicePreviewButton({ row, options }: { row: VoiceRow; options: VoicePreviewOptions }) {
  const id = useId()
  const key = `voice-preview:${id}:${row}`
  const playback = useSyncExternalStore(speechPlayback.subscribe, speechPlayback.getSnapshot)
  const active = playback.key === key
  const [error, setError] = useState<string>()
  const copy = voiceCopy[options.locale]
  const language = row === "voice_zh" ? "zh" : row === "voice_en" ? "en" : undefined
  useEffect(() => () => {
    if (speechPlayback.getSnapshot().key === key) speechPlayback.stop()
  }, [key, options.ready])
  const toggle = () => {
    setError(undefined)
    if (active) { speechPlayback.stop(); return }
    void speechPlayback.play(key, voiceCopy[language ?? options.locale].sample, {
      chunkChars: options.chunkChars,
      synthesize: (part, signal) => options.synthesize(part, signal, language),
    }).catch(failure => {
      if (!(failure instanceof DOMException && failure.name === "AbortError")) setError(options.message(failure))
    })
  }
  const Icon = !active ? Volume2 : playback.state === "loading" ? Loader2 : Square
  return <>
    <button type="button" className="inline-flex min-h-9 sm:min-h-8 shrink-0 items-center justify-center gap-1.5 rounded-md px-2 text-[13px] font-medium text-primary hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-50"
      aria-label={active ? copy.stopPreview : copy[`preview_${row}`]} data-playback-state={active ? playback.state : "idle"}
      disabled={!options.ready && !active} onClick={toggle}>
      <Icon aria-hidden className={active && playback.state === "loading" ? "size-3.5 animate-spin motion-reduce:animate-none" : "size-3.5"} />
      {active ? copy.stop : copy.preview}
    </button>
    {error ? <span role="alert" className="w-full text-xs text-destructive">{error}</span> : null}
  </>
}
