import { PROTOCOL_V } from "./rpc"
import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { defaultSpeechSettings, type SpeechSnapshot } from "../../../frontend/src/lib/speech-types"
import type { ModelPolicy } from "../../../frontend/src/lib/model-policy"
import { clearGatewaySession, loadGatewaySession, saveGatewaySession, type GatewayBootstrap } from "./gateway-account"
import { publishGatewayCapabilities } from "./gateway-capabilities"
import { acceptPhoneSpeechConfig, inputSelection, setPhoneSpeechSource, synthesizePhoneSpeech, transcribePhoneSpeech, usePhoneSpeech, usePhoneSpeechSync } from "./phone-speech"
import type { RemoteLink } from "./link"
import type { SavedLink } from "./store"

const pc: SavedLink = { fingerprint: "pc", hubURL: "https://gateway.test", hostPub: "host", ticket: "ticket", sessionID: "session" }
function signIn(withNative = false) {
  saveGatewaySession({ origin: "https://gateway.test", token: "agm_"+"a".repeat(64), user: { id: "owner", username: "owner", approval_status: "approved" }, device: { id: "phone", expires_at: "2099-01-01T00:00:00Z" } })
  const role = (endpoint: string) => ({ supported:true, available:true, configurable:true, endpoints:[endpoint] })
  const session = loadGatewaySession()!
  const bootstrap: GatewayBootstrap = {
    user: session.user, device: session.device, heartbeat_interval: 30, presence_ttl: 90,
    pairlink: { enabled: false, hub_url: session.origin, redeem_url: session.origin + "/pairlink/v1/pairings/redeem", websocket_url: "wss://gateway.test/pairlink/v1/ws", info_url: session.origin + "/pairlink/v1/info" },
    models: {
      source_id: "gateway:preset", source_kind: "gateway", execution: "phone", label: "Preset", api_access_enabled: true, catalog_url: session.origin + "/v1/models", api_base_url: "https://gateway.test/v1",
      defaults: { transcription: "recognition-model", speech: "spoken-model" },
    },
    capabilities: {
      version: 1, model_roles_version: 3,
      sources: {
        preset: {
          authorized: true, available: true, configurable: true,
          capabilities: { transcription: role("audio_transcriptions"), speech: role("audio_speech") },
        },
      },
    },
  }
  if (withNative) {
    bootstrap.gateway_models = {
      ...bootstrap.models,
      source_id: "gateway:native",
      api_base_url: session.origin + "/client/models/v1/gateway",
      catalog_url: session.origin + "/client/models/v1/gateway/models",
      defaults: { speech: "direct-voice" },
    }
    bootstrap.capabilities!.sources.gateway = {
      authorized: true, available: true, configurable: true,
      capabilities: { speech: role("audio_speech") },
    }
  }
  publishGatewayCapabilities(session, bootstrap)
  return { session, bootstrap }
}
function unconfigured(): SpeechSnapshot {
  const settings = defaultSpeechSettings()
  return { execution:"pc_local", input:{...settings.input, ready:false, label:""}, output:{...settings.output, ready:false, label:""}, limits:settings.limits }
}
afterEach(() => { act(() => { clearGatewaySession(); setPhoneSpeechSource(undefined,null) }); vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers() })

