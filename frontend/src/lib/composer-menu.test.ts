import { describe, expect, it } from "vitest"

import { composerToolPlacement, filterRemoteTools, toolHoverText, toolMenuMatches } from "./composer-menu"

import { popupPlacement } from "./use-composer-popup"

it("anchors the popup to the toolbar button and flips only when space runs out", () => {
  expect(popupPlacement(new DOMRect(20, 700, 60, 30), 800, true)).toMatchObject({side: "top", edge: 104, maxHeight: 320})
  expect(popupPlacement(new DOMRect(20, 210, 60, 30), 800, true)).toMatchObject({side: "top", edge: 594})
  expect(popupPlacement(new DOMRect(20, 80, 60, 30), 360, true)).toMatchObject({side: "bottom", edge: 114, maxHeight: 238})
})

describe("composer tools menu filter", () => {
  const tools = [{ name: "lookup" }, { name: "status" }]

  it("matches a tool or a connection and keeps a blank query open", () => {
    expect(toolMenuMatches("  ", ["Read file"])).toBe(true)
    expect(toolMenuMatches("FILE", ["Read file", "read"])).toBe(true)
    expect(toolMenuMatches("python", ["Read file", "read"])).toBe(false)
    expect(filterRemoteTools(tools, "", "Desk", "desk")).toEqual({ shown: true, tools })
    expect(filterRemoteTools(tools, "desk", "Desk", "desk").tools).toEqual(tools)
    expect(filterRemoteTools(tools, "LOOK", "Desk", "desk").tools).toEqual([{ name: "lookup" }])
    expect(filterRemoteTools(tools, "missing", "Desk", "desk").shown).toBe(false)
    expect(filterRemoteTools([], "desk", "Desk", "desk")).toEqual({ shown: true, tools: [] })
    expect(toolHoverText("read", "Read a file")).toBe("read\nRead a file")
    expect(toolHoverText("read", "  ")).toBe("read")
    expect(toolHoverText("read", "read")).toBe("read")
  })
})

describe("composer tool panel placement", () => {
  const root = { left: 320, right: 530 }

  it("aligns the right-hand pane with the tools row and clamps it at the bottom", () => {
    const toolbar = { top: 500, bottom: 535 }
    expect(composerToolPlacement(root, { top: 470, bottom: 502 }, toolbar, 1440, 900, true))
      .toEqual({ drillIn: false, left: 536, top: 460, width: 248, height: 340 })
    expect(composerToolPlacement(root, { top: 600, bottom: 632 }, toolbar, 828, 714, true))
      .toEqual({ drillIn: false, left: 536, top: 362, width: 248, height: 340 })
  })

  it.each([
    [false, 1440, 320], [true, 440, 180],
  ])("drills in above the toolbar for hover capability %s at width %s", (hover, width, left) => {
    const toolbar = { top: 270, bottom: 305 }
    const pane = composerToolPlacement(root, { top: 225, bottom: 257 }, toolbar, width, 550, hover)
    expect(pane).toEqual({ drillIn: true, left, top: 12, width: 248, height: 252 })
    expect(pane.top + pane.height).toBeLessThan(toolbar.top)
  })

  it("raises the side panel above a badge while retaining a pointer path from the tool row", () => {
    const toolbar = { top: 650, bottom: 685 }
    const badge = { left: 680, right: 750, top: 653, bottom: 680 }
    const pane = composerToolPlacement(root, { top: 625, bottom: 657 }, toolbar, 828, 714, true, [badge])
    expect(pane).toEqual({ drillIn: false, left: 536, top: 304, width: 248, height: 340 })
    expect(pane.top + pane.height).toBeLessThan(badge.top)
    expect(pane.top + pane.height).toBeGreaterThan(641)
  })

  it.each([650, 245])("drills in when shifting above a toolbar at %s disconnects the row or crosses the viewport", (top) => {
    const toolbar = { top, bottom: top + 35 }
    const badge = { left: 680, right: 750, top: top + 3, bottom: top + 30 }
    const pane = composerToolPlacement(root, { top: top - 18, bottom: top + 14 }, toolbar, 828, 714, true, [badge])
    expect(pane).toEqual({
      drillIn: true, left: 320, top: Math.max(12, top - 346), width: 248, height: Math.min(340, top - 18),
    })
  })

  it("uses the space below a high toolbar without crossing it or the viewport", () => {
    expect(composerToolPlacement({ left: 90, right: 210 }, { top: 110, bottom: 142 }, { top: 20, bottom: 55 }, 180, 210, true))
      .toEqual({ drillIn: true, left: 12, top: 61, width: 156, height: 137 })
  })
})
