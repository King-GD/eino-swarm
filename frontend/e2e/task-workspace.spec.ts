import { expectEditorText, openConversationList, openFiles, selectConversation, send, waitForIdle } from "./session"
import { mkdir, readFile, writeFile } from "node:fs/promises"
import { join } from "node:path"
import { expect, test } from "@playwright/test"

test("Windows desktop links preview and download a CSV from a task with empty Results", async ({ page, request }, info) => {
  await page.addInitScript(() => Object.defineProperty(navigator, "platform", { value: "Win32" }))
  const created = await request.post("/api/threads", { data: { title: info.title } })
  await expect(created).toBeOK()
  const { thread } = await created.json()
  const task = `/api/threads/${thread.id}`
  const name = "目录_01.csv"
  const bytes = Buffer.from("id,label\r\n1,已完成\r\n")
  try {
    const { workspace } = await (await request.get(`${task}/files`)).json()
    const dir = join(workspace, "work", "results")
    await mkdir(dir, { recursive: true, mode: 0o700 })
    await writeFile(join(dir, name), bytes, { mode: 0o600 })
    await page.goto("/?shell=desktop")
    await openConversationList(page)
    await page.getByTestId("dest-chats").click()
    await selectConversation(page, thread.id)
    await send(page, `Saved \`results\\${name}\`.`)
    await waitForIdle(page)
    const files = await openFiles(page)
    await expect(files.getByText("No deliverables yet", { exact: true })).toBeVisible()
    // Both worker reports also quote the path. Click the manager's request paragraph.
    const link = page.locator('[data-final-answer="true"]').getByRole("paragraph")
      .filter({ hasText: /^Request:/ }).getByRole("button", { name: `Preview results/${name}`, exact: true })
    await expect(link).toHaveText(`results\\${name}`)
    await link.click()
    const preview = page.getByTestId("file-preview")
    await expect(preview.getByTestId("table-preview")).toContainText("已完成")
    await expect(preview.getByTestId("file-preview-path")).toHaveText(`work/results/${name}`)
    const downloading = page.waitForEvent("download")
    await preview.getByRole("link", { name: "Download", exact: true }).click()
    const download = await downloading
    expect(download.suggestedFilename()).toBe(name)
    expect(await readFile(await download.path())).toEqual(bytes)
    await expect(preview).toBeVisible()
  } finally {
    await request.delete(task)
  }
})

test("opens task results first and reads shared project files only after switching", async ({ page, request }) => {
  const created = await request.post("/api/projects", { data: { name: "Workspace scope acceptance" } })
  expect(created.ok()).toBe(true)
  const { project } = await created.json()
  try {
    const createTask = async (title: string) => {
      const response = await request.post("/api/threads", { data: { title, project_id: project.id } })
      expect(response.ok()).toBe(true)
      const { thread } = await response.json()
      return `/api/threads/${thread.id}`
    }
    const first = await createTask("First workspace task")
    const second = await createTask("Second workspace task")
    const firstFiles = await (await request.get(`${first}/files`)).json()
    const secondFiles = await (await request.get(`${second}/files`)).json()
    const projectFiles = await (await request.get(`${first}/files?scope=project`)).json()
    expect(firstFiles.workspace).not.toBe(secondFiles.workspace)
    await writeFile(join(firstFiles.workspace, "results", "report.md"), "# First task deliverable")
    await writeFile(join(firstFiles.workspace, "work", "draft.txt"), "first intermediate file")
    await writeFile(join(secondFiles.workspace, "results", "report.md"), "# Second task deliverable")
    await writeFile(join(projectFiles.workspace, "report.md"), "# Shared project document")
    await page.goto("/")
    const projectRow = page.getByRole("button", { name: "Workspace scope acceptance", exact: true })
    if ((await projectRow.getAttribute("aria-expanded")) !== "true") await projectRow.click()
    await page.locator(`[data-testid="thread-row"][data-id="${first.split("/").at(-1)}"]`).getByTestId("row-label").click()
    await page.getByRole("tab", { name: "Files", exact: true }).click()
    const tree = page.getByTestId("file-tree")
    await expect(tree.getByRole("treeitem", { name: "Results", exact: true })).toHaveAttribute("aria-expanded", "true")
    await expect(tree.getByRole("treeitem", { name: "Working files", exact: true })).toHaveAttribute("aria-expanded", "false")
    await expect(tree.getByRole("treeitem", { name: "draft.txt", exact: true })).toHaveCount(0)
    await tree.getByRole("treeitem", { name: "report.md", exact: true }).click()
    const preview = page.getByTestId("file-preview")
    await expect(preview.getByRole("heading", { name: "First task deliverable" })).toBeVisible()
    await page.keyboard.press("Escape")
    await page.getByRole("button", { name: "Project folder", exact: true }).click()
    await expect(tree.getByRole("treeitem", { name: "Task workspaces", exact: true })).toBeVisible()
    const shared = tree.getByRole("treeitem", { name: "report.md", exact: true })
    await expect(shared.getByTitle("Delete")).toHaveCount(0)
    await shared.click()
    await expect(preview.getByRole("heading", { name: "Shared project document" })).toBeVisible()
    await page.keyboard.press("Escape")
    const rejected = await request.delete(`${first}/download/report.md?scope=project`)
    expect(rejected.status()).toBe(400)
    await page.locator(`[data-testid="thread-row"][data-id="${second.split("/").at(-1)}"]`).getByTestId("row-label").click()
    await expect(page.getByRole("button", { name: "Task files", exact: true })).toHaveAttribute("aria-pressed", "true")
    await tree.getByRole("treeitem", { name: "report.md", exact: true }).click()
    await expect(preview.getByRole("heading", { name: "Second task deliverable" })).toBeVisible()
  } finally {
    await request.delete(`/api/projects/${project.id}`).catch(() => undefined)
  }
})

