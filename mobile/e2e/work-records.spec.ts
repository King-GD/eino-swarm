import { expect, test, type Locator } from "@playwright/test"
import { readFileSync } from "node:fs"
import { writeFile } from "node:fs/promises"
import type { KindDef } from "../../frontend/src/lib/graph/types"
import { catalogGraph } from "../src/lib/mock-work-graph-catalog"

type GraphStage = HTMLDivElement & {
  __graphLinks?: () => { from: string; to: string; scope: boolean }[]
  __graphScene?: () => { id: string; x: number; y: number; badge?: { x: number; y: number } }[]
  __graphHidden?: () => string[]
}

test("paired phones open the work graph and honor the PC setting", async ({ page }, info) => {
  await page.addInitScript(() => {
    localStorage.setItem("zwai.phone.locale", "en")
    const prototype = CanvasRenderingContext2D.prototype
    const { clearRect, fillText } = prototype
    prototype.clearRect = function (...args) {
      ;(this.canvas as HTMLCanvasElement & { labels?: string[] }).labels = []
      clearRect.apply(this, args)
    }
    prototype.fillText = function (...args) {
      ;(this.canvas as HTMLCanvasElement & { labels?: string[] }).labels?.push(args[0])
      fillText.apply(this, args)
    }
  })
  await page.goto("/?mock=1&tick=0&graph=on")
  const entry = page.getByRole("button", { name: "Work records", exact: true })
  await entry.click()
  const panel = page.getByTestId("graph-panel")
  await expect(panel).toContainText("3 subjects · 2 links")
  // The real force-graph draws on a canvas; a blank one means the shared view broke on the phone.
  const canvas = panel.locator("canvas").first()
  await expect(canvas).toBeVisible()
  const labels = () => canvas.evaluate((el) => (el as HTMLCanvasElement & { labels?: string[] }).labels ?? [])
  // Clean default canvas like EASM: no permanent node labels or relationship text.
  await expect.poll(labels).toEqual([])
  const legend = panel.getByRole("list", { name: "Subject kinds" })
  await expect(legend).toBeVisible()
  const names = await legend.getByRole("listitem").locator("button").evaluateAll((items) =>
    items.map((item) => item.getAttribute("aria-label")))
  expect(names).toEqual(["Domain · 2", "org · 1"])
  const todos = panel.getByRole("list", { name: "To-dos" })
  await expect(todos.getByRole("listitem")).toHaveCount(2)
  const identify = todos.getByRole("button", { name: /Identify the organisation/ })
  const domains = todos.getByRole("button", { name: /List its domains/ })
  await expect(identify.getByText("Done", { exact: true })).toBeVisible()
  await expect(domains.getByText("Open", { exact: true })).toBeVisible()
  await domains.click()
  await expect(domains).toHaveAttribute("aria-pressed", "true")
  await writeFile(info.outputPath("phone-work-records.png"), await page.screenshot(), { mode: 0o600 })

  await page.getByRole("button", { name: "Back", exact: true }).click()
  await expect(page.getByTestId("transcript")).toBeVisible()
  await entry.click()
  await expect(panel).toContainText("3 subjects")

  await page.evaluate(() => {
    const url = new URL(location.href)
    url.searchParams.set("graph", "off")
    history.replaceState(null, "", url)
  })
  await expect(panel).toHaveCount(0)
  await expect(entry).toHaveCount(0)
  await expect(page.getByTestId("transcript")).toBeVisible()
})

