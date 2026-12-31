import { expect, it, vi } from "vitest"
import { publishGatewayCapabilities, invalidateGatewayCapabilities } from "./gateway-capabilities"
import { saveGatewaySession, type GatewayBootstrap, type GatewaySession } from "./gateway-account"
import { saveWebExecution } from "./web-execution"
import { discoverRealtime, phoneCallTicket, phoneRealtimeModels, phoneToolRunner } from "./gateway-realtime"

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
  const refused = vi.fn(async () => new Response("", { status: 403 }))
  await expect(phoneCallTicket(session, models[0], signal, refused)).rejects.toThrow("access")
  expect(phoneRealtimeModels(session).map(m => m.model)).toEqual(["omni-a"])
  await expect(phoneCallTicket(session, models[0], signal, refused)).rejects.toThrow("access")
  expect(refused).toHaveBeenCalledTimes(1)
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

it("binds the offered functions to the phone's exact source, settings and live grant", async () => {
  const origin = "https://voice.invalid"
  const session: GatewaySession = { origin, token: "agm_" + "e".repeat(64),
    user: { id: "user", username: "user", approval_status: "approved" },
    device: { id: "phone", expires_at: "2099-01-01T00:00:00Z" } }
  const source = (id: string, base: string) => ({ label: id, source_id: id, api_base_url: origin + base,
    api_access_enabled: true, configurable: false, defaults: { realtime: "voice" } })
  const grant = { authorized: true, available: true, configurable: false, gateway_web_tools: false,
    capabilities: { realtime: { supported: true, available: true, configurable: false, endpoints: ["realtime"] } } }
  const boot = {
    capabilities: { version: 1, model_roles_version: 4, sources: { preset: grant, gateway: grant } },
    models: { ...source("preset", "/v1"), profile: { label: "Test", tools: ["web_search", "exec"] } },
    gateway_models: source("native", "/client/models/v1/gateway"),
  } as unknown as GatewayBootstrap
  saveGatewaySession(session)
  boot.realtime_models = await discoverRealtime(boot, vi.fn())
  publishGatewayCapabilities(session, boot)
  const [preset, native] = phoneRealtimeModels(session)
  const signal = new AbortController().signal
  const issue = vi.fn(async () => Response.json({ value: "ek_" + "a".repeat(64), expires_at: 2000000000, session: { type: "realtime", model: "voice" } }))
  const ticket = await phoneCallTicket(session, preset, signal, issue)
  expect(ticket.tools?.map(t => t.name)).toEqual(["web_search"])
  expect((await phoneCallTicket(session, native, signal, issue)).tools).toBeUndefined()
  grant.gateway_web_tools = true
  publishGatewayCapabilities(session, boot)
  const direct = await phoneCallTicket(session, native, signal, issue)
  expect(direct.tools?.map(t => t.name)).toEqual(["web_search", "web_fetch"])
  const call = { call_id: "c", name: "web_fetch", arguments: '{"url":"https://example.org"}' }
  const fetcher = vi.fn(async () => Response.json({ success: true, data: { markdown: "好".repeat(4000) } }))
  const run = phoneToolRunner(session, fetcher)
  await expect(run(ticket.tool_session!, call, signal)).rejects.toThrow("access")
  expect(fetcher).not.toHaveBeenCalled()
  const output = await run(direct.tool_session!, call, signal)
  expect(fetcher).toHaveBeenCalledWith(origin + "/client/models/v1/gateway/web/fetch", expect.objectContaining({ redirect: "error" }))
  expect(output).toMatch(/^好+\n\[truncated\]$/)
  expect(new TextEncoder().encode(output).length).toBeLessThanOrEqual(8192)
  saveWebExecution("off")
  expect((await phoneCallTicket(session, preset, signal, issue)).tools).toBeUndefined()
  await expect(run(direct.tool_session!, call, signal)).rejects.toThrow("access")
  saveWebExecution("auto")
  grant.gateway_web_tools = false
  await expect(run(direct.tool_session!, call, signal)).rejects.toThrow("access")
  expect(fetcher).toHaveBeenCalledTimes(1)
  grant.gateway_web_tools = true
  fetcher.mockImplementationOnce(async () => {
    invalidateGatewayCapabilities(session)
    return Response.json({ success: true, data: { markdown: "late" } })
  })
  await expect(run(direct.tool_session!, call, signal)).rejects.toThrow("access")
  localStorage.clear()
})

it("never restores a missing default or disabled call model from bootstrap when the source still serves other models", async () => {
  const caps = { authorized: true, available: true, configurable: true, capabilities: {
    realtime: { supported: true, available: true, configurable: true, endpoints: ["realtime"] },
  } }
  const boot = {
    capabilities: { model_roles_version: 4, sources: { preset: caps } },
    models: { source_id: "preset", label: "Voice", api_access_enabled: true, defaults: { realtime: "old" } },
  } as unknown as GatewayBootstrap
  const other = { id: "other", model_type: "realtime" }
  const old = { id: "old", model_type: "realtime" }
  const read = async (rows: unknown[]) => (await discoverRealtime(boot, async () => rows)).map(m => m.model)
  expect(await read([other, old])).toEqual(["old", "other"])
  expect(await read([other])).toEqual(["other"])
  expect(await read([{ ...old, enabled: false }, other])).toEqual(["other"])
  expect(await read([{ ...old, model_type: "chat" }])).toEqual([])
  expect(await read([])).toEqual([])
})
