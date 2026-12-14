import { expect, test } from "@playwright/test"

for (const language of [
  { locale: "en", message: "Message", send: "Send", back: "Back", open: "Open", complete: "Standing objective completed." },
  { locale: "zh", message: "消息", send: "发送", back: "返回", open: "打开", complete: "目标已完成。" },
]) {
  test(`completed goal leaves only a history notice: ${language.locale}`, async ({ page }, info) => {
    await page.addInitScript((locale) => localStorage.setItem("zwai.phone.locale", locale), language.locale)
    await page.goto("/?mock=1&tick=0&history=goal-complete")
    await page.getByRole("button", { name: language.back, exact: true }).click()
    await page.getByRole("button", { name: `${language.open} Trim the layout pass`, exact: true }).click()
    const title = await page.getByRole("heading", { level: 1 }).textContent()
    await expect(page.getByTestId("goal-banner")).toContainText("Verify current work")
    await page.getByLabel(language.message, { exact: true }).fill("Verify the current result.")
    await page.locator("form").getByRole("button", { name: language.send, exact: true }).click()
    for (let replay = 0; replay < 2; replay++) {
      await expect(page.getByTestId("goal-banner")).toHaveCount(0)
      await expect(page.getByTestId("transcript").getByText(language.complete, { exact: true })).toHaveCount(1)
      await expect(page.getByTestId("goal-verification-details")).toHaveCount(0)
      await page.locator(".screen-push").evaluate((el) => Promise.all(el.getAnimations().map((animation) => animation.finished)))
      await page.screenshot({ path: info.outputPath(`goal-completed-${replay}.png`), animations: "disabled" })
      if (replay === 0) {
        await page.getByRole("button", { name: language.back, exact: true }).click()
        await page.getByRole("button", { name: `${language.open} ${title}`, exact: true }).first().click()
      }
    }
  })
}

test("a verified goal keeps its evidence available after reopening", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=0&history=goal-complete&verified=1")
  const back = page.getByRole("button", { name: "返回", exact: true })
  await back.click()
  const conversation = page.getByTestId("project-stack").getByRole("button", { name: "打开 Trim the layout pass", exact: true })
  await conversation.click()
  await expect(page.getByTestId("goal-banner")).toContainText("Verify current work")
  await page.getByLabel("消息", { exact: true }).fill("Verify the current result.")
  await page.locator("form").getByRole("button", { name: "发送", exact: true }).click()
  for (let replay = 0; replay < 2; replay++) {
    await expect(page.getByTestId("goal-banner")).toHaveCount(0)
    const details = page.getByTestId("goal-verification-details")
    const result = details.getByText(/^验收命令通过 · 退出码 0 · 工具结果 #\d+$/)
    const stdout = details.getByText("Original verification output", { exact: true })
    await expect(details).toHaveCount(1)
    await expect(result).toBeHidden()
    await expect(stdout).toHaveCount(0)
    await details.getByText("验收证据", { exact: true }).click()
    await expect(result).toBeVisible()
    await expect(details.getByText("true", { exact: true })).toBeVisible()
    await expect(stdout).toBeVisible()
    if (replay === 0) {
      await back.click()
      await conversation.click()
    }
  }
})

test("a pending checklist shows the remaining work without a completion notice", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=0&history=goal-checklist")
  await page.getByRole("button", { name: "返回", exact: true }).click()
  await page.getByRole("button", { name: "打开 Trim the layout pass", exact: true }).click()
  const progress = page.getByTestId("goal-progress")
  await expect(progress).toContainText("已满足 1 / 2 项")
  await expect(progress).toContainText("Review the remaining outputs.")
  await progress.locator("summary").click()
  await expect(progress.getByText("2 / 4", { exact: true })).toBeVisible()
  await expect(progress).toContainText("Input checks passed.")
  await expect(page.getByTestId("goal-banner")).toBeVisible()
  await expect(page.getByText("目标已完成。", { exact: true })).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("goal-progress.png"), animations: "disabled" })
})
