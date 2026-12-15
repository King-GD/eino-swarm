import { expect, test, type APIRequestContext } from "@playwright/test"
import { composer, freshConversation, reloadOpenConversation, waitForIdle } from "./session"

async function checkNoTurn(request: APIRequestContext, base: string) {
  const response = await request.get(base + "/turns")
  expect(response.ok()).toBe(true)
  const data = await response.json()
  expect(data).toHaveProperty("turns")
  expect(data.turns ?? []).toEqual([])
}

test("approval cannot transfer to a draft saved after the click but before admission", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const first = "# Inventory\n\nCompare the selected columns."
  const next = "# Accounts\n\nList the visible columns."
  const save = async (plan_markdown: string) => {
    const result = await request.patch(base, { data: { plan_mode: true, plan_markdown } })
    expect(result.ok()).toBe(true)
    expect((await result.json()).thread.plan_markdown).toBe(plan_markdown)
  }
  await save(first)
  await reloadOpenConversation(page)
  const plan = page.getByTestId("plan-text")
  await expect(plan.getByRole("heading", { name: "Inventory" })).toBeVisible()
  // Another client wins before the original HTTP request reaches the server.
  await page.route(`**${base}/plan/implement`, async (route) => {
    expect(route.request().postDataJSON()).toEqual({ expected_plan_markdown: first })
    await save(next)
    await route.continue()
  }, { times: 1 })
  const answer = page.waitForResponse(r => r.url().endsWith(base + "/plan/implement"))
  await page.getByTestId("plan-implement").click()
  const response = await answer
  expect(response.status()).toBe(409)
  expect((await response.json()).code).toBe("plan_changed")
  await checkNoTurn(request, base)
  const current = await request.get(base)
  expect(current.ok()).toBe(true)
  expect((await current.json()).thread).toMatchObject({ plan_mode: true, plan_markdown: next })
  await expect(plan.getByRole("heading", { name: "Accounts" })).toBeVisible()
  const retry = page.waitForResponse(r => r.url().endsWith(base + "/plan/implement"))
  await page.getByTestId("plan-implement").click()
  const accepted = await retry
  expect(accepted.request().postDataJSON()).toEqual({ expected_plan_markdown: next })
  expect(accepted.status()).toBe(202)
  await waitForIdle(page)
  expect((await (await request.get(base + "/turns")).json()).turns).toHaveLength(1)
})

test("an unsaved edit cannot approve either the old or pending draft", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const first = "# Reconcile"
  const next = "# Verify"
  const saved = await request.patch(base, { data: { plan_mode: true, plan_markdown: first } })
  expect(saved.ok()).toBe(true)
  await reloadOpenConversation(page)
  const implement = page.getByTestId("plan-implement")
  await expect(implement).toBeVisible()
  await page.getByRole("button", { name: "Edit plan", exact: true }).click()
  const editor = page.getByTestId("plan-edit")
  await editor.fill(next)
  await expect(implement).toHaveCount(0)
  let unblock!: () => void
  const gate = new Promise<void>((resolve) => { unblock = resolve })
  let pending = false
  await page.route(`**${base}`, async (route) => {
    if (route.request().method() !== "PATCH") return route.continue()
    pending = true
    await gate
    await route.fulfill({ status: 409, json: { error: "Draft not saved." } })
  })
  try {
    await editor.blur()
    await expect.poll(() => pending).toBe(true)
    await expect(implement).toHaveCount(0)
  } finally { unblock() }
  await expect(page.getByText("Draft not saved.", { exact: true }).first()).toBeVisible()
  await expect(editor).toHaveValue(next)
  await expect(implement).toHaveCount(0)
  await page.unroute(`**${base}`)
  await editor.focus()
  await editor.blur()
  await expect(page.getByTestId("plan-text").getByRole("heading", { name: "Verify" })).toBeVisible()
  await expect(implement).toBeVisible()
  await checkNoTurn(request, base)
})

