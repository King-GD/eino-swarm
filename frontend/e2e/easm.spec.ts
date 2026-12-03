import { expect, test, type Locator, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"
import type { EasmResult } from "../src/lib/easm/types"
import { firstCertificate, firstDomain, laterDomain, nextDomain, rootedEasmNodeIds, savedEasmGraph, updatedEasmGraph } from "./easm-graph-fixture"

type GraphStage = HTMLDivElement & {
  __easmNodePoint?: (id: string) => { x: number; y: number } | undefined
  __easmBadgePoint?: (id: string) => { x: number; y: number } | undefined
}

const definition = JSON.parse(readFileSync(new URL("../src/task-panels/catalog.json", import.meta.url), "utf8"))
  .find((item: { id: string }) => item.id === "easm-asset-portrait")

/** Route the panel list and let the test push patches over the real SSE
 *  listener, so the renderer is exercised exactly as the producer feeds it. */
async function servePanel(page: Page, thread: string, state: EasmResult, sourceStatus = "running") {
  const saved = { id: "easm-e2e", thread_id: thread, plugin_id: definition.id, plugin_version: definition.version, definition, revision: 1, state, source_status: sourceStatus }
  await page.addInitScript(() => {
    const Native = window.EventSource
    const active = new Set<EventSource>()
    class TrackedSource extends Native {
      constructor(url: string | URL, options?: EventSourceInit) { super(url, options); active.add(this) }
      close() { active.delete(this); super.close() }
    }
    window.EventSource = TrackedSource
    Object.assign(window, {
      emitPanelUpdate: (data: { thread_id: string }) => {
        for (const source of active) if (new URL(source.url).pathname === `/api/threads/${data.thread_id}/events`)
          source.dispatchEvent(new MessageEvent("panel_update", { data: JSON.stringify(data) }))
      },
    })
  })
  await page.route(`**/api/threads/${thread}/panels`, (route) => route.fulfill({ json: { panels: [saved], cursor: saved.revision } }))
  return saved
}

async function emit(page: Page, update: object) {
  await page.evaluate((data) => (window as unknown as { emitPanelUpdate: (value: unknown) => void }).emitPanelUpdate(data), update)
}

async function nodePoint(stage: Locator, id: string) {
  await expect.poll(() => stage.evaluate((element, nodeId) => Boolean((element as GraphStage).__easmNodePoint?.(nodeId)), id)).toBe(true)
  return (await stage.evaluate((element, nodeId) => (element as GraphStage).__easmNodePoint?.(nodeId), id))!
}

/** Fold a branch through the canvas badge the way a user does. Folding
 *  reheats the layout and the fit routine keeps moving the view, so a point
 *  taken once is stale before the click lands: chase the node until the
 *  pointer holds it and the layout has stopped. */
async function foldBadge(stage: Locator, id: string) {
  await expect.poll(async () => {
    await stage.hover({ position: await nodePoint(stage, id) })
    return [await stage.getAttribute("data-hovered-id"), await stage.getAttribute("data-layout-moving")]
  }, { timeout: 40_000, intervals: [300] }).toEqual([id, "false"])
  const point = await stage.evaluate((element, nodeId) => (element as GraphStage).__easmBadgePoint?.(nodeId), id)
  expect(point).toBeTruthy()
  await stage.click({ position: point! })
}

/** Park the pointer on empty canvas, clear of every node. The graph reports a
 *  hover again only after the pointer moves on the canvas, so a test that
 *  leaves the stage and jumps straight back would wait on a hover the first
 *  move never reports. */
async function leaveNodes(stage: Locator) {
  const box = await stage.boundingBox()
  expect(box).toBeTruthy()
  await stage.hover({ position: { x: 4, y: box!.height - 4 } })
}

const portrait: EasmResult = {
  schema_version: 1, title: "Fixture Org", query: 'org="Fixture Org"',
  collection: { status: "running", steps: [{ id: "organizations", status: "done" }, { id: "summary", status: "done" }, { id: "heat", status: "running" }, { id: "components", status: "pending" }] },
  nodes: [
    { id: "root", kind: "root", label: "Fixture Org", detail: { organization_id: "41", description: "A sourced introduction" } },
    { id: "company:org:42", kind: "company", label: "Peer Org", detail: { basis: [{ source: "organizations" }] } },
    { id: "domain:fixture.test", kind: "domain", label: "fixture.test", detail: { basis: [{ source: "organizations", via: "Fixture Org" }, { source: "filings", via: "FILING-1", date: "2026-01-02T00:00:00Z" }] } },
  ],
  edges: [
    { source: "root", target: "company:org:42", confirmed: false },
    { source: "root", target: "domain:fixture.test", confirmed: true },
  ],
  summary: { clues: 2, fofa_assets: 120, fofa_ips: 9 },
  heat: [], components: [],
}

test("FOFA chart tooltips keep the plot visible through the dark glass", async ({ page, request }, info) => {
  const settings = await request.get("/api/settings")
  await expect(settings).toBeOK()
  const previousPalette = (await settings.json()).settings.ui.palette
  const title = `Heat tooltip fixture ${Date.now()}`
  const response = await request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const heat = [8, 20, 9, 12, 5, 63, 9, 53, 35, 68].map((value, index) => ({
    date: `2026-04-${String(index + 1).padStart(2, "0")}`,
    value,
  }))
  await servePanel(page, thread.id, { ...portrait, heat }, "finished")
  try {
    await expect(await request.put("/api/settings", { data: { ui: { palette: "fofa" } } })).toBeOK()
    await page.emulateMedia({ colorScheme: "dark" })
    await page.goto("/")
    await page.getByTestId("dest-chats").click()
    await page.getByRole("button", { name: title, exact: true }).click()
    await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
    await expect(page.locator("html")).toHaveClass(/\bdark\b/)

    const chart = page.getByTestId("easm-heat")
    const gradient = chart.locator("linearGradient")
    const gradientId = await gradient.getAttribute("id")
    expect(gradientId).toBeTruthy()
    await expect(chart.locator(".recharts-area-area")).toHaveAttribute("fill", `url(#${gradientId})`)
    await expect(gradient.locator('stop[offset="1"]')).toHaveAttribute("stop-opacity", "0")
    const dot = chart.locator(".recharts-area-dot").nth(4)
    await dot.hover()
    const tooltip = chart.locator(".recharts-tooltip-wrapper").getByText(heat[4].date, { exact: true })
    await expect(tooltip).toBeVisible()
    const dotBounds = (await dot.boundingBox())!
    // Wait for the hover transition to place the glass over the curve.
    await expect.poll(async () => (await tooltip.boundingBox())!.x).toBeGreaterThan(dotBounds.x)
    await chart.screenshot({ path: info.outputPath("heat-dark-glass.png") })
    expect(await tooltip.evaluate((el) => getComputedStyle(el).backdropFilter)).toBe("blur(10px)")
    await expect(tooltip).toHaveCSS("background-color", /, 0\.6\)$/)

    await page.emulateMedia({ colorScheme: "light" })
    await expect(page.locator("html")).not.toHaveClass(/\bdark\b/)
    // The enlarged active dot sits on top of the hovered dot and intercepts
    // the pointer, so leave the plot before hovering the same point again.
    await page.mouse.move(0, 0)
    await expect(chart.locator(".recharts-active-dot")).toHaveCount(0)
    await dot.hover()
    await expect(tooltip).toBeVisible()
    await expect(tooltip).toHaveCSS("background-color", /, 0\.95\)$/)
    await chart.screenshot({ path: info.outputPath("heat-light-glass.png") })
  } finally {
    await expect(await request.put("/api/settings", { data: { ui: { palette: previousPalette } } })).toBeOK()
  }
})

