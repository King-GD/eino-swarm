import { expect, test, type Locator, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"
import { writeFile } from "node:fs/promises"
import { catalogGraph } from "../../mobile/src/lib/mock-work-graph-catalog"
import type { KindDef } from "../src/lib/graph/types"

const { kinds: catalog } = JSON.parse(readFileSync(new URL("../src/graph/kinds.json", import.meta.url), "utf8")) as { kinds: KindDef[] }

type Point = { x: number; y: number }
type GraphStage = HTMLDivElement & {
  __graphScene?: () => { id: string; x: number; y: number; badge?: Point }[]
  __graphHidden?: () => string[]
  __graphLinks?: () => { from: string; to: string; scope: boolean; unverifiedLegacyReplay?: true }[]
}

const scene = (stage: Locator) => stage.evaluate((el) => (el as GraphStage).__graphScene?.() ?? [])
const hidden = (stage: Locator) => stage.evaluate((el) => ((el as GraphStage).__graphHidden?.() ?? []).sort())
const links = (stage: Locator) => stage.evaluate((el) => (el as GraphStage).__graphLinks?.() ?? [])
const kinds = (panel: Locator) => panel.getByRole("list", { name: "Subject kinds" }).getByRole("button")

async function openFixture(page: Page, title: string) {
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const graph = catalogGraph(thread.id)
  await page.route(`**/api/threads/${thread.id}/graph?preview=1`, (route) => route.fulfill({ json: graph }))
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  await expect(panel).toContainText(`${graph.subjects.length} subjects · ${graph.links.length} links`)
  return { graph, panel, stage: panel.getByTestId("graph-stage") }
}

async function settledBadge(stage: Locator, id: string): Promise<Point> {
  let point: Point | undefined
  let still = 0
  // The force layout may keep moving after the node has been added to the scene.
  await expect.poll(async () => {
    const next = (await scene(stage)).find((node) => node.id === id)?.badge
    still = next && point && Math.hypot(next.x - point.x, next.y - point.y) < 0.15 ? still + 1 : 0
    point = next
    return still
  }, { intervals: [120, 180, 250], timeout: 15000 }).toBeGreaterThanOrEqual(3)
  return point!
}

async function foldBadge(page: Page, stage: Locator, id: string) {
  const canvas = stage.locator("canvas")
  await canvas.scrollIntoViewIfNeeded()
  const badge = await settledBadge(stage, id)
  const bounds = await canvas.boundingBox()
  expect(bounds).not.toBeNull()
  const point = { x: bounds!.x + badge.x, y: bounds!.y + badge.y }
  expect(await canvas.evaluate((el, pt) => document.elementFromPoint(pt.x, pt.y) === el, point)).toBe(true)
  await page.mouse.click(point.x, point.y)
}

test("all graph kinds stay reachable and a deep fold is shared with fullscreen", async ({ page }, info) => {
  const { graph, panel, stage } = await openFixture(page, "Work graph catalog acceptance")
  const expected = catalog.map(({ id, name }) => `${name.en} · ${graph.subjects.filter((subject) => subject.kind === id).length}`)
  const legend = kinds(panel)
  await expect(legend).toHaveCount(catalog.length)
  for (let i = 0; i < expected.length; i++) {
    await expect(legend.nth(i)).toHaveAccessibleName(expected[i])
    expect(expected[i]).not.toMatch(/ · 0$/)
  }
  const linkLegend = await panel.getByRole("list", { name: "Link types" }).boundingBox()
  const drawing = await stage.boundingBox()
  expect(drawing!.y).toBeGreaterThanOrEqual(linkLegend!.y + linkLegend!.height)
  await expect.poll(() => legend.locator("img").evaluateAll((icons) =>
    icons.filter((el) => (el as HTMLImageElement).complete && (el as HTMLImageElement).naturalWidth > 0).length)).toBe(catalog.length)
  const expectedIds = graph.subjects.map((subject) => subject.id).sort()
  await expect.poll(async () => (await scene(stage)).map(({ id }) => id).sort()).toEqual(expectedIds)

  await legend.first().click()
  await writeFile(info.outputPath("work-graph-catalog-kind-menu.png"), await panel.screenshot(), { mode: 0o600 })
  await page.getByRole("menuitem", { name: "Hide this subject kind" }).click()
  await expect.poll(() => hidden(stage)).toEqual(["a-ip-primary", "a-ip-retired"])
  // Hiding intermediate kind IP re-attaches its visible children directly under a-00-company.
  await expect.poll(() => links(stage)).toEqual(expect.arrayContaining([
    expect.objectContaining({ from: "a-00-company", to: "a-domain-primary" }),
  ]))
  await stage.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-kind-hidden.png"), await panel.screenshot(), { mode: 0o600 })
  await panel.getByRole("button", { name: "Show all kinds" }).click()
  await expect.poll(() => hidden(stage)).toEqual([])
  await legend.last().click()
  await expect(page.getByRole("menu", { name: "Other" }).getByRole("menuitem", { name: "Merge this subject kind" })).toBeVisible()
  await page.keyboard.press("Escape")
  await settledBadge(stage, "a-00-company")
  await writeFile(info.outputPath("work-graph-catalog-desktop.png"), await page.screenshot(), { mode: 0o600 })

  await panel.getByRole("button", { name: "Full screen" }).click()
  const dialog = page.getByRole("dialog", { name: "Work graph" })
  const large = dialog.getByTestId("graph-stage")
  await expect.poll(async () => (await scene(large)).map(({ id }) => id).sort()).toEqual(expectedIds)
  await settledBadge(large, "a-00-company")
  // Cross-branch link a-vuln -> a-cert stays out of the default tree and reveals only on hover.
  await expect.poll(async () => (await links(large)).some((edge) => edge.from === "a-vuln" && edge.to === "a-cert")).toBe(false)
  await expect(large).toHaveAttribute("data-relation-lines", "0")
  await writeFile(info.outputPath("work-graph-catalog-expanded.png"), await dialog.screenshot(), { mode: 0o600 })

  const largeCanvas = large.locator("canvas")
  await expect.poll(async () => {
    const vuln = (await scene(large)).find((node) => node.id === "a-vuln")
    if (!vuln) return ""
    await largeCanvas.hover({ position: { x: vuln.x, y: vuln.y } })
    return (await large.getAttribute("data-relation-lines")) ?? ""
  }).toBe("1")
  await expect(large).toHaveAttribute("data-hovered-id", "a-vuln")
  await writeFile(info.outputPath("work-graph-catalog-hover.png"), await dialog.screenshot(), { mode: 0o600 })
  await page.mouse.move(4, 4)
  await expect(large).toHaveAttribute("data-relation-lines", "0")

  // Hovering an open branch reveals the "−" fold badge on its lower-right diagonal.
  await expect.poll(async () => {
    const domain = (await scene(large)).find((node) => node.id === "a-domain-primary")
    if (!domain) return ""
    await largeCanvas.hover({ position: { x: domain.x, y: domain.y } })
    return (await large.getAttribute("data-hovered-id")) ?? ""
  }).toBe("a-domain-primary")
  await large.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-hover-fold-badge.png"), await dialog.screenshot(), { mode: 0o600 })

  await foldBadge(page, large, "a-domain-primary")
  await expect.poll(() => hidden(large)).toEqual(["a-app", "a-file-schema", "a-table", "a-url"])
  await page.mouse.move(4, 4)
  await expect(large).toHaveAttribute("data-hovered-id", "")
  await large.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-folded.png"), await dialog.screenshot(), { mode: 0o600 })
  await page.keyboard.press("Escape")
  await expect.poll(() => hidden(stage)).toEqual(["a-app", "a-file-schema", "a-table", "a-url"])

  await panel.getByRole("button", { name: "Full screen" }).click()
  await foldBadge(page, large, "a-domain-primary")
  await expect.poll(() => hidden(large)).toEqual([])
  await foldBadge(page, large, "a-00-company")
  const companyDescendants = graph.subjects.map(({ id }) => id).filter((id) => id.startsWith("a-") && id !== "a-00-company").sort()
  await expect.poll(() => hidden(large)).toEqual(companyDescendants)
  await page.mouse.move(4, 4)
  await expect(large).toHaveAttribute("data-hovered-id", "")
  await large.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-folded-root.png"), await dialog.screenshot(), { mode: 0o600 })
  await foldBadge(page, large, "a-00-company")
  await expect.poll(() => hidden(large)).toEqual([])

  // Clicking a subject opens its details and lists every recorded relationship between a pair.
  await expect.poll(async () => {
    const ip = (await scene(large)).find((node) => node.id === "a-ip-primary")
    if (!ip) return ""
    await largeCanvas.hover({ position: { x: ip.x, y: ip.y } })
    return (await large.getAttribute("data-hovered-id")) ?? ""
  }).toBe("a-ip-primary")
  await page.mouse.down()
  await page.mouse.up()
  await expect(dialog.getByRole("region", { name: "203.0.113.7" })).toBeVisible()
  await expect(dialog.getByRole("region", { name: "Relationships" })).toContainText("serves")
  await expect(dialog.getByRole("region", { name: "Relationships" })).toContainText("hosts")
  await writeFile(info.outputPath("work-graph-catalog-node-detail.png"), await dialog.screenshot(), { mode: 0o600 })
})

test("merging catalog kinds builds EASM star groups and reveals real ties when hovering an expanded member", async ({ page }, info) => {
  const { panel, stage } = await openFixture(page, "Work graph relation acceptance")
  const visibleIds = async (target: Locator) => {
    const off = new Set(await hidden(target))
    return (await scene(target)).map(({ id }) => id).filter((id) => !off.has(id)).sort()
  }
  // Multiple recorded relations between one pair collapse to a single canvas arrow.
  const directedPair = async () => (await links(stage)).filter((edge) => edge.from === "a-ip-primary" && edge.to === "a-domain-primary")
  await expect.poll(directedPair).toHaveLength(1)

  // Before merging File, the standalone unverified cross-group link is drawn as a dotted arrow.
  await expect.poll(() => links(stage)).toEqual(expect.arrayContaining([
    expect.objectContaining({ from: "a-00-company", to: "b-file", unverifiedLegacyReplay: true }),
  ]))

  const file = panel.getByRole("button", { name: /^File or directory · / })
  await file.click()
  await page.getByRole("menuitem", { name: "Merge this subject kind" }).click()
  await expect(file).toHaveAttribute("data-kind-mode", "merge")
  await expect.poll(() => hidden(stage)).toEqual(["a-file-report", "a-file-schema", "b-file"])
  await expect.poll(directedPair).toHaveLength(1)
  await settledBadge(stage, "kind:file")
  await stage.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-kind-merged-single.png"), await panel.screenshot(), { mode: 0o600 })

  await panel.getByRole("button", { name: "Full screen" }).click()
  const dialog = page.getByRole("dialog", { name: "Work graph" })
  const large = dialog.getByTestId("graph-stage")
  const mergeAll = dialog.getByRole("button", { name: "Merge all kinds" })
  await mergeAll.click()
  await expect(mergeAll).toHaveAttribute("aria-pressed", "true")
  await expect(mergeAll).toHaveAttribute("title", "Unmerge all kinds")
  // Root-only Company stays fixed ("show") and Reset hides while Merge-all can undo it.
  await expect(dialog.getByRole("button", { name: /^Company · 1$/ })).toHaveAttribute("data-kind-mode", "show")
  await expect(dialog.getByRole("button", { name: "Show all kinds" })).toHaveCount(0)
  // Root stays unmerged at the center; all 16 non-root kinds hang directly off it as collapsed `+N` groups.
  const expectedStar = ["a-00-company", ...catalog.filter(({ id }) => id !== "company").map(({ id }) => `kind:${id}`)].sort()
  await expect.poll(() => visibleIds(large)).toEqual(expectedStar)
  await expect(large).toHaveAttribute("data-collapsed-nodes", "16")
  await settledBadge(large, "kind:ip")
  await large.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-merged.png"), await dialog.screenshot(), { mode: 0o600 })

  // Clicking a folded group node opens its member detail card.
  const largeCanvas = large.locator("canvas")
  await expect.poll(async () => {
    const group = (await scene(large)).find((node) => node.id === "kind:ip")
    if (!group) return ""
    await largeCanvas.hover({ position: { x: group.x, y: group.y } })
    return (await large.getAttribute("data-hovered-id")) ?? ""
  }).toBe("kind:ip")
  await page.mouse.down()
  await page.mouse.up()
  const groupCard = dialog.getByRole("region", { name: "IP" })
  await expect(groupCard).toBeVisible()
  await expect(groupCard).toContainText("2 subjects")
  await expect(groupCard).toContainText("203.0.113.7")
  await page.mouse.move(4, 4)
  await expect(large).toHaveAttribute("data-hovered-id", "")
  await large.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-group-detail.png"), await dialog.screenshot(), { mode: 0o600 })
  await groupCard.getByRole("button", { name: "Close details" }).click()
  await expect(groupCard).toBeHidden()

  // Expand `kind:ip` (+2) while the other 15 groups remain collapsed.
  await foldBadge(page, large, "kind:ip")
  await expect.poll(() => visibleIds(large)).toEqual([...expectedStar, "a-ip-primary", "a-ip-retired"].sort())
  await expect(large).toHaveAttribute("data-collapsed-nodes", "15")
  await page.mouse.move(4, 4)
  await expect(large).toHaveAttribute("data-hovered-id", "")
  await large.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-partial-expanded.png"), await dialog.screenshot(), { mode: 0o600 })

  // Hovering the expanded `a-ip-primary` temporarily reveals its related hidden
  // nodes (`a-domain-primary`, `a-domain-secondary`, `a-asset`) and draws the
  // real unmerged relationship arrows without lighting classification edges.
  await expect.poll(async () => {
    const ip = (await scene(large)).find((node) => node.id === "a-ip-primary")
    if (!ip) return ""
    await largeCanvas.hover({ position: { x: ip.x, y: ip.y } })
    return (await large.getAttribute("data-hovered-id")) ?? ""
  }).toBe("a-ip-primary")
  await expect(large).toHaveAttribute("data-revealed-nodes", "3")
  await expect(large).toHaveAttribute("data-path-lines", "4")
  await large.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("work-graph-catalog-partial-hover-reveal.png"), await dialog.screenshot(), { mode: 0o600 })

  // Moving the pointer away folds the temporarily revealed nodes back immediately.
  await page.mouse.move(4, 4)
  await expect(large).toHaveAttribute("data-hovered-id", "")
  await expect(large).toHaveAttribute("data-revealed-nodes", "0")

  // Clicking Merge all again unmerges all kinds back to the full unmerged graph.
  await mergeAll.click()
  await expect(mergeAll).toHaveAttribute("aria-pressed", "false")
  await expect.poll(() => visibleIds(large)).toEqual(catalogGraph("catalog").subjects.map(({ id }) => id).sort())
})
