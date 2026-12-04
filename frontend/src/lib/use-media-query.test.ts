import { act, renderHook } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { useMediaQuery } from "./use-media-query"

function fakeMedia(initial: boolean) {
  const listeners = new Set<() => void>()
  const media = {
    matches: initial,
    addEventListener: (_: string, f: () => void) => { listeners.add(f) },
    removeEventListener: (_: string, f: () => void) => { listeners.delete(f) },
  }
  return { media, listeners, flip(v: boolean) { media.matches = v; listeners.forEach((f) => f()) } }
}

afterEach(() => vi.unstubAllGlobals())

// The side panel docks or overlays from this value; a missed resize leaves it
// covering the transcript on a narrow window.
it("follows window resizes and stops listening once unmounted", () => {
  const fake = fakeMedia(false)
  vi.stubGlobal("matchMedia", vi.fn(() => fake.media))
  const { result, unmount } = renderHook(() => useMediaQuery("(min-width: 1px)", () => false))
  expect(result.current).toBe(false)
  act(() => fake.flip(true))
  expect(result.current).toBe(true)
  unmount()
  expect(fake.listeners.size).toBe(0)
})

it("corrects a wrong first guess as soon as it mounts", () => {
  const fake = fakeMedia(true)
  vi.stubGlobal("matchMedia", vi.fn(() => fake.media))
  const { result } = renderHook(() => useMediaQuery("(min-width: 1px)", () => false))
  expect(result.current).toBe(true)
})

it("keeps the first guess where matchMedia does not exist", () => {
  vi.stubGlobal("matchMedia", undefined)
  const { result } = renderHook(() => useMediaQuery("(min-width: 1px)", () => true))
  expect(result.current).toBe(true)
})
