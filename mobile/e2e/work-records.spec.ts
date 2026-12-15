import { expect, test, type Page } from "@playwright/test"
import { writeFile } from "node:fs/promises"

type GraphStage = HTMLDivElement & {
  __graphLinks?: () => { from: string; to: string; scope: boolean }[]
  __graphScene?: () => { id: string; x: number; y: number }[]
}

// Call the same dispatcher as the native Android activity.
const androidBack = (page: Page) => page.evaluate(() =>
  (window as Window & { __zwaiAndroidBack?: () => boolean }).__zwaiAndroidBack?.())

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
  const labels = () => canvas.evaluate((el) => [...((el as HTMLCanvasElement & { labels?: string[] }).labels ?? [])].sort())
  // This sparse graph fits the anchor and three subjects. Wait for a
  // painted frame and reject any extra text such as relationship names.
  await expect.poll(labels).toEqual(["Current task", "Example Org", "example.test", "old.example.test"])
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

for (const fullscreen of [false, true]) {
  test(`Android Back closes the kind menu before leaving ${fullscreen ? "the full-screen graph" : "work records"}`, async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
    await page.goto("/?mock=1&tick=0&graph=on")
    await page.getByRole("button", { name: "Work records", exact: true }).tap()

    const panel = page.getByTestId("graph-panel")
    const dialog = page.getByRole("dialog", { name: "Work graph" })
    if (fullscreen) await panel.getByRole("button", { name: "Full screen" }).tap()
    const graph = fullscreen ? dialog : panel
    await graph.getByRole("button", { name: "Domain · 2", exact: true }).tap()
    const menu = page.getByRole("menu", { name: /^Domain(?: · 2)?$/ })
    await expect(menu).toBeVisible()

    expect(await androidBack(page)).toBe(true)
    await expect(menu).toHaveCount(0)
    await expect(graph).toBeVisible()

    expect(await androidBack(page)).toBe(true)
    if (fullscreen) {
      await expect(dialog).toHaveCount(0)
      await expect(panel).toBeVisible()
      expect(await androidBack(page)).toBe(true)
    }
    await expect(panel).toHaveCount(0)
    await expect(page.getByTestId("transcript")).toBeVisible()
  })
}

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
  await expect(confirm).toBeVisible()
  expect(await androidBack(page)).toBe(true)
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

  await panel.getByRole("button", { name: "Full screen" }).click()
  const graph = page.getByRole("dialog", { name: "Work graph" })
  const stage = graph.getByTestId("graph-stage")
  const edit = graph.getByRole("region", { name: "Relationships" }).getByRole("button", { name: "Update work records" })
  await expect(async () => {
    const node = await stage.evaluate((el) => (el as GraphStage).__graphScene?.().find(({ id }) => id === "s1"))
    if (!node) throw new Error("Expected the graph to place the organisation node")
    await stage.locator("canvas").click({ position: { x: node.x, y: node.y }, timeout: 1000 })
    await expect(edit).toBeVisible({ timeout: 500 })
  }).toPass({ timeout: 6000 })

  for (const dismiss of [() => editor.getByRole("button", { name: "Cancel", exact: true }).click(), async () => {
    expect(await androidBack(page)).toBe(true)
  }]) {
    await edit.click()
    await expect(editor).toBeVisible()
    await dismiss()
    await expect(editor).toBeHidden()
    await expect(graph).toBeVisible()
  }
  // Closing a correction must leave fullscreen above the Work records screen.
  expect(await androidBack(page)).toBe(true)
  await expect(graph).toBeHidden()
  await expect(panel).toBeVisible()

  await page.getByRole("button", { name: "Undo", exact: true }).click()
  await expect(page.getByText("Work record change undone.", { exact: true })).toBeVisible()
  await expect(panel).toContainText("3 subjects · 2 links")
  expect(await androidBack(page)).toBe(true)
  await expect(transcript).toBeVisible()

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
