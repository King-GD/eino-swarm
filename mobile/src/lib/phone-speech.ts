import { App } from "@capacitor/app"
import { Capacitor } from "@capacitor/core"
import { inputPreference, pruneInputPreferences, writeInputPreference } from "./phone-input-preferences"
import { GATEWAY_AUDIO_PREFERENCES_EVENT } from "./gateway-audio-parameters"
import { scopedSpeechPreferences, selectPhoneSpeech, playbackKey, type VoiceOwner } from "./phone-speech-selection"
import { authoritativeGatewayAudio, currentGatewayVoice, gatewayCapabilityAllows, gatewayCatalogSourceID, GATEWAY_CAPABILITIES_EVENT } from "./gateway-capabilities"
import { useEffect, useMemo, useSyncExternalStore } from "react"
import type { ModelPolicy } from "../../../frontend/src/lib/model-policy"
import { speechRoute, type SpeechLanguage, type SpeechSnapshot } from "../../../frontend/src/lib/speech-types"
import { speechPlayback } from "../../../frontend/src/lib/speech-media"
import { transcriptionText } from "../../../frontend/src/lib/speech-text"
import type { SpeechAudio } from "../../../frontend/src/lib/speech-stream"
import { GATEWAY_ACCOUNT_EVENT, loadGatewaySession, type GatewaySession } from "./gateway-account"
import { gatewayAuthorityCurrent, sameGatewayAuthority, GATEWAY_REFUSAL_EVENT } from "./gateway-authority"
import type { RemoteLink } from "./link"
import { OpSpeechConfig } from "./rpc"
import { forgetSpeechCache, loadSpeechCache, pruneSpeechCaches, saveSpeechCache, speechBinding, type SyncedSpeech } from "./speech-cache"
import { gatewaySpeechCall, localSpeechCall, retainSpeechStream, SpeechCallError } from "./speech-transport"
import type { SavedLink } from "./store"
import { LOCAL_SPEECH_EVENT, localPhoneSpeechCall, localSpeechSnapshot } from "./local-speech"

export type PhoneSpeechState = {
  epoch: number
  snapshot?: SpeechSnapshot
  syncedAt?: number
  host?: string
  connected: boolean
  inputReady: boolean
  outputReady: boolean
  standalone?: boolean
}
let state: PhoneSpeechState = { epoch: 0, connected: false, inputReady: false, outputReady: false }
let source: { pc: SavedLink; link: RemoteLink | null; cached?: SyncedSpeech; policy?: ModelPolicy } | undefined
let standalone = false
const listeners = new Set<() => void>()
const requests = new Set<AbortController>()
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }
const snapshot = () => state

const inputRequests = new Set<AbortController>()
let inputGeneration = 0

function cancelInput() {
  inputGeneration++
  for (const request of inputRequests) request.abort()
  window.dispatchEvent(new Event("zwai.phone.speech.cancel"))
}

export function cancelPhoneSpeech(): void {
  cancelInput()
  cancelOutput()
}

function cancelOutput() {
  for (const request of requests) request.abort()
  speechPlayback.stop()
}

let owners: Partial<Record<"input" | "output", VoiceOwner>> = {}
let executionKey = ""
let pcOwner: RemoteLink | null | undefined
let gatewayOwner = ""

/** Gateway publishes separate Desktop and Mobile IDs for the same catalog. */
function pairedGatewayVoiceCatalog(session: GatewaySession, desktopID: string): "preset" | "gateway" | undefined {
  if (standalone || !source) return
  const { pc, policy } = source
  if (pc.gatewayOrigin !== session.origin || pc.gatewayOwnerID !== session.user.id ||
      pc.gatewayMobileID !== session.device.id || !policy?.account_sources?.[desktopID]) return
  // Managed PC mode exposes one primary preset. LOCAL identifies its signed-in
  // catalogs independently of their labels, default models and edit grants.
  const group = policy.functional_catalogs?.find(row => row.provider_id === desktopID)?.catalog_group
  if (group === "original") return "gateway"
  if (group === "third_party" || policy.mode === "gateway") return "preset"
}