test("cites the selected project file after the project's workdir changes", async ({ page, request }, info) => {
  const original = info.outputPath("Selected directory ")
  const replacement = info.outputPath("Replacement directory")
  await mkdir(original, { recursive: true, mode: 0o700 })
  await mkdir(replacement, { recursive: true, mode: 0o700 })
  await writeFile(join(original, "report.md"), "# Selected document", { mode: 0o600 })
  await writeFile(join(replacement, "report.md"), "# Other document", { mode: 0o600 })
  const name = "Project citation identity"
  const created = await request.post("/api/projects", { data: { name, workdir: original } })
  await expect(created).toBeOK()
  const { project } = await created.json()
  const projectURL = `/api/projects/${project.id}`
  try {
    const task = await request.post("/api/threads", { data: { title: "Citation task", project_id: project.id } })
    await expect(task).toBeOK()
    const { thread } = await task.json()
    const filesURL = `/api/threads/${thread.id}/files?scope=project`
    const originalView = await (await request.get(filesURL)).json()
    const citation = `@"${join(originalView.workspace, "report.md")}" `

    await page.goto("/")
    await page.getByTestId("dest-projects").click()
    const projectRow = page.getByRole("button", { name, exact: true })
    if ((await projectRow.getAttribute("aria-expanded")) !== "true") await projectRow.click()
    await page.locator(`[data-testid="thread-row"][data-id="${thread.id}"]`).getByTestId("row-label").click()
    await page.getByRole("tab", { name: "Files", exact: true }).click()
    await page.getByRole("button", { name: "Project folder", exact: true }).click()
    await page.getByTestId("file-tree").getByRole("treeitem", { name: "report.md", exact: true }).click()
    const preview = page.getByTestId("file-preview")
    await expect(preview.getByRole("heading", { name: "Selected document" })).toBeVisible()
    const cite = preview.getByRole("button", { name: "Cite @path in message", exact: true })
    const composer = page.getByTestId("composer-input")
    await cite.click()
    await expectEditorText(composer, citation)

    // Renaming at the same time gives the browser a visible catalog refresh witness.
    const renamed = `${name} updated`
    await expect(await request.patch(projectURL, { data: { name: renamed, workdir: replacement } })).toBeOK()
    await expect(page.getByRole("button", { name: renamed, exact: true })).toBeVisible()
    const replacementView = await (await request.get(filesURL)).json()
    expect(replacementView.file_view.root).not.toBe(originalView.file_view.root)
    await expect(preview.getByRole("heading", { name: "Selected document" })).toBeVisible()
    await cite.click()
    await expectEditorText(composer, `${citation}${citation}`, { timeout: 3_000 })
  } finally {
    await expect(await request.delete(projectURL)).toBeOK()
  }
})
