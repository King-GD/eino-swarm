import { readFileSync } from "node:fs"
import { expect, test, type Page } from "@playwright/test"
import { composer, freshConversation, waitForDraftSaved, waitForIdle } from "./session"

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
  await expect(composer(page)).toHaveValue("unsent note")
  await expect(active(page)).toHaveCount(0)
  expect(await ids(page)).toEqual(before)
  for (const method of ["keyboard", "palette"]) {
    await old.click()
    await expect(active(page)).toHaveAttribute("data-id", thread.id)
    await expect(composer(page)).toHaveValue("")
    if (method === "keyboard") await page.keyboard.press("ControlOrMeta+n")
    else {
      await page.keyboard.press("ControlOrMeta+k")
      await page.getByRole("option", { name: /New conversation/ }).first().click()
    }
    await expect(active(page)).toHaveCount(0)
    await expect(composer(page)).toHaveValue("unsent note")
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
  await expect(composer(page)).toHaveValue("")
  await row(page, turn.thread_id).getByTestId("row-label").click()
  await expect(active(page)).toHaveAttribute("data-id", turn.thread_id)
  await expect(page.getByTestId("transcript")).toContainText("unsent note")
  const history = await (await request.get("/api/threads/" + turn.thread_id + "/turns")).json()
  expect(history.turns.map((t: { user_text: string }) => t.user_text)).toEqual(["unsent note"])
  await newChat(page).click()
  await expect(composer(page)).toBeEnabled()
  await expect(composer(page)).toHaveValue("")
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
  await expect(composer(page)).toHaveValue("previous private note")
  const earlier = await (await request.get("/api/threads/" + prior + "/turns")).json()
  expect(earlier.turns).toHaveLength(0)
  await row(page, turn.thread_id).getByTestId("row-label").click()
  await expect(page.getByTestId("transcript")).toContainText("deliver once to the new conversation")
  await waitForIdle(page)
  const sent = await (await request.get("/api/threads/" + turn.thread_id + "/turns")).json()
  expect(sent.turns.map((t: { user_text: string }) => t.user_text)).toEqual(["deliver once to the new conversation"])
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
    await expect(composer(page)).toHaveValue("keep these inputs together")
    await newChat(page).click()
    await expect(composer(page)).toHaveValue("")
    await expect(picker).not.toHaveText(model)
    await expect(level).toContainText("Default")
    await page.reload()
    await page.getByTestId("dest-projects").click()
    await start.click()
    await expect(composer(page)).toHaveValue("keep these inputs together")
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
