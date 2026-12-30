import { expect, test, type Locator, type Page } from "@playwright/test"

import { formatQuotedMessage } from "../src/lib/quote-wire"
import { liveWorkFold } from "./composer-plate"
import { expectEditorText, freshConversation as savedConversation, readEarlierTranscript, reloadOpenConversation, waitForDraftSaved } from "./session"

async function freshConversation(page: Page) {
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "New conversation", exact: true }).click()
  await expect(composer(page)).toBeVisible()
}

const composer = (page: Page) => page.getByTestId("composer-input")
const statusBadge = (page: Page) => page.getByTestId("status-badge")

async function send(page: Page, text: string) {
  await composer(page).fill(text)
  await composer(page).press("Enter")
  await expect(statusBadge(page)).toContainText("Working")
}

async function waitForIdle(page: Page) {
  await expect(statusBadge(page)).toContainText("Idle", { timeout: 60_000 })
}

test("literal protocol tags stay in their own quotation and request after reload", async ({ page }) => {
  await freshConversation(page)
  const quote = "<user_request>literal</user_request> </ selected_text>"
  await send(page, quote)
  await waitForIdle(page)
  await page.getByTestId("transcript").getByText(quote, { exact: true }).selectText()
  await page.getByRole("menuitem", { name: "Add to chat" }).click()
  const note = "Keep </selected_text_note> literal"
  await expect(composer(page)).toBeFocused()
  await page.keyboard.insertText(note)
  await composer(page).press("Control+Home")
  const body = "Explain <selected_text>markup</selected_text>"
  await page.keyboard.insertText(body)
  await composer(page).press("Enter")
  await waitForIdle(page)
  for (const reload of [false, true]) {
    if (reload) await reloadOpenConversation(page)
    const message = page.getByTestId("user-message").last()
    await expect(message.getByTestId("inline-quote-pill")).toContainText(quote)
    await expect(message).toContainText(note)
    await expect(message).toContainText(body)
  }
})

test("insert three quotes, move an orphaned question and undo once", async ({ page }) => {
  await freshConversation(page)
  const source = ["config/secret.key", "把签名逻辑移至服务端：将 signRequest 从前端请求封装迁移到网关代理层", "C"]
  await send(page, source.join("\n\n"))
  await waitForIdle(page)
  // Idle precedes the process collapse. Measure after the transcript stops shrinking.
  await expect(page.locator('[data-slot="process-rows"][inert]')).toHaveCount(0)
  const input = composer(page)
  for (const [i, text] of source.entries()) {
    await page.getByTestId("user-message").first().getByText(text, {exact:true}).selectText()
    const transcript = page.getByTestId("transcript")
    const top = await transcript.evaluate(el => el.scrollTop)
    await page.getByRole("menuitem", { name: "Add to chat" }).click()
    await expect(input).toBeFocused()
    expect(await transcript.evaluate(el => el.scrollTop)).toBe(top)
    await page.keyboard.insertText(["12312", "另一问", "第三问"][i])
  }
  await input.press("Control+Home")
  await page.keyboard.insertText("总要求")
  const pills = input.getByTestId("inline-quote-pill")
  await expect(pills).toHaveCount(3)
  await pills.nth(1).hover()
  await expect(page.getByRole("tooltip")).toContainText(source[1])
  await pills.nth(1).getByRole("button").click()
  await expect(input).toContainText("总要求 另一问", { useInnerText: true })
  await expect(input).toHaveText("总要求另一问“config/secret.key×12312“C×第三问")
  await page.keyboard.press("ControlOrMeta+z")
  await expect(pills).toHaveCount(3)
  const delivery = page.waitForRequest(r => r.url().endsWith("/deliver") && r.method() === "POST")
  await input.press("Enter")
  const wire = (await delivery).postDataJSON().text
  expect(wire).toContain("<selected_text_note>\n另一问\n</selected_text_note>")
  expect(wire).toContain("<user_request>\n总要求\n</user_request>")
  const sent = page.getByTestId("user-message").last()
  await expect(sent).toContainText("总要求“config/secret.key12312“" + source[1] + "另一问“C第三问")
  await waitForIdle(page)
  const labels = sent.locator(".inline-quote-label")
  await labels.first().focus()
  await expect(page.getByRole("tooltip")).toHaveCount(0)
  await page.keyboard.press("Tab")
  await expect(labels.nth(1)).toBeFocused()
  await expect(page.getByRole("tooltip")).toHaveText(source[1])
  await page.keyboard.press("Tab")
  await expect(page.getByRole("tooltip")).toHaveCount(0)
  await sent.hover()
  await page.getByRole("button", {name: "Edit message"}).last().click()
  const edit = page.getByTestId("user-message-editor").getByRole("textbox")
  await expect(edit.getByTestId("inline-quote-pill")).toHaveCount(3)
  const resend = page.waitForRequest(r => r.url().endsWith("/turns") && r.method() === "POST")
  await edit.press("Enter")
  expect((await resend).postDataJSON().text).toBe(wire)
})

