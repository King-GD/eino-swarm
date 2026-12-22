import { describe, expect, it } from "vitest"

import { overflowTabs } from "./overflow-tabs"

describe("overflow tabs", () => {
  const tabs = [{ id: "agents" }, { id: "files" }, { id: "trace" }, { id: "memory" }, { id: "records" }]
  const widths = [62, 48, 44, 60, 92]

  it("keeps every tab when they fit exactly", () => {
    // 62 + 48 + 44 + 60 + 92 + 4 * 4 = 322
    expect(overflowTabs(tabs, widths, 322, "agents")).toEqual([])
    expect(overflowTabs(tabs, widths, 321, "agents")).toEqual(["records"])
  })

  it("moves trailing tabs into overflow while preserving the selected tab", () => {
    expect(overflowTabs(tabs, widths, 220, "agents")).toEqual(["memory", "records"])
    expect(overflowTabs(tabs, widths, 150, "records")).toEqual(["agents", "files", "trace", "memory"])
  })

  it("respects measured gap and more-button width options", () => {
    // 306 + 4 * 8 = 338
    expect(overflowTabs(tabs, widths, 338, "agents", { gap: 8, moreWidth: 40 })).toEqual([])
    expect(overflowTabs(tabs, widths, 337, "agents", { gap: 8, moreWidth: 40 })).toEqual(["records"])
  })

  it("keeps at least the selected tab visible in a very narrow strip", () => {
    expect(overflowTabs(tabs, widths, 40, "records")).toEqual(["agents", "files", "trace", "memory"])
    expect(overflowTabs([{ id: "agents" }], [62], 20, "agents")).toEqual([])
  })
})
