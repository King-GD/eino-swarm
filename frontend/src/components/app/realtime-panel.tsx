import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { AudioLines, LoaderCircle, Mic, MicOff, Minimize2, Phone, PhoneOff, ScreenShare, ScreenShareOff, SwitchCamera, Video, VideoOff, X } from "lucide-react"
import { Button } from "../ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../ui/dialog"
import { initialCall, RealtimeCall, type CallModel, type NativeDuplex, type Ticket } from "../../lib/realtime-call"
import type { ScreenCapture } from "../../lib/realtime-video"
import { callLabels } from "../../lib/realtime-labels"
import "../../styles/realtime.css"

type Props = {
  locale: "en" | "zh"
  models: CallModel[]
  disabled?: boolean
  issue: (model: CallModel, signal: AbortSignal) => Promise<Ticket>
  installBack?: (handler: () => boolean) => () => void
  screen?: ScreenCapture
  phone?: boolean
  showLabel?: boolean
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

export function RealtimePanel({ locale, models, issue, disabled, installBack, phone, showLabel, screen, createNative, onOpen }: Props) {
  const t = callLabels[locale]
  const [open, setOpen] = useState(false)
  const [small, setSmall] = useState(false)
  const [state, setState] = useState(initialCall)
  const [selection, setSelection] = useState("")
  const [busy, setBusy] = useState<"camera" | "screen">()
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
  }, [state.caption, small])
  if (!models.length) return null

  const show = () => {
    onOpen?.()
    if (!model) setSelection(models[0].id)
    setSmall(false)
    setOpen(true)
  }
  const start = () => {
    if (!model || active) return
    const call = new RealtimeCall(next => {
      if (call !== current.current) return
      setState(next)
      if (next.phase === "stopped") setSmall(false)
    }, screen, createNative?.())
    current.current = call
    void call.start(model.model, signal => issue(model, signal))
  }
  const toggleVideo = async (kind: "camera" | "screen", flip = false) => {
    const call = current.current
    if (busy || !call) return
    setBusy(kind)
    try { await call.toggleVideo(kind, flip) }
    finally { if (call === current.current) setBusy(undefined) }
  }
  const label = starting ? t.connecting : !live ? t.ready : state.speaking ? t.speaking
    : state.muted ? t.muted : state.listening ? t.sending : t.idle
  const action = <Action label={t.hangup} onClick={close} danger><PhoneOff /></Action>
  const canShare = createNative || screen || typeof navigator.mediaDevices?.getDisplayMedia === "function"
  return <>
    <Button variant="secondary" className={showLabel ? "min-h-11 w-full" : phone ? "size-9 shrink-0 rounded-full" : "size-8 shrink-0 rounded-full"} size={showLabel ? "default" : "icon"}
      type="button" disabled={disabled && !open} onClick={show} aria-label={t.title} title={t.title} aria-haspopup={phone ? undefined : "dialog"} aria-expanded={open && !small}>
      <AudioLines aria-hidden />{showLabel && t.title}
    </Button>
    {small && live && createPortal(<div className="rt-pill" role="group" aria-label={t.title}>
      <button type="button" onClick={() => setSmall(false)}>
        {state.screen ? <ScreenShare /> : state.camera ? <Video /> : state.muted ? <MicOff /> : <AudioLines />}
        {state.screen ? t.sharing : label}
      </button>
      {action}
    </div>, document.body)}
    <Dialog open={open && !small} onOpenChange={value => { if (!value) close() }}>
      <DialogContent hideClose className="rt-panel" overlayClassName="rt-overlay" onPointerDownOutside={event => {
        if (active) event.preventDefault()
      }}>
        <header>
          <DialogTitle>{t.title}</DialogTitle>
          <div className="rt-tools">
            {live && state.startedAt !== undefined && <Clock start={state.startedAt} />}
            {live && <Action label={t.minimize} onClick={() => setSmall(true)}><Minimize2 /></Action>}
            {!active && <Action label={t.close} onClick={close}><X /></Action>}
          </div>
        </header>
        <DialogDescription className="rt-intro">{active ? t.videoNotice : t.consent}</DialogDescription>
        <div className="rt-main">
          {hasVideo && !appSharing
            ? <div className="rt-preview" ref={preview} role="img" aria-label={t.shared} />
            : <div aria-hidden className="rt-wave" data-live={live} data-speaking={state.speaking}>
              {[0.36, 0.65, 0.92, 0.56, 1, 0.72, 0.38].map((height, index) =>
                <i key={index} style={{ height: (24 + height * (live ? 21 + state.level * 55 : 45)) + "%", animationDelay: -index * 0.23 + "s" }} />)}
            </div>}
          <strong className="rt-status" role="status">{label}</strong>
          {appSharing && <p>{t.sharingApp}</p>}
          {state.caption && <p ref={caption} className="rt-caption" dir="auto">{state.caption}</p>}
          {state.error && <p role="alert" className="rt-error">{t[state.error]}</p>}
          {live && state.speaking && <button type="button" className="rt-interrupt" onClick={() => current.current?.interrupt()}>{t.interrupt}</button>}
        </div>
        <footer>
          {!active && models.length > 1 ? <label className="rt-choices">
            {models.some(m => m.configurable) ? t.model : t.source}
            <select value={selection} onChange={e => setSelection(e.target.value)}>
              {models.map(m => <option value={m.id} key={m.id}>{m.source}{m.configurable ? " · " + m.model : ""}</option>)}
            </select>
          </label> : <div className="rt-source">{model?.source}{model?.configurable ? " · " + model.model : ""}</div>}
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
          </div> : <Button className="rt-start" type="button" onClick={start} disabled={!model || disabled}>
            <Phone />{state.error ? t.retry : t.start}
          </Button>}
        </footer>
      </DialogContent>
    </Dialog>
  </>
}
