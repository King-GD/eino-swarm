import { expect, test, type APIRequestContext, type Locator, type Page } from "@playwright/test"
import type { GraphView } from "../src/lib/graph/types"
import { readEarlierTranscript } from "./session"

async function createTask(request: APIRequestContext, title: string) {
  const created = await request.post("/api/threads", { data: { title } })
  await expect(created).toBeOK()
  const { thread } = await created.json() as { thread: { id: string } }
  return `/api/threads/${thread.id}`
}

async function openTask(page: Page, title: string) {
  const row = page.getByTestId("thread-row").filter({ has: page.getByText(title, { exact: true }) }).getByTestId("row-label")
  await expect(row).toBeVisible()
  await row.click()
}

async function readGraph(request: APIRequestContext, path: string): Promise<GraphView> {
  const res = await request.get(`${path}/graph`)
  await expect(res).toBeOK()
  return res.json()
}

async function completeMessage(request: APIRequestContext, task: string, text: string) {
  const response = await request.post(`${task}/turns`, { data: { text } })
  await expect(response).toBeOK()
  const { turn } = await response.json() as { turn: { id: string } }
  await expect.poll(async () => {
    const res = await request.get(`${task}/turns`)
    const { turns } = await res.json() as { turns: { id: string; status: string }[] }
    return turns.find((row) => row.id === turn.id)?.status
  }).toBe("done")
  await expect.poll(async () => (await (await request.get(task)).json()).status.running).toBe(false)
  return turn.id
}

async function enterRelationship(dialog: Locator, from: string, to: string, rel: string) {
  await dialog.getByRole("group", { name: "Subject", exact: true }).getByRole("textbox", { name: "Name" }).fill(from)
  await dialog.getByRole("group", { name: "Object", exact: true }).getByRole("textbox", { name: "Name" }).fill(to)
  await dialog.getByRole("textbox", { name: "Relationship", exact: true }).fill(rel)
}

const correction = (page: Page) => page.getByRole("dialog", { name: "Update work records" })
const mutationAt = (url: string, task: string) => new URL(url).pathname === `${task}/graph/corrections`

test("uses the exact selected occurrence and can undo the saved task relationship", async ({ page, request }) => {
  const title = "Reviewing work record evidence"
  const task = await createTask(request, title)
  const quote = "陈列柜已复核"
  const message = `上次记录说${quote}。今天再次确认：${quote}。`
  const turnId = await completeMessage(request, task, message)
  const unaffected = await createTask(request, "Unrelated review records")
  const before = await readGraph(request, task)

  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await openTask(page, title)
  const body = page.getByTestId("user-message").getByText(message, { exact: true })
  await readEarlierTranscript(page, body)
  await expect(body).toBeVisible()
  await body.scrollIntoViewIfNeeded()
  await body.evaluate((element, { message, quote }) => {
    const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT)
    let node = walker.nextNode()
    while (node && node.nodeValue !== message) node = walker.nextNode()
    if (!node) throw new Error("saved message text is not rendered")
    const start = message.lastIndexOf(quote)
    const selected = document.createRange()
    selected.setStart(node, start)
    selected.setEnd(node, start + quote.length)
    const selection = window.getSelection()!
    selection.removeAllRanges()
    selection.addRange(selected)
  }, { message, quote })

  await expect(page.getByRole("menuitem", { name: "Add to chat" })).toBeVisible()
  await page.getByRole("menuitem", { name: "Update work records" }).click()
  const editor = correction(page)
  await expect(editor.getByRole("region", { name: "Original message excerpt" }).locator("blockquote")).toHaveText(quote)
  await enterRelationship(editor, "DisplayCase", "InspectionLog", "verified_in")
  const saved = page.waitForResponse((res) => res.request().method() === "POST" && mutationAt(res.url(), task))
  await editor.getByRole("button", { name: "Save", exact: true }).click()
  const saveResponse = await saved
  expect(saveResponse.ok(), await saveResponse.text()).toBe(true)
  await expect(editor).toHaveCount(0)
  await expect(page.getByRole("tab", { name: "Work records" })).toHaveAttribute("aria-selected", "true")
  await expect(page.getByText("Work records updated.", { exact: true })).toBeVisible()

  const recorded = await readGraph(request, task)
  const link = recorded.links.find((edge) => edge.rel === "verified_in")
  const startByte = Buffer.byteLength(message.slice(0, message.lastIndexOf(quote)))
  expect(link).toMatchObject({
    human_recorded: true, evidence: [{ turn_id: turnId, span: { start: startByte, end: startByte + Buffer.byteLength(quote) } }],
  })
  expect(recorded.links).toHaveLength(before.links.length + 1)
  expect((await readGraph(request, unaffected)).links).toHaveLength(0)
  await expect(page.getByTestId("graph-panel")).toContainText(`${recorded.links.length} links`)

  const undone = page.waitForResponse((res) => res.request().method() === "POST" && mutationAt(res.url(), task))
  await page.getByRole("button", { name: "Undo", exact: true }).click()
  const undoResponse = await undone
  expect(undoResponse.ok(), await undoResponse.text()).toBe(true)
  await expect(page.getByText("Work record change undone.", { exact: true })).toBeVisible()
  expect((await readGraph(request, task)).links).toHaveLength(before.links.length)
  await expect(page.getByTestId("graph-panel")).toContainText(`${before.links.length} links`)
  const history = await request.get(`${task}/turns`)
  await expect(history).toBeOK()
  expect((await history.json()).turns.map(({ id }: { id: string }) => id)).toEqual([turnId])
})

