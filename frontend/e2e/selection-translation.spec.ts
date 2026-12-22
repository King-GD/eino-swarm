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
    expect(requests).toEqual([{ text: word, context: { before, after }, translation_mode: "zh" }])
    await expect(menu).toBeInViewport({ ratio: 1 })
    expect(await result.innerText()).toEqual(wordResult)
    await page.screenshot({ path: info.outputPath("selection-word.png") })

    await body.selectText()
    await expect(result).toBeHidden()
    await translate.click()
    await expect(result).toHaveText(sentenceResult)
    expect(requests[1]).toEqual({ text: sentence, translation_mode: "zh" })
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

test("English UI translates Chinese and explains English selections in context", async ({ page, request }, info) => {
  const chinese = "请把音量调低。"
  const english = "Can you turn down the volume?"
  const message = chinese + " " + english
  await freshConversation(page)
  const { settings } = await (await request.get("/api/settings")).json()
  const previous = await page.evaluate(() => localStorage.getItem("zwai.locale"))
  try {
    await expect(await request.put("/api/settings", { data: {
      ui: { locale: "en" }, swarm: { ...settings.swarm, selection_translation: false },
      speech: { output: { enabled: true, source: "custom", base_url: new URL("/v1", page.url()).href,
        model: "fixture-tts", format: "wav", voice: "fixture-default" } },
    } })).toBeOK()
    await reloadOpenConversation(page)
    await expect(page.locator("html")).toHaveAttribute("lang", "en")
    await send(page, message)
    await waitForIdle(page)
    const passage = "Request: " + message
    const answer = page.getByTestId("assistant-message")
    const body = answer.getByText(passage, { exact: true })
    await readEarlierTranscript(page, body)
    await body.scrollIntoViewIfNeeded()
    const menu = page.getByTestId("selection-menu")
    const result = menu.getByRole("status", { name: "Translation" })
    await body.selectText()
    await expect(menu.getByRole("menuitem", { name: "Read aloud" })).toBeVisible()
    await expect(menu.getByRole("menuitem", { name: "Translate" })).toHaveCount(0)
    await page.keyboard.press("Escape")

    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Settings", exact: true })
    await dialog.getByRole("tab", { name: "Models", exact: true }).click()
    const toggle = dialog.getByRole("switch", { name: "Translation", exact: true })
    await expect(toggle).not.toBeChecked()
    await toggle.setChecked(true)
    await expect.poll(async () => (await (await request.get("/api/settings")).json()).settings.swarm.selection_translation).toBe(true)
    await dialog.getByRole("button", { name: "Back to app", exact: true }).click()
    await expect(dialog).toHaveCount(0)
    // A standalone heading in a rendered answer must work even with no neighbouring prose.
    const heading = answer.getByRole("heading", { name: "Result", exact: true })
    await heading.scrollIntoViewIfNeeded()
    await heading.dblclick({ position: { x: 14, y: 10 } })
    await expect.poll(() => page.evaluate(() => window.getSelection()?.toString().trim())).toBe("Result")
    await expect(menu.getByRole("menuitem", { name: "Translate" })).toBeVisible()
    await page.screenshot({ path: info.outputPath("selection-heading.png") })
    await page.keyboard.press("Escape")
    await body.scrollIntoViewIfNeeded()
    const phrase = "turn down"
    const explanation = [
      "In context", "Make a sound quieter.", "调低音量。",
      "The object is the volume, so this is about changing the level of a sound.",
      "后面的宾语是音量，所以这里指调低声音。", "",
      "Other meanings", "Decline an invitation or offer.", "拒绝邀请或提议。", "",
      "Usage examples", "Please turn down the radio while I am on the phone.", "我在打电话，请把收音机音量调低。",
      "She turned down the job.", "她拒绝了那份工作。",
    ].join("\n")
    const cases = [
      { text: chinese, mode: "en", reply: "Please turn down the volume." },
      { text: "volume", mode: "bilingual", reply: "How loud a sound is. 此处指音量。" },
      { text: english, mode: "bilingual", reply: "Could you make it quieter? 能把音量调低吗？" },
      { text: phrase, mode: "bilingual", reply: explanation },
    ]
    const requests: unknown[] = []
    const echoes: unknown[] = []
    await page.route("**/api/threads/*/translation", async route => {
      const input = route.request().postDataJSON()
      const response = await route.fetch()
      requests.push(input)
      echoes.push(await response.json())
      await route.fulfill({ response, json: { text: cases.find(c => c.text === input.text)?.reply } })
    })
    for (const [i, item] of cases.entries()) {
      const start = passage.indexOf(item.text)
      await body.evaluate((el, { start, end }) => {
        const node = el.firstChild!
        window.getSelection()!.setBaseAndExtent(node, start, node, end)
      }, { start, end: start + item.text.length })
      await expect(result).toBeHidden()
      const translate = menu.getByRole("menuitem", { name: "Translate" })
      await expect(menu.getByRole("menuitem", { name: "Read aloud" })).toBeInViewport({ ratio: 1 })
      await expect(translate).toBeInViewport({ ratio: 1 })
      if (i === 1) {
        await page.route("**/api/threads/*/translation", route => route.fulfill({ status: 504, json: {
          code: "selection_translation_timeout", error: "private diagnostic",
          translation_failure: { reason: "first_byte", seconds: 17 },
        } }), { times: 1 })
        await translate.click()
        await expect(result).toContainText("within 17s")
        await expect(result).toContainText("first-byte timeout")
        await expect(result).not.toContainText("private diagnostic")
        await expect(menu).toBeInViewport({ ratio: 1 })
        await page.screenshot({ path: info.outputPath("translation-timeout.png") })
      }
      await translate.click()
      await expect(result).toHaveText(item.reply)
      expect(await result.innerText()).toBe(item.reply)
      expect(requests[i]).toEqual({
        text: item.text, translation_mode: item.mode,
        context: { before: passage.slice(0, start), after: passage.slice(start + item.text.length) },
      })
      expect(echoes[i]).toEqual({ text: item.text })
      await expect(menu).toBeInViewport({ ratio: 1 })
      expect(await menu.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    }
    const layout = await result.evaluate(el => ({
      unusedWidth: el.parentElement!.clientWidth - el.clientWidth,
      hiddenHeight: el.scrollHeight - el.clientHeight,
    }))
    expect(layout.unusedWidth).toBeLessThanOrEqual(8)
    expect(layout.hiddenHeight).toBeLessThanOrEqual(1)
    expect(requests).toHaveLength(cases.length)
    await expect(page.getByTestId("composer-input")).toHaveValue("")
    await expect(page.getByLabel("1 annotation")).toHaveCount(0)
    await page.screenshot({ path: info.outputPath("selection-english-ui.png") })
    await menu.getByRole("menuitem", { name: "Add to chat" }).click()
    await page.getByTestId("selection-note-confirm").click()
    await page.getByLabel("1 annotation").hover()
    await expect(page.getByTestId("quote-snippet")).toContainText(phrase)
    await expect(page.getByTestId("quote-snippet")).not.toContainText(chinese)
  } finally {
    const restored = await request.put("/api/settings", { data: { ui: { locale: settings.ui.locale }, swarm: settings.swarm, speech: settings.speech } })
    await page.reload()
    await page.evaluate(locale => {
      if (locale === null) localStorage.removeItem("zwai.locale")
      else localStorage.setItem("zwai.locale", locale)
    }, previous)
    await expect(restored).toBeOK()
  }
})