// The force layout keeps moving after data arrives; wait for two frames where the
// actual plotted points barely move before recording evidence or tapping a badge.
async function waitForCanvasPaint(stage: Locator, count: number) {
  await expect.poll(() => stage.evaluate(async (el, expectedCount) => {
    const canvas = el.querySelector("canvas")
    const ctx = canvas?.getContext("2d")
    const scene = (el as GraphStage).__graphScene
    const before = scene?.()
    if (!canvas || !ctx || !scene || !canvas.clientWidth || !canvas.clientHeight ||
        !before || before.length !== expectedCount) return false
    await new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
    const after = scene()
    if (after.length !== before.length || after.some((point, i) => point.id !== before[i].id ||
      Math.hypot(point.x - before[i].x, point.y - before[i].y) > 0.75)) return false
    const anchor = after.find(({ id }) => id === "a-00-company")
    if (!anchor || anchor.x <= 0 || anchor.y <= 0 || anchor.x >= canvas.clientWidth || anchor.y >= canvas.clientHeight) return false
    return ctx.getImageData(
      Math.round(anchor.x * canvas.width / canvas.clientWidth),
      Math.round(anchor.y * canvas.height / canvas.clientHeight), 1, 1,
    ).data[3] > 0
  }, count), { timeout: 9_000 }).toBe(true)
}

test("a paired phone fits the full kind legend and folds the established branch by touch", async ({ page }, info) => {
  const { kinds } = JSON.parse(readFileSync(new URL("../../frontend/src/graph/kinds.json", import.meta.url), "utf8")) as { kinds: KindDef[] }
  const { subjects, links } = catalogGraph("catalog-acceptance")
  expect(new Set(subjects.map(({ kind }) => kind))).toEqual(new Set(kinds.map(({ id }) => id)))
  const names = kinds.map(({ id, name }) => `${name.en} · ${subjects.filter(({ kind }) => kind === id).length}`)
  const subjectIds = subjects.map(({ id }) => id).sort()
  const domainIds = subjects.filter(({ kind }) => kind === "domain").map(({ id }) => id).sort()
  const otherIds = subjects.filter(({ kind }) => kind === "other").map(({ id }) => id).sort()
  const scene = (stage: Locator) => stage.evaluate((el) => (el as GraphStage).__graphScene?.() ?? [])
  const hidden = (stage: Locator) => stage.evaluate((el) => ((el as GraphStage).__graphHidden?.() ?? []).sort())
  const legendOf = (region: Locator) => region.getByRole("list", { name: "Subject kinds" })
  const kind = (legend: Locator, id: string) => legend.locator(`[data-kind-menu="${id}"] > button`)

  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&graph=full-catalog")
  await page.getByRole("button", { name: "Work records", exact: true }).tap()
  const panel = page.getByTestId("graph-panel")
  const stage = panel.getByTestId("graph-stage")
  const legend = legendOf(panel)
  const buttons = legend.getByRole("button")
  await expect(panel).toContainText(`${subjects.length} subjects · ${links.length} links`)
  await expect(buttons).toHaveCount(kinds.length)
  await expect.poll(() => buttons.evaluateAll((items) => items.map((item) => item.getAttribute("aria-label")))).toEqual(names)
  await expect.poll(() => legend.locator("img").evaluateAll((images) =>
    images.filter((img) => img instanceof HTMLImageElement && img.complete && img.naturalWidth > 0).length)).toBe(kinds.length)
  const rows = await buttons.evaluateAll((items) => items.map((item) => item.getBoundingClientRect().top))
  expect(rows.at(-1)).toBeGreaterThan(rows[0])
  await expect(legend).toBeInViewport({ ratio: 0.95 })
  const linkLegend = await panel.getByRole("list", { name: "Link types" }).boundingBox()
  const drawing = await stage.boundingBox()
  expect(drawing!.y).toBeGreaterThanOrEqual(linkLegend!.y + linkLegend!.height)
  await expect.poll(async () => (await scene(stage)).map(({ id }) => id).sort()).toEqual(subjectIds)
  await waitForCanvasPaint(stage, subjectIds.length)
  await writeFile(info.outputPath("phone-full-catalog.png"), await page.screenshot(), { mode: 0o600 })

  const ip = kind(legend, "ip")
  await ip.tap()
  const ipMenu = legend.getByRole("menu", { name: "IP", exact: true })
  await expect(ipMenu).toBeInViewport({ ratio: 0.95 })
  await ip.tap()
  await expect(ipMenu).toHaveCount(0)
  const other = kind(legend, "other")
  await other.tap()
  const otherMenu = legend.getByRole("menu", { name: "Other", exact: true })
  await expect(otherMenu).toBeInViewport({ ratio: 0.95 })
  await otherMenu.getByRole("menuitem", { name: "Hide this subject kind" }).tap()
  await expect(other).toHaveAttribute("data-kind-mode", "hide")
  await expect.poll(() => hidden(stage)).toEqual(otherIds)
  await other.tap()
  await otherMenu.getByRole("menuitem", { name: "Show this subject kind again" }).tap()
  await expect.poll(() => hidden(stage)).toEqual([])

  await panel.getByRole("button", { name: "Full screen" }).tap()
  const expanded = page.getByRole("dialog", { name: "Work graph" })
  const fullStage = expanded.getByTestId("graph-stage")
  await waitForCanvasPaint(fullStage, subjectIds.length)
  await writeFile(info.outputPath("phone-full-catalog-expanded.png"), await page.screenshot(), { mode: 0o600 })
  const canvas = fullStage.locator("canvas")
  const badge = async () => (await scene(fullStage)).find(({ id }) => id === "a-domain-primary")?.badge
  const foldPoint = await badge()
  expect(foldPoint).toBeDefined()
  await canvas.tap({ position: foldPoint! })
  await expect.poll(() => hidden(fullStage)).toEqual(["a-app", "a-file-schema", "a-table", "a-url"])
  await fullStage.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await writeFile(info.outputPath("phone-full-catalog-folded.png"), await page.screenshot(), { mode: 0o600 })
  const unfoldPoint = await badge()
  expect(unfoldPoint).toBeDefined()
  await canvas.tap({ position: unfoldPoint! })
  await expect.poll(() => hidden(fullStage)).toEqual([])

  const fullLegend = legendOf(expanded)
  await kind(fullLegend, "domain").tap()
  await fullLegend.getByRole("menuitem", { name: "Merge this subject kind" }).tap()
  await expect(kind(fullLegend, "domain")).toHaveAttribute("data-kind-mode", "merge")
  await expect.poll(() => hidden(fullStage)).toEqual(domainIds)
  await expanded.getByRole("button", { name: "Close", exact: true }).tap()
  await expect(kind(legend, "domain")).toHaveAttribute("data-kind-mode", "merge")

  const mergeAll = panel.getByRole("button", { name: "Merge all kinds" })
  await expect(panel.getByRole("button", { name: "Show all kinds" })).toBeVisible()
  await mergeAll.tap()
  await expect(mergeAll).toHaveAttribute("aria-pressed", "true")
  // Merge-all itself undoes full merging, so Show all kinds stays hidden in its reserved slot.
  await expect(panel.getByRole("button", { name: "Show all kinds" })).toHaveCount(0)
  await expect.poll(async () => {
    const off = new Set(await hidden(stage))
    return (await scene(stage)).filter(({ id }) => !off.has(id)).length
  }).toBe(kinds.length)
  await mergeAll.tap()
  await expect(mergeAll).toHaveAttribute("aria-pressed", "false")
  await expect.poll(() => hidden(stage)).toEqual([])
  await expect.poll(async () => (await scene(stage)).map(({ id }) => id).sort()).toEqual(subjectIds)
})