function voiceSelection(sourceID?: string, forceInput?: VoiceOwner) {
  const scoped = sourceID?.startsWith("gateway:") ? sourceID : undefined
  const session = loadGatewaySession()
  const authorized = Boolean(session && gatewayAuthorityCurrent(session))
  const connected = Boolean(source?.link?.alive())
  const pairedAccountMatches = !source || !session || (
    (!source.pc.gatewayOrigin || source.pc.gatewayOrigin === session.origin) &&
    (!source.pc.gatewayOwnerID || source.pc.gatewayOwnerID === session.user.id) &&
    (!source.pc.gatewayMobileID || source.pc.gatewayMobileID === session.device.id)
  )
  const configured = standalone ? localSpeechSnapshot() : source?.cached?.snapshot
  const pairedCatalog = session && authorized && scoped ? pairedGatewayVoiceCatalog(session, scoped) : undefined
  const mobileScope = pairedCatalog && session ? gatewayCatalogSourceID(session, pairedCatalog) : scoped
  const gateway = session && authorized && pairedAccountMatches && (!scoped || mobileScope)
    ? currentGatewayVoice(session, mobileScope) : undefined
  const preferred = scoped && configured ? scopedSpeechPreferences(configured, scoped, gateway) : configured
  const gatewayAllowed = (kind: "input" | "output") => {
    const route = preferred && speechRoute(preferred, kind)
    return Boolean(route?.execution === "gateway" && session && authorized && route.gateway_origin === session.origin &&
      (!scoped || route.source_id === mobileScope) &&
      gatewayCapabilityAllows(session, route.source_id, kind === "input" ? "transcription" : "speech") &&
      pairedAccountMatches)
  }
  const computer = standalone ? undefined : source?.pc
  const preference = inputPreference(computer, session)
  const mode = !preference.enabled || (scoped && !pairedAccountMatches) ? "off"
    : forceInput ?? (preference.manual ? "pc" : "auto")
  // A PC transcriber is independent of a conversation's Gateway catalog.
  // Only the PC's own audio RPC can use it. Never borrow another catalog.
  const localPC = computer && configured?.execution === "pc_local" && speechRoute(configured, "input")?.execution === "pc_local"
  const settings = localPC && preferred ? { ...preferred, input: configured.input } : preferred
  const chosen = selectPhoneSpeech(gateway, settings, standalone && !scoped, connected, gatewayAllowed, mode)
  const speech = session && chosen.snapshot ? authoritativeGatewayAudio(session,chosen.snapshot) ?? chosen.snapshot : chosen.snapshot
  return { speech, owners: chosen.owners, session, connected, pairedCatalog, preference,
    computer: computer?.label || computer?.fingerprint, pcAvailable: Boolean(localPC && connected && configured.input.enabled && configured.input.ready && configured.input.model) }
}

function publish(forceCancel: boolean) {
  const selection = voiceSelection()
  const { speech, session, connected } = selection
  owners = selection.owners
  const key = playbackKey(speech, owners.output)
  const usesPC = Object.values(owners).includes("pc")
  const usesGateway = owners.output === "gateway"
  const nextPC = owners.output === "pc" ? source?.link : undefined
  const nextGateway = usesGateway && session ? JSON.stringify([session.origin, session.token, session.user.id, session.device.id]) : ""
  const changed = forceCancel || executionKey !== key || pcOwner !== nextPC || gatewayOwner !== nextGateway
  executionKey = key; pcOwner = nextPC; gatewayOwner = nextGateway
  if (forceCancel) cancelInput()
  if (changed) cancelOutput()
  state = { epoch: state.epoch + (changed ? 1 : 0), snapshot: speech,
    syncedAt: usesPC ? source?.cached?.syncedAt : undefined, host: usesPC ? source?.pc.label || source?.pc.fingerprint : undefined,
    connected, standalone, inputReady: Boolean(speech?.input.enabled && speech.input.ready), outputReady: Boolean(speech?.output.enabled && speech.output.ready) }
  for (const listener of listeners) listener()
}

/** Personal PC overrides require that PC. Gateway defaults use only this
 * phone's own account capability and remain independent of PC voice setup. */