test("EASM keeps the enterprise logo in the details card", async ({ page }) => {
  const title = `EASM enterprise icons ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const created = await response.json()
  const logo = `data:image/svg+xml,${encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="32" height="20"><rect width="32" height="20" fill="navy"/></svg>')}`
  const root = { id: "root", kind: "root", label: "Fixture Enterprise", detail: { logo } } as const
  const child = { id: "company:child", kind: "company", label: "Fixture subsidiary" } as const
  await servePanel(page, created.thread.id, {
    schema_version: 1, title: root.label, collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes: [root, child], edges: [{ source: root.id, target: child.id, confirmed: true }],
  }, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const panel = page.getByTestId("easm-task-panel")
  // The close control shares the subject row with the enlarge button: the
  // panel must not spend a whole band of its height on one icon.
  const header = panel.getByTestId("easm-panel-header")
  await expect(header.getByRole("button", { name: "Expand EASM" })).toBeVisible()
  await expect(header.getByRole("button", { name: "Close panel instance" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Close panel instance" })).toHaveCount(1)
  await expect(panel.getByRole("button", { name: "Related organization" }).locator("img")).toBeVisible()
  const stage = panel.getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  const colors = await stage.evaluate((element) => {
    const style = getComputedStyle(element)
    return {
      root: style.getPropertyValue("--easm-root").trim(),
      company: style.getPropertyValue("--easm-company").trim(),
    }
  })
  expect(colors.company).not.toBe("")
  expect(colors.root).toBe(colors.company)
  await expect(stage.locator("img")).toHaveCount(0)
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })
  await stage.click({ position: await nodePoint(stage, root.id) })
  const detailLogo = panel.getByRole("dialog", { name: root.label }).getByRole("img", { name: `${root.label} logo` })
  await expect(detailLogo).toHaveAttribute("src", logo)
  await expect.poll(() => detailLogo.evaluate((image: HTMLImageElement) => [image.naturalWidth, image.naturalHeight])).toEqual([32, 20])
  // Folding belongs to the canvas badge; the details card must not repeat it.
  await expect(panel.getByRole("dialog").getByRole("button", { name: /Collapse|Expand/ })).toHaveCount(0)
})

test("EASM details keep only saved company evidence when the type is merged", async ({ page }) => {
  const title = `EASM company evidence ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const root = { id: "root", kind: "root", label: "Evidence Enterprise" } as const
  const pending = { id: "company:pending", kind: "company", label: "Pending company" } as const
  const confirmed = { id: "company:confirmed", kind: "company", label: "Confirmed company" } as const
  await servePanel(page, thread.id, {
    schema_version: 1, title: root.label, collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes: [root, pending, confirmed], edges: [
      { source: root.id, target: pending.id, confirmed: false },
      { source: root.id, target: confirmed.id, confirmed: true },
    ],
  }, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const panel = page.getByTestId("easm-task-panel")
  const stage = panel.getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  await panel.getByRole("button", { name: "Related organization" }).click()
  await page.getByRole("menuitem", { name: "Merge", exact: true }).click()
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await foldBadge(stage, "group:company")
  await expect(stage).toHaveAttribute("data-visible-nodes", "4")
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })

  async function openCompany(company: typeof pending | typeof confirmed) {
    await expect.poll(async () => {
      await stage.hover({ position: await nodePoint(stage, company.id) })
      return await stage.getAttribute("data-hovered-id")
    }).toBe(company.id)
    await stage.click({ position: await nodePoint(stage, company.id) })
    const card = panel.getByRole("dialog", { name: company.label })
    await expect(card).toBeVisible()
    return card
  }
  const pendingCard = await openCompany(pending)
  await expect(pendingCard.getByText(/is confirmed to relate to/)).toHaveCount(0)
  await expect(pendingCard.getByText("No saved judgment yet", { exact: true })).toBeVisible()
  await pendingCard.getByRole("button", { name: "Close node card" }).click()

  const confirmedCard = await openCompany(confirmed)
  await expect(confirmedCard.getByText(`${confirmed.label} is confirmed to relate to Target organization ${root.label}.`)).toBeVisible()
})

// Folding is the user's way to tame a large portrait. It must hide the whole
// branch, keep their zoom, and never make a search hit unreachable. Only the
// tie under the pointer stays shown while the pointer rests on the node.
test("EASM collapses a branch from the canvas badge and a search reopens it", async ({ page }) => {
  const title = `EASM collapse ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const created = await response.json()
  const nodes: EasmResult["nodes"] = [
    { id: "root", kind: "root", label: "Fold Enterprise" },
    { id: "company:fold", kind: "company", label: "Fold subsidiary" },
    { id: "domain:fold.test", kind: "domain", label: "fold.test" },
    { id: "feature:cert:leaf-a", kind: "feature", featureKind: "cert", label: "Leaf certificate" },
    { id: "domain:leaf-b.test", kind: "domain", label: "leaf-b.test" },
  ]
  await servePanel(page, created.thread.id, {
    schema_version: 1, title: nodes[0].label, collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes,
    edges: [
      { source: "root", target: "company:fold", confirmed: true },
      { source: "company:fold", target: "domain:fold.test", confirmed: true },
      { source: "domain:fold.test", target: "feature:cert:leaf-a" },
      { source: "domain:fold.test", target: "domain:leaf-b.test" },
    ],
  }, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const panel = page.getByTestId("easm-task-panel")
  const stage = panel.getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")
  const zoom = await stage.getAttribute("data-zoom")

  // Hovering a leaf lights its path to the target and dims the sibling leaf.
  await stage.hover({ position: await nodePoint(stage, "feature:cert:leaf-a") })
  await expect(stage).toHaveAttribute("data-hovered-id", "feature:cert:leaf-a")
  await expect(stage).toHaveAttribute("data-highlighted-nodes", "4")
  // The company must light its domain and the domain's certificate and domain child.
  await stage.hover({ position: await nodePoint(stage, "company:fold") })
  await expect(stage).toHaveAttribute("data-hovered-id", "company:fold")
  await expect(stage).toHaveAttribute("data-highlighted-nodes", "5")
  // The target lights one level only: its whole tree lit says no more than the
  // graph already shows.
  await stage.hover({ position: await nodePoint(stage, "root") })
  await expect(stage).toHaveAttribute("data-hovered-id", "root")
  await expect(stage).toHaveAttribute("data-highlighted-nodes", "2")
  await page.mouse.move(0, 0)
  await expect(stage).toHaveAttribute("data-hovered-id", "")

  // A click must hide the branch even while the pointer remains on its badge.
  await foldBadge(stage, "company:fold")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await expect(stage).toHaveAttribute("data-revealed-nodes", "0", { timeout: 3000 })
  await expect(stage).toHaveAttribute("data-visible-nodes", "2")
  await expect(panel.getByRole("dialog")).toHaveCount(0)
  await expect(stage).toHaveAttribute("data-zoom", zoom!)
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })
  await leaveNodes(stage)
  await expect(stage).toHaveAttribute("data-hovered-id", "")
  await expect(stage).toHaveAttribute("data-revealed-nodes", "0")
  await expect(stage).toHaveAttribute("data-visible-nodes", "2")

  await stage.hover({ position: await nodePoint(stage, "company:fold") })
  await expect(stage).toHaveAttribute("data-revealed-nodes", "1")
  await expect(stage).toHaveAttribute("data-highlighted-nodes", "3")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await foldBadge(stage, "company:fold")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "0")
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })

  await foldBadge(stage, "company:fold")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await leaveNodes(stage)
  await expect(stage).toHaveAttribute("data-visible-nodes", "2")
  const search = panel.getByRole("searchbox", { name: "Search assets or features" })
  await search.fill("leaf-b")
  await search.press("Enter")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "0")
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")
  await expect(stage).toHaveAttribute("data-selected-id", "domain:leaf-b.test")
})

