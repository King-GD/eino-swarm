import { useEffect, useMemo, useState } from "react"
import { api, request } from "@/lib/api"
import { composerDraftSession } from "@/lib/composer-draft"
import type { ToolRunner } from "@/lib/realtime-functions"
import { capabilityAllows } from "@/lib/capabilities"
import { refreshCapabilities } from "@/lib/refresh-capabilities"
import type { CallModel, Ticket } from "@/lib/realtime-call"
import { useConversationSpeech } from "@/lib/use-conversation-speech"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { nativeDesktopScreen } from "@/lib/realtime-screen"
import { createSpeechDetector } from "@/lib/realtime-speech-detector"
import { RealtimePanel } from "./realtime-panel"

function callScope(scope?: string) {
  if (scope?.startsWith("thread:")) return { thread_id: scope.slice(7) }
  if (scope?.startsWith("new:") && scope !== "new:home") return { project_id: scope.slice(4) }
  return {}
}

// A new call remains ephemeral until the first approved task. Keep a single
// conversation for follow-ups without navigating away from the live call.
function callTools(scope?: string): ToolRunner {
  const { project_id, thread_id } = callScope(scope)
  let thread = thread_id
  return async (token, call, signal) => {
    if (!thread) {
      const choice = scope ? composerDraftSession(scope).getSnapshot().draft.selection : undefined
      const created = await api.createThread("", choice?.provider_id, project_id, choice)
      thread = created.id
      void useApp.getState().refreshThreads()
    }
    signal.throwIfAborted()
    const result = await request<{ output: string }>("/api/realtime/tools/invoke", {
      method: "POST", signal, cache: "no-store", redirect: "error",
      body: JSON.stringify({ tool_session: token, thread_id: thread, ...call }),
    })
    return result.output
  }
}

async function issue(model: CallModel, signal: AbortSignal, scope?: string): Promise<Ticket> {
  const response = await fetch("/api/realtime/client_secrets", {
    method: "POST", body: JSON.stringify({ id: model.id, direct_tools: true, ...callScope(scope) }), headers: { "Content-Type": "application/json" },
    signal, redirect: "error", cache: "no-store",
  })
  if (response.status === 401 || response.status === 403) {
    void refreshCapabilities().catch(() => undefined)
    throw new Error("access")
  }
  if (response.status === 422) throw new Error("instructions")
  if (!response.ok) throw new Error("connection")
  const ticket: Ticket = await response.json()
  if (ticket.tool_session) {
    const close = () => void fetch("/api/realtime/tools/close", {
      method: "POST", body: JSON.stringify({ tool_session: ticket.tool_session }), headers: { "Content-Type": "application/json" },
      redirect: "error", keepalive: true, cache: "no-store",
    }).catch(() => undefined)
    if (signal.aborted) close()
    else signal.addEventListener("abort", close, { once: true })
  }
  return ticket
}

export function DesktopRealtime({ disabled, scope }: { disabled?: boolean; scope?: string }) {
  const t = useT()
  const { snapshot } = useConversationSpeech(scope?.startsWith("thread:") ? scope.slice("thread:".length) : undefined)
  const policy = useApp(s => s.meta?.model_policy)
  const available = Object.values(policy?.account_sources ?? {}).some(src => capabilityAllows(src, "realtime"))
    || capabilityAllows(policy?.capabilities, "realtime")
  const signature = useMemo(() => JSON.stringify([policy?.scope, policy?.mode, policy?.capabilities, policy?.account_sources, policy?.functional_catalogs, policy?.defaults, policy?.roles]), [policy])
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
  return <RealtimePanel onOpen={() => { void refreshCapabilities().catch(() => undefined) }}
    createToolRunner={() => callTools(scope)} createSpeechDetector={createSpeechDetector} preferredMic={snapshot?.input?.device_id ?? ""} screen={screen} key={scope} models={models} issue={(model, signal) => issue(model, signal, scope)} disabled={disabled} locale={t.locale} />
}