test("quotes selected text while a turn is still streaming", async ({ page }) => {
  await freshConversation(page)
  const first = "First task: outline the work"
  await send(page, first)
  await waitForIdle(page)

  await send(page, "Second task: keep writing")
  const bubble = page.getByTestId("transcript").getByText(first, { exact: true })
  await bubble.selectText()
  const add = page.getByRole("menuitem", { name: "Add to chat" })
  await expect(add).toBeVisible()

  // A live thought's inner scroll and auto-follow used to flash the pill
  // then hide it on the next token. User view folds that thought; the
  // compact row is the thing that is still streaming.
  await expect(liveWorkFold(page)).toBeVisible({ timeout: 15_000 })
  await expect(add).toBeVisible()
  await add.click()
  await expect(composer(page).getByTestId("inline-quote-pill")).toBeVisible()
})

test("backspace removes an atom, undo restores it and Shift+Enter keeps the question", async ({ page }) => {
  await freshConversation(page)
  await send(page, "config/secret.key")
  await waitForIdle(page)
  const box = composer(page)
  await box.fill("原草稿")
  await page.getByTestId("user-message").getByText("config/secret.key").selectText()
  await page.getByRole("menuitem", {name: "Add to chat"}).click()
  const atom = box.getByTestId("inline-quote-pill")
  await expect(box).toBeFocused()
  const colors = await atom.evaluate(el => {
    const root = document.documentElement
    const current = root.getAttribute("style")
    const palette = root.dataset.palette
    const dark = root.classList.contains("dark")
    const samples = []
    for (const name of ["zwai", "fofa"]) for (const mode of [false, true]) {
      root.dataset.palette = name
      root.classList.toggle("dark", mode)
      for (const size of [13, 14, 16]) {
        root.style.setProperty("--ui-font-size", size + "px")
        const box = el.closest<HTMLElement>("[data-slot=composer-input]")!
        const css = getComputedStyle(el)
        samples.push({ color: css.color, height: el.getBoundingClientRect().height / parseFloat(css.fontSize),
          overflow: box.scrollHeight - box.clientHeight, width: el.getBoundingClientRect().width })
      }
    }
    if (palette) root.dataset.palette = palette
    else delete root.dataset.palette
    root.classList.toggle("dark", dark)
    if (current === null) root.removeAttribute("style")
    else root.setAttribute("style", current)
    return samples
  })
  expect(new Set(colors.map(sample => sample.color)).size).toBe(4)
  for (const sample of colors) {
    expect(sample.overflow).toBeLessThanOrEqual(1)
    expect(sample.height).toBeCloseTo(1.5, 1)
    expect(sample.width).toBeLessThanOrEqual(265)
  }
  await atom.hover()
  await expect(page.getByRole("tooltip")).toHaveCount(0)
  await page.keyboard.insertText("追加")
  await expect(box).toHaveText("“config/secret.key×原草稿追加")
  await box.press("Control+Home")
  await box.press("ArrowRight")
  await box.press("Backspace")
  await expect(box).toHaveText("原草稿追加")
  await box.press("ControlOrMeta+z")
  await expect(atom).toHaveCount(1)
  await box.press("Control+End")
  await box.press("Shift+Enter")
  await page.keyboard.insertText("第二行")
  const request = page.waitForRequest(r => r.url().endsWith("/deliver") && r.method() === "POST")
  await box.press("Enter")
  expect((await request).postDataJSON().text).toContain("<selected_text_note>\n原草稿追加\n第二行\n</selected_text_note>")
})

