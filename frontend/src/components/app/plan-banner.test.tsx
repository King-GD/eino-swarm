import { act, fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { PlanBanner } from "./plan-banner"

describe("PlanBanner", () => {
  it("hides when not planning", () => {
    const { container } = render(<PlanBanner />)
    expect(container.firstChild).toBeNull()
  })

  it("edits, implements, and leaves", async () => {
    const onEdit = vi.fn().mockResolvedValue(true)
    const onImplement = vi.fn()
    const onLeave = vi.fn()
    render(
      <PlanBanner
        mode
        markdown={"# Plan\n\nDo the work."}
        onEdit={onEdit}
        onImplement={onImplement}
        onLeave={onLeave}
      />,
    )
    expect(screen.getByTestId("plan-banner").textContent).toContain("Planning")
    expect(screen.getByRole("heading", { name: "Plan" })).toBeVisible()
    expect(screen.getByTestId("plan-text")).toHaveTextContent("Do the work")
    const toggle = screen.getByRole("button", { name: "Planning" })
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("plan-text")).toBeNull()
    fireEvent.click(toggle)
    expect(screen.getByRole("heading", { name: "Plan" })).toBeVisible()
    fireEvent.click(screen.getByTestId("plan-implement"))
    expect(onImplement).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole("button", { name: "Leave planning" }))
    expect(onLeave).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole("button", { name: "Edit plan" }))
    const box = screen.getByTestId("plan-edit")
    expect(box).toHaveValue("# Plan\n\nDo the work.")
    fireEvent.change(box, { target: { value: "# Plan\n\nRevised." } })
    await act(async () => { fireEvent.blur(box) })
    expect(onEdit).toHaveBeenCalledWith("# Plan\n\nRevised.", "# Plan\n\nDo the work.")
  })

  it.each([false, true])("tracks the opened plan across a live change, typing=%s", async (changed) => {
    const onEdit = vi.fn().mockResolvedValue(false)
    const original = "# Review\n\nFirst revision"
    const { rerender } = render(<PlanBanner mode markdown={original} onEdit={onEdit} />)
    fireEvent.click(screen.getByRole("button", { name: "Edit plan" }))
    const box = screen.getByTestId("plan-edit")
    if (changed) fireEvent.change(box, { target: { value: "# Edit" } })
    rerender(<PlanBanner mode markdown="# Updated" onEdit={onEdit} />)
    await act(async () => { fireEvent.blur(box) })
    if (changed) {
      expect(onEdit).toHaveBeenCalledWith("# Edit", original)
      expect(box).toHaveValue("# Edit")
      fireEvent.keyDown(box, { key: "Escape" })
    } else {
      expect(onEdit).not.toHaveBeenCalled()
    }
    expect(screen.getByRole("heading", { name: "Updated" })).toBeVisible()
  })

  it("keeps unsaved text available without an approval action until save or discard", async () => {
    let finish!: (saved: boolean) => void
    const saving = new Promise<boolean>((resolve) => { finish = resolve })
    render(<PlanBanner mode markdown="# Before" onEdit={() => saving} onImplement={vi.fn()} />)
    fireEvent.click(screen.getByRole("button", { name: "Edit plan" }))
    const box = screen.getByTestId("plan-edit")
    fireEvent.change(box, { target: { value: "# Unsaved" } })
    expect(screen.queryByTestId("plan-implement")).toBeNull()
    fireEvent.blur(box)
    expect(box).toBeDisabled()
    expect(screen.queryByTestId("plan-implement")).toBeNull()
    await act(async () => { finish(false) })
    expect(box).toBeEnabled()
    expect(box).toHaveValue("# Unsaved")
    expect(screen.queryByTestId("plan-implement")).toBeNull()
    fireEvent.keyDown(box, { key: "Escape" })
    expect(screen.getByTestId("plan-implement")).toBeVisible()
    expect(screen.getByTestId("plan-text")).toHaveTextContent("Before")
  })

  it("hides implement while a turn is running", () => {
    render(<PlanBanner mode markdown="# Plan" running />)
    expect(screen.queryByTestId("plan-implement")).toBeNull()
  })
})
