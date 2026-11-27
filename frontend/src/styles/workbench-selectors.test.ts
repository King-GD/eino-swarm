import { readFileSync } from "node:fs"
import path from "node:path"
import { describe, expect, it } from "vitest"

const sheets = ["workbench.css", "settings-workbench.css", "workbench-actions.css"].map(
  (name): [string, string] => [name, readFileSync(path.resolve(__dirname, name), "utf8")],
)

describe("workbench stylesheets", () => {
  // Renaming a test id silently unstyled the composer and the side panel.
  it.each(sheets)("%s styles data-slot hooks, not test ids", (_, css) => {
    expect(css).not.toContain("data-testid")
  })

  // body:has(open settings) restyled every menu and dialog in the app.
  it.each(sheets)("%s does not restyle the whole page while a surface is open", (_, css) => {
    expect(css).not.toMatch(/body:has\(/)
  })

  it("sizes the destination rail and its buttons from the sidebar tokens", () => {
    const css = sheets[0][1]
    expect(css).toMatch(/\.wb-rail \{[^}]*width: var\(--dest-rail-width\);[^}]*padding-inline: var\(--dest-rail-pad\);/)
    expect(css).toMatch(/\.wb-rail-button \{[^}]*width: var\(--sidebar-row-height\);[^}]*height: var\(--sidebar-row-height\);/)
  })

  // Sizes moved off inline styles, so later rules win on specificity alone.
  it.each(sheets)("%s needs no !important", (_, css) => {
    expect(css).not.toContain("!important")
  })
})
