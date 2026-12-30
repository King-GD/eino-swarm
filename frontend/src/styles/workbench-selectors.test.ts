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

  it("scopes the expanded sidebar Alpha superscript without altering the launch or rail badge", () => {
    const css = sheets[0][1]
    expect(css).toMatch(/\[data-workspace-sidebar\]\[data-expanded=true\] > \.wb-brand \{[^}]*overflow-x: clip;[^}]*overflow-y: visible;/)
    expect(css).toMatch(/\[data-workspace-sidebar\]\[data-expanded=true\] \.fofa-alpha \{[^}]*font-size: 8px;/)
    expect(css).toMatch(/\[data-workspace-sidebar\]\[data-expanded=false\] \.fofa-alpha \{[^}]*font-size: 9px;/)
  })

  it("shares interaction ink with button hover only in FOFA", () => {
    const palettes = readFileSync(path.resolve(__dirname, "palettes.css"), "utf8")
    const base = palettes.match(/:root\s*\{([^}]*)\}/)?.[1]
    const fofa = palettes.match(/html\[data-palette="fofa"\]\s*\{([^}]*)\}/)?.[1]
    expect(base).toContain("--interaction-foreground: var(--foreground);")
    expect(base).not.toContain("--button-hover-ink:")
    expect(fofa).toContain("--interaction-foreground: var(--accent-text);")
    expect(fofa).toContain("--button-hover-ink: hsl(var(--interaction-foreground));")
    expect(sheets[0][1].match(/--wb-ink:[^;]+;/g)).toEqual(["--wb-ink: hsl(var(--interaction-foreground));"])
  })

  it("keeps the FOFA One light user bubble neutral muted without a cyan border while preserving text ink and FOFA palette", () => {
    const palettes = readFileSync(path.resolve(__dirname, "palettes.css"), "utf8")
    const zwaiLight = palettes.match(/:root\s*\{[\s\S]*?\n  \}/)?.[0]
    expect(zwaiLight).toBeTruthy()
    expect(zwaiLight).toMatch(/--user-bubble-fill:\s*hsl\(var\(--muted\)\);/)
    expect(zwaiLight).toMatch(/--user-bubble-ink:\s*hsl\(185 61% 16%\);/)
    expect(zwaiLight).toMatch(/--user-bubble-edge:\s*transparent;/)
    const fofaLight = palettes.match(/html\[data-palette="fofa"\]\s*\{[\s\S]*?\n  \}/)?.[0]
    expect(fofaLight).toMatch(/--user-bubble-fill:\s*color-mix\(/)
  })

  it("keeps the FOFA light sidebar tinted rather than pure white", () => {
    const palettes = readFileSync(path.resolve(__dirname, "palettes.css"), "utf8")
    const fofaLight = palettes.match(/html\[data-palette="fofa"\]\s*\{[\s\S]*?\n  \}/)?.[0]
    expect(fofaLight).toBeTruthy()
    expect(fofaLight).toMatch(/--sidebar:\s*[^;]+;/)
    expect(fofaLight).not.toMatch(/--sidebar:\s*0 0% 100%;/)
  })

  // The welcome composer must inherit --ui-font-size from contentTypeClass so
  // switching between welcome, thread, and Settings font sizes never jumps.
  it("does not hardcode a welcome-only font-size override on composer-input", () => {
    const css = sheets[0][1]
    expect(css).not.toMatch(/\[data-slot=composer-input\][^{]*\{[^}]*font-size\s*:/)
  })
})
