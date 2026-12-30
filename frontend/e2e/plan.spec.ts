import { expect, test } from "@playwright/test"

import { expectEditorText, composer, freshConversation, reloadOpenConversation, statusBadge, waitForIdle } from "./session"

test("plan command drafts then implements", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("/plan inspect then change")
  await composer(page).press("Enter")
  await expect(page.getByTestId("plan-banner")).toContainText("Planning")
  await expect(statusBadge(page)).toContainText("Working")
  const ask = page.getByTestId("composer-dock").getByTestId("ask-card")
  await expect(ask).toBeVisible({ timeout: 30_000 })
  await expect(ask).toContainText("Your answer needed")
  await expect(ask.getByTestId("ask-mark")).toBeVisible()
  await expect(ask).not.toHaveClass(/animate-ask-ring/)
  await expect(ask.locator("[data-testid=ask-mark] .animate-ping")).toHaveCount(0)
  await expect(statusBadge(page)).toContainText("Your turn")
  await expect(
    statusBadge(page).locator("[data-testid=ask-mark] .animate-ping"),
  ).toHaveCount(1)
  const transcript = page.getByTestId("transcript")
  await expect(transcript.getByText("Waiting for your answer")).toBeVisible()
  // This fixture asks before emitting thought or tool rows to fold.
  await expect(transcript.getByTestId("work-fold")).toHaveCount(0)
  await expect(transcript.getByRole("radio")).toHaveCount(0)
  const bounds = (await ask.boundingBox())!
  const input = (await composer(page).boundingBox())!
  expect(bounds.y + bounds.height).toBeLessThanOrEqual(input.y)
  await composer(page).fill("Draft for later")
  await page.route("**/api/threads/*/answers", route =>
    route.fulfill({ status: 503, json: { error: "Answer temporarily unavailable" } }), { times: 1 })
  await ask.getByTestId("ask-option-safer").click()
  await ask.getByTestId("ask-submit").click()
  await expect(ask.getByTestId("ask-option-safer")).toHaveAttribute("aria-checked", "true")
  await expect(page.getByText(/Answer temporarily unavailable/).first()).toBeVisible()
  await ask.getByTestId("ask-submit").click()
  await expect(ask).toHaveCount(0)
  await expect(page.getByText(/Answer temporarily unavailable/)).toHaveCount(0)
  await waitForIdle(page)
  await expectEditorText(composer(page), "Draft for later")
  const plan = page.getByTestId("plan-text")
  await expect(plan.getByRole("heading", { name: "Plan" })).toBeVisible()
  await page.getByRole("button", { name: "Edit plan", exact: true }).click()
  const edit = page.getByTestId("plan-edit")
  await expect(edit).toHaveValue(/^# Plan/)
  await edit.press("Escape")
  await expect(plan.getByRole("heading", { name: "Plan" })).toBeVisible()
  await transcript.getByTestId("turn-process").click()
  await expect(transcript).toContainText("Plan updated.")
  await page.getByTestId("plan-implement").click()
  await expect(statusBadge(page)).toContainText("Working")
  await waitForIdle(page)
  await expect(page.getByTestId("plan-banner")).toHaveCount(0)
  await expect(page.getByTestId("transcript")).toContainText(
    "The human accepted the plan. Execute it.",
  )
})

