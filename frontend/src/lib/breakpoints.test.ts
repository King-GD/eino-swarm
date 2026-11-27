import { readFileSync } from "node:fs"
import path from "node:path"
import { describe, expect, it } from "vitest"

import { NARROW_SIDEBAR_MAX, WIDE_WORKSPACE_MIN, WIDE_WORKSPACE_QUERY } from "./breakpoints"

// CSS cannot import the TypeScript constants. If only one side moves, the side
// panel overlays the transcript at a width where App.tsx still docks it.
// Vitest does not hand `?raw` CSS through, so read the stylesheet from disk.
describe("workspace breakpoints", () => {
  it("match the media queries in workbench.css", () => {
    const css = readFileSync(path.resolve(__dirname, "../styles/workbench.css"), "utf8")
    const widths = [...css.matchAll(/@media \(max-width: (\d+)px\)/g)]
      .map((m) => Number(m[1]))
      .sort((a, b) => a - b)
    expect(widths).toEqual([NARROW_SIDEBAR_MAX, WIDE_WORKSPACE_MIN - 1])
  })

  it("builds the wide-workspace query from the same width", () => {
    expect(WIDE_WORKSPACE_QUERY).toBe(`(min-width: ${WIDE_WORKSPACE_MIN}px)`)
  })
})
