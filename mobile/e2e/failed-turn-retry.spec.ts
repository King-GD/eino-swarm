import { expect, test } from "@playwright/test"

test("retries the latest failed paired turn in place and keeps the earlier failure", async ({ page }, info) => {
  await page.goto("/?mock=1&tick=0&history=failed-turn-retry")
  const back = page.getByRole("button", { name: "返回", exact: true })
  await back.click()
  const thread = page.getByTestId("project-stack").getByRole("button", { name: "打开 Sweep the unused exports", exact: true })
  await thread.click()
  const transcript = page.getByTestId("transcript")
  const retry = transcript.getByRole("button", { name: "重试", exact: true })
  const failure = transcript.getByText("The model connection closed.", { exact: true })
  const earlier = transcript.getByText("Earlier model failure.", { exact: true })
  const original = transcript.getByText("Verify the latest observation.", { exact: true })
  const result = transcript.getByText("The observation is confirmed.", { exact: true })

  await expect(retry).toHaveCount(1)
  const failedTurnRow = failure.locator("xpath=ancestor::*[@data-phone-turn][1]")
  await expect(failedTurnRow.getByRole("button", { name: "重试", exact: true })).toBeEnabled()
  await page.screenshot({ path: info.outputPath("paired-turn-retry.png"), animations: "disabled" })
  await retry.tap()
  await expect(result).toBeVisible()
  await expect(retry).toHaveCount(0)
  await expect(failure).toHaveCount(0)
  await expect(earlier).toHaveCount(1)
  await expect(original).toHaveCount(1)
  await expect(transcript.getByText("The inspection result was saved.", { exact: true })).toHaveCount(1)
  await expect(result.locator("xpath=ancestor::*[@data-phone-turn][1]")).toHaveAttribute(
    "data-phone-turn", (await original.locator("xpath=ancestor::*[@data-phone-turn][1]").getAttribute("data-phone-turn"))!,
  )

  await back.click()
  await thread.click()
  await expect(result).toBeVisible()
  await expect(failure).toHaveCount(0)
  await expect(earlier).toHaveCount(1)
  await expect(original).toHaveCount(1)
  await expect(retry).toHaveCount(0)
})