test("a late plan implementation reply cannot restart a completed turn", async ({ page, request }) => {
  await page.addInitScript(() => {
    const fetch = window.fetch
    window.fetch = async (...args) => {
      const reply = await fetch(...args)
      if (typeof args[0] === "string" && args[0].endsWith("/plan/implement")) {
        const read = reply.json.bind(reply)
        reply.json = async () => {
          const body = await read()
          // The request and store continuations run before this task.
          setTimeout(() => { document.documentElement.dataset.implementationReply = "read" }, 0)
          return body
        }
      }
      return reply
    }
  })
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const staged = await request.patch("/api/threads/" + id, {
    data: { plan_mode: true, plan_markdown: "# Plan\n\nImplement the approved change." },
  })
  expect(staged.ok()).toBe(true)
  await reloadOpenConversation(page)

  let release!: () => void
  const held = new Promise<void>((resolve) => { release = resolve })
  let startedTurn = ""
  await page.route("**/api/threads/*/plan/implement", async (route) => {
    const response = await route.fetch()
    expect(response.ok()).toBe(true)
    startedTurn = (await response.json()).turn.id as string
    await held
    await route.fulfill({ response })
  }, { times: 1 })
  try {
    await page.getByTestId("plan-implement").click()
    await expect.poll(() => startedTurn).not.toBe("")
    await expect(page.getByTestId("transcript")).toContainText("The human accepted the plan. Execute it.")
    await waitForIdle(page)
  } finally {
    release()
  }
  await expect(page.locator("html")).toHaveAttribute("data-implementation-reply", "read")
  await expect(statusBadge(page)).toContainText("Idle")
})

test("a late question preview leaves one answered card and closes its form", async ({ page }) => {
  await page.addInitScript(() => {
    const listen = EventSource.prototype.addEventListener
    let released = false
    let forwardDone: (() => void) | undefined
    window.addEventListener("release-held-ask-done", () => {
      released = true
      forwardDone?.()
    }, { once: true })
    EventSource.prototype.addEventListener = function (
      this: EventSource,
      kind: string,
      listener: EventListenerOrEventListenerObject,
      options?: boolean | AddEventListenerOptions,
    ) {
      // Observe the answer while the UI still considers this turn active.
      // The terminal event also closes pending cards.
      if (kind === "done" && typeof listener === "function") {
        listen.call(this, kind, (event: Event) => {
          if (released) listener.call(this, event)
          else forwardDone = () => listener.call(this, event)
        }, options)
        return
      }
      if (kind !== "ask_ready" || typeof listener !== "function") {
        listen.call(this, kind, listener, options)
        return
      }
      listen.call(this, kind, (event: Event) => {
        listener.call(this, event)
        const ready = JSON.parse((event as MessageEvent).data)
        // Keep the real waiter and answer endpoint. Deliver one late preview
        // after readiness, using the engine's original turn and call identity.
        this.dispatchEvent(new MessageEvent("tool_call_delta", {
          data: JSON.stringify({ ...ready, seq: 0, kind: "tool_call_delta", text: "ask_user(35)" }),
        }))
      }, options)
    } as typeof listen
  })
  await freshConversation(page)
  await composer(page).fill("/plan review the draft")
  await composer(page).press("Enter")
  const ask = page.getByTestId("composer-dock").getByTestId("ask-card")
  const transcript = page.getByTestId("transcript")
  await expect(ask.getByTestId("ask-submit")).toBeVisible()

  const question = "Which approach should this work take?"
  await page.keyboard.press("ControlOrMeta+f")
  const find = page.getByRole("textbox", { name: "Find in conversation" })
  const findCount = page.getByTestId("conversation-find-count")
  await find.fill(question)
  await expect(findCount).toHaveText("1 / 1 results")
  await expect(find).toBeFocused()
  await expect.poll(() => page.evaluate(() => {
    const registry = CSS.highlights as unknown as ReadonlyMap<string, ReadonlySet<Range>>
    const highlight = registry.get("zwai-find-current")
    const range = highlight && Array.from(highlight)[0]
    return range?.startContainer.parentElement?.closest('[data-testid="pending-asks"]')
      ? range.toString()
      : null
  })).toBe(question)

  await ask.getByTestId("ask-option-safer").click()
  const accepted = page.waitForResponse(response =>
    response.request().method() === "POST" && new URL(response.url()).pathname.endsWith("/answers"))
  await ask.getByTestId("ask-submit").click()
  expect((await accepted).ok()).toBe(true)
  await expect(ask).toHaveCount(0, { timeout: 7000 })
  await expect(transcript.getByText("Waiting for your answer", { exact: true })).toHaveCount(0)
  await expect(statusBadge(page)).not.toContainText("Your turn")

  const receipt = transcript.getByTestId("ask-card")
  await expect(findCount).toHaveText("1 / 1 results")
  await expect(receipt.getByText(question, { exact: true })).toBeVisible()
  const answer = "Prefer the safer path"
  await find.fill(answer)
  await expect(findCount).toHaveText("1 / 1 results")
  await expect(receipt.getByText(answer, { exact: true })).toBeVisible()
  await find.press("Escape")
  await expect(receipt.getByText(question, { exact: true })).toBeVisible()
  await expect(receipt.getByText(answer, { exact: true })).toBeVisible()
  await expect(receipt.getByRole("radio")).toHaveCount(0)

  await page.evaluate(() => window.dispatchEvent(new Event("release-held-ask-done")))
  await waitForIdle(page)
  await transcript.getByTestId("turn-process").click()
  await expect(receipt).toHaveCount(1)
  await expect(receipt).toContainText(/prefer the safer path/i)
})