// A cross-branch relation stays off the canvas until one of its ends is
// hovered; then the far end lights and one line is drawn. Folding the far
// end's branch takes the line away until the pointer ties back to it; a node
// with no tie into the fold cannot bring it back.
test("EASM draws a hovered node's cross-branch relation only while it is hovered", async ({ page }) => {
  const title = `EASM relations ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const created = await response.json()
  await servePanel(page, created.thread.id, {
    schema_version: 1, title: "Relation Enterprise", collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes: [
      { id: "root", kind: "root", label: "Relation Enterprise" },
      { id: "company:left", kind: "company", label: "Left branch" },
      { id: "feature:icp:left", kind: "feature", featureKind: "icp", label: "Left filing" },
      { id: "domain:right.test", kind: "domain", label: "right.test" },
      { id: "feature:cert:right", kind: "feature", featureKind: "cert", label: "right cert", detail: { serial: "0001" } },
    ],
    edges: [
      { source: "root", target: "company:left", confirmed: true },
      { source: "company:left", target: "feature:icp:left", confirmed: true },
      { source: "root", target: "domain:right.test", confirmed: true },
      { source: "domain:right.test", target: "feature:cert:right", confirmed: true },
    ],
    relations: [{ source: "feature:icp:left", target: "domain:right.test", type: "icp_covers", confirmed: true }],
  }, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const stage = page.getByTestId("easm-task-panel").getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")

  // Its own branch (filing, left company, target) plus the related domain.
  await stage.hover({ position: await nodePoint(stage, "feature:icp:left") })
  await expect(stage).toHaveAttribute("data-hovered-id", "feature:icp:left")
  await expect(stage).toHaveAttribute("data-relation-lines", "1")
  await expect(stage).toHaveAttribute("data-highlighted-nodes", "4")
  // The same relation from the other end.
  await stage.hover({ position: await nodePoint(stage, "domain:right.test") })
  await expect(stage).toHaveAttribute("data-relation-lines", "1")
  await expect(stage).toHaveAttribute("data-highlighted-nodes", "4")
  // A node beside the relation and the target draw none.
  await stage.hover({ position: await nodePoint(stage, "feature:cert:right") })
  await expect(stage).toHaveAttribute("data-hovered-id", "feature:cert:right")
  await expect(stage).toHaveAttribute("data-relation-lines", "0")
  await stage.hover({ position: await nodePoint(stage, "root") })
  await expect(stage).toHaveAttribute("data-relation-lines", "0")
  await page.mouse.move(0, 0)
  await expect(stage).toHaveAttribute("data-relation-lines", "0")

  // A folded far end stays off the canvas, so its relation is not drawn.
  await foldBadge(stage, "company:left")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await leaveNodes(stage)
  await expect(stage).toHaveAttribute("data-visible-nodes", "4")
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })
  await expect(stage).toHaveAttribute("data-relation-lines", "0")
  // The other end still ties to it, so pointing there brings the folded node
  // back on its own and the relation returns with it.
  await stage.hover({ position: await nodePoint(stage, "domain:right.test") })
  await expect(stage).toHaveAttribute("data-hovered-id", "domain:right.test")
  await expect(stage).toHaveAttribute("data-revealed-nodes", "1")
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")
  await expect(stage).toHaveAttribute("data-relation-lines", "1")
  await expect(stage).toHaveAttribute("data-highlighted-nodes", "4")
  // The target has no tie into that fold, so the branch folds again.
  await stage.hover({ position: await nodePoint(stage, "root") })
  await expect(stage).toHaveAttribute("data-revealed-nodes", "0")
  await expect(stage).toHaveAttribute("data-relation-lines", "0")
})

// Same-type folding hangs the clues under one group per kind. Folding the
// target then has to take those already-folded groups away as well.
test("EASM folds every branch of the target in same-type mode", async ({ page }) => {
  const title = `EASM fold target ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const created = await response.json()
  const nodes: EasmResult["nodes"] = [
    { id: "root", kind: "root", label: "Fold Enterprise" },
    { id: "company:fold", kind: "company", label: "Fold subsidiary" },
    { id: "domain:fold.test", kind: "domain", label: "fold.test" },
    { id: "domain:leaf-a.test", kind: "domain", label: "leaf-a.test" },
    { id: "domain:leaf-b.test", kind: "domain", label: "leaf-b.test" },
  ]
  await servePanel(page, created.thread.id, {
    schema_version: 1, title: nodes[0].label, collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes,
    edges: [
      { source: "root", target: "company:fold", confirmed: true },
      { source: "company:fold", target: "domain:fold.test", confirmed: true },
      { source: "domain:fold.test", target: "domain:leaf-a.test" },
      { source: "domain:fold.test", target: "domain:leaf-b.test" },
    ],
  }, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const panel = page.getByTestId("easm-task-panel")
  const stage = panel.getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })
  await panel.getByTestId("easm-merge-all").click()
  await expect(stage).toHaveAttribute("data-visible-nodes", "3")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "2")

  await foldBadge(stage, "root")
  await expect(stage).toHaveAttribute("data-visible-nodes", "1")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "3")

  await foldBadge(stage, "root")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "2")
  await expect.poll(async () => {
    await stage.hover({ position: await nodePoint(stage, "group:company") })
    return await stage.getAttribute("data-hovered-id")
  }).toBe("group:company")
  await stage.click({ position: await nodePoint(stage, "group:company") })
  const groupCard = panel.getByRole("dialog", { name: "Related organization", exact: true })
  await groupCard.getByRole("button", { name: nodes[1].label }).click()
  await expect(stage).toHaveAttribute("data-selected-id", nodes[1].id)
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await expect(panel.getByRole("dialog", { name: nodes[1].label })).toBeVisible()
  await expect.poll(() => stage.evaluate((element, id) => {
    const point = (element as GraphStage).__easmNodePoint?.(id)
    return point ? Math.hypot(point.x - element.clientWidth / 2, point.y - element.clientHeight / 2) : Infinity
  }, nodes[1].id)).toBeLessThan(8)
})