it.each([
  { name: "preset", group: "third_party", phoneID: "gateway:preset", path: "/v1", asr: "recognition-model", tts: "spoken-model" },
  { name: "original", group: "original", phoneID: "gateway:native", path: "/client/models/v1/gateway", asr: "direct-recognition", tts: "direct-voice" },
  { name: "managed preset", group: undefined, phoneID: "gateway:preset", path: "/v1", asr: "recognition-model", tts: "spoken-model" },
])("uses the Mobile grant for a paired $name source with a different desktop ID", async ({ group, phoneID, path, asr, tts }) => {
  const { session, bootstrap } = signIn(true)
  bootstrap.gateway_models!.defaults!.transcription = "direct-recognition"
  bootstrap.capabilities!.sources.gateway!.capabilities.transcription = { supported: true, available: true, configurable: true, endpoints: ["audio_transcriptions"] }
  publishGatewayCapabilities(session, bootstrap)
  const paired = { ...pc, gatewayOrigin: session.origin, gatewayOwnerID: session.user.id, gatewayMobileID: session.device.id }
  const desktopID = "gateway:desktop-source"
  const policy: ModelPolicy = {
    mode: group ? "local" : "gateway", scope: group ? "local" : desktopID, configurable: Boolean(group), ready: true,
    account_sources: { [desktopID]: bootstrap.capabilities!.sources[group === "original" ? "gateway" : "preset"] },
    functional_catalogs: [{ provider_id: desktopID, catalog_group: group }],
  }
  const route = { execution: "gateway" as const, gateway_origin: session.origin, source_id: desktopID }
  const defaults = unconfigured()
  let config: SpeechSnapshot = {
    ...defaults,
    input: { ...defaults.input, ...route, enabled: true, ready: true, model: asr, max_duration_seconds: 44, user_disabled: false },
    output: { ...defaults.output, ...route, enabled: true, ready: true, model: tts, user_disabled: false },
  }
  const rpc = vi.fn<RemoteLink["rpc"]>(async request => ({ v: PROTOCOL_V, id: request.id ?? "speech", ok: true, speech: config }))
  const link = { alive: () => true, rpc } as unknown as RemoteLink
  const view = renderHook(({ host, modelPolicy }) => {
    usePhoneSpeechSync(link, host, [host], false, undefined, modelPolicy)
    return usePhoneSpeech(desktopID)
  }, { initialProps: { host: paired, modelPolicy: policy } })
  await waitFor(() => expect(view.result.current).toMatchObject({
    inputReady: true, outputReady: true,
    snapshot: { input: { source_id: phoneID, max_duration_seconds: 44 }, output: { source_id: phoneID } },
  }))

  const fetcher = vi.fn<typeof fetch>(async url => String(url).endsWith("/transcriptions")
    ? Response.json({ text: "recognized" })
    : new Response(new Uint8Array([1, 2]), { headers: { "Content-Type": "audio/wav" } }))
  vi.stubGlobal("fetch", fetcher)
  const signal = new AbortController().signal
  const recording = new Blob(["recording"], { type: "audio/wav" })
  await act(async () => {
    await expect(transcribePhoneSpeech(recording, signal, desktopID)).resolves.toBe("recognized")
    await expect(synthesizePhoneSpeech("Reply", signal, desktopID)).resolves.toBeInstanceOf(Blob)
  })
  expect(fetcher.mock.calls.map(([url]) => url)).toEqual([
    session.origin + path + "/audio/transcriptions", session.origin + path + "/audio/speech",
  ])
  expect((fetcher.mock.calls[0][1]?.body as FormData).get("model")).toBe(asr)
  expect(new Headers(fetcher.mock.calls[0][1]?.headers).get("Authorization")).toBe("Bearer " + session.token)
  expect(JSON.parse(String(fetcher.mock.calls[1][1]?.body)).model).toBe(tts)
  expect(rpc.mock.calls.every(([request]) => request.op === "speech_config")).toBe(true)

  act(() => acceptPhoneSpeechConfig(paired, { ...config, input: { ...config.input, model: "desktop-only", language: "en" } }))
  expect(view.result.current.snapshot?.input).toMatchObject({ source_id: phoneID, model: asr, language: "" })
  act(() => {
    config = { ...config, input: { ...config.input, user_disabled: true } }
    acceptPhoneSpeechConfig(paired, config)
  })
  expect(view.result.current).toMatchObject({ inputReady: true, outputReady: true })
  const before = rpc.mock.calls.length
  await expect(transcribePhoneSpeech(recording, signal, desktopID)).resolves.toBe("recognized")
  expect(rpc.mock.calls).toHaveLength(before)
  act(() => {
    config = { ...config, input: { ...config.input, user_disabled: false } }
    acceptPhoneSpeechConfig(paired, config)
    const kind = group === "original" ? "gateway" : "preset"
    const capability = bootstrap.capabilities!.sources[kind]!
    publishGatewayCapabilities(session, {
      ...bootstrap,
      capabilities: { ...bootstrap.capabilities!, sources: { ...bootstrap.capabilities!.sources, [kind]: {
        ...capability, capabilities: { ...capability.capabilities, transcription: { ...capability.capabilities.transcription!, available: false } },
      } } },
    })
  })
  expect(view.result.current).toMatchObject({ inputReady: false, outputReady: true })
  view.rerender({ host: { ...paired, gatewayOwnerID: "other-account" }, modelPolicy: policy })
  expect(view.result.current).toMatchObject({ inputReady: false, outputReady: false })
  if (group === "original") {
    view.rerender({ host: paired, modelPolicy: policy })
    act(() => publishGatewayCapabilities(session, {
      ...bootstrap, gateway_models: undefined, models: { ...bootstrap.models, source_id: desktopID },
    }))
    expect(view.result.current).toMatchObject({ inputReady: false, outputReady: false })
  }
  expect(fetcher).toHaveBeenCalledTimes(3)
})