export function setPhoneSpeechSource(pc: SavedLink | undefined, link: RemoteLink | null): void {
  if (pc && source && speechBinding(pc) === speechBinding(source.pc)) {
    // A PC disconnect retires its overrides; Gateway defaults own no PC socket.
    if (link && link !== source.link) source.policy = undefined
    source.pc = pc
    source.link = link
    publish(false)
    return
  }
  source = pc ? { pc, link, cached: loadSpeechCache(pc) } : undefined
  publish(true)
}

export function acceptPhoneSpeechConfig(pc: SavedLink, raw: unknown): boolean {
  if (!source || speechBinding(source.pc) !== speechBinding(pc)) return false
  const cached = saveSpeechCache(pc, raw)
  if (!cached) {
    forgetSpeechCache(pc)
    source.cached = undefined
    publish(false)
    return false
  }
  source.cached = cached
  publish(false)
  return true
}

export function usePhoneSpeechSync(link: RemoteLink | null, pc: SavedLink | undefined, hosts: SavedLink[], local = false, providers?: unknown, policy?: ModelPolicy): void {
  // WKWebView may remain visible to the DOM after Home. Use didEnterBackground
  // on iOS and Activity.onStop on Android so a microphone prompt alone does
  // not discard the recording. Keep this listener across PC reconnects.
  useEffect(() => {
    let mounted = true
    const background = () => { if (mounted) cancelPhoneSpeech() }
    window.addEventListener("pagehide", background)
    const listener = !Capacitor.isNativePlatform() ? undefined
      : Capacitor.getPlatform() === "ios" ? App.addListener("pause", background)
      : App.addListener("appStateChange", ({ isActive }) => { if (!isActive) background() })
    return () => {
      mounted = false
      window.removeEventListener("pagehide", background)
      void listener?.then(handle => handle.remove()).catch(() => undefined)
    }
  }, [])
  const binding = pc ? speechBinding(pc) : ""
  // Phone model catalogs refresh independently of the selected PC. Only a
  // standalone phone binding may retire voice when those providers change.
  const localRevision=local ? JSON.stringify(providers) : ""
  useEffect(()=>{
    standalone=local;publish(true)
    const refresh=()=>publish(true)
    window.addEventListener(LOCAL_SPEECH_EVENT,refresh)
    return ()=>{standalone=false;window.removeEventListener(LOCAL_SPEECH_EVENT,refresh);publish(true)}
  },[local,localRevision])
  useEffect(() => { pruneSpeechCaches(hosts); pruneInputPreferences(hosts) }, [hosts])
  // Retire the authority on PC/grant changes or unmount. The link effect below
  // also cancels owned audio requests when the selected transport changes.
  useEffect(() => () => {
    if (source && speechBinding(source.pc) === binding) { source = undefined; publish(true) }
  }, [binding])
  useEffect(() => {
    setPhoneSpeechSource(pc, link)
    let alive = true
    let busy = false
    const refresh = async () => {
      if (!pc || !link?.alive() || busy || document.hidden) { publish(false); return }
      busy = true
      try {
        const response = await link.rpc({ op: OpSpeechConfig }, { dropOnTimeout: false, timeoutMs: 15000 })
        if (!alive || !source || speechBinding(source.pc) !== binding || source.link !== link) return
        if (response.ok && response.speech) acceptPhoneSpeechConfig(pc, response.speech)
        else if (response.ok || response.code === "unknown_op" || response.code === "audio_config_limit") {
          // A live old host cannot authorize cached features it no longer declares.
          source.cached = undefined
          forgetSpeechCache(pc)
          publish(false)
        }
      } catch { if (alive) publish(false) }
      finally { busy = false }
    }
    let authority = loadGatewaySession()
    let authorityAllowed = Boolean(authority && gatewayAuthorityCurrent(authority))
    const authorityChanged = () => {
      const next = loadGatewaySession()
      const nextAllowed = Boolean(next && gatewayAuthorityCurrent(next))
      // Health refreshes also publish account events. A new avatar or renewed
      // expiry is not a new credential and must not interrupt dictation.
      const changed = Boolean(authority) !== Boolean(next) ||
        Boolean(authority && next && !sameGatewayAuthority(authority, next)) || authorityAllowed !== nextAllowed
      authority = next
      authorityAllowed = nextAllowed
      publish(changed)
    }
    const authorityRefused = () => publish(false)
    const revoked = () => publish(true)
    const visibility = () => { if (document.hidden) cancelPhoneSpeech(); else void refresh() }
    const timer = setInterval(() => { void refresh() }, 15000)
    window.addEventListener("focus", refresh)
    document.addEventListener("visibilitychange", visibility)
    window.addEventListener(GATEWAY_ACCOUNT_EVENT, authorityChanged)
    window.addEventListener(GATEWAY_REFUSAL_EVENT, revoked)
    window.addEventListener(GATEWAY_CAPABILITIES_EVENT, authorityRefused)
    window.addEventListener(GATEWAY_AUDIO_PREFERENCES_EVENT, authorityRefused)
    void refresh()
    return () => {
      alive = false; clearInterval(timer)
      window.removeEventListener("focus", refresh)
      document.removeEventListener("visibilitychange", visibility)
      window.removeEventListener(GATEWAY_ACCOUNT_EVENT, authorityChanged)
      window.removeEventListener(GATEWAY_REFUSAL_EVENT, revoked)
      window.removeEventListener(GATEWAY_CAPABILITIES_EVENT, authorityRefused)
      window.removeEventListener(GATEWAY_AUDIO_PREFERENCES_EVENT, authorityRefused)
    }
    // The complete binding captures every pairing authority field. Host labels
    // are presentation only, and the cached snapshot owns its own timestamp.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [link, binding])
  useEffect(() => {
    if (!link || !source || source.link !== link || speechBinding(source.pc) !== binding) return
    source.policy = policy
    publish(false)
  }, [link, binding, policy])
}

export function usePhoneSpeech(sourceID?: string): PhoneSpeechState {
  const current = useSyncExternalStore(subscribe, snapshot, snapshot)
  if (!sourceID?.startsWith("gateway:")) return current
  const { speech } = voiceSelection(sourceID)
  return { ...current, snapshot: speech,
    inputReady: Boolean(speech?.input.enabled && speech.input.ready),
    outputReady: Boolean(speech?.output.enabled && speech.output.ready) }
}

export async function synthesizePhoneSpeech(input: string, signal: AbortSignal, sourceID?: string, language?: SpeechLanguage): Promise<SpeechAudio> {
  const operation = "speak"
  const target = source
  const scoped = sourceID?.startsWith("gateway:") ? voiceSelection(sourceID) : undefined
  const speech = scoped ? scoped.speech : state.snapshot
  const kind = "output"
  const owner = (scoped?.owners ?? owners)[kind]
  const epoch = state.epoch
  if (!speech || !owner || !speech[kind].enabled || !speech[kind].ready) throw new SpeechCallError("unavailable")
  const scopedKey = scoped && playbackKey(speech, scoped.owners.output)
  let checkedState = state
  const controller = new AbortController()
  const abort = () => controller.abort()
  requests.add(controller)
  if (signal.aborted) abort(); else signal.addEventListener("abort", abort, { once: true })
  let retained = false
  const release = () => { signal.removeEventListener("abort", abort); requests.delete(controller); abort() }
  const check = () => {
    if (controller.signal.aborted || state.epoch !== epoch || (owner === "pc" && (source?.link !== target?.link || !target?.link?.alive()))) throw new DOMException("Aborted", "AbortError")
    if (scoped && checkedState !== state) {
      const latest = voiceSelection(sourceID)
      if (playbackKey(latest.speech, latest.owners.output) !== scopedKey) throw new DOMException("Aborted", "AbortError")
      checkedState = state
    }
  }
  try {
    let result: string | SpeechAudio
    if (owner === "phone") {
      result = await localPhoneSpeechCall(operation, input, controller.signal, language)
    } else if (owner === "gateway") {
      const pairedLink = target?.link
      if (target && pairedLink?.alive() && (scoped?.pairedCatalog || typeof target.cached?.snapshot[kind].user_disabled === "boolean")) {
        const response = await pairedLink.rpc({ op: OpSpeechConfig }, { dropOnTimeout: false, timeoutMs: 5000, signal: controller.signal })
        check()
        if (source?.link !== pairedLink || !pairedLink.alive() || !response.ok || !response.speech ||
            !acceptPhoneSpeechConfig(target.pc, response.speech)) throw new SpeechCallError("unavailable")
        check()
      }
      const session = loadGatewaySession()
      if (!session) throw new SpeechCallError("unavailable")
      result = await gatewaySpeechCall(speech!, session, operation, input, controller.signal, undefined, language)
    } else {
      if (!target?.link?.alive()) throw new SpeechCallError("unavailable")
      result = await localSpeechCall(speech!, target.link, operation, input, controller.signal, language)
    }
    check()
    if (typeof result === "string") throw new SpeechCallError()
    if ("chunks" in result) {
      retained = true
      return retainSpeechStream(result, release, check, undefined, controller.signal)
    }
    return result
  } finally { if (!retained) release() }
}

export function savePhoneInput(change: { enabled: boolean } | { manual: boolean }) {
  if (!writeInputPreference(standalone ? undefined : source?.pc, loadGatewaySession(), change)) return false
  cancelInput()
  publish(false)
  return true
}

// The target belongs to one recording. A changed default may affect the next
// recording but never authorizes forwarding this one to a different service.
export type InputTarget = { owner: VoiceOwner; identity: string; generation: number }

export function inputSelection(sourceID?: string, owner?: VoiceOwner) {
  const selection = voiceSelection(sourceID, owner)
  const { speech, owners } = selection
  const input = speech?.input
  const identity = JSON.stringify([sourceID, input?.gateway_origin, input?.source_id, input?.model])
  const target: InputTarget | undefined = owners.input && input?.enabled && input.ready
    ? { owner: owners.input, identity, generation: inputGeneration } : undefined
  return { ...selection, target }
}

export function usePhoneInput(sourceID?: string) {
  const revision = useSyncExternalStore(subscribe, snapshot, snapshot)
  // Avoid reading account storage and hashing the pairing on every meter tick.
  return useMemo(() => {
    const selected = inputSelection(sourceID)
    const gateway = selected.target?.owner === "gateway" ? selected : inputSelection(sourceID, "gateway")
    return { ...selected.preference, computer: selected.computer, pcAvailable: selected.pcAvailable,
      connected: selected.connected, signedIn: Boolean(selected.session), target: selected.target,
      speech: selected.speech, gateway: gateway.target }
  }, [revision, sourceID])
}

export function currentInputTarget(target: InputTarget, sourceID?: string) {
  const current = inputSelection(sourceID, target.owner)
  if (current.target?.owner !== target.owner || current.target.identity !== target.identity || target.generation !== inputGeneration) return
  return current.speech
}

export async function transcribePhoneSpeech(blob: Blob, signal: AbortSignal, sourceID?: string,
  target = inputSelection(sourceID).target, duration = 0): Promise<string> {
  const speech = target && currentInputTarget(target, sourceID)
  if (!target || !speech) throw new SpeechCallError("unavailable")
  if (duration > speech.input.max_duration_seconds || blob.size > speech.limits.input_bytes) throw new SpeechCallError("too_large")
  const link = source?.link
  const request = new AbortController()
  const abort = () => request.abort()
  const check = () => {
    if (!currentInputTarget(target, sourceID) || (target.owner === "pc" && (source?.link !== link || !link?.alive()))) abort()
  }
  const unsubscribe = subscribe(check)
  inputRequests.add(request)
  signal.addEventListener("abort", abort, { once: true })
  try {
    if (signal.aborted) throw new DOMException("Aborted", "AbortError")
    const session = loadGatewaySession()
    let result
    if (target.owner === "phone") result = await localPhoneSpeechCall("transcribe", blob, request.signal)
    else if (target.owner === "gateway" && session) result = await gatewaySpeechCall(speech, session, "transcribe", blob, request.signal)
    else if (target.owner === "pc" && link?.alive()) result = await localSpeechCall(speech, link, "transcribe", blob, request.signal)
    else throw new SpeechCallError("unavailable")
    check()
    if (request.signal.aborted) throw new DOMException("Aborted", "AbortError")
    if (typeof result !== "string") throw new SpeechCallError("failed")
    const text = transcriptionText(result)
    if (!text.trim()) throw new SpeechCallError("empty")
    return text
  } finally {
    unsubscribe()
    inputRequests.delete(request)
    signal.removeEventListener("abort", abort)
  }
}
