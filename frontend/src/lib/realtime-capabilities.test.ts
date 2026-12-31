import { expect, it } from "vitest"
import { capabilityAllows, capabilityConfigurable, parseCapabilities } from "./capabilities"

it("only negotiates realtime on the v4 source that implements duplex audio", () => {
  const source = { authorized: true, available: true, configurable: true, capabilities: {
    realtime: { supported: true, available: true, configurable: false, endpoints: ["realtime"] },
  } }
  const data = { version: 1, model_roles_version: 4, sources: { preset: source, gateway: { ...source, authorized: false } } }
  const manifest = parseCapabilities(data)
  expect(manifest?.model_roles_version).toBe(4)
  expect(capabilityAllows(manifest?.sources.preset, "realtime")).toBe(true)
  expect(capabilityConfigurable(manifest?.sources.preset, "realtime")).toBe(false)
  expect(capabilityAllows(manifest?.sources.gateway, "realtime")).toBe(false)
  expect(capabilityAllows(parseCapabilities({ ...data, model_roles_version: 3 })?.sources.preset, "realtime")).toBe(false)
  source.capabilities.realtime.endpoints = ["audio_speech"]
  expect(capabilityAllows(parseCapabilities(data)?.sources.preset, "realtime")).toBe(false)
})