it("uses the paired conversation's exact source for speech and never fills a missing role from the other source", async () => {
  signIn(true)
  setPhoneSpeechSource(pc, null)
  const view = renderHook(({ sourceId }) => usePhoneSpeech(sourceId), { initialProps: { sourceId: "gateway:preset" } })
  const calls: { url: string; model: string }[] = []
  vi.stubGlobal("fetch", vi.fn<typeof fetch>(async (url, init) => {
    const path = String(url)
    calls.push({ url: path, model: JSON.parse(String(init?.body)).model })
    if (path.endsWith("/gateway/audio/speech")) {
      return new Response(new Uint8Array([1, 2]), { headers: { "Content-Type": "audio/pcm;rate=24000;channels=1" } })
    }
    return Response.json({ error: { code: "insufficient_balance" } }, { status: 402 })
  }))
  const signal = new AbortController().signal
  expect(view.result.current).toMatchObject({ inputReady: true, outputReady: true })
  await expect(synthesizePhoneSpeech("Reply", signal, "gateway:preset")).rejects.toMatchObject({ httpStatus: 402 })
  view.rerender({ sourceId: "gateway:native" })
  expect(view.result.current).toMatchObject({ inputReady: false, outputReady: true })
  await expect(transcribePhoneSpeech(new Blob(["recording"], { type: "audio/wav" }), signal, "gateway:native")).rejects.toMatchObject({ code: "unavailable" })
  const audio = await synthesizePhoneSpeech("Reply", signal, "gateway:native")
  if (!(audio instanceof Blob)) audio.cancel()
  expect(calls).toEqual([
    { url: "https://gateway.test/v1/audio/speech", model: "spoken-model" },
    { url: "https://gateway.test/client/models/v1/gateway/audio/speech", model: "direct-voice" },
  ])
})

it("exposes complete Gateway recognition and playback when the PC has no voice configuration", async () => {
  signIn()
  const rpc = vi.fn<RemoteLink["rpc"]>(async () => { throw new Error("Voice inference cannot go through the PC") })
  setPhoneSpeechSource(pc, { alive:()=>true, rpc } as unknown as RemoteLink)
  acceptPhoneSpeechConfig(pc, unconfigured())
  const view = renderHook(() => usePhoneSpeech())
  expect(view.result.current).toMatchObject({ inputReady:true, outputReady:true })
  const requests: {url:string; body:unknown}[] = []
  vi.stubGlobal("fetch", vi.fn<typeof fetch>(async (url, init) => {
    requests.push({url:String(url),body:init?.body})
    return String(url).endsWith("transcriptions") ? new Response(JSON.stringify({text:"recognized words"}),{headers:{"Content-Type":"application/json"}}) : new Response(new Uint8Array([1,2]),{headers:{"Content-Type":"audio/pcm;rate=24000;channels=1"}})
  }))
  expect(await transcribePhoneSpeech(new Blob(["recording"],{type:"audio/wav"}),new AbortController().signal)).toBe("recognized words")
  expect((requests[0].body as FormData).get("model")).toBe("recognition-model")
  const audio = await synthesizePhoneSpeech("The complete reply.",new AbortController().signal)
  expect(audio).not.toBeInstanceOf(Blob)
  if (!(audio instanceof Blob)) audio.cancel()
  expect(JSON.parse(String(requests[1].body))).toMatchObject({model:"spoken-model",input:"The complete reply.",response_format:"pcm",stream_format:"sse"})
  expect(requests.map(r=>r.url)).toEqual(["https://gateway.test/v1/audio/transcriptions","https://gateway.test/v1/audio/speech"])
  expect(rpc).not.toHaveBeenCalled()
  act(() => setPhoneSpeechSource(pc,null))
  expect(view.result.current).toMatchObject({inputReady:true,outputReady:true,connected:false})
  view.unmount()
})

it("does not interrupt independent Gateway dictation when optional PC metadata refreshes or disconnects", async () => {
  signIn()
  const rpc = vi.fn<RemoteLink["rpc"]>(async req => ({v:PROTOCOL_V,id:req.id??"config",ok:true,speech:unconfigured()}))
  const link = {alive:()=>true,rpc} as unknown as RemoteLink
  const view = renderHook(() => { usePhoneSpeechSync(link,pc,[pc]); return usePhoneSpeech() })
  await waitFor(() => expect(view.result.current.inputReady).toBe(true))
  let complete!: (response: Response)=>void
  let signal!: AbortSignal
  vi.stubGlobal("fetch", vi.fn<typeof fetch>(async (_url, init) => { signal=init!.signal as AbortSignal; return await new Promise<Response>(resolve=>{complete=resolve}) }))
  const work = transcribePhoneSpeech(new Blob(["recording"],{type:"audio/wav"}),new AbortController().signal)
  const epoch = view.result.current.epoch
  act(() => { for(let i=0;i<4;i++) acceptPhoneSpeechConfig(pc,unconfigured()); setPhoneSpeechSource(pc,null) })
  expect(view.result.current.epoch).toBe(epoch)
  expect(signal.aborted).toBe(false)
  complete(new Response(JSON.stringify({text:"complete"}),{headers:{"Content-Type":"application/json"}}))
  expect(await work).toBe("complete")
  view.unmount()
})

