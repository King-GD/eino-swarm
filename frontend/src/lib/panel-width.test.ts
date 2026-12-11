import { afterEach, beforeEach, describe, expect, it } from "vitest"

import {
  appendFileReference,
  canFitSplitTree,
  clampPanelWidth,
  formatFileReference,
  isWorkbenchViewport,
  PANEL_PREVIEW_AUTO_TARGET,
  PANEL_WIDTH_DEFAULT,
  PANEL_WIDTH_MAX_CAP,
  PANEL_WIDTH_MIN,
  panelMaxWidth,
  readPanelWidth,
  readWorkbenchPanelWidth,
  resolvePanelWidth,
  resolveSplitTreeVisible,
  SPLIT_TREE_MIN_WIDTH,
  WORKBENCH_VIEWPORT_MIN,
  writePanelWidth,
  writeWorkbenchPanelWidth,
} from "./panel-width"

beforeEach(() => {
  localStorage.clear()
})

afterEach(() => {
  localStorage.clear()
})

describe("panel width & workbench viewport helpers", () => {
  it("computes dynamic max width bounded by viewport ratio and absolute cap", () => {
    expect(panelMaxWidth(1280)).toBe(832)
    expect(panelMaxWidth(2000)).toBe(PANEL_WIDTH_MAX_CAP)
    expect(panelMaxWidth(360)).toBe(PANEL_WIDTH_MIN)
    expect(clampPanelWidth(100, 1280)).toBe(PANEL_WIDTH_MIN)
    expect(clampPanelWidth(1200, 1280)).toBe(832)
  })

  it("leaves room for the conversation beside a docked panel and the list", () => {
    expect(panelMaxWidth(1280, 480)).toBe(440)
    expect(panelMaxWidth(1280, 252)).toBe(668)
    expect(panelMaxWidth(WORKBENCH_VIEWPORT_MIN, 480)).toBe(PANEL_WIDTH_MIN)
    expect(panelMaxWidth(1024, 480)).toBe(panelMaxWidth(1024))
  })

  it("distinguishes desktop workbench and narrow fallback viewports", () => {
    expect(WORKBENCH_VIEWPORT_MIN).toBe(1120)
    expect(isWorkbenchViewport(WORKBENCH_VIEWPORT_MIN)).toBe(true)
    expect(isWorkbenchViewport(WORKBENCH_VIEWPORT_MIN - 1)).toBe(false)
    expect(isWorkbenchViewport(1024)).toBe(false)
  })

  it("persists compact and workbench widths independently", () => {
    expect(readPanelWidth(1280)).toBe(PANEL_WIDTH_DEFAULT)
    expect(readWorkbenchPanelWidth(1280)).toBeUndefined()

    expect(writePanelWidth(420, 1280)).toBe(420)
    expect(readPanelWidth(1280)).toBe(420)
    expect(readWorkbenchPanelWidth(1280)).toBeUndefined()

    expect(writeWorkbenchPanelWidth(680, 1280)).toBe(680)
    expect(readWorkbenchPanelWidth(1280)).toBe(680)
    expect(readPanelWidth(1280)).toBe(420)
  })

  it("auto-expands compact panels when entering file workbench and respects manual width", () => {
    expect(
      resolvePanelWidth({
        inFileWorkbench: true,
        compactWidth: 352,
        workbenchWidth: undefined,
        viewportWidth: 1280,
      }),
    ).toBe(PANEL_PREVIEW_AUTO_TARGET)

    expect(
      resolvePanelWidth({
        inFileWorkbench: true,
        compactWidth: 600,
        workbenchWidth: undefined,
        viewportWidth: 1280,
      }),
    ).toBe(600)

    expect(
      resolvePanelWidth({
        inFileWorkbench: true,
        compactWidth: 352,
        workbenchWidth: 700,
        viewportWidth: 1280,
      }),
    ).toBe(700)

    expect(
      resolvePanelWidth({
        inFileWorkbench: false,
        compactWidth: 352,
        workbenchWidth: 700,
        viewportWidth: 1280,
      }),
    ).toBe(352)
  })

  it("temporarily clamps saved widths without replacing the preference", () => {
    writePanelWidth(650)
    writeWorkbenchPanelWidth(800)
    const widths = {
      compactWidth: readPanelWidth(),
      workbenchWidth: readWorkbenchPanelWidth(),
      viewportWidth: 1280,
      sidebarWidth: 480,
    }
    expect(resolvePanelWidth({ ...widths, inFileWorkbench: false })).toBe(440)
    expect(resolvePanelWidth({ ...widths, inFileWorkbench: true })).toBe(440)
    expect(resolvePanelWidth({ ...widths, sidebarWidth: 48, inFileWorkbench: true })).toBe(800)
  })

  it("derives split-tree visibility purely from panel width and user preference", () => {
    expect(SPLIT_TREE_MIN_WIDTH).toBe(520)
    expect(canFitSplitTree(520)).toBe(true)
    expect(canFitSplitTree(519)).toBe(false)
    expect(resolveSplitTreeVisible(620, true)).toBe(true)
    expect(resolveSplitTreeVisible(620, false)).toBe(false)
    expect(resolveSplitTreeVisible(280, true)).toBe(false)
    expect(resolveSplitTreeVisible(519, true)).toBe(false)
  })

  it("formats and appends @path file references without stripping filename whitespace", () => {
    expect(formatFileReference("src/main.go")).toBe("@src/main.go")
    expect(formatFileReference("notes/design draft.md")).toBe('@"notes/design draft.md"')
    expect(formatFileReference("results/report.md ")).toBe('@"results/report.md "')
    expect(formatFileReference("results/report.md")).toBe("@results/report.md")
    expect(formatFileReference(" leading.txt")).toBe('@" leading.txt"')
    expect(formatFileReference("report.md", { scope: "project" }, "/work/my-proj"))
      .toBe("@/work/my-proj/report.md")
    expect(formatFileReference("report.md ", { scope: "project" }, "/work/my proj/"))
      .toBe('@"/work/my proj/report.md "')
    expect(formatFileReference("report.md", { scope: "project" }, "/work/my proj "))
      .toBe('@"/work/my proj /report.md"')
    expect(appendFileReference("Review", "report.md", { scope: "project", root: "opaque-token" })).toBe("Review")
    expect(appendFileReference("", "src/main.go")).toBe("@src/main.go ")
    expect(appendFileReference("Please review", "src/main.go")).toBe("Please review @src/main.go ")
    expect(appendFileReference("Check ", "notes/my file.md")).toBe('Check @"notes/my file.md" ')
  })
})
