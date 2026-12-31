import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { AudioLines, Captions, LoaderCircle, Mic, MicOff, Minimize2, Phone, PhoneOff, Settings2, ScreenShare, ScreenShareOff, SwitchCamera, Video, VideoOff, X } from "lucide-react"
import { Button } from "../ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../ui/dialog"
import { initialCall, RealtimeCall, type CallModel, type NativeDuplex, type Ticket } from "../../lib/realtime-call"
import type { ToolRunner } from "../../lib/realtime-functions"
import type { SpeechDetectorFactory } from "../../lib/realtime-echo"
import type { ScreenCapture } from "../../lib/realtime-video"
import { CallDevices, useCallDevices, type DeviceSelection } from "./realtime-devices"
import { CallInput, CallTranscript, VoiceOrb } from "./realtime-conversation"
import { callLabels } from "../../lib/realtime-labels"
import "../../styles/realtime.css"

type Props = {
  locale: "en" | "zh"
  models: CallModel[]
  disabled?: boolean
  issue: (model: CallModel, signal: AbortSignal) => Promise<Ticket>
  installBack?: (handler: () => boolean) => () => void
  screen?: ScreenCapture
  preferredMic?: string
  phone?: boolean
  showLabel?: boolean
  createToolRunner?: () => ToolRunner
  createSpeechDetector?: SpeechDetectorFactory
  createNative?: () => NativeDuplex
  onOpen?: () => void
}

function Action({ label, onClick, children, selected, disabled, danger }: {
  label: string; onClick: () => void; children: ReactNode; selected?: boolean; disabled?: boolean; danger?: boolean
}) {
  return <Button type="button" variant={danger ? "destructive" : "ghost"} size="icon" className="rt-action"
    aria-pressed={selected} aria-label={label} title={label} data-danger={danger} disabled={disabled} onClick={onClick}>
    {children}
  </Button>
}

function Clock({ start }: { start: number }) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])
  const seconds = Math.max(0, Math.floor((now - start) / 1000))
  return <span className="rt-time">{Math.floor(seconds / 60).toString().padStart(2, "0")}:{(seconds % 60).toString().padStart(2, "0")}</span>
}

