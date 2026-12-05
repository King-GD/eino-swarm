import { afterEach, describe, expect, it, vi } from "vitest"

import { TYPE_DISCO, TYPE_PUNCH_PING, TYPE_PUNCH_PONG, marshalFrame } from "./frame"
import { finish, generateIdentity, initiate, respond } from "./crypto"
import { PATH_DIRECT, PATH_RELAY } from "./path-plane"
import { PunchController } from "./punch"

function sessionPair() {
  const device = generateIdentity()
  const host = generateIdentity()
  const { hs, msg } = initiate(device, host.pub)
  const { sess: hostSess, msg: reply } = respond(host, device.pub, msg)
  const deviceSess = finish(hs, reply)
  return {
    hostPub: host.pub,
    device,
    deviceSess,
    hostSess,
    sessionID: new Uint8Array(16),
  }
}

describe("punch controller prefers LAN direct when reachable", () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it("upgrades to direct after an allowed peer pong and sends data there", async () => {
    const { hostPub, device, deviceSess, hostSess, sessionID } = sessionPair()
    const relay: { type: number }[] = []
    const udpSent: { to: string; bytes: Uint8Array }[] = []
    const paths: string[] = []
    let now = 1_000
    const punch = new PunchController(
      hostPub,
      device.pub,
      sessionID,
      {
        sendRelay: (fr) => relay.push(fr),
        onPath: (path) => paths.push(path),
        now: () => now,
      },
      ["10.0.0.8:9100"],
    )
    punch.attachSession(deviceSess)
    punch.attachUdp({
      endpoints: ["10.0.0.2:40000"],
      send: async (to, bytes) => {
        udpSent.push({ to, bytes })
      },
      close: async () => undefined,
    })
    punch.start()
    expect(relay.some((fr) => fr.type === TYPE_DISCO)).toBe(true)

    const discoPlain = hostSess.seal(
      new TextEncoder().encode(JSON.stringify({ endpoints: ["10.0.0.8:9100"], call_me: true })),
    )
    punch.handleRelayFrame({
      type: TYPE_DISCO,
      dst: device.pub,
      src: hostPub,
      sessionID,
      payload: discoPlain,
    })
    expect(udpSent.some((row) => row.to === "10.0.0.8:9100")).toBe(true)

    punch.handleUdp(
      "10.0.0.8:9100",
      marshalFrame({
        type: TYPE_PUNCH_PONG,
        dst: device.pub,
        src: hostPub,
        sessionID,
        payload: new Uint8Array(0),
      }),
    )
    expect(paths.at(-1)).toBe(PATH_DIRECT)
    expect(punch.plane.path).toBe(PATH_DIRECT)

    const payload = new Uint8Array([1, 2, 3])
    await expect(punch.sendSealedData(payload)).resolves.toBe("direct")
    expect(udpSent.at(-1)).toEqual({ to: "10.0.0.8:9100", bytes: payload })

    now = 5_000
    punch["tick"](now)
    expect(punch.plane.path).toBe(PATH_RELAY)
    punch.stop()
  })

  it("ignores punch traffic from endpoints outside the disco set", () => {
    const { hostPub, device, deviceSess, sessionID } = sessionPair()
    const punch = new PunchController(
      hostPub,
      device.pub,
      sessionID,
      { sendRelay: () => undefined },
      ["10.0.0.8:9100"],
    )
    punch.attachSession(deviceSess)
    punch.attachUdp({
      endpoints: ["10.0.0.2:1"],
      send: async () => undefined,
      close: async () => undefined,
    })
    punch.handleUdp(
      "198.51.100.9:9",
      marshalFrame({
        type: TYPE_PUNCH_PING,
        dst: device.pub,
        src: hostPub,
        sessionID,
        payload: new Uint8Array(0),
      }),
    )
    expect(punch.plane.path).toBe(PATH_RELAY)
    expect(punch.plane.punched).toBe(false)
  })
})
