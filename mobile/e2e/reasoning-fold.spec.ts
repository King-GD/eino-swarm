import { expect, test } from "@playwright/test"

// The existing completed walkthrough has a stable header, not a live ticker
// that could accidentally satisfy a reasoning-body assertion.
const thought = "Reading the current shape before touching it."

test.use({ trace: "retain-on-failure" })
test.afterEach(async ({ page }, info) => {
  if (info.status !== info.expectedStatus) {
    await page.screenshot({ path: info.outputPath("reasoning-fold-failure.png") })
  }
})

for (const language of [
  { locale: "en", back: "Back", open: "Open Sweep the unused exports", thought: "Thought" },
  { locale: "zh", back: "返回", open: "打开 Sweep the unused exports", thought: "思考" },
]) {
  test(`reasoning needs its own toggle after opening work (${language.locale})`, async ({ page }, info) => {
    const errors: string[] = []
    page.on("pageerror", (error) => errors.push(String(error)))
    await page.addInitScript((locale) => localStorage.setItem("zwai.phone.locale", locale), language.locale)
    await page.goto("/?mock=1&tick=0")
    await page.getByRole("button", { name: language.back, exact: true }).click()
    await page.getByRole("button", { name: language.open, exact: true }).click()

    const transcript = page.getByTestId("transcript")
    await expect(transcript.getByText("Here is what changed:", { exact: true })).toBeVisible()
    const work = transcript.getByTestId("work-fold")
    await expect(work).toHaveCount(1)
    await expect(work).toHaveAttribute("aria-expanded", "false")
    await work.click()

    const toggle = transcript.getByTestId("phone-thought-toggle")
    const body = transcript.getByTestId("phone-thought")
    await expect(work).toHaveAttribute("aria-expanded", "true")
    await expect(toggle).toHaveText(language.thought)
    await expect(toggle).toHaveAttribute("aria-expanded", "false")
    await expect(body).not.toBeVisible()
    await expect(transcript.getByText("read", { exact: true })).toBeVisible()
    await expect(transcript.getByText("exec", { exact: true })).toBeVisible()
    await page.screenshot({ path: info.outputPath(`work-open-thought-closed-${language.locale}.png`) })

    const controlled = await toggle.getAttribute("aria-controls")
    expect(controlled).toBeTruthy()
    await toggle.click()
    await expect(toggle).toHaveAttribute("aria-expanded", "true")
    await expect(body).toHaveAttribute("id", controlled!)
    await expect(body).toHaveJSProperty("textContent", thought)
    await expect(body).toBeVisible()
    await page.screenshot({ path: info.outputPath(`thought-open-${language.locale}.png`) })

    await toggle.click()
    await expect(toggle).toHaveAttribute("aria-expanded", "false")
    await expect(body).not.toBeVisible()
    await expect(work).toHaveAttribute("aria-expanded", "true")
    await expect(transcript.getByText("Here is what changed:", { exact: true })).toBeVisible()
    await page.screenshot({ path: info.outputPath(`thought-closed-again-${language.locale}.png`) })
    expect(errors).toEqual([])
  })
}

