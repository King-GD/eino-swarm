import { readFileSync, statSync, utimesSync, writeFileSync } from "node:fs"
import { join } from "node:path"
import { expect, test, type Page } from "@playwright/test"

import { zipStore } from "../src/lib/documents/zip-store"
import { previewAudioBytes } from "./fixtures/preview-audio"
import { expectEditorText, freshConversation, openConversationList, openFiles, openSidePanel, send, waitForIdle } from "./session"
import { restoreServerThemeAfterEach } from "./theme"

// The Markdown preview case switches to dark through the app menu.
restoreServerThemeAfterEach()

const imageBytes = readFileSync(new URL("./fixtures/preview-landscape.png", import.meta.url))

async function upload(page: Page, threadId: string, name: string, bytes: Buffer, mimeType = "text/plain") {
  const response = await page.request.post(`/api/threads/${threadId}/files`, {
    multipart: { files: { name, mimeType, buffer: bytes } },
  })
  expect(response.ok()).toBe(true)
  const { files } = await response.json()
  return files[0].rel_path as string
}

async function workspace(page: Page, title: string, name: string, bytes: Buffer, mimeType?: string) {
  const created = await page.request.post("/api/threads", { data: { title } })
  expect(created.ok()).toBe(true)
  const { thread } = await created.json()
  const path = await upload(page, thread.id, name, bytes, mimeType)
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await openConversationList(page)
  await page.getByRole("button", { name: title, exact: true }).click()
  const tree = (await openFiles(page)).getByTestId("file-tree")
  await tree.getByRole("treeitem", { name: "Uploads", exact: true }).click()
  await expect(tree.getByRole("treeitem", { name, exact: true })).toBeVisible()
  return { threadId: thread.id as string, path, tree }
}

test("opens Markdown from Files with rendered content, source and keyboard return", async ({ page }, info) => {
  const source = "# Preview fixture\n\nReadable **document**.\n\n| Item | State |\n| --- | --- |\n| Alpha | Ready |\n\n```go\nfunc main() {}\n```\n"
  const { tree } = await workspace(page, info.title, "guide.md", Buffer.from(source))
  const row = tree.getByRole("treeitem", { name: "guide.md", exact: true })
  await row.click()
  const preview = page.getByTestId("file-preview")
  await expect(preview).toBeVisible()
  await expect(preview.getByRole("heading", { name: "Preview fixture", exact: true })).toBeVisible()
  await expect(preview.getByRole("table")).toContainText("Alpha")
  await expect(preview.locator("code.language-go span", { hasText: /^func$/ })).toBeVisible()
  await preview.getByRole("button", { name: "Source", exact: true }).click()
  await expect(preview.getByRole("heading", { name: "Preview fixture", exact: true })).toHaveCount(0)
  await expect(preview.locator("pre")).toHaveText(source)
  await preview.getByRole("button", { name: "Preview", exact: true }).click()
  await expect(preview.getByRole("heading", { name: "Preview fixture", exact: true })).toBeVisible()
  await expect(preview).toHaveCSS("opacity", "1")
  writeFileSync(info.outputPath("markdown-preview.png"), await page.screenshot(), { mode: 0o600 })
  await page.keyboard.press("Escape")
  await expect(preview).toBeHidden()
  await expect(tree).toBeFocused()
  await tree.press("Enter")
  await expect(preview.getByRole("heading", { name: "Preview fixture", exact: true })).toBeVisible()
  await page.keyboard.press("Escape")
  const root = page.locator("html")
  if (!await root.evaluate((element) => element.classList.contains("dark"))) {
    await page.getByRole("button", { name: "App menu" }).click()
    await page.getByRole("menuitem", { name: "Switch theme" }).click()
  }
  await expect(root).toHaveClass(/dark/)
  await row.click()
  await expect(preview.getByRole("heading", { name: "Preview fixture", exact: true })).toBeVisible()
  await expect(preview).toHaveCSS("opacity", "1")
  writeFileSync(info.outputPath("markdown-preview-dark.png"), await page.screenshot(), { mode: 0o600 })
})

