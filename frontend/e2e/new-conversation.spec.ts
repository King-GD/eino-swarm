import { readFileSync } from "node:fs"
import { expect, test, type Page } from "@playwright/test"
import { expectEditorText, composer, freshConversation, waitForDraftSaved, waitForIdle } from "./session"

const newChat = (page: Page) => page.getByRole("button", { name: "New conversation", exact: true })
const active = (page: Page) => page.locator('[data-testid="thread-row"][aria-current="true"]')
const row = (page: Page, id: string) => page.locator(`[data-testid="thread-row"][data-id="${id}"]`)

async function ids(page: Page) {
  const { threads } = await (await page.request.get("/api/threads")).json()
  return threads.map((thread: { id: string }) => thread.id).sort()
}

function creations(page: Page) {
  const posts: unknown[] = []
  page.on("request", (req) => {
    if (req.method() === "POST" && new URL(req.url()).pathname === "/api/threads") posts.push(req.postDataJSON())
  })
  return posts
}

test("New, shortcut and palette return to the draft without saving empty conversations", async ({ page, request }, info) => {
  // A genuinely empty historical conversation must remain visible and selectable.
  const { thread } = await (await request.post("/api/threads", { data: {} })).json()
  const before = await ids(page)
  const posts = creations(page)
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  const old = row(page, thread.id).getByTestId("row-label")
  await old.click()
  await expect(active(page)).toHaveAttribute("data-id", thread.id)
  for (let i = 0; i < 3; i++) await newChat(page).click()
  await expect(composer(page)).toBeEnabled()
  expect(posts).toEqual([])
  await expect(active(page)).toHaveCount(0)
  await expect(composer(page)).toBeFocused()
  await expect(old).toBeVisible()
  await composer(page).fill("unsent note")
  await waitForDraftSaved(page)
  await page.reload()
  await expectEditorText(composer(page), "unsent note")
  await expect(active(page)).toHaveCount(0)
  expect(await ids(page)).toEqual(before)
  for (const method of ["keyboard", "palette"]) {
    await old.click()
    await expect(active(page)).toHaveAttribute("data-id", thread.id)
    await expectEditorText(composer(page), "")
    if (method === "keyboard") await page.keyboard.press("ControlOrMeta+n")
    else {
      await page.keyboard.press("ControlOrMeta+k")
      await page.getByRole("option", { name: /New conversation/ }).first().click()
    }
    await expect(active(page)).toHaveCount(0)
    await expectEditorText(composer(page), "unsent note")
    await expect(composer(page)).toBeFocused()
  }
  expect(posts).toEqual([])
  expect(await ids(page)).toEqual(before)
  await page.screenshot({ path: info.outputPath("draft.png"), animations: "disabled" })
  const accepted = page.waitForResponse((res) => res.status() === 202 && new URL(res.url()).pathname.endsWith("/deliver"))
  await composer(page).press("Enter")
  const { turn } = await (await accepted).json()
  expect(posts).toHaveLength(1)
  await expect(active(page)).toHaveAttribute("data-id", turn.thread_id)
  await waitForIdle(page)
  expect(await ids(page)).toEqual([...before, turn.thread_id].sort())
  await old.click()
  await expectEditorText(composer(page), "")
  await row(page, turn.thread_id).getByTestId("row-label").click()
  await expect(active(page)).toHaveAttribute("data-id", turn.thread_id)
  await expect(page.getByTestId("transcript")).toContainText("unsent note")
  const history = await (await request.get("/api/threads/" + turn.thread_id + "/turns")).json()
  expect(history.turns.map((t: { user_text: string }) => t.user_text)).toEqual(["unsent note"])
  await newChat(page).click()
  await expect(composer(page)).toBeEnabled()
  await expectEditorText(composer(page), "")
  expect(posts).toHaveLength(1)
})

