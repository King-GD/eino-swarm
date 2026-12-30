import { draftText, setDraftText } from "@/test/lexical"
import { fireEvent, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"

import type { ModelInfo } from "@/lib/types"
import { composerElement, renderComposer } from "@/test/composer"

describe("Composer model reasoning capabilities", () => {
  it("uses only the exact model's declaration and keeps legacy off selectable", async () => {
    const models: ModelInfo[] = [
      { id: "one", provider_id: "default", provider_label: "First", label: "Shared", model: "shared", ready: true, reasoning_efforts: [] },
      { id: "two", provider_id: "other", provider_label: "Second", label: "Shared", model: "shared", ready: true },
    ]
    const onReasoningChange = vi.fn()
    const props = { models, model: "shared", reasoningLevels: ["none", "low"], onReasoningChange }
    const { rerender } = renderComposer(props)
    expect(screen.queryByLabelText("Thinking level")).toBeNull()

    rerender(composerElement({ ...props, provider: "other" }))
    const user = userEvent.setup()
    await user.click(screen.getByLabelText("Thinking level"))
    await user.click(screen.getByRole("menuitemradio", { name: "Thinking off (unverified)" }))
    expect(onReasoningChange).toHaveBeenCalledWith("none")
  })

  it("keeps an unsupported saved choice and the draft until the user selects a new level", async () => {
    const models: ModelInfo[] = [{
      id: "declared", provider_id: "default", provider_label: "Endpoint",
      label: "Declared", model: "m", ready: true, reasoning_efforts: [],
    }]
    const onSend = vi.fn()
    const onReasoningChange = vi.fn()
    renderComposer({ models, reasoning: "none", onSend, onReasoningChange })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "keep this draft")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(screen.getByText("Thinking off (unavailable)")).toBeVisible()
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled()
    expect(draftText(input)).toBe("keep this draft")
    expect(onSend).not.toHaveBeenCalled()
    expect(onReasoningChange).not.toHaveBeenCalled()

    const user = userEvent.setup()
    await user.click(screen.getByLabelText("Thinking level"))
    expect(screen.queryByRole("menuitemradio", { name: "Thinking off" })).toBeNull()
    await user.click(screen.getByRole("menuitemradio", { name: "Default thinking" }))
    expect(onReasoningChange).toHaveBeenCalledWith("")
  })
})
