import { expect, type Locator, type Page } from "@playwright/test"

/** Every spec starts on its own conversation, so one failing run cannot leave
 *  state that breaks the next. */
export async function freshConversation(page: Page) {
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "New conversation", exact: true }).click()
  await expect(composer(page)).toBeVisible()
  await expect(composer(page)).toBeEnabled()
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

/** Saved input stays visually quiet. Wait for the current scope's actual
 *  persistence acknowledgement, rather than treating absent UI as a save. */
export async function waitForDraftSaved(page: Page) {
  const text = await composer(page).inputValue()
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
    return draft.text === text && draft.revision === acknowledged.draft_revision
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