test("a choice without an option id survives reload and resumes the same turn", async ({ page, request }, info) => {
  await freshConversation(page)
  const threadID = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(threadID).toBeTruthy()
  await composer(page).fill("/plan inspect then change")
  await composer(page).press("Enter")
  await expect(statusBadge(page)).toContainText("Your turn", { timeout: 30_000 })
  const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
  expect(turns).toHaveLength(1)
  const turnID = turns[0].id as string
  type Event = { kind: string; text: string; tool_call_id?: string }
  const { events } = await (await request.get(`/api/trace/${turnID}`)).json() as { events: Event[] }
  const call = events.find((event) => event.kind === "tool_call" && event.text.startsWith("ask_user("))
  expect(call?.tool_call_id).toBeTruthy()
  const args = JSON.parse(call!.text.slice("ask_user(".length, -1)) as { questions: { options: { id?: string; label: string }[] }[] }
  expect(args.questions[0].options[0]).not.toHaveProperty("id")
  expect(args.questions[0].options[2]?.id).toBe("other")
  const ready = events.filter((event) => event.kind === "ask_ready")
  expect(ready).toHaveLength(1)
  expect(ready[0].tool_call_id).toBe(call?.tool_call_id)
  const chosenLabel = args.questions[0].options[0].label
  const ask = page.getByTestId("composer-dock").getByTestId("ask-card")
  const options = ask.getByRole("radio")
  const recommended = options.first()
  await page.screenshot({ path: info.outputPath("missing-option-id-live.png"), animations: "disabled" })
  await expect(ask).toBeVisible()
  await expect(options).toHaveCount(3)
  await expect(recommended).toHaveAccessibleName("Prefer the safer path (Recommended)")
  await expect(recommended).toHaveAccessibleDescription("Makes the change easier to reverse.")
  await expect(recommended).toHaveAttribute("aria-checked", "false")
  await expect(ask.getByTestId("ask-submit")).toBeDisabled()
  await expect(ask.getByRole("radio", { name: chosenLabel, exact: true })).toBeVisible()

  await reloadOpenConversation(page)
  await expect(statusBadge(page)).toContainText("Your turn")
  await expect(options).toHaveCount(3)
  await expect(recommended).toHaveAccessibleName("Prefer the safer path (Recommended)")
  await page.screenshot({ path: info.outputPath("missing-option-id-replayed.png"), animations: "disabled" })
  await ask.getByRole("radio", { name: chosenLabel, exact: true }).click()
  await ask.getByTestId("ask-submit").click()
  await waitForIdle(page)

  const finished = await (await request.get(`/api/trace/${turnID}`)).json() as { turn: { id: string; status: string }; events: Event[] }
  expect(finished.turn).toMatchObject({ id: turnID, status: "done" })
  const results = finished.events.filter((event) => event.kind === "tool_result" && event.tool_call_id === call!.tool_call_id)
  expect(results).toHaveLength(1)
  expect(JSON.parse(results[0].text)).toMatchObject({ answers: { approach: { answers: [chosenLabel] } } })
  expect(finished.events.filter((event) => event.kind === "done")).toHaveLength(1)
  const after = await (await request.get(`/api/threads/${threadID}/turns`)).json()
  expect(after.turns).toHaveLength(1)
  expect(after.turns[0]).toMatchObject({ id: turnID, status: "done" })

  await reloadOpenConversation(page)
  await expect(ask).toHaveCount(0)
  const transcript = page.getByTestId("transcript")
  const process = transcript.getByTestId("turn-process")
  await expect(process).toHaveAttribute("aria-expanded", "false")
  const receipt = transcript.getByTestId("ask-card")
  await expect(receipt.getByText("Which approach should this work take?", { exact: true })).toBeVisible()
  await expect(receipt.getByText(chosenLabel, { exact: true })).toBeVisible()
  await process.click()
  await expect(receipt).toContainText("Answered")
  await expect(receipt).toContainText(chosenLabel)
  await expect(receipt.getByRole("radio")).toHaveCount(0)
  await expect(statusBadge(page)).toContainText("Idle")
  await page.screenshot({ path: info.outputPath("missing-option-id-settled.png"), animations: "disabled" })
})