for (const language of [
  { locale: "en", back: "Back", open: "Open Sweep the unused exports", thought: "Thought" },
  { locale: "zh", back: "返回", open: "打开 Sweep the unused exports", thought: "思考" },
]) {
  test(`reasoning-only live and reopened history need one disclosure (${language.locale})`, async ({ page }, info) => {
    await page.addInitScript((locale) => localStorage.setItem("zwai.phone.locale", locale), language.locale)
    await page.goto("/?mock=1&tick=0&history=reasoning-only")
    const transcript = page.getByTestId("transcript")
    const toggle = transcript.getByTestId("phone-thought-toggle")
    const body = transcript.getByTestId("phone-thought")
    for (const phase of ["live", "reopened"]) {
      await expect(transcript.getByTestId("work-fold")).toHaveCount(0)
      await expect(toggle).toHaveText(language.thought)
      await expect(toggle).toHaveAttribute("aria-expanded", "false")
      await expect(body).toHaveCount(0)
      await page.screenshot({ path: info.outputPath(`one-thought-closed-${phase}-${language.locale}.png`) })
      await toggle.click()
      await expect(body).toHaveJSProperty("textContent", thought)
      await expect(body).toBeVisible()
      await page.screenshot({ path: info.outputPath(`one-thought-open-${phase}-${language.locale}.png`) })
      await toggle.click()
      await expect(body).toHaveCount(0)
      if (phase === "live") {
        await page.getByRole("button", { name: language.back, exact: true }).click()
        await page.getByRole("button", { name: language.open, exact: true }).click()
        await expect(transcript.getByText("Here is what changed:", { exact: true })).toBeVisible()
      }
    }
  })
}

test("finishing a turn folds intermediate text and both tool groups together, including after reopening", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=300&history=process")
  const back = page.getByRole("button", { name: "Back", exact: true })
  const recent = page.getByRole("button", { name: "Open Sweep the unused exports", exact: true })
  await back.click()
  await recent.click()
  const transcript = page.getByTestId("transcript")
  const heading = transcript.getByRole("button", { name: "Execution details" })
  const update = transcript.getByText("The first check passed.", { exact: true })
  const final = transcript.getByText("Here is what changed:", { exact: true })
  await expect(heading).toHaveCount(1)
  await page.getByRole("textbox", { name: "Message", exact: true }).fill("Repeat checks")
  await page.getByRole("button", { name: "Send", exact: true }).click()
  await expect(update).toBeVisible()
  await expect(heading).toHaveCount(1)
  await expect(heading).toHaveCount(2)
  for (const phase of ["completed", "reopened"]) {
    await expect(heading.last()).toHaveAttribute("aria-expanded", "false")
    await expect(update).toHaveCount(0)
    await expect(final.last()).toBeVisible()
    await expect(transcript.getByText("Repeat checks", { exact: true })).toBeVisible()
    await expect(transcript.getByTestId("work-fold")).toHaveCount(0)
    await page.screenshot({ path: info.outputPath(`process-${phase}.png`) })
    await heading.last().tap()
    await expect(update).toHaveCount(1)
    await expect(transcript.getByText("read", { exact: true })).toBeVisible()
    await expect(transcript.getByText("exec", { exact: true })).toBeVisible()
    await expect(transcript.getByTestId("phone-thought-toggle")).toHaveAttribute("aria-expanded", "false")
    await expect(final.last()).toBeVisible()
    await page.screenshot({ path: info.outputPath(`process-open-${phase}.png`) })
    if (phase === "completed") {
      await back.click()
      await recent.click()
    }
  }
})

test("Paired gateway tool cards combine the public value and status in live and completed history", async ({ page }, info) => {
  await page.goto("/?mock=1&tick=0&history=gateway-tools")
  const transcript = page.getByTestId("transcript")
  for (const phase of ["live", "history"]) {
    if (phase === "history") {
      await page.getByRole("button", { name: "返回", exact: true }).click()
      await page.getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
      await transcript.getByRole("button", { name: "执行过程", expanded: false }).click()
    }
    await expect(transcript.getByText("记录检索 · 核对更新时间 · 已完成", { exact: true })).toBeVisible()
    const failed = transcript.getByRole("status").filter({ hasText: "记录检索 · 核对历史记录 · 失败" })
    await expect(failed.getByText("Input rejected")).toBeVisible()
    await expect(transcript.getByText("核对备案信息 · 查询 example.org 的 ICP 备案 · 已完成")).toBeVisible()
    await expect(transcript).not.toContainText(/progress_message|omit-this|data_005/)
    await page.screenshot({ path: info.outputPath("paired-tools-" + phase + ".png"), animations: "disabled" })
  }
})