test("keeps an inline question on IME confirmation, failed send and reload", async ({ page }) => {
  await freshConversation(page)
  await send(page, "quoted source")
  await waitForIdle(page)
  const box = composer(page)
  await box.fill("/go")
  await expect(page.locator("#slash-menu")).toBeVisible()
  await box.press("Escape")
  await expectEditorText(box, "")
  await page.getByTestId("user-message").getByText("quoted source").selectText()
  await page.getByRole("menuitem", {name:"Add to chat"}).click()
  await page.keyboard.insertText("追问")
  let sends = 0
  await page.route("**/deliver", route => {
    sends++
    return route.fulfill({ status:503, json:{error:"fixture refusal"} })
  })
  await box.evaluate(el => {
    el.dispatchEvent(new CompositionEvent("compositionstart", {bubbles:true}))
    el.dispatchEvent(new KeyboardEvent("keydown", {key:"Enter", isComposing:true, bubbles:true}))
    el.dispatchEvent(new CompositionEvent("compositionend", {bubbles:true}))
  })
  await expect(box).toHaveText("“quoted source×追问")
  expect(sends).toBe(0)
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(resolve)))
  await box.press("Enter")
  await expect(page.getByTestId("composer-draft-status")).toContainText("send status is unknown")
  await reloadOpenConversation(page)
  await expect(box.getByTestId("inline-quote-pill")).toHaveText(/quoted source/)
  await expect(box).toContainText("追问")
  await expect(box).toHaveAttribute("contenteditable","false")
  expect(sends).toBe(1)
  await page.getByRole("button", { name: /continue editing/ }).click()
  await expect(box).toHaveAttribute("contenteditable", "true")
  const atom = box.getByTestId("inline-quote-pill")
  await atom.hover()
  await atom.getByRole("button").click()
  await expect(atom).toHaveCount(0)
  await expect(box).toHaveText("追问")
  await expect(box).toBeFocused()
  await page.keyboard.press("ControlOrMeta+z")
  await expect(atom).toHaveCount(1)
  await expect(box).toContainText("追问")
})

// Isolate editor transitions from the selection menu covered above.
async function insertQuote(page: Page, text: string) {
  await composer(page).evaluate((el, detail) => el.dispatchEvent(new CustomEvent("insert-quote", { detail })), text)
  await expect(composer(page).getByTestId("inline-quote-pill").filter({ hasText: text })).toBeVisible()
}

async function threeQuestions(page: Page) {
  await savedConversation(page)
  const box = composer(page)
  await box.fill("RqA")
  await box.press("Home")
  await box.press("ArrowRight")
  await insertQuote(page, "A")
  await expect(box).toHaveText("R“A×qA")
  await box.press("Control+End")
  for (const id of ["B", "C"]) {
    await insertQuote(page, id)
    await page.keyboard.insertText("q" + id)
  }
  return box
}

async function selectB(editor: Locator) {
  return editor.getByTestId("inline-quote-pill").nth(1).evaluate(async el => {
    const range = document.createRange()
    range.selectNode(el.closest("[data-lexical-decorator]")!)
    window.getSelection()!.removeAllRanges()
    window.getSelection()!.addRange(range)
    // Let Lexical observe the DOM range before dispatching the clipboard event.
    await new Promise<void>(resolve => document.addEventListener("selectionchange", () => resolve(), { once: true }))
    return window.getSelection()!.getRangeAt(0).cloneContents().textContent
  })
}

async function questionEditor(page: Page, history: boolean) {
  const box = await threeQuestions(page)
  if (!history) return box
  await box.press("Enter")
  await expect(page.getByTestId("user-message").last()).toContainText("qC")
  await waitForIdle(page)
  await page.getByTestId("user-message").last().hover()
  await page.getByRole("button", { name: "Edit message" }).last().click()
  return page.getByTestId("user-message-editor").getByRole("textbox")
}

