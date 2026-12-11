import { expect, test } from "@playwright/test"

import { showDeveloperLog } from "./composer-plate"

test("collapsed command leads with the action and expanded copy preserves the original", async ({ page, context, request }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"])
  const title = "Command preview"
  const created = await request.post("/api/threads", { data: { title } })
  expect(created.ok()).toBe(true)
  const { thread } = await created.json()
  const files = await request.get(`/api/threads/${thread.id}/files`)
  expect(files.ok()).toBe(true)
  const { workspace } = await files.json()
  const command = `cd "${workspace}/nested directory" && printf '%s\\n' 'preview'\n  `
  const base = {
    thread_id: thread.id, turn_id: "preview-1", agent_id: "manager",
    created_at: "2026-01-01T00:00:00Z",
  }
  await page.route(new RegExp(`/api/threads/${thread.id}/log(?:\\?|$)`), (route) => route.fulfill({ json: {
    roster: [], has_more: false, events: [
      { ...base, seq: 1, kind: "user_message", text: "Show command evidence" },
      { ...base, seq: 2, kind: "tool_call", text: `exec(${JSON.stringify({ command })})`, tool_call_id: "exec-1" },
      { ...base, seq: 3, kind: "tool_result", text: '{"stdout":"preview","exit_code":0}', tool_call_id: "exec-1" },
    ],
  } }))
  await page.goto("/")
  await showDeveloperLog(page)
  try {
    await page.getByTestId("dest-chats").click()
    await page.getByRole("button", { name: title, exact: true }).click()
    const transcript = page.getByTestId("transcript")
    const row = transcript.getByRole("button", { name: /exec.*printf.*\.\/nested directory/ })
    await expect(row).toBeVisible()
    await expect(row.getByTestId("shell-command-preview")).toHaveText("printf '%s\\n' 'preview'")
    await expect(row).not.toContainText(workspace)
    await expect(transcript.getByTestId("shell-command")).toHaveCount(0)
    await row.click()
    expect(await transcript.getByTestId("shell-command").textContent()).toBe("$ " + command)
    await transcript.getByRole("button", { name: "Copy command" }).click()
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(command)
  } finally {
    await request.put("/api/settings", { data: { ui: { transcript_mode: "user" } } })
  }
})