// Each type is shown, merged or hidden on its own. Hiding a type must say so
// on the canvas, and a search hit inside it offers the way back.
test("EASM hides or merges a single node type", async ({ page }) => {
  const title = `EASM kind modes ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const created = await response.json()
  const nodes: EasmResult["nodes"] = [
    { id: "root", kind: "root", label: "Kind Enterprise" },
    { id: "company:kind", kind: "company", label: "Kind subsidiary" },
    { id: "domain:kind.test", kind: "domain", label: "kind.test" },
    { id: "domain:leaf-a.test", kind: "domain", label: "leaf-a.test" },
    { id: "domain:leaf-b.test", kind: "domain", label: "leaf-b.test" },
  ]
  await servePanel(page, created.thread.id, {
    schema_version: 1, title: nodes[0].label, collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes,
    edges: [
      { source: "root", target: "company:kind", confirmed: true },
      { source: "company:kind", target: "domain:kind.test", confirmed: true },
      { source: "domain:kind.test", target: "domain:leaf-a.test" },
      { source: "domain:kind.test", target: "domain:leaf-b.test" },
    ],
  }, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const panel = page.getByTestId("easm-task-panel")
  const stage = panel.getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")

  // The type icon opens a two-item menu; the menu is portaled to the page.
  const domains = panel.getByRole("button", { name: "Primary domain" })
  async function choose(item: string) {
    await domains.click()
    await page.getByRole("menuitem", { name: item, exact: true }).click()
  }
  await choose("Hide")
  await expect(stage).toHaveAttribute("data-visible-nodes", "2")
  await expect(panel.getByTestId("easm-kind-status")).toContainText("1 type hidden")
  await expect(domains).toHaveAttribute("data-kind-mode", "hide")
  // The way back is one more toolbar button, not a label floating over the
  // graph: it sits in the graph actions, in line with and the size of Fit view,
  // and its name says what changed.
  const actions = panel.getByRole("group", { name: "Graph actions" })
  const reset = actions.getByRole("button", { name: "1 type hidden · select to reset", exact: true })
  await expect(reset).toBeVisible()
  await expect(panel.getByTestId("easm-kind-status").getByRole("status")).toHaveText("1 type hidden")
  const fitBox = await actions.getByRole("button", { name: "Fit view", exact: true }).boundingBox()
  const resetBox = await reset.boundingBox()
  expect(fitBox && resetBox).toBeTruthy()
  expect(Math.abs(resetBox!.y - fitBox!.y)).toBeLessThan(1)
  expect(Math.abs(resetBox!.height - fitBox!.height)).toBeLessThan(1)
  expect(resetBox!.x).toBeGreaterThan(fitBox!.x)

  const search = panel.getByRole("searchbox", { name: "Search assets or features" })
  await search.fill("leaf-b")
  await search.press("Enter")
  await expect(panel.getByTestId("easm-hidden-hit")).toContainText("Primary domain")
  await panel.getByRole("button", { name: "Show", exact: true }).click()
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")
  await expect(stage).toHaveAttribute("data-selected-id", "domain:leaf-b.test")
  await expect(panel.getByTestId("easm-kind-status")).toHaveCount(0)

  await choose("Hide")
  await search.press("Enter")
  await expect(panel.getByTestId("easm-hidden-hit")).toBeVisible()
  await choose("Show")
  await expect(domains).toHaveAttribute("data-kind-mode", "show")
  await expect(panel.getByTestId("easm-hidden-hit")).toHaveCount(0)

  await choose("Merge")
  // Root, the company and one folded domain group; the company keeps its place.
  await expect(stage).toHaveAttribute("data-visible-nodes", "3")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await expect(panel.getByTestId("easm-kind-status")).toContainText("1 type merged")
  // Hiding a merged type and showing it again keeps it merged.
  await choose("Hide")
  await expect(stage).toHaveAttribute("data-visible-nodes", "2")
  await choose("Show")
  await expect(stage).toHaveAttribute("data-visible-nodes", "3")
  await expect(domains).toHaveAttribute("data-kind-mode", "group")
  await panel.getByRole("button", { name: "1 type merged · select to reset", exact: true }).click()
  await expect(panel.getByTestId("easm-kind-status")).toHaveCount(0)
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")

  // Merge all undoes itself, so a second way back beside it would only make the
  // user choose between two buttons that do the same thing. Its slot stays
  // reserved, so the legend keeps its place while Reset comes and goes.
  const legend = panel.getByRole("group", { name: "Node types" })
  const before = await legend.boundingBox()
  await panel.getByTestId("easm-merge-all").click()
  await expect(panel.getByTestId("easm-merge-all")).toHaveAttribute("aria-pressed", "true")
  await expect(panel.getByTestId("easm-kind-status")).toHaveCount(0)
  expect(await legend.boundingBox()).toEqual(before)
  await panel.getByTestId("easm-merge-all").click()
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")
})

test("EASM remembers a fold while its child type is hidden and another branch folds", async ({ page }) => {
  const title = `EASM retains branch folds ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  await servePanel(page, thread.id, {
    schema_version: 1, title, collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes: [
      { id: "root", kind: "root", label: "Enterprise" },
      { id: "company:a", kind: "company", label: "Company A" },
      { id: "company:b", kind: "company", label: "Company B" },
      { id: "domain:a.test", kind: "domain", label: "a.test" },
      { id: "feature:cert:b", kind: "feature", featureKind: "cert", label: "Certificate B" },
    ],
    edges: [
      { source: "root", target: "company:a" }, { source: "root", target: "company:b" },
      { source: "company:a", target: "domain:a.test" }, { source: "company:b", target: "feature:cert:b" },
    ],
  }, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const panel = page.getByTestId("easm-task-panel")
  const stage = panel.getByTestId("easm-graph")
  const domains = panel.getByRole("button", { name: "Primary domain" })
  await expect(stage).toHaveAttribute("data-ready", "true")
  await foldBadge(stage, "company:a")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await domains.click()
  await page.getByRole("menuitem", { name: "Hide", exact: true }).click()
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "0")
  await foldBadge(stage, "company:b")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await domains.click()
  await page.getByRole("menuitem", { name: "Show", exact: true }).click()
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "2")
  await expect(stage).toHaveAttribute("data-visible-nodes", "3")
})

