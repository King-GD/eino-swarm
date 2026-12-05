import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { CompletionLimitEditor } from "./completion-limit-editor"
import { getLocale, setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"

const initialLocale = getLocale()
afterEach(() => setLocale(initialLocale))

function link(rpc: RemoteLink["rpc"]): RemoteLink {
  return { rpc, path: "relay", alive: () => true, close: vi.fn(), announceDevice: vi.fn() }
}

it("lets a paired phone raise the host completion cap after an output-limit interruption", async () => {
  setLocale("en")
  const rpc = vi.fn()
    .mockResolvedValueOnce({ v: 1, id: "r", ok: true, max_completion_tokens: 16384 })
    .mockResolvedValueOnce({ v: 1, id: "r", ok: true, max_completion_tokens: 64000 })
  render(<CompletionLimitEditor link={link(rpc)} />)
  const input = await screen.findByLabelText("Max completion tokens")
  expect(input).toHaveValue(16384)
  fireEvent.change(input, { target: { value: "64000" } })
  fireEvent.click(screen.getByRole("button", { name: "Save output limit" }))
  await waitFor(() => expect(screen.getByText(/Output limit saved/i)).toBeVisible())
  expect(rpc.mock.calls[1][0]).toEqual({ op: "set_completion_limit", max_completion_tokens: 64000 })
})
