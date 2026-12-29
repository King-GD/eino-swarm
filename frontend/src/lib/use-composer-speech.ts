import { useCallback, useEffect, useRef, useState, useSyncExternalStore, type RefObject } from "react"
import { toastError } from "@/store/toasts"
import { useT } from "./use-t"
import { speechFailureMessage } from "./speech-error"
import { speechRecordingSupported, startSpeechRecording, type SpeechRecording } from "./speech-media"
import { insertSpeechText } from "./speech-text"
import { transcribeSpeech } from "./speech-api"
import { useConversationSpeech } from "./use-conversation-speech"

export type VoiceInputState = "idle" | "opening" | "recording" | "transcribing" | "failed"

const busySpeechScopes = new Map<string, number>()
const busySpeechListeners = new Set<() => void>()

function emitBusySpeech() {
  busySpeechListeners.forEach((listener) => listener())
}

function subscribeBusySpeech(listener: () => void) {
  busySpeechListeners.add(listener)
  return () => { busySpeechListeners.delete(listener) }
}

/** True while the composer for `scope` has an active voice capture or transcription. */
export function useComposerSpeechBusy(scope?: string): boolean {
  return useSyncExternalStore(
    subscribeBusySpeech,
    () => Boolean(scope && (busySpeechScopes.get(scope) ?? 0) > 0),
  )
}

/** Bind every asynchronous microphone/model result to its original draft. */
export function useComposerSpeech(input: {
  scope?: string; text: string; onText: (text: string) => void; textarea: RefObject<HTMLTextAreaElement | null>; disabled: boolean
}) {
  const t = useT()
  const threadId = input.scope?.startsWith("thread:") ? input.scope.slice("thread:".length) : undefined
  const { snapshot, conversation, providerId } = useConversationSpeech(threadId)
  const ready = Boolean(snapshot?.input.enabled && snapshot.input.ready && speechRecordingSupported())
  const signature = JSON.stringify(snapshot)
  const [state, setState] = useState<VoiceInputState>("idle")
  const [seconds, setSeconds] = useState(0)
  const [level, setLevel] = useState(0)
  const latest = useRef(input)
  latest.current = input
  const recording = useRef<SpeechRecording | undefined>(undefined)
  const controller = useRef<AbortController | undefined>(undefined)
  const captureInline = useRef<(() => (spoken: string) => boolean) | null>(null)
  const captured = useRef<{ original: string; caret: number; insert?: (text: string) => boolean }>({ original: "", caret: 0 })
  const recognizing = useRef<AbortController | undefined>(undefined)
  const retryBlob = useRef<Blob | undefined>(undefined)
  const cancel = useCallback(() => {
    controller.current?.abort()
    controller.current = undefined
    recording.current?.cancel()
    recording.current = undefined
    retryBlob.current = undefined
    setState("idle")
    setLevel(0)
  }, [])

  const busy = state !== "idle"
  useEffect(() => {
    const scope = input.scope
    if (!scope || !busy) return
    busySpeechScopes.set(scope, (busySpeechScopes.get(scope) ?? 0) + 1)
    emitBusySpeech()
    return () => {
      const next = (busySpeechScopes.get(scope) ?? 1) - 1
      if (next <= 0) busySpeechScopes.delete(scope)
      else busySpeechScopes.set(scope, next)
      emitBusySpeech()
    }
  }, [input.scope, busy])

  useEffect(() => {
    cancel()
    return () => {
      // A pending transcript may finish after navigation. Detach its editor,
      // but keep the result available for manual review. Explicit cancel aborts.
      if (controller.current && recognizing.current === controller.current) controller.current = undefined
      cancel()
    }
  }, [input.scope, threadId, providerId, signature, ready, cancel])
  useEffect(() => {
    if (state === "idle") return
    const key = (event: KeyboardEvent) => { if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); cancel() } }
    const hidden = () => { if (document.hidden) cancel() }
    window.addEventListener("keydown", key, true)
    document.addEventListener("visibilitychange", hidden)
    return () => { window.removeEventListener("keydown", key, true); document.removeEventListener("visibilitychange", hidden) }
  }, [state, cancel])

  const recognize = async (blob: Blob, owner: AbortController) => {
    if (owner.signal.aborted || controller.current !== owner) return
    retryBlob.current = blob
    setState("transcribing")
    try {
      recognizing.current = owner
      const spoken = await transcribeSpeech(blob, owner.signal, conversation)
      if (owner.signal.aborted) return
      const review = () => toastError(spoken, { title: t("speech.review") })
      if (controller.current !== owner || latest.current.scope !== input.scope) { review(); return }
      const insert = captured.current.insert
      if (insert || !latest.current.textarea.current) {
        if (!insert?.(spoken)) review()
        retryBlob.current = undefined
        setState("idle")
        return
      }
      const next = insertSpeechText(latest.current.text, captured.current.original, captured.current.caret, spoken)
      latest.current.onText(next.text)
      requestAnimationFrame(() => {
        if (owner.signal.aborted || controller.current !== owner) return
        latest.current.textarea.current?.focus()
        latest.current.textarea.current?.setSelectionRange(next.caret, next.caret)
      })
      retryBlob.current = undefined
      setState("idle")
    } catch (error) {
      if (owner.signal.aborted || controller.current !== owner) return
      setState("failed")
      const message = speechFailureMessage(error, t)
      if (message) toastError(message, { title: t("speech.input") })
    }
  }
  const finish = async () => {
    const owner = controller.current
    const capture = recording.current
    if (!owner || !capture) return
    recording.current = undefined
    setState("transcribing")
    try { await recognize(await capture.stop(), owner) }
    catch (error) {
      if (owner.signal.aborted || controller.current !== owner) return
      setState("idle")
      toastError(error instanceof Error ? error.message : t("speech.failed"), { title: t("speech.input") })
    }
  }
  const toggle = async () => {
    if (state === "recording") { await finish(); return }
    if (state === "failed" && retryBlob.current && controller.current) { await recognize(retryBlob.current, controller.current); return }
    if (!ready || input.disabled || !snapshot || state !== "idle") return
    const owner = new AbortController()
    controller.current = owner
    captured.current = { insert: captureInline.current?.(), original: latest.current.text, caret: latest.current.textarea.current?.selectionStart ?? latest.current.text.length }
    setState("opening"); setSeconds(0); setLevel(0)
    try {
      const capture = await startSpeechRecording({
        signal: owner.signal, maxDurationSeconds: snapshot.input.max_duration_seconds, maxBytes: snapshot.limits.input_bytes,
        format: snapshot.input.recording_format, deviceId: snapshot.input.device_id, onDuration: setSeconds, onLevel: setLevel,
        onCancel: () => { if (controller.current === owner) { owner.abort(); controller.current = undefined; recording.current = undefined; setState("idle"); setLevel(0) } },
        onLimit: () => { void finish() }, onError: (error) => { cancel(); toastError(error instanceof Error ? error.message : t("speech.failed")) },
      })
      if (owner.signal.aborted || controller.current !== owner) { capture.cancel(); return }
      recording.current = capture
      setState("recording")
    } catch (error) {
      if (owner.signal.aborted || controller.current !== owner) return
      cancel()
      const message = speechFailureMessage(error, t)
      if (message) toastError(message, { title: t("speech.input") })
    }
  }
  return { captureInline, ready, state, seconds, level, busy: state !== "idle", disabled: input.disabled, toggle, cancel }
}