test("EASM keeps a saved domain distinct from its type group across batches", async ({ page }) => {
  const title = `EASM group identity ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const domain = { id: "group:domain", kind: "domain", label: "saved-member.test" } as const
  const root = { id: "root", kind: "root", label: "Group identity fixture" } as const
  const state: EasmResult = {
    schema_version: 1, title: root.label, collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes: [root, domain, { id: "cert", kind: "feature", featureKind: "cert", label: "Certificate" }],
    edges: [{ source: root.id, target: domain.id }, { source: domain.id, target: "cert" }],
  }
  const saved = await servePanel(page, thread.id, state, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const panel = page.getByTestId("easm-task-panel")
  const stage = panel.getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "0")
  await expect(stage).toHaveAttribute("data-visible-nodes", "3")

  await panel.getByRole("button", { name: "Primary domain" }).click()
  await page.getByRole("menuitem", { name: "Merge", exact: true }).click()
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await foldBadge(stage, "group:domain:1")
  await expect(stage).toHaveAttribute("data-visible-nodes", "4")

  // A later member takes the open group's drawing ID. The type stays open.
  const nextDomain = { id: "group:domain:1", kind: "domain", label: "new-member.test" } as const
  const nextState = { ...state, nodes: [...state.nodes, nextDomain], edges: [...state.edges, { source: root.id, target: nextDomain.id }] }
  await emit(page, {
    cursor: 2, thread_id: saved.thread_id, panel_id: saved.id, revision: 2,
    base_revision: 1, kind: "snapshot", state: nextState,
  })
  await expect(panel).toHaveAttribute("data-revision", "2")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "0")
  await expect(stage).toHaveAttribute("data-visible-nodes", "5")
  const search = panel.getByRole("searchbox", { name: "Search assets or features" })
  for (const member of [domain, nextDomain]) {
    await search.fill(member.label)
    await search.press("Enter")
    await expect(stage).toHaveAttribute("data-selected-id", member.id)
  }
})

test("EASM shows the first certificate source and hides detached clues after reopening", async ({ page }) => {
  const title = `EASM saved graph ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const created = await response.json()
  const saved = await servePanel(page, created.thread.id, savedEasmGraph, "finished")
  const panel = page.getByTestId("easm-task-panel")

  async function openConversation() {
    await page.getByTestId("dest-chats").click()
    await page.getByRole("button", { name: title, exact: true }).click()
    await expect(panel).toHaveAttribute("data-revision", String(saved.revision))
  }

  const stage = panel.getByTestId("easm-graph")
  async function expectRootedGraph(includesNextBatch: boolean) {
    await expect(stage).toHaveAttribute("data-ready", "true")
    const ids = updatedEasmGraph.nodes.map(({ id }) => id)
    await expect.poll(() => stage.evaluate((element, nodes) => nodes.filter((id) => (element as GraphStage).__easmNodePoint?.(id)), ids))
      .toEqual(includesNextBatch ? [...rootedEasmNodeIds, nextDomain.id] : rootedEasmNodeIds)
  }

  await page.goto("/")
  await openConversation()
  await expectRootedGraph(false)
  await expect(panel.getByText("Asset attention trend", { exact: false })).toHaveCount(0)
  await expect(panel.getByText("Supply chain / third-party components", { exact: false })).toHaveCount(0)
  await expect(panel.getByText(/cloud provider/i)).toHaveCount(0)
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })
  const card = panel.getByTestId("easm-node-card")
  await stage.click({ position: await nodePoint(stage, laterDomain.id) })
  await expect(card.getByRole("heading", { name: laterDomain.label, exact: true })).toBeVisible()
  await expect(card.getByText("No saved effective features")).toBeVisible()
  await expect(card.getByRole("button", { name: /certificate/i })).toHaveCount(0)
  await card.getByRole("button", { name: "Close node card" }).click()

  // Open the first source last, since opening the certificate zooms the graph.
  await stage.click({ position: await nodePoint(stage, firstDomain.id) })
  await expect(card.getByRole("heading", { name: firstDomain.label, exact: true })).toBeVisible()
  await card.getByRole("button", { name: firstCertificate.label, exact: true }).click()
  await expect(card.getByRole("heading", { name: firstCertificate.label, exact: true })).toBeVisible()
  await expect(card.getByText(firstCertificate.detail.serial, { exact: true })).toBeVisible()
  await card.getByRole("button", { name: "Close node card" }).click()

  saved.revision++
  saved.state = updatedEasmGraph
  await emit(page, {
    cursor: saved.revision, thread_id: saved.thread_id, panel_id: saved.id, revision: saved.revision, base_revision: saved.revision - 1,
    kind: "snapshot", state: saved.state, source_status: saved.source_status,
  })
  await expect(panel).toHaveAttribute("data-revision", "2")
  await expectRootedGraph(true)

  await page.reload()
  await openConversation()
  await expectRootedGraph(true)
})