test("a paired phone keeps the task graph selected after merging", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&graph=on")
  const entry = page.getByRole("button", { name: "Work records", exact: true })
  await entry.click()
  const scope = page.getByRole("combobox", { name: "Graph scope" })
  const merge = page.getByRole("button", { name: "Merge into project" })
  const panel = page.getByTestId("graph-panel")
  await expect(scope).toHaveCount(1)
  await expect(scope.getByRole("option")).toHaveText(["Current task", "Project graph"])
  await expect(scope).toHaveValue("task")
  await expect(panel).toContainText("3 subjects")
  await scope.selectOption({ label: "Project graph" })
  await expect(panel).toContainText("0 subjects")
  await expect(panel.getByRole("list", { name: "Subject kinds" })).toHaveCount(0)
  await expect(merge).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Replay into the graph" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Enrich from text" })).toHaveCount(0)

  await scope.selectOption({ label: "Current task" })
  await merge.click()
  await expect(page.getByText("Task graph merged into the project.")).toBeVisible()
  await expect(scope).toHaveValue("task")
  await expect(merge).toBeEnabled()
  await expect(panel).toContainText("3 subjects")
  await scope.selectOption({ label: "Project graph" })
  await expect(scope).toHaveValue("project")
  await expect(panel).toContainText("3 subjects")

  await page.getByRole("button", { name: "Back", exact: true }).click()
  await entry.click()
  await expect(scope).toHaveValue("task")
})

