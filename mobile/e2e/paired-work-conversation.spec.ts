import { expect, test } from "@playwright/test"

test("a request involving another computer uses the paired conversation composer", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0")
  await page.getByRole("button", { name: "Back", exact: true }).click()
  await page.getByRole("button", { name: "Open Sweep the unused exports", exact: true }).click()

  const text = "Please continue the Atlas project’s latest task from the studio computer."
  const transcript = page.getByTestId("transcript")
  const replies = transcript.getByText("Here is what changed:", { exact: true })
  await expect(replies).toHaveCount(1)
  await page.getByRole("textbox", { name: "Message", exact: true }).fill(text)
  await page.getByRole("button", { name: "Send", exact: true }).click()
  await expect(transcript.getByText(text, { exact: true })).toBeVisible()
  await expect(replies).toHaveCount(2)
  await expect(page.getByRole("button", { name: "Desktop delegations", exact: true })).toHaveCount(0)
})
