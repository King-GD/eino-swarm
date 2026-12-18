import { expect, test } from "@playwright/test"
import { writeFile } from "node:fs/promises"

const API_ERROR = "model API request failed: HTTP 502 Bad Gateway: unexpected end of JSON input"

for (const history of ["model-request-blocked", "legacy-model-request-blocked", "filtered-error", "filtered-incomplete"]) {
  test(`phone shows one safety notice for ${history} after reopening`, async ({ page }, info) => {
    await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
    await page.goto(`/?mock=1&tick=0&history=${history}`)
    for (const phase of ["initial", "reloaded"]) {
      await page.getByRole("button", { name: "返回", exact: true }).click()
      await page.getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
      const transcript = page.getByTestId("transcript")
      const notice = transcript.getByRole("status").filter({ hasText: "这条请求因安全限制未能处理。你可以调整请求内容，或换个问题继续。" })
      await expect(notice).toHaveCount(1)
      await expect(notice).toBeVisible()
      await expect(transcript.getByRole("button", { name: "重试", exact: true })).toHaveCount(0)
      await expect(transcript).not.toContainText(/integration security guard|model_request_blocked|content filtering/)
      await writeFile(info.outputPath(`request-blocked-${phase}.png`), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
      if (phase === "initial") await page.reload()
    }
  })
}

test("phone keeps one scheduled tool prose correction and the failed check after reload", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=0&history=scheduled-tool-prose")
  for (const stage of ["initial", "replayed"]) {
    await page.getByRole("button", { name: "返回", exact: true }).click()
    await page.getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
    const transcript = page.getByTestId("transcript")
    await expect(transcript.getByText("模型把工具调用写进了正文，调用未执行。正在请求纠正。", { exact: true })).toHaveCount(1)
    await expect(transcript.locator("p.text-destructive")).toHaveText("模型再次把工具调用写进了正文。这次调用未执行，定时检查失败。")
    await expect(transcript).not.toContainText("scheduled_tool_prose")
    if (stage === "initial") await page.reload()
  }
})

test("phone localizes an interrupted model response and its retries after reload", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=0&history=model-read-timeout")
  for (const stage of ["initial", "replayed"]) {
    await page.getByRole("button", { name: "返回", exact: true }).click()
    await page.getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
    const transcript = page.getByTestId("transcript")
    await expect(transcript.getByTestId("generation-notice")).toContainText("接收模型响应超时。")
    await expect(transcript.getByText("接收模型响应超时，正在重试。", { exact: true })).toHaveCount(2)
    await expect(transcript.locator("p.text-destructive")).toHaveText("接收模型响应超时。")
    await expect(transcript).not.toContainText("model response read timed out")
    if (stage === "initial") await page.reload()
  }
})