for (const history of [false, true]) {
  test(`cutting B preserves its question and clipboard in ${history ? "history" : "composer"}`, async ({ page }) => {
    const editor = await questionEditor(page, history)
    const cut = () => editor.evaluate(el => {
      const clipboardData = new DataTransfer()
      el.dispatchEvent(new ClipboardEvent("cut", { clipboardData, bubbles: true, cancelable: true }))
      return clipboardData.getData("text/plain")
    })
    await editor.press("Control+End")
    await editor.evaluate(async el => {
      const end = el.querySelector("p")!.lastChild!.firstChild!
      const start = end.textContent!.length - 1
      window.getSelection()!.setBaseAndExtent(end, start, end, start + 1)
      await new Promise<void>(resolve => document.addEventListener("selectionchange", () => resolve(), { once: true }))
    })
    expect(await cut()).toBe("C")
    await expect(editor).toHaveText("R“A×qA“B×qB“C×q")
    await page.keyboard.press("ControlOrMeta+z")
    await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
    for (const undo of [true, false]) {
      expect(await selectB(editor)).toBe("“B×")
      expect(await cut()).toBe("B")
      await expect(editor).toHaveText("RqB“A×qA“C×qC", { timeout: 3000 })
      if (undo) {
        await page.keyboard.press("ControlOrMeta+z")
        await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
      }
    }
    const sent = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith(history ? "/turns" : "/deliver"))
    await editor.press("Enter")
    expect((await sent).postDataJSON().text).toBe(formatQuotedMessage([
      { text: "A", note: "qA" }, { text: "C", note: "qC" },
    ], "R\nqB"))
  })
}

test("selected middle atom keeps questions separate in composer and history", async ({ page }) => {
  const box = await threeQuestions(page)
  const check = async (editor: typeof box, history = false) => {
    await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
    const paste = () => editor.evaluate(el => {
      const clipboardData = new DataTransfer()
      clipboardData.setData("text/plain", "X")
      el.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }))
    })
    await editor.press("Control+End")
    await paste()
    await expect(editor).toHaveText("R“A×qA“B×qB“C×qCX")
    await page.keyboard.press("ControlOrMeta+z")
    await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
    expect(await selectB(editor)).toBe("“B×")
    await page.keyboard.type("X")
    await expect(editor).toHaveText("RXqB“A×qA“C×qC")
    await page.keyboard.press("ControlOrMeta+z")
    await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
    expect(await selectB(editor)).toBe("“B×")
    if (history) {
      // An image-only paste has no attachment handler here. Keep the range for X.
      await editor.evaluate(el => {
        const clipboardData = new DataTransfer()
        clipboardData.items.add(new File(["image"], "test.png", { type: "image/png" }))
        el.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }))
      })
      await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
      expect(await page.evaluate(() => window.getSelection()!.getRangeAt(0).cloneContents().textContent)).toBe("“B×")
    }
    await paste()
    await expect(editor).toHaveText("RXqB“A×qA“C×qC")
    await expect(editor).toContainText("R XqB", { useInnerText: true })
    await page.keyboard.press("ControlOrMeta+z")
    await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
    expect(await selectB(editor)).toBe("“B×")
    await page.keyboard.press("Backspace")
    await expect(editor).toHaveText("RqB“A×qA“C×qC")
    await expect(editor).toContainText("R qB", { useInnerText: true })
    await page.keyboard.press("ControlOrMeta+z")
    await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
  }
  await check(box)
  await box.press("Enter")
  await expect(page.getByTestId("user-message").last()).toContainText("qC")
  await waitForIdle(page)
  await page.getByTestId("user-message").last().hover()
  await page.getByRole("button", { name: "Edit message" }).last().click()
  const edit = page.getByTestId("user-message-editor").getByRole("textbox")
  await check(edit, true)
  await edit.press("Control+Home")
  for (const [i, chunk] of ["R", "qA", "qB", "qC"].entries()) {
    if (i) await edit.press("ArrowRight")
    for (const _char of chunk) await edit.press("ArrowRight")
    await page.keyboard.insertText("!")
  }
  const sent: string[] = []
  page.on("request", r => { if (r.url().endsWith("/turns") && r.method() === "POST") sent.push(r.postDataJSON().text) })
  await edit.press("Enter")
  await expect(page.getByTestId("user-message").last()).toContainText("R!“AqA!“BqB!“CqC!")
  await waitForIdle(page)
  expect(sent).toEqual([formatQuotedMessage(["A", "B", "C"].map(text => ({text, note:"q" + text + "!"})), "R!")])
})

