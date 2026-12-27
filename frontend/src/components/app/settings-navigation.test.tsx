import { fireEvent, screen } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { gatewayVoicePolicy } from "@/test/gateway-policy"
import { api, base, renderDialog, resetSettingsDialogFixture } from "./settings-dialog-test-fixture"

beforeEach(resetSettingsDialogFixture)

describe("settings navigation", () => {
  it("uses focus within the list before selection and ignores focus outside it", async () => {
    renderDialog({ initialSection: "tools" })
    const [first, last] = await screen.findAllByRole("tab", { name: /Built-in|^MCP$/i })
    const list = first.closest("[role=tablist]")!
    last.focus()
    expect(first).toHaveAttribute("aria-selected", "true")
    fireEvent.keyDown(list, { key: "ArrowLeft" })
    expect(first).toHaveFocus()
    expect(first).toHaveAttribute("aria-selected", "true")

    screen.getByRole("tab", { name: "Tools" }).focus()
    fireEvent.keyDown(list, { key: "ArrowRight" })
    expect(last).toHaveFocus()
    expect(last).toHaveAttribute("aria-selected", "true")
  })

  it("ignores a list event without an enabled focused or selected tab", async () => {
    renderDialog({ initialSection: "tools" })
    const [first, last] = await screen.findAllByRole("tab", { name: /Built-in|^MCP$/i })
    const search = screen.getByLabelText("Search settings")
    search.focus()
    first.setAttribute("aria-disabled", "true")
    expect(fireEvent.keyDown(first.parentElement!, { key: "End" })).toBe(true)
    expect(search).toHaveFocus()
    expect(last).toHaveAttribute("aria-selected", "false")
  })

  it("moves selection and keyboard focus together in Tools", async () => {
    renderDialog({ initialSection: "tools" })
    const [first, last] = await screen.findAllByRole("tab", { name: /Built-in|^MCP$/i })
    first.focus()
    for (const [key, target] of [["End", last], ["Home", first], ["ArrowLeft", last], ["ArrowRight", first]] as const) {
      fireEvent.keyDown(document.activeElement!, { key })
      expect(target).toHaveFocus()
      expect(target).toHaveAttribute("aria-selected", "true")
      expect(target).toHaveAttribute("tabindex", "0")
    }
  })

  it("skips disabled tabs and leaves a disabled group unchanged", async () => {
    renderDialog({ initialSection: "tools" })
    const [first, last] = await screen.findAllByRole("tab", { name: /Built-in|^MCP$/i })
    first.focus()
    last.setAttribute("disabled", "")
    fireEvent.keyDown(first, { key: "End" })
    expect(first).toHaveFocus()
    expect(last).toHaveAttribute("aria-selected", "false")
    first.closest("fieldset")!.disabled = true
    expect(first).toBeDisabled()
    fireEvent.keyDown(first, { key: "ArrowRight" })
    expect(first).toHaveAttribute("aria-selected", "true")
  })

  it.each([
    "model_timeouts:first_byte_timeout_seconds",
    "model_timeouts:stream_idle_timeout_seconds",
  ])(
    "keeps the timed landing while editing for %s", async (focusKey) => {
      vi.mocked(api.settings).mockResolvedValue({
        ...base, model_timeouts: { first_byte_timeout_seconds: 10, stream_idle_timeout_seconds: 60 },
      })
      renderDialog({ initialSection: "swarm", focusKey })
      await screen.findByRole("heading", { name: "Swarm", level: 2 })
      const field = document.querySelector<HTMLInputElement>(`[data-settings-key="${focusKey}"] input`)!
      expect(field).toHaveFocus()
      const row = field.closest("[data-settings-key]")!
      expect(row).toHaveAttribute("data-settings-landed")
      fireEvent.change(field, { target: { value: "12" } })
      expect(row).toHaveAttribute("data-settings-landed")
    },
  )

  it("lands on a model selector when the anchor has no input", async () => {
    vi.mocked(api.settings).mockResolvedValue({ ...base, model_policy: { ...gatewayVoicePolicy(true), mode: "local" } })
    renderDialog({ initialSection: "models", focusKey: "model-image" })
    await screen.findByRole("heading", { name: "Models", level: 2 })
    const selector = document.querySelector('[data-settings-key="model-image"] [role=combobox]')
    expect(selector).toHaveFocus()
    expect(selector?.closest("[data-settings-key]")).toHaveAttribute("data-settings-landed")
    fireEvent.click(screen.getByRole("tab", { name: "General" }))
    fireEvent.click(screen.getByRole("tab", { name: "Models" }))
    expect(document.querySelector("[data-settings-landed]")).toBeNull()
  })
})
