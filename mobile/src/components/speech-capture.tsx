import { GATEWAY_CAPABILITY_REFRESH_EVENT } from "@/lib/gateway-capabilities"
import { useEffect, useRef, useState } from "react"
import { Check, Loader2, Mic, MicOff, RotateCcw, X } from "lucide-react"
import { speechRecordingSupported, startSpeechRecording, type SpeechRecording } from "../../../frontend/src/lib/speech-media"
import { installAndroidBack } from "@/lib/android-back"
import { t } from "@/lib/i18n"
import { Button } from "./ui/button"
import { inputServiceName, inputUnavailable } from "./phone-input-settings"
import { cancelPhoneSpeech, currentInputTarget, inputSelection, transcribePhoneSpeech, usePhoneInput, type InputTarget } from "@/lib/phone-speech"
import { SpeechCallError } from "@/lib/speech-transport"
import { cn } from "@/lib/cn"

export function speechFailureMessage(error: unknown): string {
  const name = error && typeof error === "object" && "name" in error ? String(error.name) : ""
  if (name === "NotAllowedError" || name === "SecurityError") return t("speech.permission")
  if (error instanceof SpeechCallError) {
    if (error.code === "invalid_audio_parameter") return t("speech.audioInvalid")
    if (error.code === "network") return t("speech.network")
    if (error.code === "timeout") return t("speech.timeout")
    if (error.code === "empty") return t("speech.empty")
    if (error.code === "too_large") return t("speech.tooLarge")
    if (error.httpStatus) return t("speech.serviceFailed", { status: error.httpStatus })
  }
  return t("speech.failed")
}

export type SpeechCapturePhase = "idle" | "preparing" | "recording" | "transcribing" | "error"
const emptyLevels = Array.from({ length: 20 }, () => 0)
const actionClass = "flex size-11 shrink-0 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-40"

/** The composer hosts the recording controls. The result is
 * always a draft edit, never a send or a turn-start operation. */