// The producer stores structured evidence and step status only. The user must
// see matching loading indicators before the first data, then the graph and
// evidence worded in their language as the producer publishes results.
test("EASM renders the producer state, words evidence and follows step status", async ({ page }, info) => {
  const title = `EASM portrait ${Date.now()}`
  const created = await (await page.request.post("/api/threads", { data: { title } })).json()
  const thread = created.thread.id as string
  await servePanel(page, thread, {
    ...portrait, nodes: [], edges: [], summary: undefined,
    collection: { status: "running", steps: portrait.collection.steps.map((step) => ({ ...step, status: "pending" })) },
  })
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const panel = page.getByTestId("easm-task-panel")
  await expect(panel).toHaveAttribute("data-revision", "1")
  await expect(panel.getByRole("searchbox", { name: "Search assets or features" })).toHaveAttribute("placeholder", "Organization, domain or certificate")
  await expect(panel.getByRole("progressbar", { name: "Loading asset data", exact: true })).toBeVisible()
  await expect(panel.getByRole("progressbar", { name: "Loading asset attention trend" })).toBeVisible()
  await expect(panel.getByRole("progressbar", { name: "Loading supply chain components" })).toBeVisible()
  await expect(panel.getByText("Waiting for asset data")).toHaveCount(0)
  await panel.screenshot({ path: info.outputPath("easm-loading.png") })
  await panel.getByRole("button", { name: "Expand EASM", exact: true }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("progressbar", { name: "Loading asset data", exact: true })).toBeVisible()
  await expect(dialog.getByRole("progressbar", { name: "Loading asset attention trend" })).toBeVisible()
  await expect(dialog.getByRole("progressbar", { name: "Loading supply chain components" })).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(dialog).toBeHidden()

  await emit(page, { cursor: 2, thread_id: thread, panel_id: "easm-e2e", revision: 2, base_revision: 1, kind: "snapshot", state: portrait, source_status: "running" })
  await expect(panel).toHaveAttribute("data-revision", "2")
  await expect(panel.getByRole("progressbar", { name: "Loading asset data", exact: true })).toHaveCount(0)
  await expect(panel.getByText("120", { exact: true })).toBeVisible()
  await expect(panel.getByText("FOFA assets")).toBeVisible()
  await expect(panel.getByRole("progressbar", { name: "Loading asset attention trend" })).toBeVisible()
  await expect(panel.getByRole("progressbar", { name: "Loading supply chain components" })).toBeVisible()

  const stage = panel.getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  await expect(stage).toHaveAttribute("data-layout-moving", "false", { timeout: 20_000 })
  const point = await nodePoint(stage, "domain:fixture.test")
  await stage.click({ position: point })
  const card = panel.getByTestId("easm-node-card")
  await expect(card.getByRole("heading", { name: "fixture.test" })).toBeVisible()
  await expect(card.getByText("From organization lookup: Fixture Org")).toBeVisible()
  await expect(card.getByText("From ICP filing: FILING-1 (2026-01-02)")).toBeVisible()
  await card.getByRole("button", { name: "Close node card" }).click()

  await emit(page, {
    cursor: 3, thread_id: thread, panel_id: "easm-e2e", revision: 3, base_revision: 2, kind: "patch", source_status: "finished",
    operations: [
      { op: "replace", path: "/collection/status", value: "done" },
      { op: "replace", path: "/collection/steps/2/status", value: "done" },
      { op: "replace", path: "/collection/steps/3/status", value: "done" },
      { op: "replace", path: "/heat", value: [{ date: "2026-01-05", value: 0 }, { date: "2026-01-12", value: 0 }] },
    ],
  })
  await expect(panel).toHaveAttribute("data-revision", "3")
  await expect(panel.getByRole("progressbar")).toHaveCount(0)
  await expect(panel.getByTestId("easm-heat")).toBeVisible()
  const heatRegion = { name: "Asset attention trend", exact: true }
  const supplyRegion = { name: "Supply chain / third-party components", exact: true }
  await expect(panel.getByRole("region", supplyRegion)).toHaveCount(0)
  await expect(panel.getByText("Supply chain / third-party components", { exact: false })).toHaveCount(0)

  await expect(panel.getByRole("button", { name: /^Expand (EASM|knowledge graph)$/ })).toHaveCount(1)
  await panel.getByRole("button", { name: "Expand EASM", exact: true }).click()
  await expect(dialog.getByTestId("easm-heat")).toBeVisible()
  await expect(dialog.getByRole("region", supplyRegion)).toHaveCount(0)
  await expect(dialog.getByText("Supply chain / third-party components", { exact: false })).toHaveCount(0)

  // A later query can return components even when trend collection fails.
  await emit(page, {
    cursor: 4, thread_id: thread, panel_id: "easm-e2e", revision: 4, base_revision: 3, kind: "snapshot", source_status: "finished",
    state: {
      ...portrait,
      query: 'domain="fixture.test"',
      collection: { status: "done", steps: [{ id: "heat", status: "failed" }, { id: "components", status: "done" }] },
      components: [{ name: "Fixture component", count: 3 }],
    },
  })
  await expect(panel).toHaveAttribute("data-revision", "4")
  await expect(dialog.getByRole("region", heatRegion)).toHaveCount(0)
  await expect(dialog.getByText("Asset attention trend · Collection failed", { exact: true })).toHaveCount(0)
  await expect(dialog.getByRole("region", supplyRegion).getByText("Fixture component", { exact: true })).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(dialog).toBeHidden()
  await expect(panel.getByRole("region", heatRegion)).toHaveCount(0)
  await expect(panel.getByText("Asset attention trend · Collection failed", { exact: true })).toHaveCount(0)
  await expect(panel.getByRole("region", supplyRegion).getByText("Fixture component", { exact: true })).toBeVisible()
})