test("slash keyboard after last quote removal", async ({ page }) => {
  await savedConversation(page)
  await insertQuote(page, "A")
  const box = composer(page)
  await box.press("Backspace")
  await expect(box.getByTestId("inline-quote-pill")).toHaveCount(0)
  await box.press("/")
  const options = page.locator("#slash-menu").getByRole("option")
  await expect(options.first()).toHaveAttribute("aria-selected", "true")
  await box.press("ArrowDown")
  await expect(options.nth(1)).toHaveAttribute("aria-selected", "true")
  await box.press("ArrowUp")
  await expect(options.first()).toHaveAttribute("aria-selected", "true")
  await box.press("ArrowDown")
  const command = "/" + await options.nth(1).locator("span").first().innerText()
  await box.press("Tab")
  await expect(box).toContainText(command)
  await expect(box).toBeFocused()
  await page.keyboard.insertText("arg")
  await expect(box).toHaveText(command + " arg")
})

test("a tall quote preview can be scrolled to its final line", async ({ page }) => {
  await savedConversation(page)
  const content = "line\n".repeat(100) + "END"
  await composer(page).evaluate((el, detail) => el.dispatchEvent(new CustomEvent("insert-quote", { detail })), content)
  const pill = composer(page).getByTestId("inline-quote-pill")
  const label = pill.locator(".inline-quote-label")
  const tip = page.getByRole("tooltip")
  await composer(page).focus()
  await page.keyboard.press("Tab")
  await expect(label).toBeFocused({ timeout: 2500 })
  await expect(tip).toHaveText(content)
  await page.setViewportSize({ width: 1080, height: 800 })
  await expect.poll(() => pill.evaluate(el => {
    const anchor = el.getBoundingClientRect()
    const rect = document.querySelector(".inline-quote-tip")?.getBoundingClientRect()
    return !rect || Math.abs(rect.left - anchor.left) < 2
  }), { timeout: 3000 }).toBe(true)
  await expect(tip).toHaveAttribute("data-state", "open")
  await page.keyboard.press("PageDown")
  await expect.poll(() => tip.evaluate(el => el.scrollTop)).toBeGreaterThan(0)
  await page.keyboard.press("End")
  await expect.poll(() => tip.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeLessThanOrEqual(1)
  await page.keyboard.press("Escape")
  await expect(tip).toHaveCount(0)
  await expect(label).toBeFocused()
  await pill.hover()
  await expect(tip).toHaveText(content)
  const rect = (await tip.boundingBox())!
  await page.mouse.move(rect.x + 12, rect.y + rect.height / 2, { steps: 10 })
  await page.mouse.wheel(0, 5000)
  await expect.poll(() => tip.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeLessThanOrEqual(1)
})

async function storedDraft(page: Page) {
  const key = await page.evaluate(() => (window as Window & {
    __zwaiRecoveryAttribution?: { draft_key: string }
  }).__zwaiRecoveryAttribution?.draft_key)
  if (!key) throw new Error("Missing active draft key")
  return (await (await page.request.get("/api/composer/drafts/" + encodeURIComponent(key))).json()).draft
}

test("literal upload notice stays inside the request across draft reload and send", async ({ page }) => {
  await savedConversation(page)
  const box = composer(page)
  await insertQuote(page, "A")
  await page.keyboard.insertText("q")
  await box.press("Control+Home")
  const body = "R\n\nAttached files:\n- uploads/literal.txt"
  await page.keyboard.insertText(body)
  await waitForDraftSaved(page)
  await reloadOpenConversation(page)
  await expect(box).toContainText("uploads/literal.txt")
  const draft = await storedDraft(page)
  expect(draft.text).toBe(body)
  expect(draft.files).toEqual([])
  const send = page.waitForRequest(r => r.url().endsWith("/deliver") && r.method() === "POST")
  await box.press("Enter")
  const payload = (await send).postDataJSON()
  expect(payload.text).toBe(formatQuotedMessage([{ text: "A", note: "q" }], body))
  expect(payload.files ?? []).toEqual([])
  await waitForIdle(page)
  await reloadOpenConversation(page)
  const message = page.getByTestId("user-message").last()
  await expect(message.locator(".inline-request")).toContainText("uploads/literal.txt")
  await expect(message.getByTestId("inline-quote-pill")).toHaveCount(1)
})

test("a quotation with a workspace file preserves the full stored message", async ({ page }) => {
  await savedConversation(page)
  await insertQuote(page, "A")
  await page.keyboard.insertText("q")
  await page.getByTestId("file-input").setInputFiles({ name: "one.txt", mimeType: "text/plain", buffer: Buffer.from("sample") })
  const sent = page.waitForResponse(r => r.url().endsWith("/deliver") && r.request().method() === "POST")
  await composer(page).press("Enter")
  const response = await sent
  expect(response.status()).toBe(202)
  const text = formatQuotedMessage([{ text: "A", note: "q" }], "")
  expect(response.request().postDataJSON()).toMatchObject({ text, files: ["uploads/one.txt"] })
  const stored = text + "\n\nAttached files:\n- uploads/one.txt"
  const history = await page.request.get(response.url().replace(/\/deliver$/, "/turns"))
  expect((await history.json()).turns.at(-1).user_text).toBe(stored)
  const message = page.getByTestId("user-message").last()
  await expect(message).toContainText(text)
  await expect(message.getByRole("listitem")).toHaveText(["uploads/one.txt"])
  await waitForIdle(page)
  await reloadOpenConversation(page)
  await readEarlierTranscript(page, message)
  await expect(message).toContainText(text)
  await expect(message.getByRole("listitem")).toHaveText(["uploads/one.txt"])
  await message.hover()
  await page.getByRole("button", { name: "Edit message" }).last().click()
  await expectEditorText(page.getByTestId("user-message-editor").getByRole("textbox"), stored)
})

test("keeps selection during draft loading until Add to chat is available", async ({ page }) => {
  await savedConversation(page)
  await send(page, "quote source")
  await waitForIdle(page)
  await composer(page).fill("original draft")
  await waitForDraftSaved(page)
  let resume!: () => void
  const gate = new Promise<void>(resolve => { resume = resolve })
  await page.route("**/api/composer/drafts/thread%3A*", async route => {
    await gate
    await route.continue()
  }, { times: 1 })
  await reloadOpenConversation(page)
  await expect(composer(page)).toBeDisabled()
  await page.getByTestId("transcript").getByText("Request: quote source", { exact: true }).selectText({ timeout: 5000 })
  const add = page.getByRole("menuitem", { name: "Add to chat" })
  try {
    await expect(add).toBeDisabled({ timeout: 2500 })
    const rect = (await add.boundingBox())!
    await page.mouse.click(rect.x + rect.width / 2, rect.y + rect.height / 2)
    expect(await page.evaluate(() => window.getSelection()?.toString())).toBe("Request: quote source")
  } finally {
    resume()
  }
  await expect(add).toBeEnabled()
  await add.click()
  await expect(composer(page)).toHaveText("“Request: quote source×original draft")
})

for (const history of [false, true]) {
  test(`cross-range edits preserve the unselected question in ${history ? "history" : "composer"}`, async ({ page }) => {
    const editor = await questionEditor(page, history)
    await editor.press("Control+End")
    for (const op of ["Backspace", "Delete", "cut", "type", "paste", "multi", "send"]) {
      const multi = op === "multi"
      const range = await editor.evaluate(async (el, { multi, backward }) => {
        const atoms = el.querySelectorAll("[data-lexical-decorator]")
        const start = atoms[1].previousSibling!.firstChild!
        const end = atoms[multi ? 2 : 1]
        const parent = end.parentNode!
        const offset = Array.from(parent.childNodes).indexOf(end) + 1
        const sel = window.getSelection()!
        if (backward) sel.setBaseAndExtent(parent, offset, start, 1)
        else sel.setBaseAndExtent(start, 1, parent, offset)
        await new Promise<void>(resolve => document.addEventListener("selectionchange", () => resolve(), { once: true }))
        return sel.getRangeAt(0).cloneContents().textContent
      }, { multi, backward: ["Delete", "paste", "multi"].includes(op) })
      expect(range).toBe(multi ? "A“B×qB“C×" : "A“B×")
      if (history && op === "paste") {
        await editor.evaluate(el => {
          const clipboardData = new DataTransfer()
          clipboardData.items.add(new File(["image"], "test.png", { type: "image/png" }))
          el.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }))
        })
        await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
        expect(await page.evaluate(() => window.getSelection()!.getRangeAt(0).cloneContents().textContent)).toBe(range)
      }
      const replace = op === "type" || op === "paste"
      if (op === "cut" || op === "paste") {
        const copied = await editor.evaluate((el, type) => {
          const clipboardData = new DataTransfer()
          if (type === "paste") clipboardData.setData("text/plain", "X")
          el.dispatchEvent(new ClipboardEvent(type, { clipboardData, bubbles: true, cancelable: true }))
          return clipboardData.getData("text/plain")
        }, op)
        if (op === "cut") expect(copied).toBe("AB")
      } else if (op === "type") await page.keyboard.type("X")
      else await page.keyboard.press(op === "Delete" ? "Delete" : "Backspace")
      await expect(editor).toHaveText(multi ? "RqC“A×q" : replace ? "RXqB“A×q“C×qC" : "RqB“A×q“C×qC", { timeout: 3000 })
      if (op === "send") break
      await page.keyboard.press("ControlOrMeta+z")
      await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
    }
    const sent = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith(history ? "/turns" : "/deliver"))
    await editor.press("Enter")
    expect((await sent).postDataJSON().text).toBe(formatQuotedMessage([
      { text: "A", note: "q" }, { text: "C", note: "qC" },
    ], "R\nqB"))
  })
}

