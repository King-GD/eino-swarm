import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { kindMode, mergeAllKinds, SHOW_ALL_KINDS, withKindMode, type KindModes } from "../../../lib/easm/model"
import { KindLegend, MergeAllButton } from "./kind-legend"

const kinds = ["company", "domain", "mx"] as const
const counts = new Map([["company", 2], ["domain", 3], ["mx", 1]] as const)

function legend(modes: KindModes = SHOW_ALL_KINDS) {
  const onChange = vi.fn<(next: KindModes) => void>()
  render(<KindLegend kinds={[...kinds]} counts={counts} modes={modes} onChange={onChange} />)
  return onChange
}

const openMenu = (name: RegExp) => fireEvent.keyDown(screen.getByRole("button", { name }), { key: "Enter" })

describe("KindLegend", () => {
  it("names each type with its count and state", () => {
    legend(withKindMode(withKindMode(SHOW_ALL_KINDS, "mx", "hide"), "domain", "group"))
    expect(screen.getByRole("button", { name: "Related organization · 2" })).toHaveAttribute("data-kind-mode", "show")
    expect(screen.getByRole("button", { name: "Primary domain · 3 · merged" })).toHaveAttribute("data-kind-mode", "group")
    expect(screen.getByRole("button", { name: "MX record · 1 · hidden" })).toHaveAttribute("data-kind-mode", "hide")
  })

  it("hides a shown type from its menu", () => {
    const onChange = legend()
    openMenu(/^Primary domain/)
    expect(screen.getByRole("menuitem", { name: "Merge" })).not.toHaveAttribute("aria-disabled")
    fireEvent.click(screen.getByRole("menuitem", { name: "Hide" }))
    const next = onChange.mock.calls[0][0]
    expect(kindMode(next, "domain")).toBe("hide")
    expect(kindMode(next, "company")).toBe("show")
  })

  it("shows a hidden type and does not merge it while hidden", () => {
    const onChange = legend(withKindMode(SHOW_ALL_KINDS, "mx", "hide"))
    openMenu(/^MX record/)
    expect(screen.getByRole("menuitem", { name: "Merge" })).toHaveAttribute("aria-disabled", "true")
    fireEvent.click(screen.getByRole("menuitem", { name: "Show" }))
    expect(kindMode(onChange.mock.calls[0][0], "mx")).toBe("show")
  })

  it("unmerges a merged type", () => {
    const onChange = legend(withKindMode(SHOW_ALL_KINDS, "domain", "group"))
    openMenu(/^Primary domain/)
    fireEvent.click(screen.getByRole("menuitem", { name: "Unmerge" }))
    expect(kindMode(onChange.mock.calls[0][0], "domain")).toBe("show")
  })
})

describe("MergeAllButton", () => {
  function button(modes: KindModes) {
    const onChange = vi.fn<(next: KindModes) => void>()
    render(<MergeAllButton kinds={[...kinds]} modes={modes} onChange={onChange} />)
    return onChange
  }

  it("merges every shown type and keeps a hidden one hidden", () => {
    const onChange = button(withKindMode(SHOW_ALL_KINDS, "mx", "hide"))
    expect(screen.getByTestId("easm-merge-all")).toHaveAttribute("aria-pressed", "false")
    fireEvent.click(screen.getByTestId("easm-merge-all"))
    expect(kinds.map((kind) => kindMode(onChange.mock.calls[0][0], kind))).toEqual(["group", "group", "hide"])
  })

  it("unmerges them again once every shown type is merged", () => {
    const onChange = button(mergeAllKinds(withKindMode(SHOW_ALL_KINDS, "mx", "hide")))
    expect(screen.getByTestId("easm-merge-all")).toHaveAttribute("aria-pressed", "true")
    fireEvent.click(screen.getByTestId("easm-merge-all"))
    expect(kinds.map((kind) => kindMode(onChange.mock.calls[0][0], kind))).toEqual(["show", "show", "hide"])
  })
})
