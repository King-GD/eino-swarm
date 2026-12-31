import { capabilityAllows } from "../../../frontend/src/lib/capabilities"
import { validateTicket, type CallModel, type Ticket } from "../../../frontend/src/lib/realtime-call"
import type { GatewayBootstrap, GatewaySession } from "./gateway-account"
import { gatewayCapabilityTarget, realtimeCatalog } from "./gateway-capabilities"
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
    if (validModel(preferred)) names.add(preferred)
    if (configurable) {
      try {
        const data = await read(kind === "preset" ? boot.models.client_catalog_url ?? descriptor.catalog_url : descriptor.catalog_url)
        if (Array.isArray(data)) {
          for (const row of data.slice(0, 1000)) {
            if (row?.model_type === "realtime" && validModel(row.id)) names.add(row.id)
          }
        }
      } catch (error) {
        if (error && typeof error === "object" && "status" in error && error.status === 401) throw error
        continue
      }
    }
    for (const model of names) choices.push({
      id: JSON.stringify([descriptor.source_id, model]), sourceID: descriptor.source_id,
      source: descriptor.label, model, configurable,
    })
  }
  return choices
}

export function phoneRealtimeModels(session: GatewaySession): PhoneModel[] {
  return (realtimeCatalog(session) ?? []).filter(m => gatewayCapabilityTarget(session, m.sourceID, "realtime"))
}

export async function phoneCallTicket(session: GatewaySession, model: CallModel, signal: AbortSignal, fetcher: typeof fetch = gatewayFetch): Promise<Ticket> {
  const resolve = () => {
    const choice = phoneRealtimeModels(session).find(m => m.id === model.id && m.model === model.model)
    const base = choice && gatewayCapabilityTarget(session, choice.sourceID, "realtime")
    if (!base || ![session.origin + "/v1", session.origin + "/client/models/v1/gateway"].includes(base)) throw new Error("access")
    return base
  }
  const base = resolve()
  const res = await fetcher(base + "/realtime/client_secrets", {
    method: "POST", headers: { "Content-Type": "application/json", Authorization: "Bearer " + session.token },
    body: JSON.stringify({ session: { type: "realtime", model: model.model } }),
    redirect: "error", credentials: "omit", cache: "no-store", signal,
  })
  if (!res.ok) throw new Error(res.status === 401 || res.status === 403 ? "access" : "connection")
  const raw = await res.text()
  if (raw.length > 8192 || signal.aborted || resolve() !== base) throw new Error("access")
  const data = JSON.parse(raw)
  if (data?.session?.model !== model.model || data?.session?.type !== "realtime") throw new Error("connection")
  const url = new URL(base + "/realtime")
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:"
  url.searchParams.set("model", model.model)
  return validateTicket({ value: data.value, url: url.href, expires_at: data.expires_at }, model.model)
}