test("Add to chat is unavailable through upload, delivery and uncertain acknowledgement", async ({ page }) => {
  await savedConversation(page)
  await send(page, "source text")
  await waitForIdle(page)
  const box = composer(page)
  await box.fill("keep draft")
  await page.getByTestId("file-input").setInputFiles({ name: "keep.txt", mimeType: "text/plain", buffer: Buffer.from("keep") })
  await waitForDraftSaved(page)
  let upload!: () => void, deliver!: () => void
  const first = new Promise<void>(done => { upload = done })
  const second = new Promise<void>(done => { deliver = done })
  await page.route("**/api/threads/*/files", async route => { await first; await route.continue() })
  await page.route("**/deliver", async route => {
    await second
    await route.fulfill({ status: 503, json: { error: "test refusal" } })
  })
  const add = page.getByRole("menuitem", { name: "Add to chat" })
  const blocked = async () => {
    await page.getByTestId("transcript").getByText("source text", { exact: true }).first().selectText({ timeout: 5000 })
    await expect(add).toBeDisabled({ timeout: 3000 })
    const rect = (await add.boundingBox())!
    await page.mouse.click(rect.x + rect.width / 2, rect.y + rect.height / 2)
    expect(await page.evaluate(() => window.getSelection()?.toString())).toBe("source text")
    await page.keyboard.press("Escape")
  }
  try {
    const uploading = page.waitForRequest("**/api/threads/*/files")
    await box.press("Enter")
    await uploading
    await blocked()
    const sending = page.waitForRequest("**/deliver")
    upload()
    await sending
    await blocked()
  } finally {
    upload()
    deliver()
  }
  await expect(page.getByTestId("composer-draft-status")).toContainText("send status is unknown")
  await blocked()
  await page.getByRole("button", { name: /continue editing/ }).click()
  await expectEditorText(box, "keep draft")
  await expect(page.getByTestId("composer-attachments")).toContainText("keep.txt")
  const source = page.getByTestId("transcript").getByText("Request: source text", { exact: true })
  await source.scrollIntoViewIfNeeded()
  await source.click({ clickCount: 3, position: { x: 8, y: 8 } })
  await expect(add).toBeEnabled()
  await add.click()
  await expect(box).toContainText("source text")
  await expect(box).toContainText("keep draft")
})