export function SpeechCapture({ disabled, providerId, onStart, onText, onPhaseChange }: {
  disabled?: boolean
  providerId?: string
  onStart: () => void
  onText: (text: string) => void
  onPhaseChange: (phase: SpeechCapturePhase) => void
}) {
  const speech = usePhoneInput(providerId)
  const target = useRef<InputTarget | undefined>(undefined)
  const duration = useRef(0)
  const [phase, setPhase] = useState<SpeechCapturePhase>("idle")
  const [seconds, setSeconds] = useState(0)
  const [levels, setLevels] = useState(emptyLevels)
  const [error, setError] = useState("")
  const controller = useRef<AbortController | undefined>(undefined)
  const recorder = useRef<SpeechRecording | undefined>(undefined)
  const recorded = useRef<Blob | undefined>(undefined)
  const phaseRef = useRef<SpeechCapturePhase>("idle")
  const panel = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const handlers = useRef({ onStart, onText, onPhaseChange })
  handlers.current = { onStart, onText, onPhaseChange }
  const changePhase = (value: SpeechCapturePhase) => {
    phaseRef.current = value
    setPhase(value)
    handlers.current.onPhaseChange(value)
  }
  const cancel = () => {
    controller.current?.abort(); recorder.current?.cancel()
    controller.current = undefined; recorder.current = undefined; recorded.current = undefined
    target.current = undefined; duration.current = 0
    setError(""); setLevels(emptyLevels); changePhase("idle")
  }
  const cancelFromControl = () => {
    cancel()
    requestAnimationFrame(() => trigger.current?.focus())
  }
  const cancelRef = useRef(cancel)
  cancelRef.current = cancel
  useEffect(() => {
    const cancelled = () => cancelRef.current()
    window.addEventListener("zwai.phone.speech.cancel", cancelled)
    return () => { window.removeEventListener("zwai.phone.speech.cancel", cancelled); cancelRef.current() }
  }, [])
  useEffect(() => { cancelRef.current() }, [providerId])
  useEffect(() => {
    const current = target.current
    if (!current || current.owner === "pc" || currentInputTarget(current, providerId)) return
    cancelRef.current()
  }, [speech, providerId])
  const open = phase !== "idle"
  useEffect(() => {
    if (!open) return
    panel.current?.focus()
    return installAndroidBack(() => { cancelRef.current(); return true })
  }, [open])

  const transcribe = async (blob: Blob, owner: AbortController) => {
    recorded.current = blob
    changePhase("transcribing")
    try {
      const selected = target.current
      if (!selected) throw new SpeechCallError("unavailable")
      const text = await transcribePhoneSpeech(blob, owner.signal, providerId, selected, duration.current)
      if (controller.current !== owner || owner.signal.aborted) return
      handlers.current.onText(text)
      recorded.current = undefined; controller.current = undefined; target.current = undefined; changePhase("idle")
    } catch (failure) {
      if (controller.current !== owner || owner.signal.aborted) return
      setError(selectedError(failure)); changePhase("error")
    }
  }
  const selectedError = (failure: unknown) => {
    if (failure instanceof SpeechCallError && failure.code === "too_large") return t("speech.inputLimit")
    if (target.current?.owner === "pc" && speech.computer) return t("speech.inputPCFailed", { name: speech.computer })
    return speechFailureMessage(failure)
  }
  const finish = async () => {
    const owner = controller.current
    const active = recorder.current
    if (!owner || !active || phaseRef.current !== "recording") return
    changePhase("transcribing")
    try {
      const blob = await active.stop()
      recorder.current = undefined
      if (controller.current !== owner || owner.signal.aborted) return
      await transcribe(blob, owner)
    } catch (failure) {
      if (controller.current !== owner || owner.signal.aborted) return
      setError(speechFailureMessage(failure)); changePhase("error")
    }
  }
  const finishRef = useRef(finish)
  finishRef.current = finish
  const start = async (once = false) => {
    if (disabled || !["idle", "error"].includes(phaseRef.current)) return
    const shown = once ? speech.gateway : speech.target
    window.dispatchEvent(new Event(GATEWAY_CAPABILITY_REFRESH_EVENT))
    cancelPhoneSpeech()
    const selection = inputSelection(providerId, once ? "gateway" : undefined)
    const input = selection.speech?.input
    if (!shown || !input || !selection.target || shown.owner !== selection.target.owner || shown.identity !== selection.target.identity) {
      setError(inputUnavailable(speech)); changePhase("error"); return
    }
    target.current = selection.target
    handlers.current.onStart()
    const owner = new AbortController()
    controller.current = owner
    recorded.current = undefined
    setError(""); setSeconds(0); setLevels(emptyLevels); changePhase("preparing")
    try {
      const active = await startSpeechRecording({ signal: owner.signal, format: input.recording_format,
        maxDurationSeconds: input.max_duration_seconds, maxBytes: selection.speech!.limits.input_bytes,
        onDuration: (elapsed) => {
          // The limit callback runs on the first timer tick at or past the cap.
          duration.current = Math.min(elapsed, input.max_duration_seconds)
          setSeconds(Math.floor(duration.current))
        },
        onLevel: (value) => setLevels(history => [...history.slice(1), value]),
        onLimit: () => { void finishRef.current() },
        onError: (failure) => { if (!owner.signal.aborted) { setError(speechFailureMessage(failure)); changePhase("error") } },
        onCancel: () => { if (controller.current === owner) { owner.abort(); controller.current = undefined; recorder.current = undefined; changePhase("idle") } },
      })
      if (controller.current !== owner || owner.signal.aborted) { active.cancel(); return }
      recorder.current = active; changePhase("recording")
    } catch (failure) {
      if (controller.current !== owner || owner.signal.aborted) return
      setError(speechFailureMessage(failure)); changePhase("error")
    }
  }
  const retry = (once = false) => {
    if (phaseRef.current !== "error" || disabled) return
    if (!recorded.current) { void start(once); return }
    if (once) {
      const gateway = inputSelection(providerId, "gateway").target
      if (!gateway || gateway.identity !== speech.gateway?.identity) {
        setError(inputUnavailable(speech))
        return
      }
      target.current = gateway
    }
    const owner = new AbortController()
    controller.current?.abort(); controller.current = owner
    setError("")
    void transcribe(recorded.current, owner)
  }
  const computer = target.current ? target.current.owner === "pc" : speech.manual
  const offerGateway = computer && !!speech.gateway
  if (!open) {
    if (!speech.enabled || !speechRecordingSupported()) return null
    const name = inputServiceName(speech)
    const label = t(speech.target ? "speech.start" : "speech.inputUnavailable")
    return <button ref={trigger} type="button" aria-label={label} title={name} aria-description={name} disabled={disabled}
      className="flex size-9 w-auto min-w-9 max-w-24 shrink-0 flex-col items-center justify-center self-end rounded-md text-muted-foreground focus-visible:outline-2 focus-visible:outline-ring active:bg-accent disabled:opacity-40"
      onClick={() => { void start() }}>
      {speech.target ? <Mic className="size-4" aria-hidden /> : <MicOff className="size-4" aria-hidden />}
      {speech.target && <span aria-hidden className="max-w-full truncate text-xs leading-tight">{name}</span>}
    </button>
  }

  const recording = phase === "recording"
  const preparing = phase === "preparing"
  const status = recording ? t("speech.recording", { seconds }) : preparing ? t("speech.preparing") : t("speech.transcribing")
  return (
    <div ref={panel} role="group" aria-label={t("speech.panel")} tabIndex={-1}
      className="order-first flex flex-wrap min-h-11 min-w-0 basis-full items-center gap-2 outline-none"
      onKeyDown={(event) => {
        if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); cancelFromControl() }
      }}>
      <button type="button" className={cn(actionClass, "text-muted-foreground active:bg-accent")}
        aria-label={t("speech.cancel")} title={t("speech.cancel")} onClick={cancelFromControl}><X className="size-5" aria-hidden /></button>
      {phase === "error" ? (
        <p role="alert" className="min-w-0 flex-1 py-1 text-sm leading-snug text-destructive">{error}</p>
      ) : recording ? (
        <div className="flex min-w-0 flex-1 items-center justify-between gap-2.5">
          <span className="sr-only">{status}</span>
          <meter className="sr-only" aria-label={t("speech.level")} min={0} max={1} value={levels.at(-1) ?? 0} />
          <span aria-hidden className="flex shrink-0 items-center gap-1.5 text-xs font-medium tabular-nums">
            <span className="size-1.5 rounded-full bg-destructive" />
            {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, "0")}
          </span>
          <div className="flex h-7 min-w-0 flex-1 items-center justify-center gap-[3px]" aria-hidden>
            {levels.map((value, index) => (
              // scaleY keeps the meter on the compositor; animating the bars'
              // height relaid out the row on every frame of the recording.
              <span key={index} className="h-6 max-w-1 flex-1 origin-center rounded-full bg-current text-muted-foreground transition-transform duration-100 motion-reduce:transition-none"
                style={{ transform: `scaleY(${0.125 + 0.875 * value ** 0.65})` }} />
            ))}
          </div>
        </div>
      ) : (
        <div role="status" className="flex min-w-0 flex-1 items-center gap-2 py-1 text-sm text-muted-foreground">
          <Loader2 className="size-4 shrink-0 motion-safe:animate-spin" aria-hidden />
          <span>{status}</span>
        </div>
      )}
      {phase === "error" ? (
        <div className="flex w-full flex-wrap justify-end gap-2">
          {offerGateway && <Button type="button" variant="outline" disabled={disabled} onClick={() => retry(true)}>{t("speech.inputOnce")}</Button>}
          <Button type="button" disabled={disabled || (computer && !speech.pcAvailable)} onClick={() => retry()}>
            <RotateCcw className="me-1 size-4" aria-hidden />{t(computer ? "speech.inputRetryPC" : "speech.retry")}
          </Button>
        </div>
      ) : preparing || recording ? (
        <button type="button" disabled={!recording} className={cn(actionClass, "bg-primary text-primary-foreground active:opacity-75")}
          aria-label={t("speech.finish")} title={t("speech.finish")}
          onClick={() => { void finish() }}><Check className="size-5" aria-hidden /></button>
      ) : null}
    </div>
  )
}