test("shows SVG as source without executing workspace content", async ({ page }, info) => {
  const source = '<svg xmlns="http://www.w3.org/2000/svg" onload="window.__previewExecuted = true"><text>document</text></svg>'
  const { tree } = await workspace(page, info.title, "document.svg", Buffer.from(source), "image/svg+xml")
  await tree.getByRole("treeitem", { name: "document.svg", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.locator("pre")).toHaveText(source)
  await expect(preview.locator("iframe, object, img, script")).toHaveCount(0)
  expect(await page.evaluate(() => (window as Window & { __previewExecuted?: boolean }).__previewExecuted)).toBeUndefined()
})

test("renders HTML in a sandboxed artifact and keeps its source", async ({ page }, info) => {
  const source = '<p id="preview-script-target">document</p><script>parent.__previewExecuted = true</script>'
  const { tree } = await workspace(page, info.title, "page.html", Buffer.from(source), "text/html")
  await tree.getByRole("treeitem", { name: "page.html", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  const frame = preview.frameLocator('[data-testid="html-artifact"]')
  await expect(frame.locator("#preview-script-target")).toHaveText("document")
  await expect(preview.locator('[data-testid="html-artifact"]')).toHaveAttribute("sandbox", "allow-scripts allow-forms allow-modals")
  expect(await page.evaluate(() => (window as Window & { __previewExecuted?: boolean }).__previewExecuted)).toBeUndefined()
  await preview.getByRole("button", { name: "Source", exact: true }).click()
  await expect(preview.locator("pre")).toHaveText(source)
})

test("renders a CSV file as a table", async ({ page }, info) => {
  const source = "Item,Count\nAlpha,2\n"
  const { tree } = await workspace(page, info.title, "data.csv", Buffer.from(source), "text/csv")
  await tree.getByRole("treeitem", { name: "data.csv", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByRole("columnheader", { name: "Item", exact: true })).toBeVisible()
  await expect(preview.getByRole("cell", { name: "Alpha", exact: true })).toBeVisible()
  await preview.getByRole("button", { name: "Source", exact: true }).click()
  await expect(preview.locator("pre")).toHaveText(source)
})

test("browses DuckDB tables over byte ranges without executing views", async ({ page }, info) => {
  const fixture = readFileSync(new URL("./fixtures/preview.duckdb", import.meta.url))
  const name = "orders #1.DUCKDB"
  const { tree, threadId, path } = await workspace(page, info.title, name, fixture)
  const ranges: (string | undefined)[] = []
  page.context().on("request", (request) => {
    if (request.method() === "GET" && request.url().includes("/download/")) ranges.push(request.headers().range)
  })
  await tree.getByRole("treeitem", { name, exact: true }).click()
  const preview = page.getByTestId("file-preview")
  const table = preview.getByRole("combobox", { name: "Table" })
  await expect(table.locator("option")).toHaveText(["main.records", "main.vacant", 'other.schema.quoted"table'])
  await expect(preview.getByRole("columnheader").filter({ hasText: "BIGINT" })).toContainText("id")
  await expect(preview.getByRole("cell", { name: "9007199254740993" })).toBeVisible()
  await expect(preview.getByText("<em>数据</em>")).toBeVisible()
  await expect(preview.getByRole("cell", { name: "NULL" })).toHaveCount(50)
  await expect(preview.getByText("Rows 1–50 of 53")).toBeVisible()
  const longValue = preview.getByText("x".repeat(512) + "…").first()
  await expect(longValue).toBeVisible()
  writeFileSync(info.outputPath("duckdb.png"), await page.screenshot(), { mode: 0o600 })
  const collapsed = await longValue.evaluate((el) => el.clientHeight)
  await longValue.click()
  await expect.poll(() => longValue.evaluate((el) => el.clientHeight)).toBeGreaterThan(collapsed)
  await preview.getByRole("button", { name: "Next page" }).click()
  await expect(preview.getByText("item 52")).toBeVisible()
  await expect(preview.getByText("Rows 51–53 of 53")).toBeVisible()
  await expect(preview.getByRole("button", { name: "Next page" })).toBeDisabled()
  await preview.getByRole("button", { name: "Previous page" }).click()
  await expect(preview.getByText("<em>数据</em>")).toBeVisible()
  await table.selectOption({ label: "main.vacant" })
  await expect(preview.getByText("This table is empty.")).toBeVisible()
  await expect(preview.getByText("0 rows")).toBeVisible()
  await expect(preview.getByText("DECIMAL(10,2)")).toBeVisible()
  await table.selectOption({ index: 2 })
  await expect(preview.getByText("2025-04-02")).toBeVisible()
  await expect(preview.getByText("Rows 1–1 of 1")).toBeVisible()
  await preview.getByRole("button", { name: "Refresh" }).click()
  await expect(preview.getByText("<em>数据</em>")).toBeVisible()
  expect(ranges.length).toBeGreaterThan(2)
  expect(ranges.every((value) => value?.startsWith("bytes="))).toBe(true)
  const download = await page.request.get(`/api/threads/${threadId}/download/${path.split("/").map(encodeURIComponent).join("/")}`)
  expect((await download.body()).equals(fixture)).toBe(true)
})

test("queries DuckDB with full-result NULL rates and resets on table change", async ({ page }, info) => {
  const fixture = readFileSync(new URL("./fixtures/preview.duckdb", import.meta.url))
  const name = "stats.duckdb"
  const { tree } = await workspace(page, info.title, name, fixture)
  await tree.getByRole("treeitem", { name, exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByText("Rows 1–50 of 53")).toBeVisible()
  await preview.getByRole("button", { name: "NULL rates" }).click()
  const column = (name: string) => preview.getByRole("columnheader").filter({ hasText: name })
  await expect(column("missing")).toContainText("NULL 53 · 100%")
  await expect(column("label")).toContainText("NULL 0 · 0%")
  await preview.getByRole("button", { name: "SQL" }).click()
  const editor = preview.getByRole("textbox", { name: "SQL query" })
  await expect(editor).toHaveValue('SELECT * FROM "main"."records"')
  await editor.fill(`WITH src AS (SELECT * FROM records WHERE label LIKE 'item %')
SELECT label, CASE WHEN label = 'item 52' THEN NULL ELSE '' END AS "a'b"
FROM src ORDER BY id;`)
  await editor.press("Control+Enter")
  await expect(preview.getByText("Result rows 1–50 of 52")).toBeVisible()
  await expect(preview.getByText("Selected table: 53 rows")).toBeVisible()
  await expect(column("a'b")).toContainText("NULL 1 · 1.92%")
  await expect(preview.getByRole("cell", { name: "NULL" })).toHaveCount(0)
  writeFileSync(info.outputPath("duckdb-query.png"), await page.screenshot(), { mode: 0o600 })
  await preview.getByRole("button", { name: "Next page" }).click()
  await expect(preview.getByText("Result rows 51–52 of 52")).toBeVisible()
  await expect(preview.getByRole("cell", { name: "NULL" })).toHaveCount(1)
  await expect(column("a'b")).toContainText("NULL 1 · 1.92%")
  await editor.fill("WHERE missing IS NOT NULL")
  await preview.getByRole("button", { name: "Run query" }).click()
  await expect(preview.getByText("No matching rows.")).toBeVisible()
  await expect(column("missing")).toContainText("NULL 0 · —")
  await expect(preview.getByRole("button", { name: "Next page" })).toBeDisabled()
  await preview.getByRole("button", { name: "Reset" }).click()
  await expect(preview.getByText("Rows 1–50 of 53")).toBeVisible()
  await editor.fill("WHERE false")
  await preview.getByRole("combobox").selectOption({ index: 2 })
  await expect(editor).toHaveValue('SELECT * FROM "other.schema"."quoted""table"')
  await preview.getByRole("button", { name: "Run query" }).click()
  await expect(preview.getByText("Result rows 1–1 of 1")).toBeVisible()
  await expect(preview.getByText("2025-04-02")).toBeVisible()
})

test("rejects writes, multiple statements and external reads in DuckDB SQL", async ({ page }, info) => {
  const fixture = readFileSync(new URL("./fixtures/preview.duckdb", import.meta.url))
  const name = "readonly.duckdb"
  const { tree, threadId, path } = await workspace(page, info.title, name, fixture)
  await tree.getByRole("treeitem", { name, exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await preview.getByRole("button", { name: "SQL" }).click()
  const editor = preview.getByRole("textbox", { name: "SQL query" })
  const run = preview.getByRole("button", { name: "Run query" })
  const external: string[] = []
  await page.context().route("**/forbidden.csv", route => {
    external.push(route.request().url())
    return route.abort()
  })
  for (const sql of ["DELETE FROM records", "SELECT 1; SELECT 2", "SET enable_external_access=true",
    `SELECT * FROM read_csv('${new URL("/forbidden.csv", page.url())}')`, "SELECT unknown_col FROM records"]) {
    await editor.fill(sql)
    await run.click()
    await expect(preview.getByRole("alert")).toContainText("Query failed")
    await expect(editor).toHaveValue(sql)
  }
  expect(external).toEqual([])
  await expect(preview.locator("pre")).toContainText("unknown_col")
  await editor.fill("SELECT 'a;''b' AS value FROM records LIMIT 1;")
  await run.click()
  await expect(preview.getByRole("cell", { name: "a;'b" })).toBeVisible()
  const download = await page.request.get(`/api/threads/${threadId}/download/${path}`)
  expect((await download.body()).equals(fixture)).toBe(true)
})

test("reloads a replaced DuckDB at the same path while paging", async ({ page }, info) => {
  const fixture = readFileSync(new URL("./fixtures/preview.duckdb", import.meta.url))
  const updated = readFileSync(new URL("./fixtures/preview-updated.duckdb", import.meta.url))
  expect(updated.length).toBe(fixture.length)
  const workers = new Set<string>()
  page.on("worker", worker => {
    if (worker.url().includes("duckdb-browser")) workers.add(worker.url())
  })
  const activeReaders = () => page.workers().filter(worker => workers.has(worker.url()))
  const name = "changing.duckdb"
  const { tree, threadId, path } = await workspace(page, info.title, name, fixture)
  const listing = await (await page.request.get(`/api/threads/${threadId}/files`)).json()
  const filename = join(listing.workspace, path)
  await tree.getByRole("treeitem", { name, exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByText("item 49")).toBeVisible()
  expect(workers.size).toBeGreaterThan(0)
  await expect.poll(activeReaders).toHaveLength(0)
  const before = statSync(filename)
  writeFileSync(filename, updated)
  utimesSync(filename, before.atime, before.mtime)
  await preview.getByRole("button", { name: "Next page" }).click()
  await expect(preview.getByText("changed 52")).toBeVisible()
  await expect.poll(activeReaders).toHaveLength(0)
  const table = preview.getByRole("combobox", { name: "Table" })
  await expect(table.locator("option:checked")).toHaveText("main.records")
  await expect(table.locator("option")).toHaveText(["main.added", "main.records"])
  writeFileSync(filename, readFileSync(new URL("./fixtures/preview-empty.duckdb", import.meta.url)))
  await table.selectOption({ label: "main.added" })
  await expect(preview.getByText("No stored tables in this database.")).toBeVisible()
})

test("discards a DuckDB read if the file changes before the final header check", async ({ page }, info) => {
  const fixture = readFileSync(new URL("./fixtures/preview.duckdb", import.meta.url))
  const updated = readFileSync(new URL("./fixtures/preview-updated.duckdb", import.meta.url))
  const name = "saving.duckdb"
  const { tree, threadId, path } = await workspace(page, info.title, name, fixture)
  const listing = await (await page.request.get(`/api/threads/${threadId}/files`)).json()
  const filename = join(listing.workspace, path)
  let checks = 0
  await page.route("**/download/**", async route => {
    const request = route.request()
    if (request.resourceType() === "fetch" && request.headers().range === "bytes=0-12287") {
      if (++checks === 2) writeFileSync(filename, updated)
    }
    await route.continue()
  })
  await tree.getByRole("treeitem", { name, exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByRole("cell", { name: "42" })).toBeVisible()
  await expect(preview.getByText("Rows 1–1 of 1")).toBeVisible()
  await expect(preview.getByRole("combobox")).toHaveValue("0")
  await expect(preview.getByText("item 49")).toHaveCount(0)
  expect(checks).toBe(4)
})

test("opens a legacy DuckDB database without stored tables in a narrow window", async ({ page }, info) => {
  const fixture = readFileSync(new URL("./fixtures/preview-empty.duckdb", import.meta.url))
  await page.setViewportSize({ width: 1024, height: 720 })
  const { tree } = await workspace(page, info.title, "empty.db", fixture)
  await tree.getByRole("treeitem", { name: "empty.db", exact: true }).click()
  await expect(page.getByTestId("file-preview").getByText("No stored tables in this database.")).toBeVisible()
})

test("retains download for an invalid DuckDB file", async ({ page }, info) => {
  const { tree } = await workspace(page, info.title, "broken.duckdb", Buffer.from("12345678DUCKinvalid"))
  await tree.getByRole("treeitem", { name: "broken.duckdb", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByRole("alert")).toContainText("DuckDB")
  await expect(preview.getByRole("link", { name: "Download" })).toBeVisible()
})

test("renders a DOCX heading", async ({ page }, info) => {
  const bytes = Buffer.from(zipStore([{
    name: "word/document.xml",
    data: '<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Preview title</w:t></w:r></w:p></w:body></w:document>',
  }]))
  const { tree } = await workspace(page, info.title, "note.docx", bytes, "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
  await tree.getByRole("treeitem", { name: "note.docx", exact: true }).click()
  await expect(page.getByTestId("file-preview").getByRole("heading", { name: "Preview title", exact: true })).toBeVisible()
})

test("plays workspace audio and stops it when the preview closes", async ({ page }, info) => {
  const name = "recording.wav"
  const bytes = Buffer.from(previewAudioBytes())
  const { tree } = await workspace(page, info.title, name, bytes, "audio/wav")
  const row = tree.getByRole("treeitem", { name, exact: true })
  await row.click()
  const preview = page.getByTestId("file-preview")
  const play = preview.getByRole("button", { name: "Play", exact: true })
  await expect(play).toBeVisible()
  await expect(preview.locator("audio")).not.toHaveAttribute("src")
  const player = preview.locator("audio[controls]").and(preview.getByLabel(name, { exact: true }))
  const downloading = page.waitForEvent("download")
  await preview.getByRole("link", { name: "Download", exact: true }).click()
  const download = await downloading
  expect(download.suggestedFilename()).toBe(name)
  expect(readFileSync((await download.path())!)).toEqual(bytes)

  await play.click()
  await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.duration)).toBe(4)
  await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.currentTime)).toBeGreaterThan(0)
  await player.click({ position: { x: 23, y: 27 } })
  await expect(player).toHaveJSProperty("paused", true)
  await player.evaluate((audio: HTMLAudioElement) => { audio.currentTime = 2 })
  await expect(player).toHaveJSProperty("currentTime", 2)
  await player.click({ position: { x: 23, y: 27 } })
  await expect(player).toHaveJSProperty("paused", false)
  const playing = await player.elementHandle()
  // Native media controls handle their own keyboard events while focused.
  await preview.getByRole("button", { name: "Close", exact: true }).click()
  await expect(preview).toHaveCount(0)
  await expect(tree).toBeFocused()
  await expect.poll(() => playing!.evaluate((audio: HTMLAudioElement) => [audio.paused, audio.ended])).toEqual([true, false])
  await tree.press("Enter")
  await expect(play).toBeVisible()
  await expect(preview.locator("audio")).not.toHaveAttribute("src")
})

test("streams the AAC M4A preview from the real download handler", async ({ page }, info) => {
  const name = "中文朗读.m4a"
  const bytes = readFileSync(new URL("./fixtures/preview-recording.m4a", import.meta.url))
  const { tree } = await workspace(page, info.title, name, bytes, "audio/mp4")
  const canDecode = await page.evaluate(() => Boolean(document.createElement("audio").canPlayType('audio/mp4; codecs="mp4a.40.2"')))
  await tree.getByRole("treeitem", { name, exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.locator("audio")).not.toHaveAttribute("src")
  const response = page.waitForResponse((res) => res.url().includes("preview=media"))
  await preview.getByRole("button", { name: "Play", exact: true }).click()
  const mediaResponse = await response
  expect(mediaResponse.headers()["content-type"]).toBe("audio/mp4")
  expect(mediaResponse.headers()["accept-ranges"]).toBe("bytes")
  if (!canDecode) {
    await expect(preview.getByRole("alert")).toHaveText("This audio file could not be played.")
    await expect(preview.getByRole("link", { name: "Download", exact: true })).toBeVisible()
    return
  }
  const player = preview.locator("audio[controls]")
  await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.duration)).toBeGreaterThan(3)
  await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.currentTime)).toBeGreaterThan(0.5)
})

test("decodes frames from an MP4 workspace file", async ({ page }, info) => {
  const name = "clip.mp4"
  const bytes = readFileSync(new URL("./fixtures/preview-clip.mp4", import.meta.url))
  const { tree } = await workspace(page, info.title, name, bytes, "video/mp4")
  await tree.getByRole("treeitem", { name, exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.locator("video")).not.toHaveAttribute("src")
  await preview.getByRole("button", { name: "Play", exact: true }).click()
  const player = preview.locator("video[controls]")
  await expect(player).toHaveJSProperty("videoWidth", 160)
  await expect.poll(() => player.evaluate((video: HTMLVideoElement) => video.currentTime)).toBeGreaterThan(0)
})

test("opens media above the preview byte limit", async ({ page }, info) => {
  const name = "long-recording.wav"
  const bytes = Buffer.from(previewAudioBytes(550))
  const { tree } = await workspace(page, info.title, name, bytes, "audio/wav")
  await tree.getByRole("treeitem", { name, exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await preview.getByRole("button", { name: "Play", exact: true }).click()
  const player = preview.locator("audio[controls]")
  await expect(player).toHaveJSProperty("duration", 550)
  await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.currentTime)).toBeGreaterThan(0)
  await player.evaluate((audio: HTMLAudioElement) => { audio.currentTime = 480 })
  await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => !audio.seeking && audio.currentTime >= 480)).toBe(true)
})

test("zooms a decoded workspace image, restores its fit and downloads unchanged bytes", async ({ page }, info) => {
  const { tree, threadId, path } = await workspace(page, info.title, "landscape.png", imageBytes, "image/png")
  const saved = await page.request.get(`/api/threads/${threadId}/download/${path.split("/").map(encodeURIComponent).join("/")}`)
  expect(saved.ok()).toBe(true)
  expect(saved.headers()["content-type"]).toMatch(/^image\/png(?:;|$)/)
  expect(await saved.body()).toEqual(imageBytes)
  await tree.getByRole("treeitem", { name: "landscape.png", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  const image = preview.getByRole("img", { name: "landscape.png", exact: true })
  await expect(image).toBeVisible()
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => [element.naturalWidth, element.naturalHeight]))
    .toEqual([imageBytes.readUInt32BE(16), imageBytes.readUInt32BE(20)])
  await expect.poll(() => preview.evaluate((element) =>
    element.getAnimations().every((animation) => animation.playState !== "running"),
  )).toBe(true)
  const viewport = preview.getByTestId("image-preview-viewport")
  const level = preview.getByLabel("Zoom level", { exact: true })
  const zoomIn = preview.getByRole("button", { name: "Zoom in", exact: true })
  const zoomOut = preview.getByRole("button", { name: "Zoom out", exact: true })
  const actualSize = preview.getByRole("button", { name: "Actual size", exact: true })
  const fit = preview.getByRole("button", { name: "Fit to window", exact: true })
  await expect(zoomIn).toBeEnabled()
  const fittedSize = await image.boundingBox()
  const fittedLevel = await level.textContent()
  expect(fittedSize).toBeTruthy()
  expect(fittedSize!.width).toBeLessThanOrEqual(1200)
  expect(fittedSize!.height).toBeLessThanOrEqual(800)
  expect(fittedSize!.width / fittedSize!.height).toBeCloseTo(1.5, 2)
  const initialViewport = await viewport.boundingBox()
  expect(initialViewport).toBeTruthy()
  expect(fittedSize!.width).toBeLessThanOrEqual(initialViewport!.width + 1)
  expect(fittedSize!.height).toBeLessThanOrEqual(initialViewport!.height + 1)

  await zoomIn.click()
  await expect.poll(async () => (await image.boundingBox())!.width).toBeGreaterThan(fittedSize!.width)
  const enlargedSize = await image.boundingBox()
  expect(enlargedSize!.width / enlargedSize!.height).toBeCloseTo(1.5, 2)
  await zoomOut.click()
  await expect.poll(async () => (await image.boundingBox())!.width).toBeLessThan(enlargedSize!.width)
  await actualSize.click()
  await expect(level).toHaveText("100%")
  await expect.poll(() => image.evaluate((element) => [element.getBoundingClientRect().width, element.getBoundingClientRect().height]))
    .toEqual([1200, 800])

  for (let clicks = 0; clicks < 60 && await zoomIn.isEnabled(); clicks++) await zoomIn.click()
  await expect(zoomIn).toBeDisabled()
  await expect(level).toHaveText("400%")
  await expect.poll(() => image.evaluate((element) => [element.getBoundingClientRect().width, element.getBoundingClientRect().height]))
    .toEqual([4800, 3200])
  const overflow = await viewport.evaluate((element) => ({
    width: element.scrollWidth, height: element.scrollHeight, clientWidth: element.clientWidth, clientHeight: element.clientHeight,
  }))
  expect(overflow.width).toBeGreaterThan(overflow.clientWidth)
  expect(overflow.height).toBeGreaterThan(overflow.clientHeight)
  await viewport.evaluate((element) => { element.scrollLeft = element.scrollWidth; element.scrollTop = element.scrollHeight })
  const corner = await viewport.evaluate((element) => {
    const bounds = element.getBoundingClientRect()
    const image = element.querySelector("img")!.getBoundingClientRect()
    return { x: element.scrollLeft, y: element.scrollTop, right: image.right, bottom: image.bottom,
      left: bounds.left, top: bounds.top, viewportRight: bounds.left + element.clientWidth, viewportBottom: bounds.top + element.clientHeight }
  })
  expect(corner.x).toBeGreaterThan(0)
  expect(corner.y).toBeGreaterThan(0)
  expect(corner.right).toBeGreaterThan(corner.left)
  expect(corner.bottom).toBeGreaterThan(corner.top)
  expect(corner.right).toBeLessThanOrEqual(corner.viewportRight + 1)
  expect(corner.bottom).toBeLessThanOrEqual(corner.viewportBottom + 1)
  writeFileSync(info.outputPath("image-preview-zoomed.png"), await page.screenshot(), { mode: 0o600 })

  for (let clicks = 0; clicks < 60 && await zoomOut.isEnabled(); clicks++) await zoomOut.click()
  await expect(zoomOut).toBeDisabled()
  await expect(level).toHaveText("10%")
  await expect.poll(() => image.evaluate((element) => [element.getBoundingClientRect().width, element.getBoundingClientRect().height]))
    .toEqual([120, 80])
  await fit.click()
  await expect(level).toHaveText(fittedLevel!)
  await expect.poll(async () => (await image.boundingBox())!.width).toBeCloseTo(fittedSize!.width, 0)
  await expect.poll(() => viewport.evaluate((element) => [element.scrollLeft, element.scrollTop])).toEqual([0, 0])

  await actualSize.click()
  const oldImageURL = await image.getAttribute("src")
  await preview.getByRole("button", { name: "Refresh", exact: true }).click()
  await expect(image).toBeVisible()
  await expect(image).not.toHaveAttribute("src", oldImageURL!)
  await expect(level).toHaveText(fittedLevel!)
  await expect.poll(async () => (await image.boundingBox())!.width).toBeCloseTo(fittedSize!.width, 0)
  await actualSize.click()
  await page.keyboard.press("Escape")
  await expect(preview).toBeHidden()
  await expect(tree).toBeFocused()
  await tree.press("Enter")
  await expect(level).toHaveText(fittedLevel!)

  const downloaded = page.waitForEvent("download")
  await preview.locator("a[download]").click()
  const download = await downloaded
  expect(download.suggestedFilename()).toBe("landscape.png")
  const downloadedPath = await download.path()
  expect(downloadedPath).toBeTruthy()
  expect(readFileSync(downloadedPath!)).toEqual(imageBytes)
  await page.keyboard.press("Escape")
  await page.reload()
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: info.title, exact: true }).click()
  await page.getByRole("tab", { name: "Files", exact: true }).click()
  await tree.getByRole("treeitem", { name: "Uploads", exact: true }).click()
  await tree.getByRole("treeitem", { name: "landscape.png", exact: true }).click()
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => [element.naturalWidth, element.naturalHeight]))
    .toEqual([1200, 800])
  const reloaded = await page.request.get(`/api/threads/${threadId}/download/${path.split("/").map(encodeURIComponent).join("/")}`)
  expect(reloaded.headers()["content-type"]).toMatch(/^image\/png(?:;|$)/)
  expect(await reloaded.body()).toEqual(imageBytes)

  await page.setViewportSize({ width: 480, height: 720 })
  await fit.click()
  const narrowPreview = await preview.boundingBox()
  expect(narrowPreview).toBeTruthy()
  expect(narrowPreview!.x).toBeGreaterThanOrEqual(0)
  expect(narrowPreview!.x + narrowPreview!.width).toBeLessThanOrEqual(481)
  for (const control of [zoomIn, zoomOut, actualSize, fit, level, preview.locator("a[download]")]) {
    await expect(control).toBeVisible()
    const bounds = await control.boundingBox()
    expect(bounds!.x).toBeGreaterThanOrEqual(narrowPreview!.x)
    expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(narrowPreview!.x + narrowPreview!.width + 1)
  }
  const narrowImage = await image.boundingBox()
  const narrowViewport = await viewport.boundingBox()
  expect(narrowImage!.width).toBeLessThanOrEqual(narrowViewport!.width + 1)
  expect(narrowImage!.height).toBeLessThanOrEqual(narrowViewport!.height + 1)
  writeFileSync(info.outputPath("image-preview-narrow.png"), await page.screenshot(), { mode: 0o600 })
})

