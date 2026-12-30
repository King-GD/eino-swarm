import { readFile } from "node:fs/promises"
import { expect, test } from "@playwright/test"

import { expectEditorText, composer, freshConversation, reloadOpenConversation } from "./session"

test.skip(process.env.ZWAI_E2E_IMAGE_GENERATION !== "1", "requires the isolated image gateway fixture")

test("a command animates then displays the original image after reopening", async ({ page, request }, info) => {
  await freshConversation(page)
  await composer(page).fill("/im")
  await page.getByTestId("slash-command-image").click()
  await expectEditorText(composer(page), "/image ")
  await composer(page).fill("/image An abstract field of color")
  await composer(page).press("Enter")

  const card = page.getByTestId("image-generation")
  await expect(card).toHaveAttribute("data-status", "running")
  await expect(card).toContainText("Generating image")
  await page.screenshot({ path: info.outputPath("generating.png"), animations: "disabled" })

  const thumbnail = card.getByAltText("generated-image.png")
  await expect(thumbnail).toBeVisible()
  await expect(card).toHaveCount(1)
  await expect.poll(() => thumbnail.evaluate((img: HTMLImageElement) => [img.naturalWidth, img.naturalHeight])).toEqual([168, 117])
  await card.getByRole("button", { name: /enlarge/i }).click()
  const preview = page.getByRole("dialog", { name: "generated-image.png" })
  await expect(preview.getByRole("img", { name: "generated-image.png" })).toBeVisible()
  await page.keyboard.press("Escape")
  const saving = page.waitForEvent("download")
  await card.getByRole("link", { name: "Save image" }).click()
  const download = await saving
  expect(download.suggestedFilename()).toBe("generated-image.png")
  const source = await thumbnail.getAttribute("src")
  expect(source).toContain("/generated-images/")
  const saved = await request.get(source!)
  expect(saved.headers()["content-type"]).toBe("image/png")
  expect(await readFile((await download.path())!)).toEqual(await saved.body())

  await reloadOpenConversation(page)
  await expect(card).toHaveCount(1)
  await expect(card).toHaveAttribute("data-status", "completed")
  await expect.poll(() => thumbnail.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(168)
  await page.screenshot({ path: info.outputPath("generated-reloaded.png") })
})

test("separate manager images keep their own files after reopening", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("Generate four separate abstract patterns.")
  await composer(page).press("Enter")
  const cards = page.getByTestId("image-generation")
  const pictures = cards.getByAltText("generated-image.png")
  async function sources() {
    await expect(cards).toHaveCount(4)
    await expect.poll(() => pictures.evaluateAll((nodes) => nodes.map(node => {
      const image = node as HTMLImageElement
      return [image.naturalWidth, image.naturalHeight]
    }))).toEqual(Array(4).fill([168, 117]))
    return pictures.evaluateAll(nodes => nodes.map(node => (node as HTMLImageElement).src).sort())
  }
  const original = await sources()
  expect(new Set(original).size).toBe(4)
  await expect(page.getByText("Finished.", { exact: true })).toBeVisible()
  await reloadOpenConversation(page)
  expect(await sources()).toEqual(original)
})

test("OCR reads only current attachments, preserves page order and survives reload", async ({ page }, info) => {
  await freshConversation(page)
  const box = composer(page)
  await box.fill("/oc")
  await page.getByTestId("slash-command-ocr").click()
  await box.press("Enter")
  await expect(page.getByText(/Attach 1–8 images/)).toBeVisible()
  const file = await readFile(new URL("./fixtures/preview-landscape.png", import.meta.url))
  const attach = async () => {
    const dataTransfer = await page.evaluateHandle(b64 => {
      const dt = new DataTransfer()
      for (const name of ["one.png", "two.png"]) dt.items.add(new File([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], name, { type: "image/png" }))
      return dt
    }, file.toString("base64"))
    const zone = page.getByTestId("composer-drop")
    await zone.dispatchEvent("dragenter", { dataTransfer })
    await zone.dispatchEvent("drop", { dataTransfer })
    await dataTransfer.dispose()
  }
  await attach()
  await box.fill("/ocr")
  await box.press("Enter")
  const region = page.getByRole("region", { name: "Extracted text" })
  await expect(region.getByText("fixture transcription", { exact: true })).toHaveCount(2)
  await expect(region.getByRole("button", { name: "Copy text" })).toBeVisible()
  await reloadOpenConversation(page)
  await expect(region.getByText("fixture transcription", { exact: true })).toHaveCount(2)
  await page.getByTestId("file-input").setInputFiles({ name: "picked.png", mimeType: "image/png", buffer: file })
  await box.fill("/ocr process")
  await page.route("**/api/threads/*/turns", route => route.fulfill({ status: 400, json: { code: "ocr_unavailable", error: "ocr_unavailable" } }), { times: 1 })
  await box.press("Enter")
  await expect(page.getByText(/No OCR model available/).first()).toBeVisible()
  await expect(box).toBeEditable()
  await expectEditorText(box, "/ocr process")
  await box.press("Enter")
  await expect(region).toHaveCount(2)
  await expect(page.getByText(/No OCR model available/)).toHaveCount(0)
  await expect(page.getByText("Finished.", { exact: true }).first()).toBeVisible()
  await page.screenshot({ path: info.outputPath("ocr-result.png") })
})

test("OCR marks a truncated page and excludes it from copy and processing after reload", async ({ page }) => {
  await freshConversation(page)
  const image = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAIAAAA2iEnWAAAAEklEQVR4nGP4bySgcOYDAwoFAF/KCVhRsx0PAAAAAElFTkSuQmCC", "base64")
  await page.getByTestId("file-input").setInputFiles({ name: "page.png", mimeType: "image/png", buffer: image })
  const box = composer(page)
  await box.fill("/ocr process")
  await box.press("Enter")
  const region = page.getByRole("region", { name: "Extracted text" })
  await expect(region.getByText(/Incomplete text/)).toBeVisible()
  await reloadOpenConversation(page)
  await expect(region.getByText(/Incomplete text/)).toBeVisible()
  await expect(region.getByText("partial fragment", { exact: true })).toBeVisible()
  await expect(region.getByRole("button", { name: "Copy text" })).toHaveCount(0)
  await expect(page.getByText("Finished.", { exact: true })).toHaveCount(0)
})
