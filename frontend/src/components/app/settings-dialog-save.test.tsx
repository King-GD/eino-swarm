import { act, fireEvent, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { api, base, dialogNode, renderDialog, resetSettingsDialogFixture, saveNotice, waitSettingsLoaded } from "./settings-dialog-test-fixture"
import type { Settings } from "@/lib/types"

beforeEach(resetSettingsDialogFixture)

describe("Settings save feedback", () => {
  // Item 25: the notice follows the newest draft, not whichever reply the
  // network returns last.
  it("reports saving, then saved, then clears the notice", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Memory" }))
    await user.click(await screen.findByRole("switch", { name: "Remember anything at all" }))
    expect(saveNotice()).toHaveTextContent("Saving…")
    expect(saveNotice()).toHaveAttribute("data-state", "saving")
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "saved"))
    expect(saveNotice()).toHaveTextContent("Saved")
    await waitFor(() => expect(saveNotice()).toBeEmptyDOMElement(), { timeout: 4000 })
  })

  it("marks a rejected write unsaved and accepts the retried draft", async () => {
    vi.mocked(api.saveSettings).mockRejectedValueOnce(new Error("disk full"))
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Personality" }))
    const box = await screen.findByLabelText("Personal preferences")
    fireEvent.change(box, { target: { value: "first preference" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "failed"))
    expect(saveNotice()).toHaveTextContent("Unsaved changes")
    expect(await screen.findByRole("alert")).toHaveTextContent("disk full")
    fireEvent.change(box, { target: { value: "second preference" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "saved"))
  })

  it("keeps a slower older draft from claiming the newer one is saved", async () => {
    let finishOlder!: (value: Settings) => void
    let finishNewer!: (value: Settings) => void
    vi.mocked(api.saveSettings)
      .mockReturnValueOnce(new Promise<Settings>((done) => { finishOlder = done }))
      .mockReturnValueOnce(new Promise<Settings>((done) => { finishNewer = done }))
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Personality" }))
    const box = await screen.findByLabelText("Personal preferences")
    fireEvent.change(box, { target: { value: "older draft" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    fireEvent.change(box, { target: { value: "newer draft" } })
    expect(saveNotice()).toHaveAttribute("data-state", "saving")
    // Let the newer draft queue its own request behind the older one.
    await new Promise((resolve) => setTimeout(resolve, 450))
    await act(async () => { finishOlder(base) })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
    expect(saveNotice()).toHaveAttribute("data-state", "saving")
    await act(async () => { finishNewer(base) })
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "saved"))
  })

  it("forgets the last notice when the sheet reopens", async () => {
    const user = userEvent.setup()
    const ui = renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Memory" }))
    await user.click(await screen.findByRole("switch", { name: "Remember anything at all" }))
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "saved"))
    ui.rerender(dialogNode({ open: false }))
    ui.rerender(dialogNode({ open: true }))
    await waitSettingsLoaded()
    expect(saveNotice()).toBeEmptyDOMElement()
  })
})