test("does not offer working zoom controls for an image that cannot decode", async ({ page }, info) => {
  const { tree } = await workspace(page, info.title, "broken.png", imageBytes, "image/png")
  await page.route("**/download/**", (route) => route.fulfill({
    status: 200, contentType: "image/png", body: Buffer.from("invalid image bytes"),
  }))
  await tree.getByRole("treeitem", { name: "broken.png", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByRole("alert")).toBeVisible()
  for (const name of ["Zoom in", "Zoom out", "Actual size", "Fit to window"]) {
    const button = preview.getByRole("button", { name, exact: true })
    if (await button.count()) await expect(button).toBeDisabled()
  }
  await expect(preview.locator("a[download]")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(preview).toBeHidden()
  await expect(tree).toBeFocused()
})

test("refreshing a removed file shows its failure and can read its replacement", async ({ page }, info) => {
  const { threadId, path, tree } = await workspace(page, info.title, "status.txt", Buffer.from("Original bytes"))
  await tree.getByRole("treeitem", { name: "status.txt", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.locator("pre")).toHaveText("Original bytes")
  const url = `/api/threads/${threadId}/download/${path.split("/").map(encodeURIComponent).join("/")}`
  expect((await page.request.delete(url)).ok()).toBe(true)
  await preview.getByRole("button", { name: "Refresh", exact: true }).click()
  await expect(preview.getByRole("alert")).toBeVisible()
  await expect(preview.locator("pre")).toHaveCount(0)
  expect(await upload(page, threadId, "status.txt", Buffer.from("Replacement bytes"))).toBe(path)
  await preview.getByRole("button", { name: "Refresh", exact: true }).click()
  await expect(preview.locator("pre")).toHaveText("Replacement bytes")
  await expect(preview.getByRole("alert")).toHaveCount(0)
})

test("refresh reads changed bytes even when file size and modification time stay the same", async ({ page }, info) => {
  const original = Buffer.from("Original bytes")
  const updated = Buffer.from("Revision bytes")
  expect(updated.length).toBe(original.length)
  const { threadId, path, tree } = await workspace(page, info.title, "current.txt", original)
  await tree.getByRole("treeitem", { name: "current.txt", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByTestId("file-source")).toHaveText(original.toString())
  // This is the suite's private workspace. Preserve Last-Modified so a
  // conditional response could incorrectly serve the browser's earlier bytes.
  const listed = await page.request.get(`/api/threads/${threadId}/files`)
  expect(listed.ok()).toBe(true)
  const listing = await listed.json()
  const filename = join(listing.workspace as string, path)
  const before = statSync(filename)
  writeFileSync(filename, updated)
  utimesSync(filename, before.atime, before.mtime)
  const refreshed = page.waitForResponse((response) => response.url().includes(`/download/${path}`))
  await preview.getByRole("button", { name: "Refresh", exact: true }).click()
  expect((await refreshed).status()).toBe(200)
  await expect(preview.getByTestId("file-source")).toHaveText(updated.toString())
})

test("contains a wide Markdown table in a short preview window", async ({ page }, info) => {
  await page.setViewportSize({ width: 1000, height: 640 })
  const source = `# Compact preview\n\n| Token | Description |\n| --- | --- |\n| ${"unbroken".repeat(100)} | ${"Long content ".repeat(50)} |\n`
  const { tree } = await workspace(page, info.title, "wide.md", Buffer.from(source))
  await tree.getByRole("treeitem", { name: "wide.md", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByRole("table")).toBeVisible()
  // Visibility can precede completion of the dialog's entrance animation.
  // Measure its settled layout rather than the intermediate scale/translation.
  await expect.poll(() => preview.evaluate((element) =>
    element.getAnimations().every((animation) => animation.playState !== "running"),
  )).toBe(true)
  const box = await preview.boundingBox()
  expect(box).toBeTruthy()
  expect(box!.x).toBeGreaterThanOrEqual(0)
  expect(box!.y).toBeGreaterThanOrEqual(0)
  expect(box!.x + box!.width).toBeLessThanOrEqual(1001)
  expect(box!.y + box!.height).toBeLessThanOrEqual(641)
  const table = await preview.getByTestId("markdown-table").boundingBox()
  expect(table).toBeTruthy()
  expect(table!.x + table!.width).toBeLessThanOrEqual(box!.x + box!.width + 1)
  writeFileSync(info.outputPath("markdown-preview-short.png"), await page.screenshot(), { mode: 0o600 })
})

test("keeps short table labels readable beside long content and scrolls excess columns", async ({ page }, info) => {
  await page.setViewportSize({ width: 1000, height: 760 })
  const token = "identifier_".repeat(60)
  const source = [
    "# Table layout", "",
    "| Area | Details |", "| --- | --- |",
    `| GPU/API | ${"说明内容应有足够空间自然换行，同时保留短标签的可读宽度。".repeat(12)} |`,
    `| 部署范围 | \`${token}\` |`, "",
    "| Left | Center | Right | Fourth | Fifth | Sixth | Seventh | Eighth | Ninth | Last |",
    "| :--- | :---: | ---: | --- | --- | --- | --- | --- | --- | --- |",
    "| One | Two | Three | Four | Five | Six | Seven | Eight | Nine | End |",
  ].join("\n")
  const { tree } = await workspace(page, info.title, "table-layout.md", Buffer.from(source))
  await tree.getByRole("treeitem", { name: "table-layout.md", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByRole("heading", { name: "Table layout", exact: true })).toBeVisible()
  await expect.poll(() => preview.evaluate((element) =>
    element.getAnimations().every((animation) => animation.playState !== "running"),
  )).toBe(true)
  const tables = preview.getByTestId("markdown-table")
  for (const width of [1000, 640]) {
    await page.setViewportSize({ width, height: 760 })
    for (const label of ["GPU/API", "部署范围"]) {
      const cell = tables.first().getByRole("cell", { name: label, exact: true })
      // DOM containment alone misses a label squeezed into one-character lines.
      const dimensions = await cell.evaluate((element) => {
        const range = document.createRange()
        range.selectNodeContents(element)
        return { textHeight: range.getBoundingClientRect().height, lineHeight: parseFloat(getComputedStyle(element).lineHeight) }
      })
      expect(dimensions.textHeight).toBeGreaterThan(0)
      expect(dimensions.textHeight).toBeLessThanOrEqual(dimensions.lineHeight + 1)
    }
    const columns = await tables.first().locator("th").evaluateAll((cells) => cells.map((cell) => cell.getBoundingClientRect().width))
    expect(columns[1]).toBeGreaterThan(columns[0] * 2)
    await expect(tables.first().locator("code")).toHaveText(token)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
    const bounds = await tables.first().evaluate((element) => ({ client: element.clientWidth, scroll: element.scrollWidth }))
    expect(bounds.scroll).toBeLessThanOrEqual(bounds.client + 1)
    writeFileSync(info.outputPath(`table-layout-${width}.png`), await page.screenshot(), { mode: 0o600 })
  }
  const wide = tables.nth(1)
  await expect(wide.locator("tbody td").nth(0)).toHaveCSS("text-align", "left")
  await expect(wide.locator("tbody td").nth(1)).toHaveCSS("text-align", "center")
  await expect(wide.locator("tbody td").nth(2)).toHaveCSS("text-align", "right")
  expect(await wide.evaluate((element) => element.scrollWidth)).toBeGreaterThan(await wide.evaluate((element) => element.clientWidth))
  await wide.evaluate((element) => { element.scrollLeft = element.scrollWidth })
  expect(await wide.evaluate((element) => element.scrollLeft)).toBeGreaterThan(0)
  const lastCell = await wide.getByRole("cell", { name: "End", exact: true }).boundingBox()
  const scrollport = await wide.boundingBox()
  expect(lastCell!.x + lastCell!.width).toBeLessThanOrEqual(scrollport!.x + scrollport!.width + 1)
})

test("a denied long path stays selectable without displacing the split file tree", async ({ page }, info) => {
  await page.setViewportSize({ width: 1120, height: 440 })
  const path = ("/" + "a".repeat(99)).repeat(20)
  await page.route("**/api/threads/*/files*", async route => {
    if (route.request().method() !== "GET") return route.continue()
    const response = await route.fetch()
    const data = await response.json()
    await route.fulfill({ response, json: { ...data, workspace: path } })
  })
  const { threadId, tree } = await workspace(page, info.title, "first.txt", Buffer.from("first"))
  await upload(page, threadId, "second.txt", Buffer.from("second"))
  await page.getByTestId("side-panel").getByRole("button", { name: "Refresh", exact: true }).click()
  await expect(tree.getByText("second.txt")).toBeVisible()
  await page.locator("[data-sidebar-toggle]").click()
  await tree.getByText("first.txt").click()
  const split = page.getByTestId("workbench-tree-pane")
  await expect(split).toHaveCSS("width", "196px")
  const copy = split.getByRole("button", { name: "Copy", exact: true })
  const attempts: string[] = []
  await page.exposeFunction("writePath", (text: string) => {
    attempts.push(text)
    if (attempts.length === 1) throw new Error("denied")
  })
  await page.evaluate(() => {
    document.execCommand = () => false
    const { writePath } = window as Window & { writePath?: (text: string) => Promise<void> }
    Object.defineProperty(navigator, "clipboard", { value: { writeText: writePath } })
  })
  await copy.press("Enter")
  await expect(split.getByRole("alert")).toBeVisible()
  const second = split.getByText("second.txt")
  await expect(second).toBeInViewport({ ratio: 1 })
  await expect(split.getByLabel("Filter files")).toBeInViewport({ ratio: 1 })
  const source = split.getByRole("textbox", { name: "Text to copy" })
  await page.keyboard.press("Tab")
  await expect(source).toBeFocused()
  await expect(source).toHaveValue(path)
  expect(await source.evaluate(el => el.scrollHeight > el.clientHeight)).toBe(true)
  await page.keyboard.press("ControlOrMeta+a")
  expect(await source.evaluate((el: HTMLTextAreaElement) => el.value.slice(el.selectionStart, el.selectionEnd))).toBe(attempts[0])
  await second.click()
  await expect(page.getByTestId("file-workbench-pane")).toContainText("second.txt")
  await copy.press("Space")
  await expect(copy).toBeFocused()
  await expect(copy).toHaveAttribute("title", "Copied")
  await expect(source).toHaveCount(0)
  await expect(split.getByRole("alert")).toHaveCount(0)
  expect(attempts).toEqual([path, path])
})

test("opens multiple files in the right-panel workbench beside the composer, toggles split tree, cites @path, and expands full screen", async ({ page }, info) => {
  const { threadId, tree } = await workspace(page, info.title, "first.md", Buffer.from("# First document\n"))
  await upload(page, threadId, "second.ts", Buffer.from('export const answer = 42\n'), "text/plain")
  await page.getByTestId("side-panel").getByRole("button", { name: "Refresh", exact: true }).click()
  await expect(tree.getByRole("treeitem", { name: "second.ts", exact: true })).toBeVisible()

  // Double-click from 0 open tabs keeps the split tree visible through the gesture and pins first.md.
  await tree.getByRole("treeitem", { name: "first.md", exact: true }).dblclick()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByRole("heading", { name: "First document", exact: true })).toBeVisible()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(page.getByTestId("workbench-tree-pane")).toBeVisible()
  const composerInput = page.getByTestId("composer-input")
  await expect(composerInput).toBeVisible()
  await composerInput.fill("Reviewing side by side")
  await expectEditorText(composerInput, "Reviewing side by side")

  // Toggle split tree closed and back open; verify first.md is pinned, then open second.ts as a second tab.
  await page.getByTestId("workbench-toggle-tree").click()
  await expect(page.getByTestId("workbench-tree-pane")).toHaveCount(0)
  await page.getByTestId("workbench-toggle-tree").click()
  await expect(page.getByTestId("workbench-tree-pane")).toBeVisible()
  const firstTab = page.getByTestId("workbench-tab").first()
  await expect(firstTab).toHaveAttribute("data-pinned", "true")

  await tree.getByRole("treeitem", { name: "second.ts", exact: true }).click()
  await expect(preview.getByTestId("file-source")).toHaveText("export const answer = 42\n")
  await expect(page.getByTestId("workbench-tab")).toHaveCount(2)
  await expect(page.getByTestId("panel-files-count")).toHaveText("2")

  // Cite @path appends the relative path to the composer while keeping the file open.
  await preview.getByRole("button", { name: "Cite @path in message", exact: true }).click()
  await expectEditorText(composerInput, "Reviewing side by side @uploads/second.ts ")
  await expect(page.getByTestId("workbench-tab")).toHaveCount(2)

  // Expand to full-screen dialog and press Escape: focus returns inside the inline workbench
  // so Ctrl/Cmd+W closes the active tab rather than falling through to document.body.
  await preview.getByRole("button", { name: "Open full-screen preview", exact: true }).click()
  await expect(page.getByRole("dialog")).toBeVisible()
  await expect(page.getByTestId("file-preview")).toHaveCount(1)
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(page.getByTestId("workbench-tab")).toHaveCount(2)
  await expect(preview.getByTestId("file-source")).toHaveText("export const answer = 42\n")
  await expect(preview.getByRole("button", { name: "Open full-screen preview", exact: true })).toBeFocused()

  // Switch back to first.md tab, then re-focus second.ts and verify Cmd/Ctrl+W after fullscreen exit works.
  await page.getByTestId("workbench-tab").first().getByRole("tab").click()
  await expect(preview.getByRole("heading", { name: "First document", exact: true })).toBeVisible()
})

test("pins the first-click file when the new tab strip shifts the tree during a double-click", async ({ page }, info) => {
  await page.setViewportSize({ width: 1600, height: 900 })
  await page.addInitScript(() => {
    localStorage.setItem("zwai.panel.width", "560")
    localStorage.setItem("zwai.panel.workbenchWidth", "560")
  })
  const { threadId, tree } = await workspace(page, info.title, "alpha.md", Buffer.from("# Alpha\n"))
  await upload(page, threadId, "bravo.md", Buffer.from("# Bravo\n"))
  const panel = page.getByTestId("side-panel")
  await panel.getByRole("button", { name: "Refresh", exact: true }).click()
  await expect(panel).toHaveCSS("width", "560px")

  // The workbench adds its tab strip without widening the panel, so the
  // second click at this position can hit alpha.md after the first click.
  await tree.getByRole("treeitem", { name: "bravo.md", exact: true }).dblclick({ position: { x: 42, y: 14 }, delay: 90 })
  const tabs = panel.getByTestId("workbench-tab")
  await expect(tabs).toHaveCount(1)
  await expect(tabs).toHaveAttribute("data-path", "uploads/bravo.md")
  await expect(tabs).toHaveAttribute("data-pinned", "true")
  await expect(page.getByTestId("file-preview").getByRole("heading", { name: "Bravo" })).toBeVisible()

  await tree.getByRole("treeitem", { name: "alpha.md", exact: true }).click()
  await expect(tabs).toHaveCount(2)
  await expect(tabs.filter({ hasText: "alpha.md" })).toHaveAttribute("data-pinned", "false")
  await expect(tabs.filter({ hasText: "bravo.md" })).toHaveAttribute("data-pinned", "true")
})

test("moves keyboard focus and selection together between pinned file tabs", async ({ page }, info) => {
  const { threadId, tree } = await workspace(page, info.title, "first.txt", Buffer.from("First file"))
  await upload(page, threadId, "second.txt", Buffer.from("Second file"))
  await page.getByTestId("side-panel").getByRole("button", { name: "Refresh", exact: true }).click()
  await tree.getByRole("treeitem", { name: "first.txt", exact: true }).dblclick()
  await expect(page.getByTestId("file-preview")).toBeVisible()
  await tree.getByRole("treeitem", { name: "second.txt", exact: true }).dblclick()

  const first = page.getByRole("tab", { name: "first.txt", exact: true })
  const second = page.getByRole("tab", { name: "second.txt", exact: true })
  await first.click()
  await first.focus()
  await expect(first).toBeFocused()
  await page.keyboard.press("ArrowRight")
  await expect(second).toBeFocused({ timeout: 3_000 })
  await expect(second).toHaveAttribute("aria-selected", "true")
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("file-source")).toHaveText("Second file")
})

test("keeps successive close shortcuts inside the file workbench", async ({ page }, info) => {
  const { threadId, tree } = await workspace(page, info.title, "first.txt", Buffer.from("First file"))
  await upload(page, threadId, "second.txt", Buffer.from("Second file"))
  await page.getByTestId("side-panel").getByRole("button", { name: "Refresh", exact: true }).click()
  await tree.getByRole("treeitem", { name: "first.txt", exact: true }).dblclick()
  const preview = page.getByTestId("file-preview")
  await expect(preview).toBeVisible()
  await tree.getByRole("treeitem", { name: "second.txt", exact: true }).dblclick()
  await expect(preview.getByTestId("file-source")).toHaveText("Second file")

  const refresh = preview.getByRole("button", { name: "Refresh", exact: true })
  await refresh.focus()
  await expect(refresh).toBeFocused()
  await page.keyboard.press("ControlOrMeta+w")
  await expect(page.getByRole("tab", { name: "first.txt", exact: true })).toBeFocused({ timeout: 3_000 })
  await expect(preview.getByTestId("file-source")).toHaveText("First file")
  await page.keyboard.press("ControlOrMeta+w")
  await expect(preview).toHaveCount(0)
  await expect(tree).toBeFocused()
})

test("uses FOFA icon hover and keyboard focus styling for file tab actions", async ({ page, request }, info) => {
  const { settings } = await (await request.get("/api/settings")).json()
  try {
    await expect(await request.put("/api/settings", { data: { ui: { palette: "fofa" } } })).toBeOK()
    const { tree } = await workspace(page, info.title, "notes.txt", Buffer.from("Preview"))
    await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
    await tree.getByRole("treeitem", { name: "notes.txt", exact: true }).click()
    const tab = page.getByRole("tab", { name: "notes.txt", exact: true })
    await expect(tab).toBeVisible()

    for (const name of ["Pin notes.txt", "Close notes.txt"]) {
      const action = page.getByRole("button", { name, exact: true })
      await action.hover()
      await expect(action).toHaveCSS("background-color", "rgba(0, 0, 0, 0)", { timeout: 3_000 })
      await tab.focus()
      await tab.press("Tab")
      // Browser keyboard settings differ on whether Tab visits every button.
      await action.focus()
      await expect(action).toBeFocused()
      await expect(action).toHaveCSS("opacity", "1")
      await expect(action).toHaveCSS("box-shadow", /0px 0px 0px 1px/)
    }
  } finally {
    await expect(await request.put("/api/settings", { data: { ui: { palette: settings.ui.palette } } })).toBeOK()
  }
})

test("opens narrow file links in an independent modal without forcing the side panel open on resize", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Compare two approaches and report the findings")
  await waitForIdle(page)
  const link = page.getByRole("button", { name: "Preview notes/researcher.md", exact: true })
  await expect(link).toBeVisible()
  const panel = await openSidePanel(page)
  await panel.getByRole("tab", { name: "Agents", exact: true }).click()

  await page.setViewportSize({ width: 1000, height: 760 })
  await expect(page.getByTestId("conversation-list")).toHaveAttribute("data-expanded", "false")
  await link.click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("heading", { name: "researcher notes", exact: true })).toBeVisible()

  await page.keyboard.press("Escape")
  await expect(dialog).toHaveCount(0)
  await expect(link).toBeFocused()

  await page.setViewportSize({ width: 1440, height: 900 })
  await expect(panel.getByRole("tab", { name: "Agents", exact: true })).toHaveAttribute("aria-selected", "true")
})

test("hides the split directory tree when a narrow docked panel (< 520px) opens a file", async ({ page }, info) => {
  await page.setViewportSize({ width: 1120, height: 900 })
  await page.addInitScript(() => {
    localStorage.setItem("zwai.sidebar.width", "480")
  })
  const { tree } = await workspace(page, info.title, "notes.txt", Buffer.from("Readable width"))
  await tree.getByRole("treeitem", { name: "notes.txt", exact: true }).click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByTestId("file-source")).toHaveText("Readable width")
  await expect(page.getByTestId("workbench-tree-pane")).toHaveCount(0)
  await expect(page.getByTestId("workbench-toggle-tree")).toBeDisabled()
  const box = await preview.boundingBox()
  expect(box).toBeTruthy()
  expect(box!.width).toBeGreaterThanOrEqual(270)
})

test("keeps the composer usable at the saved and dragged side panel limit", async ({ page }, info) => {
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.addInitScript(() => {
    localStorage.setItem("zwai.sidebar.width", "480")
    localStorage.setItem("zwai.panel.workbenchWidth", "960")
  })
  const { tree } = await workspace(page, info.title, "notes.txt", Buffer.from("Side by side"))
  await tree.getByRole("treeitem", { name: "notes.txt", exact: true }).click()
  await expect(page.getByTestId("file-preview")).toBeVisible()
  await expect(page.getByTestId("conversation-list")).toHaveCSS("width", "480px")
  const stage = page.getByTestId("composer-stage")
  await expect(stage).toHaveCSS("width", "360px", { timeout: 3_000 })

  const listHandle = page.getByRole("separator", { name: "Resize the conversation list" })
  await listHandle.press("ArrowLeft")
  const panel = page.getByTestId("side-panel")
  await expect(panel).toHaveCSS("width", "464px")
  await listHandle.press("ArrowRight")
  await expect(panel).toHaveCSS("width", "440px")

  const handle = page.getByRole("separator", { name: "Resize the side panel" })
  const start = (await handle.boundingBox())!
  const grip = start.x + start.width / 2
  await page.mouse.move(grip, start.y + 100)
  await page.mouse.down()
  await page.mouse.move(grip + 120, start.y + 100)
  await expect(panel).toHaveCSS("width", "320px")
  await page.mouse.move(grip - 180, start.y + 100)
  await page.mouse.up()
  await expect(stage).toHaveCSS("width", "360px")
  const composer = page.getByTestId("composer-input")
  await composer.click()
  await composer.fill("Both sidebars can stay open")
  await expectEditorText(composer, "Both sidebars can stay open")
})

for (const hideBy of ["switching to Agents", "closing the inspector"] as const) {
  test(`keeps background file tabs hidden when narrowing after ${hideBy}`, async ({ page }, info) => {
    const { tree } = await workspace(page, info.title, "background.txt", Buffer.from("Retained file"))
    await tree.getByRole("treeitem", { name: "background.txt", exact: true }).click()
    await expect(page.getByTestId("file-preview")).toBeVisible()

    const panel = page.getByTestId("side-panel")
    const panelToggle = page.getByRole("button", { name: "Toggle side panel", exact: true })
    await panelToggle.click()
    await expect(panelToggle).toHaveAttribute("aria-expanded", "false")
    if (hideBy === "switching to Agents") {
      await panelToggle.click()
      await panel.getByRole("tab", { name: "Agents", exact: true }).click()
    }
    await expect(page.getByTestId("file-preview")).toBeHidden()

    await page.setViewportSize({ width: 1000, height: 760 })
    await expect(page.getByTestId("conversation-list")).toHaveAttribute("data-expanded", "false")
    await expect(page.getByRole("dialog")).toHaveCount(0, { timeout: 3_000 })

    await page.setViewportSize({ width: 1440, height: 900 })
    // Let the shell restore the wide layout before reading its inspector toggle.
    await expect(page.getByTestId("conversation-list")).toHaveAttribute("data-expanded", "true")
    await openFiles(page)
    await expect(page.getByRole("tab", { name: "background.txt", exact: true })).toHaveAttribute("aria-selected", "true")
    await expect(page.getByTestId("file-source")).toHaveText("Retained file")
  })
}

test("highlights JSON file previews with Shiki inside CodeBlock without breaking indentation", async ({ page }, info) => {
  const payload = `${JSON.stringify({
    title: "preview",
    count: 7,
    long_value: "a".repeat(120),
  }, null, 2)}\n`
  const { tree } = await workspace(page, info.title, "sample.json", Buffer.from(payload))
  await tree.getByRole("treeitem", { name: "sample.json", exact: true }).click()

  const preview = page.getByTestId("file-preview")
  const source = preview.getByTestId("file-source")
  await expect(source).toBeVisible()
  await expect(source).toHaveText(payload)
  await expect(source.locator("[style*='--shiki-light']").first()).toBeVisible()

  const keyColor = await source.getByText('"title"', { exact: true }).evaluate((el) => getComputedStyle(el).color)
  const valueColor = await source.getByText('"preview"', { exact: true }).evaluate((el) => getComputedStyle(el).color)
  expect(keyColor).not.toBe(valueColor)

  const layout = await source.evaluate((el) => ({
    whiteSpace: getComputedStyle(el).whiteSpace,
    overflowsX: el.scrollWidth > el.clientWidth,
  }))
  expect(layout.whiteSpace).toBe("pre")
  expect(layout.overflowsX).toBe(true)
})
