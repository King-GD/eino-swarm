/** Pairlink data-plane preference: relay first, upgrade to direct when a
 *  punched peer UDP endpoint is reachable, and fall back if keepalive dies. */

export const PATH_RELAY = "relay"
export const PATH_DIRECT = "direct"

export type PathKind = typeof PATH_RELAY | typeof PATH_DIRECT

export type PathPlane = {
  path: PathKind
  peer: string | null
  endpoints: string[]
  local: string[]
  punched: boolean
  lastPongMs: number
}

export function blankPathPlane(local: string[] = []): PathPlane {
  return {
    path: PATH_RELAY,
    peer: null,
    endpoints: [],
    local: [...local],
    punched: false,
    lastPongMs: 0,
  }
}

/** Prefer LAN / disco endpoints that are already known before punching. */
export function rememberPeerEndpoints(plane: PathPlane, endpoints: string[]): PathPlane {
  const next = uniqueEndpoints([...plane.endpoints, ...endpoints])
  if (sameList(plane.endpoints, next)) return plane
  return { ...plane, endpoints: next }
}

export function rememberLocalEndpoints(plane: PathPlane, endpoints: string[]): PathPlane {
  const next = uniqueEndpoints([...plane.local, ...endpoints])
  if (sameList(plane.local, next)) return plane
  return { ...plane, local: next }
}

/** A successful punch pong from an allowed endpoint upgrades to direct. */
export function acceptPunchPong(
  plane: PathPlane,
  from: string,
  nowMs: number,
): PathPlane | null {
  if (!endpointAllowed(plane.endpoints, from)) return null
  return {
    ...plane,
    peer: from,
    punched: true,
    lastPongMs: nowMs,
    path: PATH_DIRECT,
  }
}

/** A punch ping from an allowed endpoint is answered; it does not upgrade alone. */
export function acceptPunchPing(plane: PathPlane, from: string): PathPlane | null {
  if (!endpointAllowed(plane.endpoints, from)) return null
  return { ...plane, peer: from, punched: true }
}

/** Keepalive expiry returns to relay without forgetting peer endpoints. */
export function expireDirect(plane: PathPlane, nowMs: number, staleAfterMs: number): PathPlane {
  if (plane.path !== PATH_DIRECT) return plane
  if (plane.lastPongMs > 0 && nowMs - plane.lastPongMs <= staleAfterMs) return plane
  return { ...plane, path: PATH_RELAY, peer: null }
}

/** Direct sends only when a punched peer address is still preferred. */
export function preferredSendPeer(plane: PathPlane): string | null {
  if (plane.path !== PATH_DIRECT || !plane.peer) return null
  if (!endpointAllowed(plane.endpoints, plane.peer)) return null
  return plane.peer
}

export function punchTargets(plane: PathPlane): string[] {
  if (plane.peer) return [plane.peer]
  return plane.endpoints
}

export function endpointAllowed(endpoints: string[], candidate: string): boolean {
  const key = normalizeEndpoint(candidate)
  if (!key) return false
  return endpoints.some((ep) => normalizeEndpoint(ep) === key)
}

export function normalizeEndpoint(raw: string): string {
  const text = raw.trim()
  if (!text) return ""
  try {
    // IPv6 needs brackets; URL parsing keeps host/port identity stable.
    const withScheme = text.includes("://") ? text : `udp://${text}`
    const url = new URL(withScheme)
    if (!url.hostname || !url.port) return ""
    const host = url.hostname.replace(/^\[|\]$/g, "").toLowerCase()
    return `${host}:${url.port}`
  } catch {
    return ""
  }
}

function uniqueEndpoints(list: string[]): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const raw of list) {
    const key = normalizeEndpoint(raw)
    if (!key || seen.has(key)) continue
    seen.add(key)
    out.push(key)
  }
  return out
}

function sameList(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false
  return a.every((v, i) => v === b[i])
}
