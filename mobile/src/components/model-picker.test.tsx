import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { setLocale } from "@/lib/i18n"
import { installAndroidBack } from "@/lib/android-back"
import { ModelPicker } from "./model-picker"

describe("model refresh controls", () => {
  it("keeps the picker above a covered page when a newer overlay is dismissed", () => {
    const close = vi.fn()
    const lower = vi.fn(() => true)
    const removeLower = installAndroidBack(lower)
    const picker = render(<ModelPicker models={[]} providerId="" model="" onSelect={vi.fn()} onClose={close} />)
    try {
      const dismiss = installAndroidBack(() => true)
      dismiss()
      expect(window.__zwaiAndroidBack?.()).toBe(true)
      expect(close).toHaveBeenCalledOnce()
      expect(lower).not.toHaveBeenCalled()
    } finally {
      picker.unmount()
      removeLower()
    }
  })

  it("offers a local refresh even when no model is listed", () => {
    setLocale("en")
    const refresh = vi.fn()
    render(<ModelPicker {...{ models: [], providerId: "", model: "", onSelect: vi.fn(), onClose: vi.fn(), onRefresh: refresh }} />)
    fireEvent.click(screen.getByRole("button", { name: "Refresh models" }))
    expect(refresh).toHaveBeenCalledOnce()
    expect(screen.getByText("No models available.")).toBeVisible()
  })

  it("keeps close available while refresh is busy and shows retry errors locally", () => {
    setLocale("en")
    const close = vi.fn()
    render(<ModelPicker {...{ models: [], providerId: "", model: "", onSelect: vi.fn(), onClose: close, onRefresh: vi.fn(), refreshBusy: true, refreshError: "Try again" }} />)
    expect(screen.getByRole("button", { name: "Refresh models" })).toBeDisabled()
    expect(screen.getByRole("alert")).toHaveTextContent("Try again")
    fireEvent.keyDown(window, { key: "Escape" })
    expect(close).toHaveBeenCalledOnce()
  })
})