test("an overlong plan must stay editable without publishing its prefix", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const saved = "# Check the table"
  const original = await request.patch(base, { data: { plan_mode: true, plan_markdown: saved } })
  expect(original.ok()).toBe(true)
  await reloadOpenConversation(page)
  await page.getByRole("button", { name: "Edit plan", exact: true }).click()
  const editor = page.getByTestId("plan-edit")
  // Exercise the length boundary without simulating thousands of line breaks.
  const proposed = "Review this entry. ".repeat(5300) + "\nWait for final confirmation."
  const patch = () => page.waitForResponse(r => r.request().method() === "PATCH" && r.url().endsWith(base))
  await editor.fill(proposed)
  const rejected = patch()
  await editor.blur()
  expect((await rejected).status()).toBe(400)
  await expect(page.getByText(/Shorten the plan to 100000 characters/).first()).toBeVisible()
  await expect(editor).toBeEnabled()
  await expect(editor).toHaveValue(proposed)
  await expect(page.getByTestId("plan-implement")).toHaveCount(0)
  expect((await (await request.get(base)).json()).thread.plan_markdown).toBe(saved)
  const shorter = "# Review on request"
  await editor.fill(shorter)
  const accepted = patch()
  await editor.blur()
  expect((await accepted).ok()).toBe(true)
  await expect(page.getByTestId("plan-implement")).toBeVisible()
  expect((await (await request.get(base)).json()).thread.plan_markdown).toBe(shorter)
  await checkNoTurn(request, base)
})

test("an edit opened before a new draft was saved must not replace it", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const first = "# Current\n\nPrepare the summary."
  const replacement = "# Updated\n\nWait for new input."
  const local = "# My edit\n\nCheck the summary."
  expect((await request.patch(base, { data: { plan_mode: true, plan_markdown: first } })).ok()).toBe(true)
  await reloadOpenConversation(page)
  const edit = page.getByRole("button", { name: "Edit plan", exact: true })
  await edit.click()
  const editor = page.getByTestId("plan-edit")
  await editor.fill(local)
  const editSaved = () => page.waitForResponse(r => r.url().endsWith(base) && r.request().method() === "PATCH")
  // The editor may or may not have seen the event. The original basis of
  // the edit must still be the exact same draft in either order.
  expect((await request.patch(base, { data: { plan_markdown: replacement } })).ok()).toBe(true)
  const response = editSaved()
  await editor.blur()
  const rejected = await response
  const current = async () => (await (await request.get(base)).json()).thread.plan_markdown
  expect({ status: rejected.status(), stored: await current() }).toEqual({ status: 409, stored: replacement })
  expect(rejected.request().postDataJSON()).toMatchObject({ expected_plan_markdown: first, plan_markdown: local })
  await expect(page.getByText(/Your edit was not saved/).first()).toBeVisible()
  await expect(editor).toHaveValue(local)
  await expect(page.getByTestId("plan-implement")).toHaveCount(0)
  await editor.press("Escape")
  await expect(page.getByTestId("plan-text").getByRole("heading", { name: "Updated" })).toBeVisible()
  await edit.click()
  await expect(editor).toHaveValue(replacement)
  await editor.fill(replacement + "\n\nNotify the reviewer.")
  const accepted = editSaved()
  await editor.blur()
  expect((await accepted).ok()).toBe(true)
  expect(await current()).toBe(replacement + "\n\nNotify the reviewer.")
  await checkNoTurn(request, base)
})

test("a proposal made before a live edit cannot replace it after answering", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  await composer(page).fill("/plan compare the available records")
  await composer(page).press("Enter")
  const ask = page.getByTestId("composer-dock").getByTestId("ask-card")
  await expect(ask).toBeVisible({ timeout: 30_000 })
  const restriction = "Wait for review before making any changes."
  const revised = "# Scope\n\n" + restriction
  await page.getByRole("button", { name: "Edit plan", exact: true }).click()
  const editor = page.getByTestId("plan-edit")
  await editor.fill(revised)
  await editor.blur()
  await expect(page.getByTestId("plan-text")).toContainText(restriction)
  await ask.getByTestId("ask-option-safer").click()
  await ask.getByTestId("ask-submit").click()
  await expect(ask).toHaveCount(0)
  await waitForIdle(page)
  const { turns } = await (await request.get(base + "/turns")).json()
  expect(turns).toHaveLength(1)
  const { events } = await (await request.get(`/api/trace/${turns[0].id}`)).json() as {
    events: { kind: string; text: string; tool_call_id?: string }[]
  }
  const call = events.find(e => e.kind === "tool_call" && e.text.startsWith("propose_plan("))
  expect(call?.tool_call_id).toBeTruthy()
  const receipt = events.find(e => e.kind === "tool_result" && e.tool_call_id === call?.tool_call_id)
  expect((await (await request.get(base)).json()).thread.plan_markdown).toBe(revised)
  expect(JSON.parse(receipt!.text)).toMatchObject({ ok: false, code: "plan_changed" })
  expect(events.filter(e => e.kind === "plan_updated").map(e => e.text)).toEqual([revised])
  await expect(page.getByTestId("plan-text")).toContainText(restriction)
  await reloadOpenConversation(page)
  await expect(page.getByTestId("plan-text")).toContainText(restriction)
  await expect(page.getByTestId("plan-implement")).toBeVisible()
})