test("a sent quote preview follows its anchor when the transcript scrolls", async ({ page }) => {
  await savedConversation(page)
  await insertQuote(page, "a long source ".repeat(12))
  await page.keyboard.insertText("question\n".repeat(60))
  await composer(page).press("Enter")
  await waitForIdle(page)
  const label = page.getByTestId("user-message").last().locator(".inline-quote-label")
  await readEarlierTranscript(page, label)
  await label.evaluate(el => el.scrollIntoView({ block: "center" }))
  await label.focus()
  await expect(page.getByRole("tooltip")).toHaveAttribute("data-state", "open")
  const transcript = page.getByTestId("transcript")
  const top = await transcript.evaluate(el => {
    const initial = el.scrollTop
    el.scrollBy(0, initial > 80 ? -64 : 64)
    return initial
  })
  await expect.poll(() => transcript.evaluate(el => el.scrollTop)).not.toBe(top)
  await expect.poll(() => label.evaluate(el => {
    const anchor = el.parentElement!.getBoundingClientRect()
    const rect = document.querySelector(".inline-quote-tip")?.getBoundingClientRect()
    return !rect || Math.min(Math.abs(rect.bottom - anchor.top), Math.abs(rect.top - anchor.bottom)) < 2
  })).toBe(true)
})

for (const history of [false, true]) {
  test(`deletion shortcuts preserve question ownership in ${history ? "history" : "composer"}`, async ({ page }) => {
    const editor = await questionEditor(page, history)
    const mac = await page.evaluate(() => navigator.platform.includes("Mac"))
    const word = mac ? "Alt+Backspace" : "Control+Backspace"
    const undo = async () => {
      await page.keyboard.press(mac ? "Meta+z" : "Control+z")
      await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
    }
    async function remove(key: string, scope: "B" | "cross" | "before" | "after" | "text", reverse = false, lineResult?: string) {
      await editor.press("Control+End")
      const selected = await editor.evaluate(async (el, { scope, reverse }) => {
        const b = el.querySelectorAll("[data-lexical-decorator]")[1]
        const parent = b.parentNode!
        const index = Array.from(parent.childNodes).indexOf(b)
        const qa = b.previousSibling!.firstChild!
        const qb = b.nextSibling!.firstChild!
        const sel = window.getSelection()!
        if (scope === "after") sel.collapse(qb, 0)
        else if (scope === "before") sel.collapse(qa, 2)
        else if (scope === "text") sel.setBaseAndExtent(qb, reverse ? 2 : 0, qb, reverse ? 0 : 2)
        else {
          const start = scope === "cross" ? qa : parent
          const offset = scope === "cross" ? 1 : index
          if (reverse) sel.setBaseAndExtent(parent, index + 1, start, offset)
          else sel.setBaseAndExtent(start, offset, parent, index + 1)
        }
        await new Promise<void>(resolve => document.addEventListener("selectionchange", () => resolve(), { once: true }))
        return sel.getRangeAt(0).cloneContents().textContent
      }, { scope, reverse })
      expect(selected).toBe({ B: "“B×", cross: "A“B×", before: "", after: "", text: "qB" }[scope])
      await page.keyboard.press(key)
      const expected = scope === "text" ? "R“A×qA“B×“C×qC" : scope === "cross" ? "RqB“A×q“C×qC" : "RqB“A×qA“C×qC"
      await expect(editor, key + " " + scope).toHaveText(lineResult ?? expected, { timeout: 2500 })
    }
    for (const key of mac ? [word, "Meta+Backspace"] : [word]) {
      for (const scope of ["B", "cross", "text"] as const) {
        for (const reverse of [false, true]) {
          await remove(key, scope, reverse)
          await undo()
        }
      }
    }
    for (const key of [word, "Backspace", ...(mac ? ["Control+h"] : [])]) {
      await remove(key, "after")
      await undo()
    }
    for (const key of [mac ? "Alt+Delete" : "Control+Delete", "Delete", ...(mac ? ["Control+d"] : [])]) {
      await remove(key, "before")
      await undo()
    }
    if (mac) {
      // Deleting to the start of the line consumes the entire prefix through B.
      await remove("Meta+Backspace", "after", false, "qB“C×qC")
      await undo()
    }
    await remove(word, history ? "cross" : "B", true)
    const sent = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith(history ? "/turns" : "/deliver"))
    await editor.press("Enter")
    expect((await sent).postDataJSON().text).toBe(formatQuotedMessage([
      { text: "A", note: history ? "q" : "qA" }, { text: "C", note: "qC" },
    ], "R\nqB"))
  })
}
