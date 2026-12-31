import { useEffect, useMemo, useState } from "react"
import { capabilityAllows } from "@/lib/capabilities"
import { refreshCapabilities } from "@/lib/refresh-capabilities"
import type { CallModel, Ticket } from "@/lib/realtime-call"
import { transcribeSpeech } from "@/lib/speech-api"
import type { SpeechRecognition } from "@/lib/realtime-transcript"
import { useConversationSpeech } from "@/lib/use-conversation-speech"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { nativeDesktopScreen } from "@/lib/realtime-screen"
import { RealtimePanel } from "./realtime-panel"

async function issue(model: CallModel, signal: AbortSignal): Promise<Ticket> {
  const response = await fetch("/api/realtime/client_secrets", {
    method: "POST", body: JSON.stringify({ id: model.id }), headers: { "Content-Type": "application/json" },
    signal, redirect: "error", cache: "no-store",
  })
  if (response.status === 401 || response.status === 403) {
    void refreshCapabilities().catch(() => undefined)
    throw new Error("access")
  }
  if (!response.ok) throw new Error("connection")
  return response.json()
}

export function DesktopRealtime({ disabled, scope }: { disabled?: boolean; scope?: string }) {
  const t = useT()
  const { snapshot, conversation } = useConversationSpeech(scope?.startsWith("thread:") ? scope.slice("thread:".length) : undefined)
  const policy = useApp(s => s.meta?.model_policy)
  const available = Object.values(policy?.account_sources ?? {}).some(src => capabilityAllows(src, "realtime"))
    || capabilityAllows(policy?.capabilities, "realtime")
  const signature = useMemo(() => JSON.stringify([policy?.scope, policy?.mode, policy?.account_sources, policy?.functional_catalogs, policy?.defaults, policy?.roles]), [policy])
  const screen = useMemo(nativeDesktopScreen, [])
  const [models, setModels] = useState<CallModel[]>([])
  useEffect(() => {
    if (!available) { setModels([]); return }
    const pending = new AbortController()
    void fetch("/api/realtime/models", { signal: pending.signal, redirect: "error", cache: "no-store" })
      .then(response => response.ok ? response.json() : undefined)
      .then(data => { if (!pending.signal.aborted) setModels(Array.isArray(data?.models) ? data.models : []) })
      .catch(() => { if (!pending.signal.aborted) setModels([]) })
    return () => pending.abort()
  }, [signature, available])
  if (!available) return null
  const recognition: SpeechRecognition | undefined = snapshot?.input?.ready && snapshot.input.enabled ? {
    recognize: (wav, signal) => transcribeSpeech(wav, signal, conversation),
    maxSeconds: snapshot.input.max_duration_seconds,
    maxBytes: snapshot.limits.input_bytes,
    label: snapshot.input.label || snapshot.input.model,
  } : undefined
  return <RealtimePanel recognition={recognition} preferredMic={snapshot?.input?.device_id ?? ""} screen={screen} key={scope} models={models} issue={issue} disabled={disabled} locale={t.locale} />
}