test("a paired phone can replay and enrich the selected task graph", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&graph=on")
  const entry = page.getByRole("button", { name: "Work records", exact: true })
  const back = page.getByRole("button", { name: "Back", exact: true })
  const replay = page.getByRole("button", { name: "Replay into the graph", exact: true })
  const enrich = page.getByRole("button", { name: "Enrich from text", exact: true })
  const panel = page.getByTestId("graph-panel")
  const original = panel.getByText("Identify the organisation", { exact: true })

  await entry.click()
  await expect(panel).toContainText("3 subjects")
  await expect(replay).toBeDisabled()
  await expect(enrich).toBeDisabled()
  await expect(page.getByRole("button", { name: "Subjects and relationships", exact: true })).toHaveCount(0)
  await back.click()
  await back.click()
  await page.getByRole("button", { name: "Open Sweep the unused exports", exact: true }).click()
  await entry.click()
  await expect(replay).toBeEnabled()
  await expect(enrich).toBeEnabled()

  const confirm = page.getByRole("dialog", { name: "This graph already has records" })
  await replay.click()
  await confirm.getByRole("button", { name: "Cancel", exact: true }).click()
  await expect(confirm).toHaveCount(0)
  await expect(original).toBeVisible()

  await replay.click()
  await confirm.getByRole("button", { name: "Write on the current graph" }).click()
  await expect(panel.getByText("Replay completed", { exact: true })).toBeVisible()
  await expect(original).toBeVisible()

  await enrich.click()
  await expect(panel.getByText("Semantic enrichment completed", { exact: true })).toBeVisible()
  await expect(original).toBeVisible()

  await replay.click()
  await confirm.getByRole("button", { name: "Clear, then write" }).click()
  await expect(panel.getByText("Rebuild completed", { exact: true })).toBeVisible()
  await expect(original).toHaveCount(0)
})

test("a capable paired host offers subjects and relationships beside semantic enrichment", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&graph=basic")
  await page.getByRole("button", { name: "Back", exact: true }).click()
  await page.getByRole("button", { name: "Open Sweep the unused exports", exact: true }).click()
  await page.getByRole("button", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  const main = page.getByRole("button", { name: "Enrich from text", exact: true })
  const subjects = page.getByRole("button", { name: "Subjects and relationships", exact: true })
  await expect(panel).toContainText("3 subjects · 2 links")
  await main.click()
  await expect(panel.getByText("Semantic enrichment completed", { exact: true })).toBeVisible()
  await expect(panel).toContainText("3 subjects · 2 links")
  await subjects.click()
  await expect(panel).toContainText("3 subjects · 3 links")
})

test("a paired phone keeps disconnected findings visible in both task and project graphs", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&graph=split")
  await page.getByRole("button", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  const stage = panel.getByTestId("graph-stage")
  const graphScope = page.getByRole("combobox", { name: "Graph scope", exact: true })

  for (const scope of ["task", "project"]) {
    await expect(graphScope).toHaveValue(scope)
    await expect(panel).toContainText("4 subjects · 2 links")
    await expect.poll(() => stage.evaluate((el) => (el as GraphStage).__graphScene?.().map(({ id }) => id).sort())).toEqual(["s1", "s2", "s3", "s4"])
    await expect.poll(() => stage.evaluate((el) => (el as GraphStage).__graphLinks?.())).toEqual([
      { from: "s1", to: "s2", scope: false }, { from: "s1", to: "s3", scope: false },
    ])
    if (scope === "task") {
      await page.getByRole("button", { name: "Merge into project" }).click()
      await page.getByText("Task graph merged into the project.").waitFor()
      await graphScope.selectOption("project")
    }
  }
})

