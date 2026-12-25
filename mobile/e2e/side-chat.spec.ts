import { expect, test } from "@playwright/test"

import { startAccountFixture } from "./account-fixture/browser-fixture"

test("paired side chat streams, quotes, cancels and reconnects without sending to the task", async ({ page }, info) => {
  test.setTimeout(150_000)
  await page.setViewportSize({ width: 320, height: 640 })
  const fixture = await startAccountFixture(info, ["--side-chat"])
  const state = async () => (await (await page.request.get(fixture.origin + "/fixture/side-chat/state")).json()).data as {
    requests: { question: string; selected_quotation: string; selected_message: { role: string; text: string }; earlier_side_chat: { question: string; answer: string }[] | null }[]
    cancelled: number
  }
  const advance = async () => expect((await page.request.post(fixture.origin + "/fixture/side-chat/advance")).status()).toBe(204)

  try {
    const offer = (await (await page.request.get(fixture.origin + "/fixture/anonymous-offer?origin=primary")).json()).data.uri as string
    await page.addInitScript(origin => {
      localStorage.setItem("zwai.phone.locale", "en")
      localStorage.setItem("zwai.phone.gateway.origin", origin)
      // The socket still talks to the real Pairlink relay, including its Noise
      // handshake. Close that exact connection with a side reply in flight.
      const Socket = window.WebSocket
      let paired: WebSocket | undefined
      window.WebSocket = class extends Socket {
        constructor(url: string | URL, protocols?: string | string[]) {
          super(url, protocols)
          if (String(url) === origin.replace(/^http/, "ws") + "/pairlink/v1/ws") paired = this
        }
      }
      window.addEventListener("fixture-pairlink-disconnect", () => paired?.close())
    }, fixture.origin)
    await page.goto("/")
    await page.getByRole("button", { name: "Other ways", exact: true }).click()
    await page.getByLabel("Pairing URI").fill(offer)
    await page.getByRole("button", { name: "Paste and bind", exact: true }).click()
    await page.getByRole("button", { name: /Native PC conversation/ }).click()

    const main = page.getByRole("textbox", { name: "Message", exact: true })
    const transcript = page.getByTestId("transcript")
    const mainText = "Gather the task evidence"
    const quote = "task evidence"
    await main.fill(mainText)
    await page.getByRole("button", { name: "Send", exact: true }).click()
    const evidence = transcript.getByText("Main task evidence", { exact: true })
    await expect(evidence).toBeVisible()
    await main.fill("Unsent main draft")
    await transcript.getByText(mainText, { exact: true }).evaluate((node, quote) => {
      const text = node.firstChild!
      const start = text.textContent!.indexOf(quote)
      const range = document.createRange()
      range.setStart(text, start)
      range.setEnd(text, start + quote.length)
      window.getSelection()?.removeAllRanges()
      window.getSelection()?.addRange(range)
      document.dispatchEvent(new Event("selectionchange"))
    }, quote)
    await page.getByRole("button", { name: "Quote in side chat", exact: true }).click()

    const panel = page.getByRole("dialog", { name: "Task side chat" })
    const side = panel.getByRole("textbox", { name: "Side question" })
    const send = panel.getByRole("button", { name: "Send side question" })
    const cancel = panel.getByRole("button", { name: "Cancel side reply" })
    const partial = panel.getByTestId("side-chat-partial")
    await expect(panel.getByTestId("side-chat-quote")).toHaveText(quote)
    const ask = async (question: string) => {
      await side.fill(question)
      await send.click()
      await expect(partial.locator("strong")).toHaveText("Side evidence")
    }
    const first = { question: "What supports this?", answer: "**Side evidence** is ready." }
    const rendered = "Side evidence is ready."
    const replies = panel.locator("p").filter({ hasText: rendered })
    await ask(first.question)
    await expect(replies).toHaveCount(0)
    await expect(cancel).toBeInViewport()
    expect(await panel.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
    await page.screenshot({ path: info.outputPath("side-chat-stream.png"), animations: "disabled" })
    await advance()
    await expect(replies.locator("strong")).toHaveText("Side evidence")
    expect((await state()).requests[0]).toMatchObject({
      question: first.question, selected_quotation: quote, selected_message: { role: "user", text: mainText },
    })

    await ask("Cancel only this reply")
    await panel.evaluate(node => {
      node.addEventListener("submit", event => {
        const submitter = (event as SubmitEvent).submitter
        node.setAttribute("data-cancel-submitted", submitter?.getAttribute("aria-label") ?? "true")
      }, { once: true })
    })
    await cancel.click()
    expect(await panel.getAttribute("data-cancel-submitted")).toBeNull()
    await expect(partial).toHaveCount(0)
    await expect(side).toHaveValue("Cancel only this reply")
    await expect.poll(async () => (await state()).cancelled).toBe(1)
    expect((await state()).requests[1].earlier_side_chat).toEqual([first])

    await ask("Interrupted during streaming")
    await page.evaluate(() => window.dispatchEvent(new Event("fixture-pairlink-disconnect")))
    await expect(panel.getByRole("alert")).toContainText("The connection was interrupted")
    await expect(partial).toHaveCount(0)
    await expect(replies).toBeVisible()
    await expect(side).toHaveValue("Interrupted during streaming")
    await expect(send).toBeEnabled()
    await expect.poll(async () => (await state()).cancelled).toBe(2)
    expect((await state()).requests).toHaveLength(3)

    await send.click()
    await expect(partial).toHaveText("Side evidence")
    expect((await state()).requests[3]).toMatchObject({ question: "Interrupted during streaming", earlier_side_chat: [first] })
    await advance()
    await expect(replies).toHaveCount(2)

    await panel.getByRole("button", { name: "Close side chat" }).click()
    await expect(main).toHaveValue("Unsent main draft")
    await expect(evidence).toBeVisible()
    await expect(transcript).not.toContainText(first.question)
    await expect(transcript).not.toContainText(first.answer)
    await expect(transcript).not.toContainText(rendered)
    await page.getByRole("button", { name: "Task side chat", exact: true }).click()
    await expect(panel).toBeVisible()
    await expect(replies).toHaveCount(2)
    await expect(panel.getByTestId("side-chat-quote")).toHaveCount(0)
  } finally {
    await fixture.cleanup()
  }
})

test("plan and peer formatting survive a side reply file preview and Back", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&history=file-links&file-preview=task-workspaces")
  const transcript = page.getByTestId("transcript")
  await expect(transcript.getByRole("heading", { name: "File review" })).toBeVisible()
  await expect(transcript.getByRole("heading", { name: "Source notes" })).toBeVisible()
  await expect(transcript.getByRole("cell", { name: "Ready" })).toBeVisible()
  await page.getByRole("button", { name: "任务侧聊", exact: true }).tap()
  const dialog = page.getByRole("dialog", { name: "任务侧聊" })
  const input = dialog.getByRole("textbox", { name: "侧聊问题" })
  await input.fill("Report")
  await dialog.getByRole("button", { name: "发送侧聊问题" }).tap()
  const link = dialog.getByRole("button", { name: "the task result" })
  await expect(link).toBeVisible()
  await input.fill("Next question")
  for (const back of ["button", "escape"]) {
    await link.tap()
    await expect(page.getByTestId("phone-file-preview")).toContainText("Current task deliverable")
    await expect(dialog).toHaveCount(0)
    if (back === "button") await page.getByRole("button", { name: "返回", exact: true }).tap()
    else await page.keyboard.press("Escape")
    await expect(link).toBeFocused()
    await expect(input).toHaveValue("Next question")
  }
  await dialog.getByRole("button", { name: "关闭侧聊" }).tap()
  await expect(transcript).toBeVisible()
})
