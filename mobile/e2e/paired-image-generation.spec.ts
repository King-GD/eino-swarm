import { expect, test } from "@playwright/test"

test("a paired image replaces its live card and reopens from PC history", async ({ page }, info) => {
  await page.goto("/?mock=1&tick=700&images=1")
  await page.getByRole("button", { name: "返回", exact: true }).click()
  await page.getByTestId("project-stack").getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
  const input = page.getByLabel("消息", { exact: true })
  await input.fill("/ima")
  await page.getByTestId("slash-command-image").click()
  await expect(input).toHaveValue("/image ")
  await expect(page.locator("form").getByRole("button", { name: "发送", exact: true })).toBeDisabled()
  await input.fill("/image Draw the coast")
  await page.locator("form").getByRole("button", { name: "发送", exact: true }).click()

  const card = page.getByTestId("generated-image-result")
  await expect(card).toHaveAttribute("data-status", "running")
  await expect(card).toContainText("正在生成图片")
  await page.screenshot({ path: info.outputPath("waiting.png"), animations: "disabled" })

  const picture = card.getByAltText("生成的图片")
  await expect(picture).toBeInViewport({ ratio: 0.9 })
  await expect.poll(() => picture.evaluate((img: HTMLImageElement) => [img.naturalWidth, img.naturalHeight])).toEqual([1200, 800])
  await card.getByRole("button", { name: "查看大图" }).click()
  await expect(page.getByRole("dialog").getByTestId("phone-image-viewport")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await page.getByRole("button", { name: "返回", exact: true }).click()
  await page.getByTestId("project-stack").getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
  await expect(card).toHaveCount(1)
  await expect(card).toHaveAttribute("data-status", "completed")
  await expect(picture).toBeInViewport({ ratio: 0.9 })
  await page.screenshot({ path: info.outputPath("paired-reopened.png") })
})

test("paired images finish out of order and all reopen in the same turn", async ({ page }) => {
  await page.goto("/?mock=1&tick=100&images=batch")
  const back = page.getByRole("button", { name: "返回", exact: true })
  const open = page.getByTestId("project-stack").getByRole("button", { name: "打开 Sweep the unused exports", exact: true })
  await back.click()
  await open.click()
  await page.getByLabel("消息", { exact: true }).fill("Generate separate patterns.")
  await page.locator("form").getByRole("button", { name: "发送", exact: true }).click()
  const cards = page.getByTestId("generated-image-result")
  async function checkPictures() {
    await expect(cards).toHaveCount(4)
    for (let i = 3; i >= 0; i--) {
      const card = cards.nth(i)
      await expect(card).toHaveAttribute("data-status", "completed")
      await card.scrollIntoViewIfNeeded()
      const picture = card.getByAltText("生成的图片")
      await expect(picture).toBeVisible()
      await expect.poll(() => picture.evaluate((img: HTMLImageElement) => [img.naturalWidth, img.naturalHeight])).toEqual([1200, 800])
    }
  }
  await checkPictures()
  await back.click()
  await open.click()
  await checkPictures()
})