for (const language of [
  { locale: "en", service: "Waiting 5s before retrying the model request.", next: "Waiting 10s before retrying the model request.", candidate: "Waiting 5s before checking the unpublished answer again.", deferred: "The verification response was invalid. The unpublished answer is retained.", failed: "The verification request failed. The unpublished answer is retained.", lastFailure: "A claim has a missing or ungrounded destination quote.", unknown: "Waiting before retrying the model request.", details: "Retry details", invalid: "Waiting 10s before checking the unpublished answer again.", deferredReason: "This candidate reached the total verification attempt limit. Verification was deferred." },
  { locale: "zh", service: "等待 5 秒后重试模型请求。", next: "等待 10 秒后重试模型请求。", candidate: "等待 5 秒后重试未发布答复的核对。", deferred: "核对响应无效，未发布候选已保留。", failed: "核对请求失败，未发布候选已保留。", lastFailure: "声明的范围引文缺失或没有原文依据。", unknown: "等待后重试模型请求。", details: "重试说明", invalid: "等待 10 秒后重试未发布答复的核对。", deferredReason: "这份候选答复的核对总尝试次数达到上限，已暂缓。" },
]) {
  test(`phone separates answer checks from one service notice per cooldown (${language.locale})`, async ({ page }, info) => {
    const errors: string[] = []
    page.on("pageerror", (error) => errors.push(error.message))
    page.on("console", (message) => { if (message.type() === "error") errors.push(message.text()) })
    await page.addInitScript((locale) => localStorage.setItem("zwai.phone.locale", locale), language.locale)
    await page.goto("/?mock=1&tick=0&history=answer-backoff")
    await expect(page).toHaveURL(/history=answer-backoff/)
    await expect(page).toHaveTitle("zwai")
    for (const phase of ["first-open", "replayed"]) {
      const transcript = page.getByTestId("transcript")
      for (const text of [language.service, language.next, language.candidate, language.deferred, language.failed]) {
        await expect(transcript.getByText(text, { exact: true })).toHaveCount(1)
      }
      await expect(transcript.getByText(language.unknown, { exact: true })).toHaveCount(0)
      await expect(page.getByTestId("agent-roster")).toHaveCount(0)
      await expect(transcript).not.toContainText("private-answer")
      await expect(transcript).not.toContainText("wait_ms")
      await expect(transcript.getByText(language.invalid, { exact: true })).toHaveCount(0)
      const deferred = transcript.getByTestId("backoff-notice").filter({ hasText: language.deferred })
      await deferred.getByRole("button", { name: language.details, exact: true }).click()
      await expect(deferred.getByText(language.deferredReason, { exact: true })).toBeVisible()
      await expect(deferred.getByText(language.lastFailure, { exact: true })).toBeVisible()
      await writeFile(info.outputPath(`answer-backoff-${language.locale}-${phase}.png`), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
      if (phase === "first-open") await page.reload()
    }
    expect(errors).toEqual([])
  })
}

test("phone shows a completed reply without classifier waits or pause controls", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=0&history=invalid-answer-complete")
  const back = page.getByRole("button", { name: "返回", exact: true })
  const open = page.getByRole("button", { name: "打开 Sweep the unused exports", exact: true })
  await back.click()
  await open.click()
  for (const phase of ["first-open", "replayed"]) {
    const transcript = page.getByTestId("transcript")
    await expect(transcript.getByText("The inspection is complete.", { exact: true })).toBeVisible()
    await expect(transcript.getByTestId("backoff-notice")).toHaveCount(0)
    await expect(transcript).not.toContainText(/重试未发布答复的核对|核对响应无效|scope_quote|private-answer/)
    await expect(page.getByRole("button", { name: /核对暂缓后|^继续$|^停止$/ })).toHaveCount(0)
    await writeFile(info.outputPath(`invalid-answer-${phase}.png`), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    if (phase === "first-open") {
      await page.reload()
      // Reopen from the inbox so this also exercises the cold history route.
      await back.click()
      await open.click()
    }
  }
})

for (const language of [
  { locale: "en", back: "Back", open: "Open Sweep the unused exports", stop: "Stop", send: "Send", retry: "The model service returned a response that could not be decoded. Retrying.", error: "the model service returned a response that could not be decoded", blame: "tool call" },
  { locale: "zh", back: "返回", open: "打开 Sweep the unused exports", stop: "停止", send: "发送", retry: "模型服务返回的响应无法解析，正在重试。", error: "模型服务返回的响应无法解析。", blame: "工具调用" },
]) {
  test(`phone replays the model response decoding error without tool blame (${language.locale})`, async ({ page }, info) => {
    await page.addInitScript((locale) => localStorage.setItem("zwai.phone.locale", locale), language.locale)
    await page.goto("/?mock=1&tick=0&history=model-response-error")
    const back = page.getByRole("button", { name: language.back, exact: true })
    const open = page.getByRole("button", { name: language.open, exact: true })
    await back.click()
    const transcript = page.getByTestId("transcript")
    const error = transcript.locator("p.text-destructive")
    for (const phase of ["first-open", "reopened", "replayed"]) {
      await open.click()
      await expect(error).toHaveText(language.error)
      await expect(error).toBeVisible()
      await expect(transcript.getByText(language.retry, { exact: true })).toHaveCount(2)
      await expect(transcript).not.toContainText(language.blame)
      await expect(transcript.getByTestId("work-fold")).toHaveCount(0)
      await expect(page.getByRole("button", { name: language.stop, exact: true })).toHaveCount(0)
      await expect(page.getByRole("button", { name: language.send, exact: true })).toBeDisabled()
      await page.screenshot({ path: info.outputPath(`model-response-error-${language.locale}-${phase}.png`), animations: "disabled" })
      await back.click()
      if (phase === "reopened") {
        await page.reload()
        await back.click()
      }
    }
  })
}

test("phone preserves a failed model API status and cause when replaying an idle conversation", async ({ page }, info) => {
  await page.goto("/?mock=1&tick=0&history=api-error")
  const back = page.getByRole("button", { name: "返回", exact: true })
  const open = page.getByRole("button", { name: /^打开 Sweep the unused exports$/ })
  await back.click()
  await open.click()
  const transcript = page.getByTestId("transcript")
  // Model failures are error paragraphs, not tool arguments hidden in Work.
  const error = transcript.locator("p.text-destructive")
  await expect(error).toHaveText(API_ERROR)
  await expect(error).toBeVisible()
  await expect(transcript.getByRole("button", { name: /\b\d+ tools?\b/ })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "停止", exact: true })).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("api-error-chat.png"), animations: "disabled" })
  await back.click()
  await open.click()
  await expect(error).toHaveText(API_ERROR)
  await page.screenshot({ path: info.outputPath("api-error-reopened.png"), animations: "disabled" })
  await page.reload()
  await back.click()
  await open.click()
  await expect(error).toHaveText(API_ERROR)
  await expect(error).toBeVisible()
  await expect(page.getByRole("button", { name: "停止", exact: true })).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("api-error-replayed.png"), animations: "disabled" })
})


