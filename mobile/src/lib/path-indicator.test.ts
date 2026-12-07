import { describe, expect, it } from "vitest"

import {
  pathIndicatorIcon,
  pathIndicatorKind,
  pathIndicatorTitleKey,
} from "./path-indicator"

describe("path indicator surface", () => {
  it("names direct and relay with distinct icons while online", () => {
    expect(pathIndicatorKind({ path: "direct", connected: true })).toBe("direct")
    expect(pathIndicatorIcon("direct")).toBe("cable")
    expect(pathIndicatorTitleKey("direct")).toBe("home.direct")

    expect(pathIndicatorKind({ path: "relay", connected: true })).toBe("relay")
    expect(pathIndicatorIcon("relay")).toBe("cloud")
    expect(pathIndicatorTitleKey("relay")).toBe("home.relay")
  })

  it("keeps reconnect and offline separate from the data plane", () => {
    expect(pathIndicatorKind({ path: "direct", connected: false })).toBe("offline")
    expect(pathIndicatorKind({ path: "relay", connected: true, reconnecting: true })).toBe("reconnecting")
    expect(pathIndicatorKind({ path: "reconnecting", connected: true })).toBe("reconnecting")
    expect(pathIndicatorIcon("offline")).toBe("cloud-off")
    expect(pathIndicatorIcon("reconnecting")).toBe("refresh-cw")
  })
})
