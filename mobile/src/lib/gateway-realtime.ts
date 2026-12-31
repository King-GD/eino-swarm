import { capabilityAllows } from "../../../frontend/src/lib/capabilities"
import { validateTicket, type CallModel, type Ticket } from "../../../frontend/src/lib/realtime-call"
import type { ToolRunner } from "../../../frontend/src/lib/realtime-functions"
import { presetCallGuidance, type GatewayBootstrap, type GatewaySession } from "./gateway-account"
import { currentCloudWebTools, executeCloudWebTool, voiceWebDefinitions } from "./cloud-web-tools"
import { sameWebAuthority } from "./web-execution"
import { gatewayCapabilityTarget, realtimeCatalog, realtimePolicy, withdrawRealtimeChoice } from "./gateway-capabilities"
import { gatewayFetch } from "./gateway-fetch"

export type PhoneModel = CallModel & { sourceID: string }

const validModel = (value: unknown): value is string => typeof value === "string" && value !== "" &&
  value.trim() === value && value.length <= 255 && !/[\u0000-\u001f\u007f]/.test(value)

export async function discoverRealtime(boot: GatewayBootstrap, read: (url: string) => Promise<unknown>): Promise<PhoneModel[]> {
  if (boot.capabilities?.model_roles_version !== 4) return []
  const choices: PhoneModel[] = []
  for (const kind of ["preset", "gateway"] as const) {
    const descriptor = kind === "preset" ? boot.models : boot.gateway_models
    const caps = boot.capabilities.sources[kind]
    if (!descriptor?.api_access_enabled || !capabilityAllows(caps, "realtime")) continue
    const configurable = Boolean(descriptor.configurable !== false && caps?.configurable && caps.capabilities.realtime?.configurable)
    const alias = kind === "preset" && !configurable && boot.models.roles?.length
    const preferred = alias ? (boot.models.roles?.some(r => r.id === "realtime" && r.enabled) ? "realtime" : undefined)
      : descriptor.defaults?.realtime
    const names = new Set<string>()
    if (!configurable && validModel(preferred)) names.add(preferred)
    if (configurable) {
      try {
        const data = await read(kind === "preset" ? boot.models.client_catalog_url ?? descriptor.catalog_url : descriptor.catalog_url)
        if (Array.isArray(data)) {
          for (const row of data.slice(0, 1000)) {
            if (row?.model_type === "realtime" && row.enabled !== false && validModel(row.id)) names.add(row.id)
          }
        }
      } catch (error) {
        if (error && typeof error === "object" && "status" in error && error.status === 401) throw error
        continue
      }
    }
    // An editable default orders the current catalog. It cannot restore a
    // removed, reclassified or unauthorized model from an older bootstrap.
    const ordered = [...names]
    if (preferred && names.has(preferred)) {
      ordered.splice(ordered.indexOf(preferred), 1)
      ordered.unshift(preferred)
    }
    for (const model of ordered) choices.push({
      id: JSON.stringify([descriptor.source_id, model]), sourceID: descriptor.source_id,
      source: descriptor.label, model, configurable,
    })
  }
  return choices
}

export function phoneRealtimeModels(session: GatewaySession): PhoneModel[] {
  return (realtimeCatalog(session) ?? []).filter(m => gatewayCapabilityTarget(session, m.sourceID, "realtime"))
}

function phoneWebOffer(session: GatewaySession, choice: PhoneModel, fetcher: typeof fetch) {
  const policy = realtimePolicy(session, choice.sourceID)
  if (!policy?.web || !sameWebAuthority(session)) return
  const web = currentCloudWebTools(fetcher, policy.web)
  if (!web || gatewayCapabilityTarget(session, choice.sourceID, "realtime") !== session.origin + web.basePath) return
  const tools = voiceWebDefinitions(policy.profile?.tools)
  if (!tools.length) return
  return { tools, web, key: JSON.stringify([choice.id, web.basePath, web.mode]) }
}

export function phoneToolRunner(session: GatewaySession, fetcher: typeof fetch = gatewayFetch): ToolRunner {
  return async (key, call, signal) => {
    const [id] = JSON.parse(key)
    const check = () => {
      const choice = phoneRealtimeModels(session).find(m => m.id === id)
      const offer = choice && phoneWebOffer(session, choice, fetcher)
      if (signal.aborted || !offer || offer.key !== key || !offer.tools.some(t => t.name === call.name)) throw new Error("access")
      return offer.web
    }
    const web = check()
    // A safe fetch can retry. Recheck the voice grant before each attempt.
    const guarded: typeof fetch = (input, init) => check().fetcher(input, init)
    const output = await executeCloudWebTool({ ...web, fetcher: guarded }, { ...call, id: call.call_id }, signal, 60000)
    check()
    const bytes = new TextEncoder().encode(output)
    if (bytes.length <= 8192) return output
    // A streaming decode drops a partial final UTF-8 sequence.
    return new TextDecoder().decode(bytes.subarray(0, 8180), { stream: true }) + "\n[truncated]"
  }
}

export async function phoneCallTicket(session: GatewaySession, model: CallModel, signal: AbortSignal, fetcher: typeof fetch = gatewayFetch): Promise<Ticket> {
  const resolve = () => {
    const choice = phoneRealtimeModels(session).find(m => m.id === model.id && m.model === model.model)
    const base = choice && gatewayCapabilityTarget(session, choice.sourceID, "realtime")
    if (!base || ![session.origin + "/v1", session.origin + "/client/models/v1/gateway"].includes(base)) throw new Error("access")
    const instructions = presetCallGuidance(realtimePolicy(session, choice.sourceID)?.profile)
    if (instructions && new TextEncoder().encode(instructions).length > 4096) throw new Error("instructions")
    return { base, choice, instructions }
  }
  const { base, choice } = resolve()
  const res = await fetcher(base + "/realtime/client_secrets", {
    method: "POST", headers: { "Content-Type": "application/json", Authorization: "Bearer " + session.token },
    body: JSON.stringify({ session: { type: "realtime", model: model.model } }),
    redirect: "error", credentials: "omit", cache: "no-store", signal,
  })
  if (res.status === 403 && !signal.aborted) withdrawRealtimeChoice(session, choice)
  if (!res.ok) throw new Error(res.status === 401 || res.status === 403 ? "access" : "connection")
  const raw = await res.text()
  const current = resolve()
  if (raw.length > 8192 || signal.aborted || current.base !== base) throw new Error("access")
  const data = JSON.parse(raw)
  if (data?.session?.model !== model.model || data?.session?.type !== "realtime") throw new Error("connection")
  const url = new URL(base + "/realtime")
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:"
  url.searchParams.set("model", model.model)
  const offer = phoneWebOffer(session, current.choice, fetcher)
  return validateTicket({ value: data.value, url: url.href, expires_at: data.expires_at,
    instructions: current.instructions, ...(offer && { tools: offer.tools, tool_session: offer.key }),
  }, model.model)
}
