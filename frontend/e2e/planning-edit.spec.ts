import { expect, test } from "@playwright/test"

import { expectEditorText, freshConversation, readEarlierTranscript, reloadOpenConversation, send, waitForIdle } from "./session"

test("leaving planning while editing history preserves the timeline through a retry", async ({ page, request }) => {
  await freshConversation(page)
  const original = "Compare both outputs"
  const later = "Describe the differences"
  const edited = "Review the changed fields"
  for (const text of [original, later]) {
    await send(page, text)
    await waitForIdle(page)
  }
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const plan = async (plan_mode: boolean) => {
    expect((await request.patch(base, { data: { plan_mode } })).ok()).toBe(true)
  }
  await plan(true)
  await reloadOpenConversation(page)
  const banner = page.getByTestId("plan-banner")
  await expect(banner).toBeVisible()
  const messages = page.getByTestId("user-message")
  const editor = page.getByTestId("user-message-editor")
  const draft = editor.getByRole("textbox", { name: "Edit message" })
  const first = messages.filter({ hasText: original })
  await readEarlierTranscript(page, first)
  await first.hover()
  await page.getByRole("button", { name: "Edit message" }).first().click()
  await draft.fill(edited)
  await banner.getByRole("button", { name: "Leave planning" }).click()
  await expect(banner).toHaveCount(0)

  const submit = async () => {
    const response = page.waitForResponse(r => r.request().method() === "POST" && r.url().endsWith(base + "/turns"))
    await editor.getByRole("button", { name: "Send", exact: true }).click()
    return response
  }
  for (let attempt = 0; attempt < 2; attempt++) {
    const refused = await submit()
    expect(refused.status()).toBe(409)
    expect((await refused.json()).code).toBe("plan_changed")
    expect(refused.request().postDataJSON()).toMatchObject({ text: edited, planning_only: true, from_event_seq: expect.any(Number) })
    await expect(page.getByText(/To resend an edit you started in planning/).first()).toBeVisible()
    await expectEditorText(draft, edited)
    await expect(page.getByText(later, { exact: true })).toBeVisible()
  }
  await plan(true)
  const accepted = await submit()
  expect(accepted.status()).toBe(202)
  expect(accepted.request().postDataJSON()).toMatchObject({ planning_only: true, text: edited })
  await expect(messages).toHaveText([edited])
  await expect(editor).toHaveCount(0)
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  expect((await request.post(base + "/interrupt")).status()).toBe(202)
  await waitForIdle(page)
})
