import { expect, test } from "@playwright/test"
import { freshConversation, readEarlierTranscript, reloadOpenConversation, send, waitForIdle } from "./session"

test("translation uses the highlighted occurrence and keeps explanations in view", async ({ page, request }, info) => {
  const before = "Keep a record of what you "
  const word = "record"
  const after = " during the interview."
  const sentence = before + word + after
  await freshConversation(page)
  await send(page, sentence)
  await waitForIdle(page)
  const { settings } = await (await request.get("/api/settings")).json()
  const locale = await page.evaluate(() => localStorage.getItem("zwai.locale"))
  try {
    await expect(await request.put("/api/settings", { data: {
      ui: { locale: "zh" }, swarm: { ...settings.swarm, selection_translation: true },
    } })).toBeOK()
    await reloadOpenConversation(page)
    await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN")
    const body = page.getByTestId("user-message").getByText(sentence, { exact: true })
    await readEarlierTranscript(page, body)
    await body.scrollIntoViewIfNeeded()
    const wordResult = [
      "这里作动词，意思是“录下”。",
      "它跟在主语 you 后面，表示采访中做的动作。",
      "",
      "其他常见义",
      "名词，纪录。",
      "",
      "例句",
      "Can we record your answer?",
      "我们可以录下你的回答吗？",
      "She set a new record.",
      "她创造了新纪录。",
    ].join("\n")
    const sentenceResult = "请把采访期间录下的内容留档。\n\n要点\n前一个 record 是名词，后一个是动词。"
    const requests: unknown[] = []
    const echoes: unknown[] = []
    await page.route("**/api/threads/*/translation", async route => {
      const input = route.request().postDataJSON()
      requests.push(input)
      // Exercise the real route and offline source echo before simulating a longer model reply.
      const response = await route.fetch()
      echoes.push(await response.json())
      await route.fulfill({ response, json: { text: input.text === word ? wordResult : sentenceResult } })
    })
    // The second occurrence has a different grammatical role from the first.
    await body.evaluate((el, { before, word }) => {
      const text = el.firstChild!
      window.getSelection()!.setBaseAndExtent(text, before.length, text, before.length + word.length)
    }, { before, word })
    const menu = page.getByTestId("selection-menu")
    const translate = menu.getByRole("menuitem", { name: "翻译" })
    const result = menu.getByRole("status", { name: "译文" })
    await translate.click()
    await expect(result).toHaveText(wordResult)
    expect(requests).toEqual([{ text: word, context: { before, after } }])
    await expect(menu).toBeInViewport({ ratio: 1 })
    expect(await result.innerText()).toEqual(wordResult)
    await page.screenshot({ path: info.outputPath("selection-word.png") })

    await body.selectText()
    await expect(result).toBeHidden()
    await translate.click()
    await expect(result).toHaveText(sentenceResult)
    expect(requests[1]).toEqual({ text: sentence })
    expect(echoes).toEqual([{ text: word }, { text: sentence }])
    await expect(menu).toBeInViewport({ ratio: 1 })
  } finally {
    const restored = await request.put("/api/settings", { data: { ui: { locale: settings.ui.locale }, swarm: settings.swarm } })
    await page.reload()
    await page.evaluate(previous => {
      if (previous === null) localStorage.removeItem("zwai.locale")
      else localStorage.setItem("zwai.locale", previous)
    }, locale)
    await expect(restored).toBeOK()
  }
})
