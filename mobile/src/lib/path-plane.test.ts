import { describe, expect, it } from "vitest"

import {
  PATH_DIRECT,
  PATH_RELAY,
  acceptPunchPing,
  acceptPunchPong,
  blankPathPlane,
  expireDirect,
  preferredSendPeer,
  punchTargets,
  rememberLocalEndpoints,
  rememberPeerEndpoints,
} from "./path-plane"

describe("path plane prefers direct once a LAN peer punches back", () => {
  it("stays on relay until an allowed endpoint answers", () => {
    let plane = blankPathPlane(["10.0.0.2:40000"])
    plane = rememberPeerEndpoints(plane, ["10.0.0.8:9100", "127.0.0.1:9100"])
    expect(plane.path).toBe(PATH_RELAY)
    expect(preferredSendPeer(plane)).toBeNull()
    expect(punchTargets(plane)).toEqual(["10.0.0.8:9100", "127.0.0.1:9100"])

    expect(acceptPunchPong(plane, "203.0.113.9:9", 1000)).toBeNull()
    const direct = acceptPunchPong(plane, "10.0.0.8:9100", 1000)
    expect(direct?.path).toBe(PATH_DIRECT)
    expect(preferredSendPeer(direct!)).toBe("10.0.0.8:9100")
  })

  it("keeps advertising peer endpoints after a direct keepalive expires", () => {
    let plane = rememberPeerEndpoints(blankPathPlane(), ["192.168.1.20:7777"])
    plane = acceptPunchPong(plane, "192.168.1.20:7777", 1_000)!
    expect(plane.path).toBe(PATH_DIRECT)

    const relay = expireDirect(plane, 4_000, 2_000)
    expect(relay.path).toBe(PATH_RELAY)
    expect(relay.endpoints).toEqual(["192.168.1.20:7777"])
    expect(preferredSendPeer(relay)).toBeNull()
    expect(punchTargets(relay)).toEqual(["192.168.1.20:7777"])
  })

  it("accepts a punch ping only from disco/LAN candidates", () => {
    const plane = rememberPeerEndpoints(blankPathPlane(["10.0.0.2:1"]), ["10.0.0.8:9"])
    expect(acceptPunchPing(plane, "198.51.100.1:9")).toBeNull()
    const answered = acceptPunchPing(plane, "10.0.0.8:9")
    expect(answered?.punched).toBe(true)
    expect(answered?.path).toBe(PATH_RELAY)
    expect(answered?.peer).toBe("10.0.0.8:9")
  })

  it("deduplicates LAN offer endpoints with later disco", () => {
    let plane = rememberPeerEndpoints(blankPathPlane(), ["10.8.0.2:9100"])
    plane = rememberPeerEndpoints(plane, ["10.8.0.2:9100", "10.8.0.3:9100"])
    plane = rememberLocalEndpoints(plane, ["10.0.0.2:40000", "10.0.0.2:40000"])
    expect(plane.endpoints).toEqual(["10.8.0.2:9100", "10.8.0.3:9100"])
    expect(plane.local).toEqual(["10.0.0.2:40000"])
  })
})