export function RealtimePanel({ locale, models, issue, disabled, installBack, phone, preferredMic, showLabel, screen, createNative, createSpeechDetector, createToolRunner, onOpen }: Props) {
  const t = callLabels[locale]
  const [open, setOpen] = useState(false)
  const [text, setText] = useState(false)
  const [settings, setSettings] = useState(false)
  const [message, setMessage] = useState("")
  const trigger = useRef<HTMLButtonElement>(null)
  const stage = useRef<HTMLElement | null>(null)
  const [small, setSmall] = useState(false)
  const [state, setState] = useState(initialCall)
  const [selection, setSelection] = useState("")
  const [busy, setBusy] = useState<"camera" | "screen" | "microphone">()
  const [devices, setDevices] = useState<DeviceSelection>({ microphone: "", camera: "" })
  const directory = useCallDevices(open && !phone && !!models.length, state, devices.microphone)
  const [switchFailed, setSwitchFailed] = useState(false)
  const current = useRef<RealtimeCall | undefined>(undefined)
  const preview = useRef<HTMLDivElement>(null)
  const caption = useRef<HTMLParagraphElement>(null)
  const model = models.find(m => m.id === selection)
  const live = state.phase === "live"
  const starting = state.phase === "connecting"
  const active = live || starting
  const hasVideo = state.screen || state.camera
  const appSharing = screen?.inApp && state.screen
  const close = useCallback(() => {
    const call = current.current
    current.current = undefined
    call?.stop()
    setOpen(false)
    setText(false)
    setMessage("")
    setSettings(false)
    queueMicrotask(() => trigger.current?.focus({ preventScroll: true }))
    setSmall(false)
    setBusy(undefined)
    setState(initialCall)
  }, [])
  useEffect(() => () => { current.current?.stop() }, [])
  useEffect(() => {
    if (open && !model) close()
  }, [open, model, close])
  useEffect(() => {
    if (!open) return
    const visibility = () => {
      if (phone && !createNative && document.hidden && !current.current?.video.sharingInBackground) close()
    }
    const removeBack = !small && installBack?.(() => { close(); return true })
    window.addEventListener("pagehide", close)
    document.addEventListener("visibilitychange", visibility)
    return () => {
      if (removeBack) removeBack()
      window.removeEventListener("pagehide", close)
      document.removeEventListener("visibilitychange", visibility)
    }
  }, [open, small, close, phone, createNative, installBack])
  useEffect(() => {
    const target = preview.current
    const canvas = current.current?.video.canvas
    if (!small && target && canvas && hasVideo && !appSharing) {
      target.replaceChildren(canvas)
      return () => canvas.remove()
    }
  }, [hasVideo, appSharing, small, live])
  useEffect(() => {
    if (caption.current) caption.current.scrollTop = caption.current.scrollHeight
  }, [state.caption, small, text])
  useEffect(() => {
    if (open && !small && !phone) stage.current?.querySelector<HTMLElement>(".rt-inline")?.focus({ preventScroll: true })
  }, [open, small, phone])
  useEffect(() => { if (state.silent) setSettings(true) }, [state.silent])
  if (!models.length) return null

  const show = () => {
    if (open) { setSmall(false); return }
    stage.current = trigger.current?.closest("[data-composer-stage]") ?? null
    setSettings(false)
    setText(!!phone)
    onOpen?.()
    setDevices({ microphone: preferredMic ?? "", camera: "" })
    setSwitchFailed(false)
    if (!model) setSelection(models[0].id)
    setSmall(false)
    setOpen(true)
  }
  const start = () => {
    if (!model || active || !directory.canStart) return
    const call = new RealtimeCall(next => {
      if (call !== current.current) return
      setState(next)
      if (next.phase === "stopped") {
        setMessage("")
        setSmall(false)
        setBusy(undefined)
        setSwitchFailed(false)
      }
    }, screen, createNative?.(), createSpeechDetector, createToolRunner?.())
    current.current = call
    if (text && !phone) call.showText(true)
    void call.start(model.model, signal => issue(model, signal), devices.microphone, !phone)
  }
  const choose = async (kind: keyof DeviceSelection, id: string) => {
    if (busy || starting) return
    setSwitchFailed(false)
    const call = current.current
    if (live && call && (kind === "microphone" || state.camera)) {
      setBusy(kind)
      try {
        const ok = await (kind === "microphone" ? call.switchMicrophone(id) : call.switchCamera(id))
        if (!ok || current.current !== call) return
      } catch {
        if (current.current === call && !call.stopped) setSwitchFailed(true)
        return
      } finally { if (current.current === call) setBusy(undefined) }
    }
    if (kind === "microphone" && !live && (state.error === "microphone" || state.error === "permission")) setState(initialCall)
    setDevices(prev => ({ ...prev, [kind]: id }))
  }
  const toggleVideo = async (kind: "camera" | "screen", flip = false) => {
    const call = current.current
    if (busy || !call) return
    setBusy(kind)
    setSwitchFailed(false)
    try { await call.toggleVideo(kind, flip, phone ? undefined : devices.camera) }
    finally { if (call === current.current) setBusy(undefined) }
  }
  const label = starting ? t.connecting : !live ? t.ready : state.task?.phase === "confirm" ? t.pendingTask : state.speaking ? t.speaking
    : state.muted ? t.muted : state.silent ? t.noSignal : state.listening ? t.sending : t.idle
  const toggleText = () => {
    if (!phone && active) current.current?.showText(!text)
    setText(!text)
  }
  const action = <Action label={t.hangup} onClick={close} danger><PhoneOff /></Action>
  const canShare = createNative || screen || typeof navigator.mediaDevices?.getDisplayMedia === "function"
  const showDevices = !phone && (settings || !active)
  const content = <>
    <header>
      {phone ? <DialogTitle>{t.title}</DialogTitle> : <h2>{t.title}</h2>}
      <div className="rt-tools">
        {live && state.startedAt !== undefined && <Clock start={state.startedAt} />}
        <Button type="button" variant="ghost" size="sm" className="rt-text-toggle"
          aria-pressed={text} title={phone ? undefined : t.captionNotice} onClick={toggleText}>
          <Captions />{text ? t.hide : t.show}
        </Button>
        {live && <Action label={t.minimize} onClick={() => setSmall(true)}><Minimize2 /></Action>}
        {!active && <Action label={t.close} onClick={close}><X /></Action>}
      </div>
    </header>
    {phone ? <DialogDescription className="rt-intro">{active ? t.videoNotice : t.phoneConsent + (createToolRunner ? t.toolConsent : "")}</DialogDescription>
      : <div className="rt-intro">
        {!active && <p>{t.consent}{createToolRunner && t.toolConsent}</p>}
        {hasVideo && <p>{t.videoNotice}</p>}
        {!active && text && <p>{t.captionNotice}</p>}
      </div>}
    {!phone && text && live && <CallTranscript state={state} t={t} />}
    <div className="rt-main" data-compact={!phone && text && live}>
      {hasVideo && !appSharing && <div className="rt-preview" ref={preview} role="img" aria-label={t.shared} />}
      <VoiceOrb state={state} />
      <strong className="rt-status" role="status">{label}</strong>
      {state.silent && <p className="rt-error">{t.checkMic}</p>}
      {switchFailed && <p role="alert" className="rt-error">{t.switchFailed}</p>}
      {appSharing && <p>{t.sharingApp}</p>}
      {phone && text && state.caption && <p ref={caption} className="rt-caption" dir="auto">{state.caption}</p>}
      {state.error && <p role="alert" className="rt-error">{phone && state.error === "instructions" ? t.phoneInstructions : t[state.error]}</p>}
      {live && state.speaking && <Button type="button" variant="ghost" size="sm" className="rt-interrupt" onClick={() => current.current?.interrupt()}>{t.interrupt}</Button>}
    </div>
    <footer>
      {showDevices && <CallDevices directory={directory} locale={locale} value={devices} state={state}
        disabled={starting || !!busy} onChange={choose} />}
      {live && state.task && <div className="rt-task" aria-live="polite">
        {state.task.phase === "confirm" && <>
          <p dir="ltr" className="whitespace-pre-wrap break-all font-mono">{state.task.task}</p>
          <small>{t.confirmTask}</small>
          <div>
            <Button type="button" variant="ghost" size="sm" onClick={() => current.current?.functions?.dismiss()}>{t.declineTask}</Button>
            <Button type="button" size="sm" onClick={() => void current.current?.functions?.approve()}>{t.runTask}</Button>
          </div>
        </>}
        {state.task.phase === "running" && <small>{t.runningTask}</small>}
        {(state.task.phase === "done" || state.task.phase === "failed") && <div>
          <p dir="auto">{state.task.phase === "done" ? state.task.answer : t.failedTask}</p>
          <Action label={t.close} onClick={() => current.current?.functions?.dismiss()}><X /></Action>
        </div>}
      </div>}
      {live && !phone && <CallInput t={t} draft={message} setDraft={setMessage} send={message => current.current?.sendText(message) ?? false} />}
      <div className="rt-toolbar">
        {live && !phone && <Action label={t.devices} selected={!!showDevices} onClick={() => setSettings(!settings)}><Settings2 /></Action>}
        {!active && models.length > 1 ? <label className="rt-choices">
            {models.some(m => m.configurable) ? t.model : t.source}
            <select value={selection} onChange={e => setSelection(e.target.value)}>
              {models.map(m => <option value={m.id} key={m.id}>{m.source}{m.configurable ? " · " + m.model : ""}</option>)}
            </select>
          </label> : <div className="rt-source">{model?.source}{model?.configurable ? " · " + model.model : ""}{live && createToolRunner && (state.functionsEnabled ? t.toolsOn : t.toolsOff)}</div>}
        {active ? <div className="rt-controls">
            {starting ? <LoaderCircle className="size-5 motion-safe:animate-spin" /> : <>
              <Action label={state.muted ? t.mic : t.mute} selected={state.muted} onClick={() => current.current?.mute()}>
                {state.muted ? <MicOff /> : <Mic />}
              </Action>
              <Action label={state.camera ? t.cameraOff : t.camera} selected={state.camera} disabled={!!busy} onClick={() => void toggleVideo("camera")}>
                {busy === "camera" ? <LoaderCircle className="motion-safe:animate-spin" /> : state.camera ? <Video /> : <VideoOff />}
              </Action>
              {phone && <Action label={t.flip} disabled={!state.camera || !!busy} onClick={() => void toggleVideo("camera", true)}><SwitchCamera /></Action>}
              {canShare && <Action label={state.screen ? t.screenOff : screen?.inApp ? t.app : t.screen} selected={state.screen} disabled={!!busy} onClick={() => void toggleVideo("screen")}>
                {busy === "screen" ? <LoaderCircle className="motion-safe:animate-spin" /> : state.screen ? <ScreenShareOff /> : <ScreenShare />}
              </Action>}
            </>}
            {action}
          </div> : <Button className="rt-start" type="button" onClick={start} disabled={!model || disabled || !directory.canStart}>
            <Phone />{state.error ? t.retry : t.start}
          </Button>}
      </div>
    </footer>
  </>
  const inline = <section className="rt-inline" aria-label={t.title} tabIndex={-1}
    onKeyDown={event => {
      if (event.key === "Escape" && !event.defaultPrevented && !event.nativeEvent.isComposing) {
        event.stopPropagation()
        if (live) setSmall(true)
        else close()
      }
    }}>{content}</section>
  return <>
    <Button ref={trigger} variant="secondary" className={showLabel ? "min-h-11 w-full" : phone ? "size-9 shrink-0 rounded-full" : "size-8 shrink-0 rounded-full"} size={showLabel ? "default" : "icon"}
      type="button" disabled={disabled && !open} onClick={show} aria-label={t.title} title={t.title} aria-expanded={open && !small}>
      <AudioLines aria-hidden />{showLabel && t.title}
    </Button>
    {small && live && createPortal(<div className="rt-pill" role="group" aria-label={t.title}>
      <button type="button" onClick={() => setSmall(false)}>
        {state.screen ? <ScreenShare /> : state.camera ? <Video /> : state.muted ? <MicOff /> : <AudioLines />}
        {state.screen ? t.sharing : label}
        {state.screen && state.task?.phase === "confirm" && " · " + t.pendingTask}
      </button>
      {action}
    </div>, document.body)}
    {phone ? <Dialog open={open && !small} onOpenChange={value => { if (!value) close() }}>
      <DialogContent hideClose className="rt-panel" overlayClassName="rt-overlay" onPointerDownOutside={event => {
        if (active) event.preventDefault()
      }}>{content}</DialogContent>
    </Dialog> : open && !small && (stage.current ? createPortal(inline, stage.current) : inline)}
  </>
}