test("a typed answer stays with its question after reload", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("/plan inspect then change")
  await composer(page).press("Enter")
  const ask = page.getByTestId("composer-dock").getByTestId("ask-card")
  const answer = "Keep **both** steps.\nReview together."
  await ask.getByTestId("ask-option-other").click()
  await ask.getByRole("textbox").fill(answer)
  await ask.getByTestId("ask-submit").click()
  await waitForIdle(page)
  await reloadOpenConversation(page)
  const receipt = page.getByTestId("transcript").getByTestId("ask-card")
  await expect(receipt.locator("dt")).toContainText("Which approach should this work take?")
  await expect(receipt.locator("dd")).toHaveText(answer, { useInnerText: true })
  await expect(receipt.getByRole("textbox")).toHaveCount(0)
})

test("a plan objective keeps its literal goal marker without activating a goal", async ({ page, request }, info) => {
  await freshConversation(page)
  const threadID = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(threadID).toBeTruthy()
  const objective = "Inspect the assigned operation /goal"
  const sent = page.waitForRequest((request) => request.method() === "POST"
    && new URL(request.url()).pathname === `/api/threads/${threadID}/turns`)
  await composer(page).fill(`/plan ${objective}`)
  await composer(page).press("Enter")
  expect((await sent).postDataJSON()).toEqual({ text: `/plan ${objective}`, model: "mock" })
  await expect(page.getByTestId("plan-banner")).toContainText("Planning")
  await expect(page.getByTestId("goal-banner")).toHaveCount(0)
  await expect(statusBadge(page)).toContainText("Your turn", { timeout: 30_000 })
  await expect(page.getByTestId("user-message")).toHaveText(objective)
  const { thread } = await (await request.get(`/api/threads/${threadID}`)).json()
  expect(thread).toMatchObject({ goal: "", plan_mode: true })
  const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
  expect(turns).toHaveLength(1)
  expect(turns[0]).toMatchObject({ user_text: objective })

  await page.getByTestId("ask-option-safer").click()
  await page.getByTestId("ask-submit").click()
  await waitForIdle(page)
  await reloadOpenConversation(page)
  await expect(page.getByTestId("plan-banner")).toContainText("Planning")
  await expect(page.getByTestId("goal-banner")).toHaveCount(0)
  await expect(page.getByTestId("user-message")).toHaveText(objective)
  const replayed = await (await request.get(`/api/threads/${threadID}`)).json()
  expect(replayed.thread).toMatchObject({ goal: "", plan_mode: true })
  const trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
  expect(trace.events.some((event: { kind: string }) => event.kind === "goal" || event.kind === "goal_complete")).toBe(false)
  await page.screenshot({ path: info.outputPath("plan-retains-literal-goal.png"), animations: "disabled" })
})