// The hosting providers follow the supply chain. Outside Chinese a provider
// keeps FOFA's spelling, even though the stored row carries the maintained
// Chinese name.
test("EASM lists hosting providers below the supply chain in the source spelling", async ({ page }) => {
  const title = `EASM clouds ${Date.now()}`
  const created = await (await page.request.post("/api/threads", { data: { title } })).json()
  const thread = created.thread.id as string
  await servePanel(page, thread, {
    ...portrait,
    collection: { status: "done", steps: [...portrait.collection.steps.map((step) => ({ ...step, status: "done" as const })), { id: "clouds", status: "done" }] },
    components: [{ name: "Fixture component", count: 3 }],
    clouds: [{ name: "akamai", display_name: "阿卡迈", category: "cdn", assets: 7, ips: 3, services: [{ name: "NGINX", count: 5 }] }],
  }, "finished")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const panel = page.getByTestId("easm-task-panel")
  const table = panel.getByTestId("easm-clouds")
  await expect(table).toBeVisible()
  const row = table.getByRole("row").nth(1)
  await expect(row).toContainText("akamai")
  await expect(row).not.toContainText("阿卡迈")
  await expect(row).toContainText("CDN")
  await expect(row).toContainText("NGINX 5")
  const supply = await panel.getByRole("heading", { name: "Supply chain / third-party components" }).boundingBox()
  const clouds = await panel.getByRole("heading", { name: "Cloud providers" }).boundingBox()
  expect(supply && clouds && clouds.y > supply.y).toBe(true)

  // A phone-width panel must not cut the service counts off: the cell wraps,
  // and a title tooltip cannot be read by tapping.
  await page.setViewportSize({ width: 390, height: 800 })
  const services = row.getByRole("cell").last()
  await expect(services).toContainText("NGINX 5")
  await expect.poll(async () => services.evaluate((cell) => cell.scrollWidth <= cell.clientWidth + 1)).toBe(true)
})