test("closes a draft after restore and refuses its delayed write", async ({ page, request }) => {
  const title = "Draft awaiting restored data"
  const task = await createTask(request, title)
  const alternateTitle = "Another task with its own records"
  const alternate = await createTask(request, alternateTitle)
  const created = await request.post("/api/projects", { data: { name: "Graph generation restore fixture" } })
  await expect(created).toBeOK()
  const { project } = await created.json()
  const archive = await request.post("/api/backup", { data: { kind: "project", project_id: project.id } })
  await expect(archive).toBeOK()
  const backup = await archive.body()
  await expect(await request.delete(`/api/projects/${project.id}`)).toBeOK()
  const prior = (await (await request.get("/api/meta")).json()).data_generation

  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await openTask(page, title)
  await page.getByRole("tab", { name: "Work records" }).click()
  await page.getByRole("button", { name: "Add a relationship", exact: true }).click()
  const editor = correction(page)
  await expect(editor.getByText("Manually recorded · No chat excerpt")).toBeVisible()
  await enterRelationship(editor, "CaseOwner", "OldDraft", "assigned_to")
  let allowWrite!: () => void
  const hold = new Promise<void>((resolve) => { allowWrite = resolve })
  await page.route(`**${task}/graph/corrections`, async (route) => {
    await hold
    await route.continue()
  })
  const submitted = page.waitForRequest((req) => req.method() === "POST" && mutationAt(req.url(), task))
  const refused = page.waitForResponse((res) => res.request().method() === "POST" && mutationAt(res.url(), task))
  try {
    await editor.getByRole("button", { name: "Save", exact: true }).click()
    expect((await submitted).postDataJSON().data_generation).toBe(prior)
    await expect(editor.getByRole("button", { name: "Saving…", exact: true })).toBeDisabled()
    const restore = await request.post("/api/backup/restore?confirm=1", {
      headers: { "Content-Type": "application/octet-stream" },
      data: backup,
    })
    await expect(restore).toBeOK()
    const verified = (await (await request.get("/api/meta")).json()).data_generation
    expect(verified).toBeGreaterThan(prior)
    await expect(editor).toHaveCount(0)
    await openTask(page, alternateTitle)
  } finally {
    allowWrite()
  }
  expect((await refused).status()).toBe(409)
  expect((await readGraph(request, alternate)).links).toHaveLength(0)
  expect((await readGraph(request, task)).links).toHaveLength(0)
  await openTask(page, title)
  await expect(editor).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Undo", exact: true })).toHaveCount(0)
})