test("an older PC that cannot send the graph offers the update path", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&graph=large")
  await page.getByRole("button", { name: "Work records", exact: true }).click()
  await expect(page.getByRole("alert")).toContainText("Update the PC app")
})

test("a few subjects with long results load across multiple graph frames", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&graph=chunked")
  await page.getByRole("button", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  await expect(panel).toContainText("3 subjects · 2 links")
  const todos = panel.getByRole("list", { name: "To-dos" })
  await expect(todos.getByRole("listitem")).toHaveCount(6)
  await expect(todos.getByRole("listitem").last()).toContainText("Final evidence detail")
  await expect(page.getByRole("alert")).toHaveCount(0)
})

test("paired phone saves and undoes one selected durable message and disowns a stale correction", async ({ page }, info) => {
  await page.setViewportSize({ width: 320, height: 640 })
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&graph=correction")
  const transcript = page.getByTestId("transcript")
  const quote = "The labelled sample is ready."
  const prompt = `${quote} 记录：${quote}`
  const input = page.getByRole("textbox", { name: "Message", exact: true })
  await input.fill(prompt)
  await page.getByRole("button", { name: /^(Send|Follow-up)$/ }).click()
  const original = transcript.getByText(prompt, { exact: true })
  const work = page.getByRole("button", { name: "Work records", exact: true })
  const editor = page.getByRole("dialog", { name: "Update work records" })
  const panel = page.getByTestId("graph-panel")

  const openFromSelection = async () => {
    await original.scrollIntoViewIfNeeded()
    await original.evaluate((element, excerpt) => {
      const text = element.firstChild!
      const start = text.textContent!.lastIndexOf(excerpt)
      const range = document.createRange()
      range.setStart(text, start)
      range.setEnd(text, start + excerpt.length)
      window.getSelection()?.removeAllRanges()
      window.getSelection()?.addRange(range)
      document.dispatchEvent(new Event("selectionchange"))
    }, quote)
    const toolbar = page.getByRole("toolbar", { name: "Selected text actions" })
    await expect(toolbar.getByRole("button", { name: "Add to chat" })).toBeVisible()
    const correction = toolbar.getByRole("button", { name: "Fix graph", exact: true })
    await expect(correction).toBeInViewport()
    await expect(correction).toHaveText("Fix graph")
    await correction.tap()
    const source = editor.getByRole("region", { name: "Original message excerpt" })
    await expect(source.getByText(quote, { exact: true })).toBeVisible()
    await expect(source.getByRole("textbox")).toHaveCount(0)
    await editor.getByRole("combobox", { name: "Subject", exact: true }).selectOption("s1")
    await editor.getByRole("combobox", { name: "Object", exact: true }).selectOption("s2")
    await editor.getByRole("textbox", { name: "Relationship", exact: true }).fill("tracks")
  }

  await openFromSelection()
  const save = editor.getByRole("button", { name: "Save", exact: true })
  await expect(save).toBeInViewport()
  await expect(editor.getByRole("button", { name: "Cancel", exact: true })).toBeInViewport()
  await page.screenshot({ path: info.outputPath("selected-graph-correction.png") })
  await save.click()
  await expect(page.getByText("Work records updated.", { exact: true })).toBeVisible()
  await expect(panel).toContainText("3 subjects · 3 links")
  await page.getByRole("button", { name: "Undo", exact: true }).click()
  await expect(page.getByText("Work record change undone.", { exact: true })).toBeVisible()
  await expect(panel).toContainText("3 subjects · 2 links")
  await page.getByRole("button", { name: "Back", exact: true }).click()

  await openFromSelection()
  await page.evaluate(() => {
    const url = new URL(location.href)
    url.searchParams.set("graph_generation", "2")
    history.replaceState(null, "", url)
  })
  await expect(editor).toHaveCount(0)
  await expect(transcript).toBeVisible()
  await work.click()
  await expect(panel).toContainText("3 subjects · 2 links")
})
