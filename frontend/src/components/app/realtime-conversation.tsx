import { useEffect, useRef, type CSSProperties } from "react"
import { ArrowUp } from "lucide-react"
import { Button } from "../ui/button"
import { Textarea } from "../ui/textarea"
import type { CallState } from "../../lib/realtime-call"
import { callLabels } from "../../lib/realtime-labels"

type Labels = typeof callLabels.en

export function VoiceOrb({ state }: { state: CallState }) {
  const output = state.speaking ? state.outputLevel ?? 0 : 0
  const level = Math.sqrt(Math.max(state.muted ? 0 : state.level, output))
  return <div aria-hidden className="rt-orb" data-speaking={state.speaking}
    data-native={state.speaking && state.outputLevel === undefined}
    style={{ "--voice": level } as CSSProperties}>
    <div className="rt-cloud" />
  </div>
}

export function CallTranscript({ state, t }: { state: CallState; t: Labels }) {
  const scroll = useRef<HTMLDivElement>(null)
  const following = useRef(true)
  useEffect(() => {
    if (scroll.current && following.current) scroll.current.scrollTop = scroll.current.scrollHeight
  }, [state.lines])
  return <div ref={scroll} className="rt-history" role="log" aria-label={t.title} onScroll={e => {
    const el = e.currentTarget
    following.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40
  }}>
    {state.lines?.map(row => <div key={row.id} className="rt-row" data-speaker={row.speaker}>
      <span className="sr-only">{row.speaker === "user" ? t.me : t.assistant}</span>
      <p dir="auto" className={row.speaker === "user" ? "wb-user-message" : undefined}>{row.text}
        {row.interrupted && <small className="ml-2 text-muted-foreground">{t.interrupted}</small>}
      </p>
    </div>)}
  </div>
}

export function CallInput({ t, draft, setDraft, send, agentHint }: {
  agentHint?: boolean
  t: Labels
  draft: string
  setDraft: (value: string) => void
  send: (text: string) => boolean
}) {
  const text = draft.trim()
  const tooLong = new TextEncoder().encode(text).length > 2048
  const submit = () => {
    if (text && !tooLong && send(text)) setDraft("")
  }
  return <div className="rt-write">
    <Textarea rows={1} value={draft} placeholder={agentHint ? t.agentHint : t.write} aria-label={t.write} maxLength={2048}
      onChange={event => setDraft(event.target.value)} onKeyDown={event => {
        if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing && event.keyCode !== 229) {
          event.preventDefault()
          submit()
        }
      }} />
    {text && <Button type="button" size="icon" disabled={tooLong} aria-label={t.send} onClick={submit}><ArrowUp /></Button>}
    {tooLong && <span role="alert">{t.tooLong}</span>}
  </div>
}
