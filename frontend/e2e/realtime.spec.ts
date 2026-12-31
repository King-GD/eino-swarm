import { expect, test } from "@playwright/test"
import { callFixture, realtimeCapability, sampleTicket } from "./realtime-media"

test.use({ launchOptions: { args: ["--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream", "--disable-audio-output"] } })
test("desktop composer streams microphone and both video sources while receiving audio", async ({ page }) => {
  const origin = "https://calls.test"
  const verify = await callFixture(page, expect, origin)
  await page.route("**/api/meta", async route => {
    const data = await (await route.fetch()).json()
    const account = { authorized: true, available: true, configurable: true, capabilities: { realtime: realtimeCapability } }
    await route.fulfill({ json: { ...data, model_policy: { ...data.model_policy, account_sources: { "gateway:call": account } } } })
  })
  await page.route("**/api/realtime/models", route => route.fulfill({ json: {
    models: [{ id: "call-choice", model: "video-call", source: "Testing", configurable: true }],
  } }))
  await page.route("**/api/realtime/client_secrets", async route => {
    expect(route.request().postDataJSON()).toEqual({ id: "call-choice" })
    await route.fulfill({ json: { ...sampleTicket(), url: "wss://calls.test/v1/realtime?model=video-call" } })
  })
  await page.goto("/")
  await verify()
})