it.each(["disabled", "personal", "blocked"])("dictates via the phone without consulting a %s PC input", async mode => {
  signIn()
  const config = unconfigured()
  config.input = { ...config.input, enabled: mode !== "disabled", user_disabled: mode === "disabled",
    ready: mode !== "disabled", model: "pc-asr", execution: mode === "personal" ? "pc_local" : "gateway",
    gateway_origin: mode === "personal" ? undefined : "https://gateway.test", source_id: "gateway:preset" }
  const rpc = vi.fn<RemoteLink["rpc"]>(async () => { throw new Error("PC unavailable") })
  setPhoneSpeechSource(pc, { alive: () => true, rpc } as unknown as RemoteLink)
  expect(acceptPhoneSpeechConfig(pc, config)).toBe(true)
  const fetcher = vi.fn<typeof fetch>(async () => Response.json({ text: "recognized" }))
  vi.stubGlobal("fetch", fetcher)
  const recording = new Blob(["recording"], { type: "audio/wav" })
  await expect(transcribePhoneSpeech(recording, new AbortController().signal)).resolves.toBe("recognized")
  expect(rpc).not.toHaveBeenCalled()
  expect(fetcher).toHaveBeenCalledOnce()
  expect((fetcher.mock.calls[0][1]?.body as FormData).get("model")).toBe("recognition-model")
})

it("does not forward failed or refused Gateway dictation to an available computer", async () => {
  signIn()
  const config = unconfigured()
  config.input = { ...config.input, enabled: true, ready: true, model: "computer" }
  const rpc = vi.fn<RemoteLink["rpc"]>()
  setPhoneSpeechSource(pc, { alive: () => true, rpc } as unknown as RemoteLink)
  acceptPhoneSpeechConfig(pc, config)
  const fetcher = vi.fn<typeof fetch>(async () => new Response("payment required", { status: 402 }))
  vi.stubGlobal("fetch", fetcher)
  const signal = new AbortController().signal
  const blob = new Blob(["recording"], { type: "audio/wav" })
  await expect(transcribePhoneSpeech(blob, signal)).rejects.toMatchObject({ httpStatus: 402 })
  expect(fetcher).toHaveBeenCalledOnce()
  expect(rpc).not.toHaveBeenCalled()
})

it("keeps authorized phone input independent of read-aloud and personal PC changes during upload", async () => {
  signIn()
  const rpc = vi.fn<RemoteLink["rpc"]>()
  setPhoneSpeechSource(pc, { alive: () => true, rpc } as unknown as RemoteLink)
  const config = unconfigured()
  config.output = { ...config.output, enabled: true, ready: true, model: "read" }
  acceptPhoneSpeechConfig(pc, config)
  let release!: (value: Response) => void
  let signal!: AbortSignal
  vi.stubGlobal("fetch", vi.fn<typeof fetch>(async (_url, init) => {
    signal = init!.signal!
    return new Promise<Response>(resolve => { release = resolve })
  }))
  const result = transcribePhoneSpeech(new Blob(["recording"], { type: "audio/wav" }), new AbortController().signal)
  acceptPhoneSpeechConfig(pc, { ...config, input: { ...config.input, enabled: true, ready: true, model: "local" },
    output: { ...config.output, user_disabled: true, enabled: false } })
  setPhoneSpeechSource(pc, null)
  expect(signal.aborted).toBe(false)
  release(Response.json({ text: "dictated" }))
  await expect(result).resolves.toBe("dictated")
  expect(rpc).not.toHaveBeenCalled()
})

it("rejects a recording outside the newly confirmed Gateway limits before upload", async () => {
  signIn()
  const fetcher = vi.fn<typeof fetch>()
  vi.stubGlobal("fetch", fetcher)
  const { target, speech } = inputSelection(undefined, "gateway")
  expect(target?.owner).toBe("gateway")
  const signal = new AbortController().signal
  const blob = new Blob(["audio"], { type: "audio/wav" })
  await expect(transcribePhoneSpeech(blob, signal, undefined, target, speech!.input.max_duration_seconds + 1))
    .rejects.toMatchObject({ code: "too_large" })
  const large = Object.defineProperty(blob, "size", { value: speech!.limits.input_bytes + 1 })
  await expect(transcribePhoneSpeech(large, signal, undefined, target)).rejects.toMatchObject({ code: "too_large" })
  expect(fetcher).not.toHaveBeenCalled()
})
