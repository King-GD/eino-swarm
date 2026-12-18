import { expect, test } from "@playwright/test"
import { execFileSync } from "node:child_process"
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises"
import { join } from "node:path"

test("a browser receives the exact project archive before its temporary URL expires", async ({ page, request }) => {
  const name = "Archive download"
  const created = await request.post("/api/projects", { data: { name } })
  expect(created.ok()).toBeTruthy()
  const { project } = await created.json()
  await page.goto("/")
  await page.getByRole("button", { name, exact: true }).click()
  await page.getByRole("button", { name: "Settings" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("tab", { name: "Backup" }).click()
  const [download, response] = await Promise.all([
    page.waitForEvent("download"),
    page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/backup"),
    dialog.getByRole("button", { name: "Back up this project" }).click(),
  ])
  expect(response.ok()).toBe(true)
  expect(response.request().postDataJSON()).toMatchObject({ kind: "project", project_id: project.id })
  expect(download.suggestedFilename()).toBe("project.zwai-backup")
  const bytes = await readFile(await download.path())
  expect(bytes.subarray(0, 2).toString()).toBe("PK")
  expect(bytes.equals(await response.body())).toBe(true)
})

test("a project backup joins a directory that already has another project", async ({ page, request }) => {
  const created = await request.post("/api/projects", { data: { name: "Carried" } })
  expect(created.ok()).toBeTruthy()
  const project = (await created.json()).project
  const archive = await request.post("/api/backup", {
    data: { kind: "project", project_id: project.id },
  })
  expect(archive.ok()).toBeTruthy()
  const bytes = await archive.body()
  expect(bytes.subarray(0, 2).toString()).toBe("PK")
  expect((await request.delete(`/api/projects/${project.id}`)).ok()).toBeTruthy()
  expect((await request.post("/api/projects", { data: { name: "Already" } })).ok()).toBeTruthy()

  await page.goto("/")
  await page.getByRole("button", { name: "Settings" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("tab", { name: "Backup" }).click()
  await dialog.locator("#backup-file").setInputFiles({
    name: "project.zwai-backup",
    mimeType: "application/octet-stream",
    buffer: bytes,
  })
  await dialog.getByRole("button", { name: "Add project from backup" }).click()
  await expect(dialog.getByRole("status")).toContainText("Restore finished")
  await page.keyboard.press("Escape")
  await expect(page.getByTestId("project-row").filter({ hasText: "Carried" })).toBeVisible()
  await expect(page.getByTestId("project-row").filter({ hasText: "Already" })).toBeVisible()
})

test("a full backup with a named pipe reports the omission on download and preview", async ({ page }) => {
  test.skip(process.platform === "win32", "Unix named pipe fixture")
  const root = join(process.env.ZWAI_E2E_DATA_DIR ?? ".e2e-data", "workspaces")
  await mkdir(root, { recursive: true })
  const dir = await mkdtemp(join(root, "th_pipe_"))
  try {
    execFileSync("mkfifo", [join(dir, "data")])
    const canDeny = process.getuid?.() !== 0
    if (canDeny) await writeFile(join(dir, "restricted.txt"), "unreadable", { mode: 0 })
    await page.goto("/")
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Backup" }).click()
    if (canDeny) {
      const toggle = dialog.getByRole("switch", { name: /Skip workspace files/ })
      await expect(toggle).not.toBeChecked()
      const [refusal] = await Promise.all([
        page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/backup"),
        dialog.getByRole("button", { name: "Back up all data" }).click(),
      ])
      expect(refusal.ok()).toBe(false)
      expect((await refusal.json()).error).toContain("restricted.txt")
      await toggle.click()
    }
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      dialog.getByRole("button", { name: "Back up all data" }).click(),
    ])
    await expect(dialog.getByRole("status")).toContainText(/Special files skipped.*1/)
    if (canDeny) await expect(dialog.getByRole("status")).toContainText(/read permission: 1/)
    await dialog.locator("#backup-file").setInputFiles(await download.path())
    await expect(dialog.getByRole("button", { name: "Restore all data" })).toBeVisible()
    await expect(dialog.getByText(/Special files skipped.*1/)).toBeVisible()
    if (canDeny) {
      await expect(dialog.getByRole("alert")).toContainText(/read permission: 1/)
      await dialog.getByText("View omitted paths").click()
      await expect(dialog.getByText(/restricted.txt$/)).toBeVisible()
    }
  } finally {
    await rm(dir, { recursive: true, force: true })
  }
})
