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

test("project and task prefixes leave the command and edit targets visible", async ({ page, request, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"])
  const created = await request.post("/api/projects", { data: { name: "Preview roots" } })
  expect(created.ok()).toBe(true)
  const { project } = await created.json()
  try {
    const response = await request.post("/api/threads", { data: { title: "Path previews", project_id: project.id } })
    expect(response.ok()).toBe(true)
    const { thread } = await response.json()
    const { workspace } = await (await request.get(`/api/threads/${thread.id}/files`)).json()
    const command = `DEST=${workspace}/work && cat "${project.resolved_workdir}/src/input.md"`
    const edit = { file_path: workspace + "/results/output.md", search_block: "old", replace_block: "new" }
    const base = { thread_id: thread.id, turn_id: "paths", agent_id: "manager", created_at: "2026-01-01T00:00:00Z" }
    await page.route(new RegExp(`/api/threads/${thread.id}/log(?:\\?|$)`), (route) => route.fulfill({ json: {
      roster: [], has_more: false, events: [
        { ...base, seq: 1, kind: "user_message", text: "Inspect paths" },
        { ...base, seq: 2, kind: "tool_call", text: `edit(${JSON.stringify(edit)})`, tool_call_id: "edit" },
        { ...base, seq: 3, kind: "tool_result", text: "ok", tool_call_id: "edit" },
        { ...base, seq: 4, kind: "tool_call", text: `exec(${JSON.stringify({ command })})`, tool_call_id: "cmd" },
      ],
    } }))
    await page.goto("/")
    await showDeveloperLog(page)
    const projectRow = page.getByRole("button", { name: project.name, exact: true })
    if ((await projectRow.getAttribute("aria-expanded")) !== "true") await projectRow.click()
    await page.locator(`[data-testid="thread-row"][data-id="${thread.id}"]`).getByTestId("row-label").click()
    const transcript = page.getByTestId("transcript")
    const preview = transcript.getByTestId("shell-command-preview")
    await expect(preview).toHaveText('DEST=./work && cat "@/src/input.md"')
    const file = transcript.getByRole("button").filter({ has: page.getByTestId("edit-counts") })
    await expect(file).toContainText("./results/output.md")
    await expect(transcript).not.toContainText(project.resolved_workdir)
    for (const target of [preview, file.getByText("./results/output.md", { exact: true })]) {
      await expect(target).toBeVisible()
      await expect.poll(() => target.evaluate(el => el.clientWidth > 0 && el.scrollWidth <= el.clientWidth)).toBe(true)
    }
    await page.getByRole("tab", { name: "Files", exact: true }).click()
    await page.getByRole("button", { name: "Project folder", exact: true }).click()
    await expect(page.getByRole("treeitem", { name: "Task workspaces", exact: true })).toBeVisible()
    await expect(file).toContainText("./results/output.md")
    await file.click()
    await expect(transcript.getByText(edit.file_path, { exact: true })).toBeVisible()
    await preview.click()
    await expect(transcript.getByTestId("shell-command")).toHaveText("$ " + command)
    await transcript.getByRole("button", { name: "Copy command" }).click()
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(command)
  } finally {
    await request.put("/api/settings", { data: { ui: { transcript_mode: "user" } } })
    await request.delete(`/api/projects/${project.id}`)
  }
})
