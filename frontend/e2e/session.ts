import { expect, type Locator, type Page } from "@playwright/test"

/** Fixtures that need a saved ID before sending must create their own row.
 *  Product entry points stay on the draft until the first message. */
export async function freshConversation(page: Page) {
  const id = await seedConversation(page)
  await page.goto("/")
  await openConversationList(page)
  await page.getByTestId("dest-chats").click()
  await selectConversation(page, id)
  await expect(composer(page)).toBeEnabled()
}

async function seedConversation(page: Page, projectName?: string): Promise<string> {
  let project_id: string | undefined
  if (projectName) {
    const { projects } = await (await page.request.get("/api/projects")).json()
    const matches = projects.filter((p: { name: string }) => p.name === projectName)
    expect(matches).toHaveLength(1)
    project_id = matches[0].id
  }
  const created = await page.request.post("/api/threads", { data: { project_id } })
  expect(created.status()).toBe(201)
  return (await created.json()).thread.id
}

export async function selectConversation(page: Page, id: string) {
  const row = page.locator(`[data-testid="thread-row"][data-id="${id}"]`)
  await row.getByTestId("row-label").click()
  await expect(row).toHaveAttribute("aria-current", "true")
  await expect(composer(page)).toBeVisible()
}

/** A second saved conversation, without reloading the original page. A send
 *  from the first scope may still be holding the shared editor disabled. */
export async function openSavedConversation(page: Page, projectName?: string) {
  const id = await seedConversation(page, projectName)
  await openConversationList(page)
  if (projectName) {
    await page.getByTestId("dest-projects").click()
    await page.getByRole("button", { name: `New conversation in ${projectName}` }).click()
  } else {
    await page.getByTestId("dest-chats").click()
  }
  // The app catches up with another client's creation on visibility change.
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")))
  await selectConversation(page, id)
  return id
}

/** Cold history opens at the latest message. Read upward to an older row. */
export async function readEarlierTranscript(page: Page, target: Locator) {
  if (await target.count()) return
  // Use the transcript gutter instead of a nested Markdown scroller.
  await page.getByTestId("transcript").hover({ position: { x: 12, y: 24 } })
  await expect.poll(async () => {
    const count = await target.count()
    if (!count) await page.mouse.wheel(0, -10_000)
    return count
  }).toBeGreaterThan(0)
}

export async function openConversationList(page: Page) {
  const toggle = page.locator("[data-sidebar-toggle]")
  if (await toggle.getAttribute("aria-expanded") === "false") await toggle.click()
}

/** Reload lands on the home page with nothing selected. Reopen the original
 *  conversation from the list, which may start folded in a narrow window. */
export async function reloadOpenConversation(page: Page) {
  await openConversationList(page)
  const title = (await page.getByTestId("thread-title").allTextContents()).join("").trim()
  const project = page.getByTestId("thread-project")
  const projectName = (await project.count()) > 0 ? (await project.innerText()).trim() : ""
  const id = await page
    .locator('[data-testid="thread-row"][aria-current="true"]')
    .getAttribute("data-id")
  if (!id) throw new Error("reloadOpenConversation: no conversation selected")
  await page.reload()
  await expect(page.locator("#welcome-title")).toBeVisible()
  await openConversationList(page)
  await expect(page.locator('[data-testid="thread-row"][aria-current="true"]')).toHaveCount(0)
  if (projectName) {
    await page.getByRole("button", { name: projectName, exact: true }).click()
  }
  const row = page.locator(`[data-testid="thread-row"][data-id="${id}"]`)
  if ((await row.count()) === 0) {
    const more = page.getByRole("button", { name: "Show more" })
    if ((await more.count()) > 0) await more.first().click()
  }
  await expect(row).toBeVisible()
  await row.getByTestId("row-label").click()
  if (title) await expect(page.getByTestId("thread-title")).toHaveText(title)
  else await expect(page.getByTestId("thread-title")).toHaveCount(0)
}

export const composer = (page: Page) => page.getByTestId("composer-input")
export const statusBadge = (page: Page) => page.getByTestId("status-badge")

/** Keep significant whitespace and real line breaks, excluding Lexical's caret spacer. */
export function editorText(input: Locator) {
  return input.evaluate(el => {
    const copy = el.cloneNode(true) as HTMLElement
    copy.querySelectorAll("[data-testid=inline-quote-pill]").forEach(atom => atom.replaceWith("\uFFFC"))
    copy.querySelectorAll("[data-lexical-managed-linebreak]").forEach(br => br.remove())
    copy.querySelectorAll("br").forEach(br => br.replaceWith("\n"))
    return copy.textContent
  })
}

export async function expectEditorText(input: Locator, text: string, options?: { timeout: number }) {
  await expect.poll(() => editorText(input), options).toBe(text)
}

/** Saved input stays visually quiet. Wait for the current scope's actual
 *  persistence acknowledgement, rather than treating absent UI as a save. */
export async function waitForDraftSaved(page: Page) {
  const text = await editorText(composer(page))
  const key = await page.evaluate(() => (window as Window & {
    __zwaiRecoveryAttribution?: { draft_key: string }
  }).__zwaiRecoveryAttribution?.draft_key)
  expect(key).toBeTruthy()
  await expect.poll(async () => {
    const acknowledged = await page.evaluate(() => (window as Window & {
      __zwaiRecoveryAttribution?: { draft_key: string; draft_saved: boolean; draft_revision: number }
    }).__zwaiRecoveryAttribution)
    if (!acknowledged || !acknowledged.draft_saved || acknowledged.draft_key !== key) return false
    const response = await page.request.get(`/api/composer/drafts/${encodeURIComponent(key!)}`)
    if (!response.ok()) return false
    const { draft } = await response.json()
    const content = draft.text + (draft.quotes ?? []).map((q: { note?: string }) => "\uFFFC" + (q.note ?? "")).join("")
    return content === text && draft.revision === acknowledged.draft_revision
  }).toBe(true)
}

export async function send(page: Page, text: string) {
  await composer(page).fill(text)
  await composer(page).press("Enter")
  await expect(statusBadge(page)).toContainText("Working")
}

export async function waitForIdle(page: Page) {
  await expect(statusBadge(page)).toContainText("Idle", { timeout: 60_000 })
}

export async function expandTurnProcess(toggle: Locator) {
  await expect(toggle).toHaveAttribute("aria-expanded", "false")
  await toggle.click()
}

export async function openSidePanel(page: Page) {
  const toggle = page.getByRole("button", { name: "Toggle side panel", exact: true })
  if (await toggle.getAttribute("aria-expanded") === "false") await toggle.click()
  const panel = page.getByTestId("side-panel")
  await expect(panel).toBeVisible()
  return panel
}

export async function openFiles(page: Page) {
  const panel = await openSidePanel(page)
  await panel.getByRole("tab", { name: "Files", exact: true }).click()
  return panel.getByRole("tabpanel").filter({ has: page.getByTestId("file-tree") })
}

export async function filterFiles(page: Page, query: string) {
  const panel = await openFiles(page)
  await panel.getByLabel("Filter files").fill(query)
  return panel
}
