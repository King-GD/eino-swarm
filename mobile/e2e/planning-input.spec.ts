import { expect, test } from "@playwright/test"

for (const [scenario, copy] of [["stale", "规划状态已变更"], ["legacy", "请更新配对的 PC"]] as const) {
  test(`phone keeps the draft when the planning submission is refused by a ${scenario} PC`, async ({ page }) => {
    await page.goto("/?mock=1&tick=0&planningInput=" + scenario)
    await expect(page.getByText("规划中", { exact: true })).toBeVisible()
    const composer = page.getByTestId("message-composer")
    const input = composer.locator("textarea")
    const draft = "Review both source columns."
    await input.fill(draft)
    if (scenario === "stale") {
      await composer.locator('input[type=file]').setInputFiles({ name: "columns.txt", mimeType: "text/plain", buffer: Buffer.from("left right") })
      await expect(page.getByText("columns.txt", { exact: true }).first()).toBeVisible()
    }
    await composer.locator('button[type=submit]').click()
    await expect(page.getByText(copy, { exact: false }).first()).toBeVisible()
    await expect(input).toHaveValue(draft)
    await expect(input).toBeEditable()
    if (scenario === "stale") await expect(page.getByText("columns.txt", { exact: true }).first()).toBeVisible()
    await expect(page.getByTestId("transcript")).not.toContainText(draft)
  })
}

test("a planning refusal leaves the edited message and its original history available", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&history=input-images&planningInput=stale")
  await page.getByRole("button", { name: "返回", exact: true }).click()
  await page.getByTestId("project-stack").getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
  await expect(page.getByText("规划中", { exact: true })).toBeVisible()
  await page.getByRole("button", { name: "编辑消息", exact: true }).tap()
  const editor = page.getByRole("textbox", { name: "编辑消息", exact: true })
  await expect(editor).toHaveValue("Screenshots from the PC")
  await editor.fill("Check the two images again.")
  await page.getByRole("button", { name: "重新发送", exact: true }).tap()
  await expect(page.getByText(/规划状态已变更/).first()).toBeVisible()
  await expect(editor).toHaveValue("Check the two images again.")
  await page.getByRole("button", { name: "取消", exact: true }).tap()
  await expect(page.getByText("Screenshots from the PC", { exact: true })).toBeVisible()
  await expect(page.getByText("I received both screenshots.", { exact: true })).toBeVisible()
})
