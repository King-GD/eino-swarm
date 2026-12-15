import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { speechPlayback } from "../../lib/speech-media"
import { VoicePreviewButton } from "./voice-preview"

afterEach(() => { speechPlayback.stop(); vi.unstubAllGlobals() })

it("uses the selected row even for a localized default sample, and stops only its own audio", async () => {
  vi.stubGlobal("AudioContext", class { async resume() {} async close() {} })
  const synthesize = vi.fn((_text: string, signal: AbortSignal, _language?: string) =>
    new Promise<Blob>((_, reject) => signal.addEventListener("abort", () => reject(signal.reason))))
  const options = { locale: "en" as const, ready: true, chunkChars: 1000, synthesize, message: () => "failed" }
  const { rerender, unmount } = render(<VoicePreviewButton row="voice" options={options} />)
  fireEvent.click(screen.getByRole("button", { name: "Preview default voice" }))
  await waitFor(() => expect(synthesize).toHaveBeenCalledTimes(1))
  expect(synthesize.mock.calls[0][2]).toBeUndefined()
  fireEvent.click(screen.getByRole("button", { name: "Stop preview" }))
  expect(synthesize.mock.calls[0][1].aborted).toBe(true)
  rerender(<VoicePreviewButton row="voice_zh" options={options} />)
  fireEvent.click(screen.getByRole("button", { name: "Preview Chinese voice" }))
  await waitFor(() => expect(synthesize).toHaveBeenCalledTimes(2))
  expect(synthesize.mock.calls[1][2]).toBe("zh")
  expect(synthesize.mock.calls[1][0]).toMatch(/\p{Script=Han}/u)
  await act(async () => { void speechPlayback.play("another", "playing", options) })
  unmount()
  expect(speechPlayback.getSnapshot().key).toBe("another")
  expect(synthesize.mock.calls[1][1].aborted).toBe(true)
})

it("keeps a failed preview retryable and exposes a disabled state when unavailable", async () => {
  vi.stubGlobal("AudioContext", class { async resume() {} async close() {} })
  const options = { locale: "zh" as const, ready: true, chunkChars: 1000, synthesize: vi.fn().mockRejectedValue(new Error()), message: () => "failed" }
  const { rerender } = render(<VoicePreviewButton row="voice_en" options={options} />)
  const play = screen.getByRole("button", { name: "试听英文音色" })
  fireEvent.click(play)
  expect(await screen.findByRole("alert")).toHaveTextContent("failed")
  expect(options.synthesize).toHaveBeenCalledWith(expect.stringMatching(/[A-Za-z]/), expect.any(AbortSignal), "en")
  expect(play).toBeEnabled()
  rerender(<VoicePreviewButton row="voice_en" options={{ ...options, ready: false }} />)
  expect(play).toBeDisabled()
})
