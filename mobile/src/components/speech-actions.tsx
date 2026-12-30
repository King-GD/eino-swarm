import { useEffect, useMemo, useState, useSyncExternalStore } from "react"
import { Check, Copy, Loader2, Square, Volume2 } from "lucide-react"
import { speechPlayback } from "../../../frontend/src/lib/speech-media"
import { useCopyFeedback } from "../../../frontend/src/lib/use-copy-feedback"
import { speechText } from "../../../frontend/src/lib/speech-text"
import { copyText } from "@/lib/copy-text"
import { t } from "@/lib/i18n"
import { cancelPhoneSpeech, synthesizePhoneSpeech, usePhoneSpeech } from "@/lib/phone-speech"
import { speechFailureMessage } from "./speech-capture"

export function SpeechActions({ id, text, providerId }: { id: string; text: string; providerId?: string }) {
  const speech = usePhoneSpeech(providerId)
  const playback = useSyncExternalStore(speechPlayback.subscribe, speechPlayback.getSnapshot, speechPlayback.getSnapshot)
  const active = playback.key === id && playback.state !== "idle"
  const hasProse = useMemo(() => Boolean(speechText(text)), [text])
  const { copied, failed, pending, copy } = useCopyFeedback(copyText, text, 1600)
  const [error, setError] = useState("")
  useEffect(() => () => { if (speechPlayback.getSnapshot().key === id) speechPlayback.stop() }, [id, providerId])
  const read = () => {
    setError("")
    if (active) { speechPlayback.stop(); return }
    if (!speech.outputReady || !speech.snapshot || !hasProse) return
    cancelPhoneSpeech()
    void speechPlayback.play(id, text, { chunkChars: speech.snapshot.limits.chunk_chars,
      synthesize: (part, signal, language) => synthesizePhoneSpeech(part, signal, providerId, language),
    }).catch((failure) => { if (!(failure instanceof DOMException && failure.name === "AbortError")) setError(speechFailureMessage(failure)) })
  }
  return <div className="mt-2 flex flex-wrap items-center gap-1 text-muted-foreground" data-testid="response-actions">
    <button type="button" aria-label={t(copied ? "speech.copied" : "speech.copy")} className="flex size-9 items-center justify-center rounded-full active:bg-accent" aria-busy={pending || undefined} onClick={() => void copy()}>
      {copied ? <Check aria-hidden className="size-4" /> : <Copy aria-hidden className="size-4" />}
    </button>
    {speech.outputReady && hasProse ? <button type="button" aria-label={t(active ? "speech.stop" : "speech.read")} data-playback-state={active ? playback.state : "idle"} className="flex size-9 items-center justify-center rounded-full active:bg-accent" onClick={read}>
      {active && playback.state === "loading" ? <Loader2 aria-hidden className="size-4 animate-spin motion-reduce:animate-none" /> : active ? <Square aria-hidden className="size-4" /> : <Volume2 aria-hidden className="size-4" />}
    </button> : null}
    {failed ? <p role="alert" className="w-full text-xs text-destructive">{t("speech.copyFailed")}</p> : null}
    {error ? <p role="alert" className="w-full text-xs text-destructive">{error}</p> : null}
  </div>
}
