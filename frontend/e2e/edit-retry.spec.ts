import { execFileSync } from "node:child_process"
import { join } from "node:path"
import { expect, test } from "@playwright/test"
import { expectEditorText, freshConversation, readEarlierTranscript, reloadOpenConversation, send, waitForIdle } from "./session"

test("a rejected history edit keeps both the recorded conversation and the unsent edit", async ({ page }) => {
  await freshConversation(page)
  const original = "Describe the workspace from two angles"
  const later = "Compare the observations from that pass"
  const edited = "Describe the workspace from a third angle"
  await send(page, original)
  await waitForIdle(page)
  await send(page, later)
  await waitForIdle(page)
  const row = page.locator('[data-testid="thread-row"][aria-current="true"]')
  const thread = await row.getAttribute("data-id")
  expect(thread).toBeTruthy()

  const dataDir = process.env.ZWAI_E2E_DATA_DIR ?? ".e2e-data"
  const db = join(dataDir, "zwai.db")
  const reject = (on: boolean) => execFileSync("python3", ["-c", `
import sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    db.execute('DROP TRIGGER IF EXISTS refuse_history_edit')
    if sys.argv[3] == 'true':
        thread = db.execute('SELECT quote(?)', (sys.argv[2],)).fetchone()[0]
        db.execute(f"""CREATE TRIGGER refuse_history_edit BEFORE INSERT ON events
            WHEN NEW.thread_id = {thread} AND NEW.kind = 'rewound'
            BEGIN SELECT RAISE(ABORT, 'edit write unavailable'); END""")
`, db, thread!, String(on)])
  const messages = page.getByTestId("user-message")
  const editor = page.getByTestId("user-message-editor")
  const draft = editor.getByRole("textbox", { name: "Edit message" })
  const editResponse = () => page.waitForResponse((response) =>
    response.url().endsWith(`/api/threads/${thread}/turns`) && response.request().method() === "POST")
  await messages.first().hover()
  await page.getByRole("button", { name: "Edit message" }).first().click()
  await expect(editor).toBeVisible()
  const [columnBox, editorBox] = await Promise.all([
    page.locator(".wb-thread-scroll > .content-column").first().boundingBox(),
    editor.boundingBox(),
  ])
  expect(columnBox).not.toBeNull()
  expect(editorBox).not.toBeNull()
  // Inline editor resolves its target width instead of collapsing to the
  // textarea's intrinsic width, while staying right-aligned within the user
  // bubble band rather than spanning the full conversation column.
  expect(editorBox!.width).toBeGreaterThanOrEqual(400)
  expect(editorBox!.width).toBeLessThanOrEqual(columnBox!.width * 0.85 + 2)
  expect(Math.abs((editorBox!.x + editorBox!.width) - (columnBox!.x + columnBox!.width))).toBeLessThan(4)
  await draft.fill(edited)
  reject(true)
  try {
    const refusal = editResponse()
    await editor.getByRole("button", { name: "Send", exact: true }).click()
    expect((await refusal).ok()).toBe(false)
    await expect(page.getByText(later, { exact: true })).toBeVisible()
    await expectEditorText(draft, edited)
  } finally {
    reject(false)
  }
  const accepted = editResponse()
  await editor.getByRole("button", { name: "Send", exact: true }).click()
  expect((await accepted).status()).toBe(202)
  await waitForIdle(page)
  await reloadOpenConversation(page)
  await readEarlierTranscript(page, messages.first())
  await expect(messages).toHaveText([edited])
  await expect(editor).toHaveCount(0)
})
