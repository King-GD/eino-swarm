import { expect, test } from "@playwright/test"
import { readFile } from "node:fs/promises"

import { freshConversation, openSavedConversation, send, waitForIdle } from "./session"

test("exports only checked saved prose and never publishes while downloading or signed out", async ({ page }) => {
  const shareTraffic: string[] = []
  page.on("request", request => {
    const path = new URL(request.url()).pathname
    if (/\/(conversation-shares|shares)(\/|$)/.test(path)) shareTraffic.push(request.method() + " " + path)
  })
  await freshConversation(page)
  const current = page.locator('[data-testid="thread-row"][aria-current="true"]')
  const id = await current.getAttribute("data-id")
  const thread = `/api/threads/${id}`
  const title = "Confidential conversation"
  expect((await page.request.patch(thread, { data: { title } })).ok()).toBeTruthy()
  const text = "已确认的内容 · Markdown **sample**"
  await send(page, text)
  await waitForIdle(page)
  const dialog = page.getByTestId("conversation-export")
  const button = (name: string) => dialog.getByRole("button", { name, exact: true })
  const opened = page.waitForResponse(r => r.url().endsWith(thread + "/export"))
  await page.getByRole("button", { name: "Export & share" }).click()
  const response = await opened
  expect(response.headers()["cache-control"]).toBe("no-store")
  const preview = await response.json()
  expect(preview.title).toBe(title)
  expect(preview.messages[0]).toEqual({ role: "user", text })
  expect(preview.messages.some((m: { role: string }) => m.role === "assistant")).toBeTruthy()
  await expect(dialog.getByText(text, { exact: true })).toBeVisible()
  await button("Clear all").click()
  await expect(button("Share link")).toBeDisabled()
  await dialog.getByRole("checkbox", { name: "User 1", exact: true }).check()
  await dialog.getByRole("checkbox", { name: "Include title" }).uncheck()
  for (const format of ["markdown", "pdf"]) {
    const pdf = format === "pdf"
    const [download, saved] = await Promise.all([
      page.waitForEvent("download"),
      page.waitForResponse(r => r.request().method() === "POST" && r.url().endsWith(thread + "/export")),
      button(pdf ? "Export PDF" : "Export Markdown").click(),
    ])
    expect(saved.status()).toBe(200)
    expect(saved.headers()["content-type"]).toContain(pdf ? "application/pdf" : "text/markdown")
    expect(saved.request().postDataJSON()).toEqual({
      format, locale: "en", indices: [0], revision: preview.revision, hide_title: true,
    })
    expect(download.suggestedFilename()).toBe(pdf ? "conversation.pdf" : "conversation.md")
    const bytes = await readFile(await download.path())
    expect(bytes.equals(await saved.body())).toBe(true)
    if (pdf) {
      expect(bytes.subarray(0, 5).toString()).toBe("%PDF-")
      expect(bytes.subarray(-20).toString()).toContain("%%EOF")
    } else {
      expect(bytes.toString()).toBe(`# Untitled conversation\n\n## User\n\n${text}\n`)
    }
  }
  expect(shareTraffic).toEqual([])
  await button("Share link").click()
  await expect(dialog.getByRole("alert")).toContainText("Sign in")
  await expect(button("Create link")).toHaveCount(0)
  expect(shareTraffic).toEqual(["GET /api/conversation-shares"])
  await button("Back").click()
  expect((await page.request.patch(thread, { data: { title: "Changed while reviewing" } })).ok()).toBeTruthy()
  await button("Export Markdown").click()
  await expect(dialog.getByRole("alert")).toContainText("changed")
  await button("Reload preview").click()
  await expect(dialog.getByText("Changed while reviewing")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(dialog).toHaveCount(0)

  const second = await openSavedConversation(page)
  const original = page.locator(`[data-testid="thread-row"][data-id="${id}"]`)
  await original.hover()
  await original.getByRole("button", { name: "More" }).click()
  await page.getByRole("menuitem", { name: "Export & share" }).click()
  await expect(dialog.getByText(text, { exact: true })).toBeVisible()
  await expect(current).toHaveAttribute("data-id", second)
  await page.keyboard.press("Escape")
  await page.getByRole("button", { name: "Export & share" }).click()
  await expect(dialog).toContainText("no saved messages")
  await expect(button("Share link")).toHaveCount(0)
  expect(shareTraffic).toEqual(["GET /api/conversation-shares"])
})