test("EASM hides an empty cloud card and keeps known providers after a failure", async ({ page }) => {
  const title = `EASM cloud collection ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const saved = await servePanel(page, thread.id, {
    ...portrait,
    collection: { status: "running", steps: [{ id: "clouds", status: "running" }] },
    clouds: [],
  })
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const panel = page.getByTestId("easm-task-panel")
  const cloudLoading = { name: "Loading cloud providers", exact: true }
  const cloudHeading = { name: "Cloud providers", exact: true }
  await expect(panel.getByRole("progressbar", cloudLoading)).toBeVisible()

  const dialog = page.getByRole("dialog", { name: /knowledge graph/i })
  await panel.getByRole("button", { name: "Expand EASM", exact: true }).click()
  await expect(dialog.getByRole("progressbar", cloudLoading)).toBeVisible()

  async function publishCloud(status: "done" | "failed" | "unavailable", clouds: EasmResult["clouds"] = []) {
    saved.state = { ...saved.state, collection: { status: "done", steps: [{ id: "clouds", status }] }, clouds }
    const base = saved.revision++
    saved.source_status = "finished"
    await emit(page, {
      cursor: saved.revision, thread_id: saved.thread_id, panel_id: saved.id, revision: saved.revision, base_revision: base,
      kind: "snapshot", state: saved.state, source_status: saved.source_status,
    })
    await expect(panel).toHaveAttribute("data-revision", String(saved.revision))
  }

  await publishCloud("done")
  await expect(dialog.getByRole("heading", cloudHeading)).toHaveCount(0)
  await page.keyboard.press("Escape")
  await expect(dialog).toBeHidden()
  await expect(panel.getByRole("heading", cloudHeading)).toHaveCount(0)
  await expect(panel.getByText(/cloud provider/i)).toHaveCount(0)

  await publishCloud("failed")
  await expect(panel.getByText(/cloud provider/i)).toHaveCount(0)
  await panel.getByRole("button", { name: "Expand EASM", exact: true }).click()
  await expect(dialog.getByRole("heading", cloudHeading)).toHaveCount(0)
  await expect(dialog.getByText(/cloud provider/i)).toHaveCount(0)

  await publishCloud("unavailable")
  await expect(dialog.getByText(/cloud provider/i)).toHaveCount(0)

  await publishCloud("failed", [{ name: "akamai", category: "cdn", assets: 7, ips: 3, services: [] }])
  await expect(dialog.getByTestId("easm-clouds").getByText("akamai", { exact: true })).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(dialog).toBeHidden()
  await expect(panel.getByTestId("easm-clouds").getByText("akamai", { exact: true })).toBeVisible()
})

test("EASM hides interrupted empty sections and gives the expanded graph the full width", async ({ page }) => {
  const title = `EASM interrupted ${Date.now()}`
  const created = await (await page.request.post("/api/threads", { data: { title } })).json()
  const thread = created.thread.id as string
  await servePanel(page, thread, {
    ...portrait, nodes: [], edges: [], summary: undefined,
    collection: { status: "interrupted", steps: [{ id: "heat", status: "interrupted" }, { id: "components", status: "interrupted" }, { id: "clouds", status: "interrupted" }] },
    clouds: [],
  }, "interrupted")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const panel = page.getByTestId("easm-task-panel")
  await expect(panel.getByText("No asset data", { exact: true })).toBeVisible()
  await expect(panel.getByRole("progressbar")).toHaveCount(0)
  await expect(panel.getByText(/collection interrupted/i)).toHaveCount(0)
  await expect(panel.getByRole("heading", { name: "Cloud providers", exact: true })).toHaveCount(0)
  await expect(panel.getByRole("region", { name: "Asset attention trend", exact: true })).toHaveCount(0)
  await expect(panel.getByRole("region", { name: "Supply chain / third-party components", exact: true })).toHaveCount(0)

  await panel.getByRole("button", { name: "Expand EASM", exact: true }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText(/collection interrupted/i)).toHaveCount(0)
  await expect(dialog.getByRole("heading", { name: "Cloud providers", exact: true })).toHaveCount(0)
  await expect(dialog.getByRole("region", { name: "Asset attention trend", exact: true })).toHaveCount(0)
  await expect(dialog.getByRole("region", { name: "Supply chain / third-party components", exact: true })).toHaveCount(0)
  const graph = dialog.getByRole("region", { name: "Knowledge graph", exact: true })
  await expect(graph).toBeVisible()
  await expect.poll(async () => {
    const [graphBox, dialogBox] = await Promise.all([graph.boundingBox(), dialog.boundingBox()])
    return graphBox && dialogBox ? graphBox.width / dialogBox.width : 0
  }).toBeGreaterThan(0.9)
})

// An engine restart interrupts a source in the middle of a collection. The
// state it published can still say a step is running. The host's receipt ends
// that wait without overwriting a different step's recorded unavailability.
test("EASM stops spinning when the host reports the source interrupted mid-collection", async ({ page }) => {
  const title = `EASM restarted ${Date.now()}`
  const created = await (await page.request.post("/api/threads", { data: { title } })).json()
  const thread = created.thread.id as string
  await servePanel(page, thread, {
    ...portrait, nodes: [], edges: [], summary: undefined,
    collection: { status: "running", steps: [{ id: "heat", status: "running" }, { id: "components", status: "unavailable" }, { id: "clouds", status: "running" }] },
    clouds: [],
  }, "interrupted")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const panel = page.getByTestId("easm-task-panel")
  await expect(panel.getByText("No asset data", { exact: true })).toBeVisible()
  await expect(panel.getByRole("progressbar")).toHaveCount(0)
  await expect(panel.getByText(/collection interrupted|source unavailable/i)).toHaveCount(0)
  await expect(panel.getByRole("region", { name: "Asset attention trend", exact: true })).toHaveCount(0)
  await expect(panel.getByRole("region", { name: "Supply chain / third-party components", exact: true })).toHaveCount(0)
  await expect(panel.getByRole("heading", { name: "Cloud providers", exact: true })).toHaveCount(0)
})

test("EASM clears a folded root when the subject changes within the same panel", async ({ page }) => {
  const title = `EASM subject change ${Date.now()}`
  const response = await page.request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  function portrait(subject: string, domain: string, registry?: string): EasmResult {
    return {
      schema_version: 1, title: subject, collection: { status: "done", steps: [] }, heat: [], components: [],
      nodes: [
        { id: "root", kind: "root", label: subject, detail: registry ? { registry_id: registry } : undefined },
        { id: domain, kind: "domain", label: domain },
      ],
      edges: [{ source: "root", target: domain, confirmed: true }],
    }
  }
  const saved = await servePanel(page, thread.id, portrait("First subject", "first.test"), "finished")
  async function publish(state: EasmResult) {
    saved.revision++
    saved.state = state
    await emit(page, {
      cursor: saved.revision, thread_id: saved.thread_id, panel_id: saved.id, revision: saved.revision,
      base_revision: saved.revision - 1, kind: "snapshot", state,
    })
  }

  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()

  const panel = page.getByTestId("easm-task-panel")
  const stage = panel.getByTestId("easm-graph")
  await expect(stage).toHaveAttribute("data-ready", "true")
  await expect(stage).toHaveAttribute("data-visible-nodes", "2")
  await foldBadge(stage, "root")
  await expect(stage).toHaveAttribute("data-visible-nodes", "1")

  // A later batch can add a registry identity and clues to the same subject.
  await publish(portrait("First subject", "first-later.test", "registry-a"))
  await expect(panel).toHaveAttribute("data-revision", "2")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "1")
  await expect(stage).toHaveAttribute("data-visible-nodes", "1")

  await publish(portrait("Second subject", "second.test", "registry-b"))
  await expect(panel.getByTestId("easm-panel-header")).toHaveText("Second subject")
  await expect(stage).toHaveAttribute("data-collapsed-nodes", "0")
  await expect(stage).toHaveAttribute("data-visible-nodes", "2")
})
