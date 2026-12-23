import { render, screen, waitForElementToBeRemoved } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { useState } from "react"
import { describe, expect, it, vi } from "vitest"

import { TooltipProvider } from "@/components/ui/tooltip"
import { api } from "@/lib/api"

import { ComposerAddMenu } from "./composer-add-menu"

vi.mock("@/lib/api", () => ({ api: {
  tools: vi.fn().mockResolvedValue({ catalog: [] }),
  mcpServers: vi.fn().mockResolvedValue([]),
  settings: vi.fn().mockResolvedValue({}),
} }))

function setup({ disabled = false, attachDisabled = false } = {}) {
  const onAttach = vi.fn()
  function Harness() {
    const [open, setOpen] = useState(false)
    return (
      <TooltipProvider>
        <div data-testid="composer-body">Conversation body</div>
        <ComposerAddMenu open={open} onOpenChange={setOpen} onAttach={onAttach} disabled={disabled} attachDisabled={attachDisabled} />
      </TooltipProvider>
    )
  }
  render(<Harness />)
  return { onAttach, user: userEvent.setup(), add: screen.getByTestId("composer-add") }
}

function desktopPointer() {
  vi.stubGlobal("matchMedia", vi.fn().mockReturnValue({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  const measure = HTMLElement.prototype.getBoundingClientRect
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    return this.dataset.testid === "composer-tools" ? new DOMRect(24, 100, 200, 32) : measure.call(this)
  })
}

describe("Composer add menu", () => {
  it("closes and opens the file chooser when Add files is pressed", async () => {
    const { add, user, onAttach } = setup()
    await user.click(add)
    await user.click(screen.getByRole("button", { name: "Add files" }))
    expect(onAttach).toHaveBeenCalledOnce()
    expect(add).toHaveAttribute("aria-expanded", "false")
    expect(api.tools).not.toHaveBeenCalled()
  })

  it("opens only the tools panel while attaching is unavailable and restores keyboard focus", async () => {
    const { add, user, onAttach } = setup({ attachDisabled: true })
    await user.click(add)
    const file = screen.getByRole("button", { name: "Add files" })
    expect(file).toBeDisabled()
    const tools = screen.getByRole("button", { name: "Tools" })
    tools.focus()
    await user.keyboard("{ArrowRight}")
    expect(await screen.findByRole("textbox", { name: "Filter tools" })).toHaveFocus()
    expect(screen.getByRole("button", { name: "Back to add menu" })).toBeVisible()
    await user.keyboard("{Escape}")
    expect(tools).toHaveFocus()
    expect(tools).toHaveAttribute("aria-expanded", "false")
    await user.keyboard("{Escape}")
    expect(add).toHaveFocus()
    expect(add).toHaveAttribute("aria-expanded", "false")
    expect(onAttach).not.toHaveBeenCalled()
  })

  it.each(["trigger", "panel"] as const)("closes a hover-open panel when leaving the %s for the conversation", async (from) => {
    desktopPointer()
    try {
      const { add, user } = setup()
      await user.click(add)
      const tools = await screen.findByTestId("composer-tools")
      await user.hover(tools)
      const pane = await screen.findByTestId("composer-tools-menu")
      if (from === "panel") await user.hover(pane)
      await user.hover(screen.getByTestId("composer-body"))
      expect(pane).toBeVisible()
      await waitForElementToBeRemoved(pane)
      expect(tools).toHaveAttribute("aria-expanded", "false")
    } finally {
      vi.restoreAllMocks()
      vi.unstubAllGlobals()
    }
  })

  it("locks the hover-open tools on the first click and closes them on the second", async () => {
    desktopPointer()
    try {
      const { add, user } = setup()
      await user.click(add)
      const tools = await screen.findByTestId("composer-tools")
      await user.hover(tools)
      const pane = await screen.findByTestId("composer-tools-menu")
      expect(pane).toHaveAttribute("data-placement", "side")
      await user.click(tools)
      await user.hover(screen.getByTestId("composer-body"))
      // Wait beyond the shared pointer-exit delay.
      await new Promise((resolve) => setTimeout(resolve, 240))
      expect(pane).toBeVisible()
      expect(tools).toHaveAttribute("aria-expanded", "true")
      await user.click(tools)
      expect(pane).not.toBeInTheDocument()
      expect(tools).toHaveAttribute("aria-expanded", "false")
    } finally {
      vi.restoreAllMocks()
      vi.unstubAllGlobals()
    }
  })

  it("keeps a hover-open panel and its filter when the pointer leaves after editing", async () => {
    desktopPointer()
    try {
      const { add, user } = setup()
      await user.click(add)
      await user.hover(screen.getByTestId("composer-tools"))
      const pane = await screen.findByTestId("composer-tools-menu")
      const filter = screen.getByRole("textbox", { name: "Filter tools" })
      await user.type(filter, "python")
      await user.hover(screen.getByTestId("composer-body"))
      await new Promise((resolve) => setTimeout(resolve, 270))
      expect(pane).toBeVisible()
      expect(filter).toHaveValue("python")
    } finally {
      vi.restoreAllMocks()
      vi.unstubAllGlobals()
    }
  })

  it("disables the unified trigger for a locked composer", async () => {
    const { user, add } = setup({ disabled: true })
    expect(add).toBeDisabled()
    await user.click(add)
    expect(screen.queryByTestId("composer-add-menu")).not.toBeInTheDocument()
  })
})
