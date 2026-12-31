import { expect, it, vi } from "vitest"
import { publishGatewayCapabilities, invalidateGatewayCapabilities } from "./gateway-capabilities"
import type { GatewayBootstrap, GatewaySession } from "./gateway-account"
import { discoverRealtime, phoneCallTicket, phoneRealtimeModels } from "./gateway-realtime"

it("uses this device's realtime catalog, honors fixed choices and revocation, and never forwards a bearer to a PC", async () => {
  const session: GatewaySession = { origin: "https://gateway.test", token: "fixture", user: { id: "me", username: "user" }, device: { id: "phone", expires_at: "2099-01-01T00:00:00Z" } }
  const capability = { supported: true, configurable: true, available: true, endpoints: ["realtime"] }
  const bootstrap = {
    capabilities: { version: 1, model_roles_version: 4, sources: { preset: { authorized: true, available: true, configurable: true, capabilities: { realtime: capability } } } },
    models: { label: "Sign-in", source_id: "gateway:preset", api_base_url: session.origin + "/v1", api_access_enabled: true, catalog_url: session.origin + "/v1/models", defaults: { realtime: "omni-b" } },
  } as unknown as GatewayBootstrap
  const read = vi.fn(async () => [{ id: "text", model_type: "chat" }, { id: "omni-a", model_type: "realtime" }, { id: "omni-b", model_type: "realtime" }])
  bootstrap.realtime_models = await discoverRealtime(bootstrap, read)
  publishGatewayCapabilities(session, bootstrap)
  const models = phoneRealtimeModels(session)
  expect(models.map(m => m.model)).toEqual(["omni-b", "omni-a"])
  expect(phoneRealtimeModels({ ...session, device: { ...session.device, id: "pc" } })).toEqual([])
  const fetcher = vi.fn(async () => new Response(JSON.stringify({ value: "ek_" + "a".repeat(64), expires_at: Math.floor(Date.now() / 1000) + 45, session: { type: "realtime", model: "omni-b" } })))
  const signal = new AbortController().signal
  const ticket = await phoneCallTicket(session, models[0], signal, fetcher)
  expect(ticket.url).toBe("wss://gateway.test/v1/realtime?model=omni-b")
  expect(fetcher).toHaveBeenCalledWith(session.origin + "/v1/realtime/client_secrets", expect.objectContaining({ redirect: "error", credentials: "omit", headers: expect.objectContaining({ Authorization: "Bearer fixture" }) }))
  invalidateGatewayCapabilities(session)
  await expect(phoneCallTicket(session, models[0], signal, fetcher)).rejects.toThrow()
  expect(fetcher).toHaveBeenCalledTimes(1)
  capability.configurable = false
  bootstrap.models.configurable = false
  bootstrap.models.roles = [{ id: "realtime", label: "Call", enabled: true }]
  bootstrap.realtime_models = await discoverRealtime(bootstrap, read)
  publishGatewayCapabilities(session, bootstrap)
  expect(phoneRealtimeModels(session)).toEqual([expect.objectContaining({ model: "realtime", configurable: false })])
  expect(read).toHaveBeenCalledTimes(1)
})

it("hides stale choices while an editable source switches to a locked role or loses access", async () => {
  const session: GatewaySession = { origin: "https://gateway.test", token: "fixture-2", user: { id: "me", username: "user" }, device: { id: "phone", expires_at: "2099-01-01T00:00:00Z" } }
  const capability = { supported: true, configurable: true, available: true, endpoints: ["realtime"] }
  const bootstrap = {
    capabilities: { version: 1, model_roles_version: 4, sources: { preset: { authorized: true, available: true, configurable: true, capabilities: { realtime: capability } } } },
    models: { label: "Gateway", source_id: "gateway:preset", api_base_url: session.origin + "/v1", api_access_enabled: true, configurable: true, catalog_url: session.origin + "/v1/models", defaults: { realtime: "omni-b" } },
  } as unknown as GatewayBootstrap
  bootstrap.realtime_models = await discoverRealtime(bootstrap, async () => [{id:"omni-a",model_type:"realtime"},{id:"omni-b",model_type:"realtime"}])
  publishGatewayCapabilities(session, bootstrap)
  const choice = phoneRealtimeModels(session)[0]
  const fetcher = vi.fn(async () => {
    publishGatewayCapabilities(session, {...bootstrap,models:{...bootstrap.models,configurable:false}})
    return new Response(JSON.stringify({ value: "ek_" + "a".repeat(64), expires_at: Math.floor(Date.now() / 1000) + 45, session: { type: "realtime", model: choice.model } }))
  })
  await expect(phoneCallTicket(session, choice, new AbortController().signal, fetcher)).rejects.toThrow("access")
  expect(phoneRealtimeModels(session)).toEqual([])
  publishGatewayCapabilities(session, {...bootstrap,models:{...bootstrap.models,api_access_enabled:false}})
  expect(phoneRealtimeModels(session)).toEqual([])
  publishGatewayCapabilities(session, {...bootstrap,capabilities: {...bootstrap.capabilities!,model_roles_version:3}})
  expect(phoneRealtimeModels(session)).toEqual([])
  invalidateGatewayCapabilities(session)
})