test("phone replay clears a successfully retried answer check", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=0&history=recovered-answer-complete")
  for (const phase of ["initial", "reloaded"]) {
    await page.getByRole("button", { name: "返回", exact: true }).click()
    await page.getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
    const transcript = page.getByTestId("transcript")
    await expect(transcript.getByText("The inspection is complete.", { exact: true })).toBeVisible()
    await expect(transcript.getByTestId("backoff-notice")).toHaveCount(0)
    await expect(transcript).not.toContainText("等待 5 秒后重试未发布答复的核对。")
    if (phase === "initial") await page.reload()
  }
})

test("phone keeps the waiting row and explains a planning conflict", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&queue=1&planningQueue=1")
  const queue = page.getByTestId("followup-queue")
  await expect(queue).toContainText("second waiting message")
  await queue.getByRole("button", { name: "second waiting message 的发送选项" }).click()
  await page.getByRole("menuitem", { name: "中断并插入", exact: true }).click()
  await expect(page.getByText(/在电脑上回到规划模式/).first()).toBeVisible()
  await expect(queue).toContainText("second waiting message")
  await expect(page.getByTestId("transcript")).not.toContainText("second waiting message")
})

for (const action of ["steer", "interrupt", "drop"]) {
  test(`phone checks a desktop edit before ${action} and waits for a new selection`, async ({ page }) => {
    await page.goto("/?mock=1&tick=0&queue=1&queueSelection=edit")
    const queue = page.getByTestId("followup-queue")
    const original = queue.getByRole("listitem").filter({ hasText: "second waiting message" })
    if (action === "interrupt") {
      await original.getByRole("button", { name: "second waiting message 的发送选项" }).click()
      await page.getByRole("menuitem", { name: "中断并插入", exact: true }).click()
    } else {
      await original.getByRole("button", { name: action === "drop" ? "移除排队消息" : "插入本轮", exact: true }).click()
    }
    await expect(page.getByText(/排队消息已变更/).first()).toBeVisible()
    const changed = queue.getByRole("listitem").filter({ hasText: "updated on desktop" })
    await expect(changed).toBeVisible()
    await expect(page.getByTestId("transcript")).not.toContainText("updated on desktop")
    await changed.getByRole("button", { name: "移除排队消息" }).click()
    await expect(changed).toHaveCount(0)
    await expect(queue).toContainText("first waiting message")
  })
}

test("phone keeps a selection intact when a paired PC cannot check revisions", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&queue=1&queueSelection=legacy")
  const queue = page.getByTestId("followup-queue")
  await queue.getByRole("button", { name: "移除排队消息" }).last().click()
  await expect(page.getByText(/请更新配对的 PC/).first()).toBeVisible()
  await expect(queue).toContainText("second waiting message")
})

test("phone shows the scheduled preamble pause and recovery action after reload", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=0&history=scheduled-preamble")
  for (const stage of ["initial", "reloaded"]) {
    await page.getByRole("button", { name: "返回", exact: true }).click()
    await page.getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
    const transcript = page.getByTestId("transcript")
    await expect(transcript.locator("p.text-destructive")).toHaveText("助手连续 3 次只预告要做什么，未给出检查结果。已暂停这项计划，请检查任务说明或模型设置后再恢复。")
    await expect(transcript).not.toContainText("scheduled_preamble_only")
    await writeFile(info.outputPath(`scheduled-pause-${stage}.png`), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    if (stage === "initial") await page.reload()
  }
})
