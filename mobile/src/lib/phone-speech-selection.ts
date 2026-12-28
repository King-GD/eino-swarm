import { speechRoute, type SpeechSnapshot } from "../../../frontend/src/lib/speech-types"

export type VoiceOwner = "gateway" | "pc" | "phone"

/** Inherit a PC preference across client IDs only for the same role model.
 * The phone's declaration will still validate the inherited parameters. */
export function scopedSpeechPreferences(configured: SpeechSnapshot, sourceID: string, gateway?: SpeechSnapshot): SpeechSnapshot {
  const preference = <K extends "input" | "output">(kind: K): SpeechSnapshot[K] => {
    const slot = configured[kind]
    const route = speechRoute(configured, kind)
    const mobile = gateway?.[kind]
    if (route?.source_id === sourceID) {
      if (!mobile?.source_id || mobile.source_id === sourceID) return slot
      if (route.gateway_origin === mobile.gateway_origin && slot.model === mobile.model) return { ...slot, source_id: mobile.source_id }
    }
    // Retain an explicit PC opt-out even when its configured source differs.
    return { ...slot, enabled: false, ready: false }
  }
  return { ...configured, input: preference("input"), output: preference("output") }
}

/** One direction may use a PC override while the other inherits the Gateway. */
export function selectPhoneSpeech(gateway: SpeechSnapshot | undefined, preferred: SpeechSnapshot | undefined, personal: boolean, connected: boolean, gatewayAllowed: (kind: "input" | "output") => boolean,
  inputMode: "auto" | "off" | VoiceOwner = "auto") {
  const base = gateway ?? preferred
  if (!base) return { snapshot: undefined, owners: {} as Partial<Record<"input" | "output", VoiceOwner>> }
  const snapshot: SpeechSnapshot = { ...base, input: { ...base.input }, output: { ...base.output }, limits: { ...base.limits } }
  const owners: Partial<Record<"input" | "output", VoiceOwner>> = {}
  for (const kind of ["input", "output"] as const) {
    const slot = preferred?.[kind]
    if (kind === "output" && !personal && slot?.user_disabled) {
      Object.assign(snapshot[kind], { enabled: false, ready: false })
      continue
    }
    const route = preferred && speechRoute(preferred, kind)
    const custom = slot?.enabled && slot.model && (personal || (route?.execution === "pc_local" &&
      (kind === "output" || preferred?.execution === "pc_local")))
    const pcGateway = slot?.enabled && (slot.ready || slot.audio !== undefined) && slot.model && connected && route?.execution === "gateway" && gatewayAllowed(kind)
    const mobile = gateway?.input
    const automatic = mobile?.enabled && mobile.ready && mobile.model
    // A matching PC hint may supply parameters. A different PC model or an
    // explicit desktop opt-out cannot displace an authorized phone default.
    const inherit = pcGateway && (kind === "output" || !automatic ||
      (slot.model === mobile.model && slot.source_id === mobile.source_id && !slot.user_disabled))
    const useCustom = custom && (kind === "output" || personal || inputMode === "pc" ||
      (!automatic && inputMode === "auto"))
    const usePreferred = Boolean(useCustom || inherit)
    const selected = usePreferred ? slot : gateway?.[kind]
    const selectedRoute = usePreferred ? route : gateway && speechRoute(gateway, kind)
    if (!selected) {
      Object.assign(snapshot[kind], { enabled: false, ready: false })
      continue
    }
    const owner: VoiceOwner = useCustom ? personal ? "phone" : "pc" : "gateway"
    if (kind === "input" && inputMode !== "auto" && inputMode !== owner) {
      Object.assign(snapshot.input, { enabled: false, ready: false })
      continue
    }
    owners[kind] = owner
    const ready = selected.ready && (owner !== "pc" || connected)
    if (kind === "input") snapshot.input = { ...selected as SpeechSnapshot["input"], ...selectedRoute, ready }
    else snapshot.output = { ...selected as SpeechSnapshot["output"], ...selectedRoute, ready }
    const limits = usePreferred ? preferred!.limits : gateway!.limits
    if (kind === "input") snapshot.limits.input_bytes = limits.input_bytes
    else { snapshot.limits.output_bytes = limits.output_bytes; snapshot.limits.chunk_chars = limits.chunk_chars }
    if (owner === "pc") snapshot.limits.staging_ttl_seconds = limits.staging_ttl_seconds
  }
  return { snapshot, owners }
}

/** Input changes must not stop an unrelated read-aloud request. */
export function playbackKey(snapshot: SpeechSnapshot | undefined, owner?: VoiceOwner): string {
  if (!snapshot) return ""
  const output = snapshot.output
  return JSON.stringify([owner, speechRoute(snapshot, "output"), output.enabled, output.ready,
    output.model, output.timeout_seconds, output.audio, output.voice, output.voice_zh, output.voice_en,
    output.speed, output.format, output.instructions, snapshot.limits.output_bytes, snapshot.limits.chunk_chars])
}
