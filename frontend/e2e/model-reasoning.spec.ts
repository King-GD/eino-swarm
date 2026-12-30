import { expect, test } from "@playwright/test"
import { createServer } from "node:http"
import { expectEditorText, composer, waitForIdle } from "./session"

test("refreshes thinking support for the current model without losing its saved level or draft", async ({ page, request }) => {
  test.skip(process.env.ZWAI_E2E_MODEL_REASONING !== "1", "requires the keyless loopback model catalog")
  const modelID = "changing-route"
  const otherModel = "default-only-route"
  let routeEfforts = ["none", "low"]
  let unexpectedReasoning = false
  const generations: { model: string; reasoning_effort?: string }[] = []
  const errors: string[] = []
  const upstream = createServer(async (incoming, response) => {
    try {
      if (incoming.headers.authorization) throw new Error("Fixture catalog is keyless")
      if (incoming.method === "GET" && incoming.url === "/models") {
        response.writeHead(200, { "Content-Type": "application/json" })
        response.end(JSON.stringify({ data: [
          { id: modelID, reasoning_efforts: routeEfforts },
          { id: otherModel, reasoning_efforts: [] },
        ] }))
        return
      }
      if (incoming.method !== "POST" || incoming.url !== "/chat/completions") throw new Error("Unexpected upstream request")
      const chunks: Buffer[] = []
      for await (const chunk of incoming) chunks.push(Buffer.from(chunk))
      const input = JSON.parse(Buffer.concat(chunks).toString()) as {
        model: string
        reasoning_effort?: string
        stream?: boolean
        messages?: { content?: string }[]
      }
      if (!input.stream && input.messages?.[0]?.content?.startsWith("## Schedule answer claims")) {
        response.writeHead(200, { "Content-Type": "application/json" })
        response.end(JSON.stringify({ choices: [{ index: 0, message: { role: "assistant", content: '{"claims":[]}' }, finish_reason: "stop" }] }))
        return
      }
      if (!input.stream || input.model !== modelID) throw new Error("Unexpected model generation")
      generations.push({ model: input.model, reasoning_effort: input.reasoning_effort })
      response.writeHead(200, { "Content-Type": "text/event-stream" })
      const writeChunk = (delta: object, finish_reason: string | null = null) => {
        const body = { id: "model-reasoning-fixture", object: "chat.completion.chunk", model: modelID, choices: [{ index: 0, delta, finish_reason }] }
        response.write("data: " + JSON.stringify(body) + "\n\n")
      }
      if (unexpectedReasoning) writeChunk({ role: "assistant", reasoning_content: "Unexpected model reasoning." })
      writeChunk({ role: "assistant", content: "Reply " + generations.length + " from the fixture." })
      writeChunk({}, "stop")
      response.end("data: [DONE]\n\n")
    } catch (error) {
      errors.push(String(error))
      if (!response.headersSent) response.writeHead(400, { "Content-Type": "application/json" })
      response.end(JSON.stringify({ error: { message: String(error), type: "invalid_request_error" } }))
    }
  })
  await new Promise<void>((resolve, reject) => {
    upstream.once("error", reject)
    upstream.listen(0, "127.0.0.1", () => { upstream.off("error", reject); resolve() })
  })
  try {
    const address = upstream.address()
    if (!address || typeof address === "string") throw new Error("The fixture endpoint did not listen")
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "reasoning-fixture", providers: [{
        id: "reasoning-fixture", label: "Reasoning catalog", base_url: "http://127.0.0.1:" + address.port,
        model: otherModel, api_key: "", api_mode: "chat_completions",
      }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false },
      memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    expect((await request.post("/api/models/refresh")).ok()).toBe(true)
    const { models } = await (await request.get("/api/models")).json()
    expect(models).toEqual(expect.arrayContaining([
      expect.objectContaining({ model: modelID, reasoning_efforts: ["none", "low"] }),
      expect.objectContaining({ model: otherModel, reasoning_efforts: [] }),
    ]))

    await page.goto("/")
    const selected = page.locator('[data-testid="thread-row"][aria-current="true"]')
    let deliveries = 0
    page.on("request", sent => {
      if (sent.method() === "POST" && /^\/api\/threads\/[^/]+\/deliver$/.test(new URL(sent.url()).pathname)) deliveries++
    })
    const thinking = page.getByLabel("Thinking level")
    const off = page.getByRole("menuitemradio", { name: "Thinking off", exact: true })
    const modelPicker = page.getByLabel("Model", { exact: true })
    const input = composer(page)
    const transcript = page.getByTestId("transcript")
    await expect(modelPicker).toHaveText(otherModel)
    await modelPicker.click()
    await page.getByRole("option", { name: modelID }).click()
    await expect(modelPicker).toHaveText(modelID)
    await thinking.click()
    await expect(page.getByRole("menuitemradio", { name: "High thinking" })).toHaveCount(0)
    await off.click()
    await expect(thinking).toHaveText("Thinking off")
    await expect(selected).toHaveCount(0)
    await input.fill("Try the advertised explicit effort")
    await input.press("Enter")
    await expect(transcript.getByText("Reply 1 from the fixture.", { exact: true })).toBeVisible()
    await waitForIdle(page)
    expect(generations).toEqual([{ model: modelID, reasoning_effort: "none" }])
    const threadID = await selected.getAttribute("data-id")
    expect(threadID).toBeTruthy()
    const threadPath = "/api/threads/" + threadID

    // A catalog declaration still needs a valid actual model response.
    unexpectedReasoning = true
    await input.fill("Check the response from the changed route")
    await input.press("Enter")
    await expect(transcript.getByText(/the model still generated reasoning with Thinking off/).first()).toBeVisible()
    await waitForIdle(page)
    expect(generations).toHaveLength(2)
    await expect(transcript.getByText("Reply 2 from the fixture.", { exact: true })).toHaveCount(0)
    unexpectedReasoning = false

    // Refresh the same model ID with a new route contract while the draft is open.
    routeEfforts = ["high"]
    await input.fill("Keep this draft while updating the route")
    await modelPicker.click()
    await page.getByRole("button", { name: "Refresh models" }).click()
    await expect(thinking).toHaveText("Thinking off (unavailable)")
    await expect(page.getByText(/choose an available level or Default thinking/i)).toBeVisible()
    await input.press("Enter")
    await expectEditorText(input, "Keep this draft while updating the route")
    await expect(page.getByRole("button", { name: "Send", exact: true })).toBeDisabled()
    expect(deliveries).toBe(2)
    const { thread: saved } = await (await request.get(threadPath)).json()
    expect(saved).toMatchObject({ model: modelID, reasoning_effort: "none" })

    await thinking.click()
    await expect(off).toHaveCount(0)
    await page.getByRole("menuitemradio", { name: "High thinking" }).click()
    await expect(thinking).toHaveText("High thinking")
    await input.press("Enter")
    await expect(transcript.getByText("Reply 3 from the fixture.", { exact: true })).toBeVisible()
    await waitForIdle(page)
    expect(generations[2]).toEqual({ model: modelID, reasoning_effort: "high" })

    await modelPicker.click()
    await page.getByRole("option", { name: otherModel }).click()
    await expect(modelPicker).toHaveText(otherModel)
    await expect(thinking).toHaveText("High thinking (unavailable)")
    await thinking.click()
    await page.getByRole("menuitemradio", { name: "Default thinking" }).click()
    await expect(thinking).toHaveCount(0)
    expect(deliveries).toBe(3)
    expect(errors).toEqual([])
  } finally {
    await new Promise<void>((resolve, reject) => {
      upstream.close(error => error ? reject(error) : resolve())
      upstream.closeAllConnections()
    })
  }
})
