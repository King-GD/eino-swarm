import { expect, test, type Page } from "@playwright/test"

import { formatQuotedMessage } from "../src/lib/quote-wire"
import { liveWorkFold } from "./composer-plate"
import { freshConversation as savedConversation, selectConversation, readEarlierTranscript, reloadOpenConversation, waitForDraftSaved } from "./session"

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
  await expect(box).toHaveValue("")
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

test("selected middle atom keeps questions separate in composer and history", async ({ page }) => {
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
  const check = async (editor: typeof box) => {
    await expect(editor).toHaveText("R“A×qA“B×qB“C×qC")
    await editor.getByTestId("inline-quote-pill").nth(1).evaluate(el => {
      const range = document.createRange()
      range.selectNode(el.closest("[data-lexical-decorator]")!)
      window.getSelection()!.removeAllRanges()
      window.getSelection()!.addRange(range)
    })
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
  await check(edit)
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

test("quoted steer retains uploaded path after retraction and editing", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const mode = settings.ui?.transcript_mode ?? "user"
  const setMode = async (transcript_mode: string) => {
    expect((await request.put("/api/settings", { data: { ui: { transcript_mode } } })).ok()).toBeTruthy()
  }
  await setMode("developer")
  try {
    await editQuotedSteer(page)
  } finally {
    await setMode(mode)
  }
})

async function editQuotedSteer(page: Page) {
  await savedConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  const box = composer(page)
  await insertQuote(page, "context")
  await page.keyboard.insertText("question")
  await page.getByTestId("file-input").setInputFiles({ name:"one.txt", mimeType:"text/plain", buffer:Buffer.from("sample") })
  await expect(page.getByText(/Waiting for/)).toBeVisible({ timeout:30000 })
  await box.press("ControlOrMeta+Enter")
  const queued = page.getByTestId("queued-steers")
  await expect(queued).toContainText("uploads/one.txt")
  await queued.getByTestId("queued-steer-edit").click()
  await expect(queued).toHaveCount(0)
  await expect(box).toBeFocused()
  await page.keyboard.type(" edited")
  await expect(box).toContainText("question edited")
  const shell = page.locator("[data-composer-box]")
  const saved = () => storedDraft(page)
  await box.press("Control+Home")
  await box.press("ArrowRight")
  await box.press("Backspace")
  await expect(box).toHaveText("question edited")
  await expect(shell).toContainText("uploads/one.txt")
  await expect.poll(saved).toMatchObject({ text: "question edited", quotes: [], uploads: ["uploads/one.txt"] })
  await page.keyboard.press("ControlOrMeta+z")
  await expect(box.getByTestId("inline-quote-pill")).toHaveCount(1)
  const original = { text: "", quotes: [expect.objectContaining({ text: "context", note: "question edited" })], uploads: ["uploads/one.txt"] }
  await expect.poll(saved).toMatchObject(original)
  await page.getByTestId("file-input").setInputFiles({ name: "two.txt", mimeType: "text/plain", buffer: Buffer.from("second") })
  const wire = formatQuotedMessage([{ text: "context", note: "question edited" }], "")
  const files = ["uploads/one.txt", "uploads/two.txt"]
  await page.route("**/deliver", route => route.fulfill({ status: 400, json: { error: "fixture refusal" } }), { times: 1 })
  for (const refused of [true, false]) {
    const sendAgain = page.waitForResponse(r => r.url().endsWith("/deliver") && r.request().method() === "POST")
    await box.press("Enter")
    const result = await sendAgain
    expect(result.ok()).toBe(!refused)
    expect(result.request().postDataJSON()).toMatchObject({ text: wire, files })
    if (refused) {
      await expect.poll(saved).toMatchObject({ ...original, files: [expect.objectContaining({ uploaded: files[1] })] })
      await expect(box.getByTestId("inline-quote-pill")).toHaveCount(1)
      await reloadOpenConversation(page)
      await expect(shell).toContainText("uploads/one.txt")
      await expect(shell).toContainText("two.txt")
      await expect(box.getByTestId("inline-quote-pill")).toHaveCount(1)
      await page.getByRole("button", { name: /continue editing/i }).click()
    }
  }
  const message = page.getByTestId("user-message").last()
  const check = async () => {
    await expect(message).toContainText("uploads/two.txt", { timeout: 30000 })
    await expect(message.getByTestId("inline-quote-pill")).toHaveCount(1)
    await expect(message).not.toContainText("<selected_text>")
    expect((await message.innerText()).match(/uploads\/\w+\.txt/g)).toEqual(["uploads/one.txt", "uploads/two.txt"])
  }
  await check()
  await waitForIdle(page)
  await reloadOpenConversation(page)
  await readEarlierTranscript(page, message)
  await check()
  await message.hover()
  await page.getByRole("button", { name: "Edit message" }).last().click()
  const edit = page.getByTestId("user-message-editor").getByRole("textbox")
  await page.route("**/api/threads/*/turns", route => route.fulfill({ status: 400, json: { error: "fixture refusal" } }), { times: 1 })
  for (let attempt = 0; attempt < 2; attempt++) {
    await expect(edit.getByTestId("inline-quote-pill")).toHaveCount(1)
    await expect(edit).toHaveText("“context×question edited")
    const resend = page.waitForResponse(r => r.url().endsWith("/turns") && r.request().method() === "POST")
    await edit.press("Enter")
    const response = await resend
    expect(response.status()).toBe(attempt === 0 ? 400 : 202)
    expect(response.request().postDataJSON()).toMatchObject({ text: wire, files })
  }
  await waitForIdle(page)
  await check()
}

test("rejected edit after last quote removal retains exactly one attachment notice", async ({ page }) => {
  await savedConversation(page)
  await insertQuote(page, "context")
  await page.keyboard.insertText("question")
  await page.getByTestId("file-input").setInputFiles({ name:"one.txt", mimeType:"text/plain", buffer:Buffer.from("sample") })
  await composer(page).press("Enter")
  const msg = page.getByTestId("user-message").last()
  await expect(msg).toContainText("uploads/one.txt")
  await waitForIdle(page)
  await msg.hover()
  await page.getByRole("button", { name:"Edit message" }).last().click()
  const edit = page.getByTestId("user-message-editor").getByRole("textbox")
  await edit.getByTestId("inline-quote-pill").hover()
  await edit.getByRole("button").click()
  const sent: unknown[] = []
  await page.route("**/api/threads/*/turns", route => {
    if (route.request().method() !== "POST") return route.continue()
    sent.push(route.request().postDataJSON())
    return route.fulfill({status:400, json:{error:"fixture refusal"}})
  })
  for (let n = 1; n <= 3; n++) {
    await expect(edit).toBeFocused()
    await edit.press("Enter")
    await expect.poll(() => sent.length).toBe(n)
    expect(sent[n - 1]).toMatchObject({ text: "question", files: ["uploads/one.txt"] })
    await expect(edit).toHaveText("question")
  }
})

test("a tall quote preview can be scrolled to its final line", async ({ page }) => {
  await savedConversation(page)
  const content = "line\n".repeat(100) + "END"
  await composer(page).evaluate((el, detail) => el.dispatchEvent(new CustomEvent("insert-quote", { detail })), content)
  const pill = composer(page).getByTestId("inline-quote-pill")
  await pill.hover()
  const tip = page.getByRole("tooltip")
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
  return (await (await page.request.get("/api/composer/drafts/" + encodeURIComponent(key), { headers: { "X-Draft-Uploads": "separate" } })).json()).draft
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
  expect(draft.uploads ?? []).toEqual([])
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

for (const action of ["append file", "save current", "use saved"] as const) {
  test("plain steer attachment ownership on " + action, async ({ page, request, context }) => {
    const previous = (await (await request.get("/api/settings")).json()).settings.ui?.transcript_mode ?? "user"
    const mode = (transcript_mode: string) => request.put("/api/settings", { data: { ui: { transcript_mode } } })
    const attach = (name: string) => page.getByTestId("file-input").setInputFiles({
      name, mimeType: "text/plain", buffer: Buffer.from(name),
    })
    await mode("developer")
    try {
      await savedConversation(page)
      await send(page, "Look at this from two angles and merge the findings")
      await expect(page.getByText(/Waiting for/)).toBeVisible()
      await composer(page).fill("T")
      await attach("A.txt")
      await composer(page).press("ControlOrMeta+Enter")
      const edit = page.getByTestId("queued-steer-edit")
      await expect(edit).toBeVisible()
      await expect.poll(() => storedDraft(page)).toMatchObject({ text: "", files: [] })
      const target = action === "append file" ? page : await context.newPage()
      const box = composer(target)
      if (target !== page) {
        const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
        await target.goto("/")
        await target.getByTestId("dest-chats").click()
        await selectConversation(target, id!)
        await expect(box).toBeEnabled()
        await expect(box).toHaveValue("")
      }
      await edit.click()
      await expect(composer(page)).toHaveValue("T")
      await expect.poll(() => storedDraft(page)).toMatchObject({ uploads: ["uploads/A.txt"] })
      const replace = action === "save current"
      if (target === page) {
        await attach("B.txt")
        await expect.poll(async () => (await storedDraft(page)).files.length).toBe(1)
      } else {
        await box.fill("B")
        await target.getByRole("button", { name: replace ? /Save this input/ : /Use the saved version/ }).click()
        await expect(box).toBeEnabled()
        await expect.poll(async () => (await storedDraft(target)).uploads ?? []).toEqual(replace ? [] : ["uploads/A.txt"])
        await reloadOpenConversation(target)
        await expect(box).toHaveValue(replace ? "B" : "T")
      }
      const shell = target.locator("[data-composer-box]")
      if (replace) await expect(shell).not.toContainText("uploads/A.txt")
      else await expect(shell).toContainText("uploads/A.txt")
      const sends: { text: string; files?: string[] }[] = []
      target.on("request", req => {
        if (req.method() === "POST" && req.url().endsWith("/deliver")) sends.push(req.postDataJSON())
      })
      await box.press("Enter")
      await expect.poll(() => sends.length).toBe(1)
      await waitForIdle(target)
      expect(sends).toHaveLength(1)
      expect(sends[0].text).toBe(replace ? "B" : "T")
      expect(sends[0].files ?? []).toEqual(replace ? [] : target === page ? ["uploads/A.txt", "uploads/B.txt"] : ["uploads/A.txt"])
    } finally {
      await mode(previous)
    }
  })
}