test("a delayed first Send stays with its draft after opening another conversation", async ({ page, request }) => {
  await freshConversation(page)
  const prior = (await active(page).getAttribute("data-id"))!
  await composer(page).fill("previous private note")
  await waitForDraftSaved(page)
  await newChat(page).click()
  await expect(active(page)).toHaveCount(0)
  await composer(page).fill("deliver once to the new conversation")
  const posts = creations(page)
  let release!: () => void
  const held = new Promise<void>(done => { release = done })
  const creating = page.waitForRequest(req => req.method() === "POST" && new URL(req.url()).pathname === "/api/threads")
  await page.route("**/api/threads", async route => {
    if (route.request().method() === "POST") await held
    await route.continue()
  })
  const accepted = page.waitForResponse(res => res.status() === 202 && new URL(res.url()).pathname.endsWith("/deliver"))
  try {
    await composer(page).press("Enter")
    await creating
    await page.keyboard.press("Enter")
    await row(page, prior).getByTestId("row-label").click()
    await expect(active(page)).toHaveAttribute("data-id", prior)
  } finally { release() }
  const { turn } = await (await accepted).json()
  expect(turn.thread_id).not.toBe(prior)
  expect(posts).toHaveLength(1)
  await expect(active(page)).toHaveAttribute("data-id", prior)
  await expectEditorText(composer(page), "previous private note")
  const earlier = await (await request.get("/api/threads/" + prior + "/turns")).json()
  expect(earlier.turns).toHaveLength(0)
  await row(page, turn.thread_id).getByTestId("row-label").click()
  await expect(page.getByTestId("transcript")).toContainText("deliver once to the new conversation")
  await waitForIdle(page)
  const sent = await (await request.get("/api/threads/" + turn.thread_id + "/turns")).json()
  expect(sent.turns.map((t: { user_text: string }) => t.user_text)).toEqual(["deliver once to the new conversation"])
})

test("a planning restriction restored during the first save keeps the project draft without creating a chat", async ({ page, request }) => {
  const name = `Restricted draft ${Date.now()}`
  const { project } = await (await request.post("/api/projects", { data: { name } })).json()
  const key = `new:${project.id}`
  const path = `/api/composer/drafts/${encodeURIComponent(key)}`
  const read = async () => (await (await request.get(path)).json()).draft
  const before = await ids(page)
  const posts = creations(page)
  await page.goto("/")
  await page.getByTestId("dest-projects").click()
  await page.getByRole("button", { name: `New conversation in ${name}` }).click()
  await expect(composer(page)).toBeEnabled()
  await page.getByLabel("Thinking level").click()
  await page.getByRole("menuitemradio", { name: "High thinking" }).click()
  await expect.poll(read).toMatchObject({ selection: { reasoning_effort: "high" } })
  // A persisted choice can precede the editor's own acknowledgement.
  // Allow that write to finish before holding the next one.
  await expect(page.getByLabel("Thinking level")).toBeEnabled()
  // Hold the last editor save until Send is waiting for it. The server
  // receives both revisions and returns the actual restricted snapshot.
  let release!: () => void
  const waiting = new Promise<void>(resolve => { release = resolve })
  await page.route("**" + path, async route => {
    if (route.request().method() !== "PUT") return route.continue()
    const saved = await route.fetch()
    const { draft } = await saved.json()
    await waiting
    const updated = await request.put(path, {
      multipart: { snapshot: JSON.stringify({ ...draft, planning_only: true }) },
    })
    expect(updated.ok()).toBe(true)
    await route.fulfill({ response: updated })
  })
  const text = "Keep the proposed changes"
  const send = page.getByTestId("composer-dock").getByRole("button", { name: "Send", exact: true })
  try {
    await composer(page).fill(text)
    await expect(send).toBeEnabled()
    await composer(page).press("Enter")
    await expect(page.getByTestId("composer-dock")).toHaveAttribute("aria-disabled", "true")
    await expect(composer(page)).toHaveAttribute("contenteditable", "false")
    await expectEditorText(composer(page), text)
  } finally { release() }
  const status = page.getByTestId("composer-draft-status")
  await expect(status).toContainText("only be sent in planning")
  await expect(composer(page)).toBeEnabled()
  await expectEditorText(composer(page), text)
  await expect(status.getByRole("button", { name: "Return to planning" })).toHaveCount(0)
  await expect(send).toBeDisabled()
  expect(await read()).toMatchObject({ text, planning_only: true, selection: { reasoning_effort: "high" } })
  await status.getByRole("button", { name: "Delete draft" }).click()
  await expect.poll(read).toMatchObject({ text: "", state: "editing" })
  expect(await read()).not.toHaveProperty("selection")
  expect(posts).toEqual([])
  expect(await ids(page)).toEqual(before)
})

test("a project draft keeps its model, effort, file and photograph until first Send", async ({ page, request }, info) => {
  const name = `Draft project ${Date.now()}`
  const { project } = await (await request.post("/api/projects", { data: { name } })).json()
  const before = await ids(page)
  const posts = creations(page)
  const { settings } = await (await request.get("/api/settings")).json()
  const provider = settings.models.providers[0]
  const model = "draft-alternate"
  const image = readFileSync(new URL("./fixtures/vision-photo.jpg", import.meta.url))
  const file = Buffer.from([0, 245, 171, 0, 42])
  const level = page.getByLabel("Thinking level")
  const picker = page.getByRole("button", { name: "Model", exact: true })
  const start = page.getByRole("button", { name: `New conversation in ${name}` })
  try {
    const changed = await request.put("/api/settings", { data: {
      models: { ...settings.models, providers: [{ ...provider, catalog: [provider.model, model] }] },
    } })
    expect(changed.ok()).toBe(true)
    await page.goto("/")
    await page.getByTestId("dest-projects").click()
    await start.click()
    await expect(composer(page)).toBeEnabled()
    await picker.click()
    await page.getByRole("option", { name: new RegExp(model) }).click()
    await level.click()
    await page.getByRole("menuitemradio", { name: "High thinking" }).click()
    await composer(page).fill("keep these inputs together")
    await page.getByTestId("file-input").setInputFiles({ name: "payload.bin", mimeType: "application/octet-stream", buffer: file })
    await composer(page).evaluate((element, encoded) => {
      const data = new DataTransfer()
      data.items.add(new File([Uint8Array.from(atob(encoded), c => c.charCodeAt(0))], "draft.jpg", { type: "image/jpeg" }))
      const event = new Event("paste", { bubbles: true, cancelable: true })
      Object.defineProperty(event, "clipboardData", { value: data })
      element.dispatchEvent(event)
    }, image.toString("base64"))
    await waitForDraftSaved(page)
    expect(posts).toEqual([])
    await start.click()
    await expectEditorText(composer(page), "keep these inputs together")
    await newChat(page).click()
    await expectEditorText(composer(page), "")
    await expect(picker).not.toHaveText(model)
    await expect(level).toContainText("Default")
    await page.reload()
    await page.getByTestId("dest-projects").click()
    await start.click()
    await expectEditorText(composer(page), "keep these inputs together")
    await expect(picker).toHaveText(model)
    await expect(level).toContainText("High")
    await expect(page.getByTestId("composer-attachments")).toContainText("payload.bin")
    const photo = page.getByTestId("composer-images").getByAltText("draft.jpg")
    await expect.poll(() => photo.evaluate((el: HTMLImageElement) => [el.naturalWidth, el.naturalHeight])).toEqual([16, 12])
    const path = "/api/composer/drafts/" + encodeURIComponent("new:" + project.id)
    const { draft } = await (await request.get(path)).json()
    expect(draft.files).toHaveLength(2)
    for (const item of draft.files) {
      const bytes = await (await request.get(path + "/files/" + item.id)).body()
      expect(bytes).toEqual(item.kind === "image" ? image : file)
    }
    expect(posts).toEqual([])
    expect(await ids(page)).toEqual(before)
    await page.screenshot({ path: info.outputPath("project-draft.png"), animations: "disabled" })
    const accepted = page.waitForResponse((res) => res.status() === 202 && new URL(res.url()).pathname.endsWith("/deliver"))
    await composer(page).press("Enter")
    const res = await accepted
    const { turn } = await res.json()
    expect(posts).toHaveLength(1)
    expect(res.request().postDataJSON()).toMatchObject({
      images: [{ mime: "image/jpeg", data: image.toString("base64") }],
      files: [expect.stringContaining("payload.bin")],
    })
    await expect(active(page)).toHaveAttribute("data-id", turn.thread_id)
    await waitForIdle(page)
    const { thread } = await (await request.get("/api/threads/" + turn.thread_id)).json()
    expect(thread).toMatchObject({ project_id: project.id, provider_id: provider.id, model, reasoning_effort: "high" })
    expect(await ids(page)).toEqual([...before, thread.id].sort())
    const { draft: cleared } = await (await request.get(path)).json()
    expect(cleared).toMatchObject({ text: "", files: [] })
    expect(cleared.selection).toBeUndefined()
    await page.screenshot({ path: info.outputPath("project-sent.png"), animations: "disabled" })
  } finally {
    await request.put("/api/settings", { data: { models: settings.models } })
    await request.delete("/api/projects/" + project.id)
  }
})
