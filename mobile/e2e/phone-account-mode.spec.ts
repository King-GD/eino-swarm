import { activateComposer } from "./composer-controls"
import { fixtureCapabilities } from "../src/test/capabilities"
import { TYPE_HANDSHAKE, unmarshalFrame } from "../src/lib/frame"
import { test, expect, type Page } from "@playwright/test"
import { startAccountFixture } from "./account-fixture/browser-fixture"

const origin = "https://gateway.invalid"
const user = { id: "owner", username: "Test user", avatar_url: "https://images.fofa.info/account.png", approval_status: "approved", enabled: true }
const device = { id: "phone", expires_at: "2099-01-01T00:00:00Z" }
const token = "agm_" + "a".repeat(64)
function conversationCapabilities(endpoint: "chat_completions" | "responses" = "chat_completions", toolEvents = false) {
  const grants = fixtureCapabilities()
  for (const source of Object.values(grants.sources)) {
    if (!source) continue
    source.capabilities.conversation!.endpoints = [endpoint]
    if (toolEvents) source.capabilities.conversation!.tool_events_version = "2"
    delete source.capabilities.speech
    delete source.capabilities.transcription
  }
  return grants
}

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.removeItem("zwai.phone.mode"))
})

test("default Account mode blocks chat and QR until sign-in", async ({ page }, info) => {
  await page.goto("/")
  await expect(page.getByTestId("gateway-account")).toBeVisible()
  await expect(page.getByTestId("speech-status")).toHaveCount(0)
  await expect(page.getByRole("button", { name: "登录", exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "关闭", exact: true })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "其他方式", exact: true })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "其他服务器", exact: true })).toHaveCount(0)
  await expect(page.getByLabel("手机直聊联网工具", { exact: true })).toHaveCount(0)
  await expect(page.getByLabel("消息", { exact: true })).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("account-login.png") })
})

test("signed-in avatar toggles Local menus and returns to Account without a connected PC", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
  await page.addInitScript(({ origin, user, device, token }) => {
    localStorage.setItem("zwai.phone.gateway.origin", origin)
    localStorage.setItem("zwai.phone.gateway.session", JSON.stringify({ origin, user, device, token }))
  }, { origin, user, device, token })
  await page.route(origin + "/**", async (route) => {
    const path = new URL(route.request().url()).pathname
    const data = path === "/client/api/v1/capabilities" ? conversationCapabilities() : path.endsWith("/auth/me") ? { user, device }
      : path.endsWith("/bootstrap") ? { user, device, capabilities_url: origin + "/client/api/v1/capabilities", models: { source_id: "gateway:owner", source_kind: "gateway", label: "Team", execution: "phone", api_base_url: origin + "/v1", catalog_url: origin + "/v1/models", api_access_enabled: true }, pairlink: { enabled: false, hub_url: origin, redeem_url: origin + "/pairlink/v1/pairings/redeem", info_url: origin + "/pairlink/v1/info", websocket_url: origin.replace("https:", "wss:") + "/pairlink/v1/ws" }, heartbeat_interval: 30, presence_ttl: 90 }
      : path === "/v1/models" ? [{ id: "shared-model" }] : []
    await route.fulfill({ contentType: "application/json", body: JSON.stringify({ data }) })
  })
  await page.route(user.avatar_url, (route) => route.fulfill({ contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" width="36" height="36"><rect width="36" height="36" fill="#457dcc"/></svg>' }))
  await page.goto("/")
  await expect(page.getByTestId("pc-wait")).toBeVisible()
  await expect(page.getByTestId("speech-status")).toHaveCount(0)
  await expect(page.getByLabel("消息",{exact:true})).toHaveCount(0)
  await expect(page.getByRole("button",{name:"其他方式",exact:true})).toHaveCount(0)
  const portrait = page.getByTestId("account-portrait")
  await expect(portrait.locator("img")).toHaveAttribute("src", user.avatar_url)
  await portrait.tap()
  await portrait.tap()
  expect(await page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBeNull()
  // The third touch moves the embedded waiting page into the User center overlay.
  const bounds = await portrait.boundingBox()
  expect(bounds).not.toBeNull()
  await page.touchscreen.tap(bounds!.x + bounds!.width / 2, bounds!.y + bounds!.height / 2)
  await expect.poll(() => page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBe("local")
  await page.getByRole("dialog", { name: "用户中心", exact: true }).getByRole("button", { name: "关闭", exact: true }).click()
  await expect(page.getByLabel("消息", { exact: true })).toBeVisible()
  await page.getByRole("button", { name: "用户中心", exact: true }).click()
  const center = page.getByRole("dialog", { name: "用户中心", exact: true })
  await expect(center.getByLabel("手机直聊联网工具", { exact: true })).toHaveCount(0)
  await center.getByRole("button", { name: "本机设置" }).click()
  const preferences = page.getByRole("dialog", { name: "本机设置" })
  await expect(preferences.getByLabel("手机直聊联网工具", { exact: true })).toBeVisible()
  await preferences.getByRole("button", { name: "关闭" }).click()
  await page.getByRole("button", { name: "用户中心", exact: true }).click()
  await expect(center.getByRole("button", { name: "其他服务器", exact: true })).toHaveCount(0)
  const dialogPortrait = center.getByTestId("account-portrait")
  const dialogBounds = await dialogPortrait.boundingBox()
  expect(dialogBounds).not.toBeNull()
  for (let tap = 0; tap < 3; tap++) await page.touchscreen.tap(dialogBounds!.x + dialogBounds!.width / 2, dialogBounds!.y + dialogBounds!.height / 2)
  expect(await page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBe("account")
  await page.screenshot({ path: info.outputPath("account-portrait.png") })
  await page.getByRole("button", { name: "退出登录", exact: true }).click()
  await expect(page.getByRole("button", { name: "登录", exact: true })).toBeVisible()
  await expect(page.getByLabel("消息", { exact: true })).toHaveCount(0)
})

test("Account waits for its selected PC engine and restores the unchanged draft when ready", async ({ page }, info) => {
  await page.addInitScript(({ origin, user, device, token }) => {
    localStorage.setItem("zwai.phone.gateway.origin", origin)
    localStorage.setItem("zwai.phone.gateway.session", JSON.stringify({ origin, user, device, token }))
    // Attach account identity to the walkthrough PC, as the Connect response
    // does in production. Account admission still checks that exact identity.
    const write = Storage.prototype.setItem
    Storage.prototype.setItem = function (key, value) {
      if (key === "zwai.remote.links") value = JSON.stringify(JSON.parse(value).map((link: { fingerprint: string }) => link.fingerprint === "walkthrough"
        ? { ...link, gatewayOrigin: origin, gatewayOwnerID: user.id, gatewayMobileID: device.id, gatewayHostID: "selected-pc" } : link))
      write.call(this, key, value)
    }
  }, { origin, user, device, token })
  let modelRequests = 0
  await page.route(origin + "/**", async route => {
    const path = new URL(route.request().url()).pathname
    if (path.startsWith("/v1/") && route.request().method() === "POST") modelRequests++
    const data = path === "/client/api/v1/capabilities" ? conversationCapabilities() : path.endsWith("/auth/me") ? { user, device }
      : path.endsWith("/bootstrap") ? { user, device, capabilities_url: origin + "/client/api/v1/capabilities", models: { source_id: "gateway:owner", source_kind: "gateway", label: "Team", execution: "phone", api_base_url: origin + "/v1", catalog_url: origin + "/v1/models", api_access_enabled: true }, pairlink: { enabled: false, hub_url: origin, redeem_url: origin + "/pairlink/v1/pairings/redeem", info_url: origin + "/pairlink/v1/info", websocket_url: origin.replace("https:", "wss:") + "/pairlink/v1/ws" }, heartbeat_interval: 30, presence_ttl: 90 } : []
    await route.fulfill({ json: { data } })
  })
  await page.goto("/?mock=1&tick=0")
  const input = page.getByLabel("消息", { exact: true })
  await expect(input).toBeVisible()
  await input.fill("等待电脑恢复后再发送")
  const transcript = await page.getByTestId("transcript").textContent()
  await page.evaluate(() => history.replaceState(null, "", "?mock=1&tick=0&startup=restoring&restore=1,3"))
  await expect(page.getByTestId("pc-connection")).toBeVisible()
  await expect(page.getByTestId("gateway-account")).toHaveCount(0)
  await expect(input).toBeHidden()
  await expect(page.getByTestId("pc-connection").getByRole("status")).toHaveText("已连接Walkthrough PC，正在等待电脑端应用就绪…")
  await page.screenshot({ path: info.outputPath("account-engine-wait.png") })
  await page.evaluate(() => history.replaceState(null, "", "?mock=1&tick=0&startup=ready"))
  await expect(input).toHaveValue("等待电脑恢复后再发送")
  await expect(input).toBeVisible()
  await expect(page.getByTestId("transcript")).toHaveText(transcript || "")
  expect(modelRequests).toBe(0)
})

// A hidden catalog is a valid third-party configuration, independent of mode.
async function hiddenGateway(page: Page, bindMockPC = false, endpoint?: "responses", toolEvents = false, thirdPartyPreset = false) {
  await page.route(user.avatar_url, route => route.fulfill({ contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" width="36" height="36"/>' }))
  await page.addInitScript(({ origin, user, device, token, bindMockPC }) => {
    localStorage.setItem("zwai.phone.gateway.origin", origin)
    localStorage.setItem("zwai.phone.gateway.session", JSON.stringify({ origin, user, device, token }))
    if (bindMockPC) {
      const write = Storage.prototype.setItem
      Storage.prototype.setItem = function (key, value) {
        if (key === "zwai.remote.links") value = JSON.stringify(JSON.parse(value).map((link: { fingerprint: string }) => link.fingerprint === "walkthrough"
          ? { ...link, gatewayOrigin: origin, gatewayOwnerID: user.id, gatewayMobileID: device.id, gatewayHostID: "selected-pc" } : link))
        write.call(this, key, value)
      }
    }
  }, { origin, user, device, token, bindMockPC })
  let modelRequests = 0
  const models = { source_id: "gateway:owner", source_kind: "gateway", label: "Managed", execution: "phone", api_base_url: origin + "/v1",
    catalog_url: origin + "/v1/models", api_access_enabled: true, configurable: false, defaults: { conversation: "conversation" },
    ...(thirdPartyPreset ? { client_catalog_url: origin + "/client/models/v1/preset/models", roles: [{ id: "conversation", enabled: true, label: "Partner chat" }] } : {}) }
  await page.route(origin + "/**", async route => {
    const path = new URL(route.request().url()).pathname
    if (path.startsWith("/v1/")) modelRequests++
    const data = path === "/client/api/v1/capabilities" ? conversationCapabilities(endpoint, toolEvents) : path.endsWith("/auth/me") ? { user, device }
      : path.endsWith("/bootstrap") ? { user, device, capabilities_url: origin + "/client/api/v1/capabilities", models, pairlink: { enabled: false, hub_url: origin, redeem_url: origin + "/pairlink/v1/pairings/redeem", info_url: origin + "/pairlink/v1/info", websocket_url: origin.replace("https:", "wss:") + "/pairlink/v1/ws" }, heartbeat_interval: 30, presence_ttl: 90 } : []
    await route.fulfill({ json: { data } })
  })
  return () => modelRequests
}

test("the Chat tab is opt-in per device even with the same Gateway login", async ({ page, browser, baseURL }, info) => {
  const second = await browser.newContext({ baseURL, locale: "zh-CN", storageState: { cookies: [], origins: [] } })
  const chat = (phone: Page) => phone.getByRole("tab", { name: "对话", exact: true })
  const toggle = async (phone: Page, enabled: boolean) => {
    await phone.getByRole("button", { name: "菜单", exact: true }).click()
    await phone.getByRole("menuitem", { name: "本机设置" }).click()
    const settings = phone.getByRole("dialog", { name: "本机设置" })
    const control = settings.getByRole("switch", { name: "显示「对话」标签" })
    await expect(control).toBeChecked({ checked: !enabled })
    if (enabled) await phone.screenshot({ path: info.outputPath("device-settings.png") })
    await control.click()
    await expect(control).toBeChecked({ checked: enabled })
    await settings.getByRole("button", { name: "关闭" }).click()
  }
  try {
    await hiddenGateway(page)
    await page.goto("/")
    await expect(page.getByTestId("pc-wait")).toBeVisible()
    await expect(chat(page)).toHaveCount(0)
    await toggle(page, true)
    await page.reload()
    await expect(chat(page)).toHaveAttribute("aria-selected", "false")
    const other = await second.newPage()
    await hiddenGateway(other)
    await other.goto("/")
    await expect(other.getByTestId("pc-wait")).toBeVisible()
    await expect(chat(other)).toHaveCount(0)
    await chat(page).click()
    await expect(page.getByLabel("消息", { exact: true })).toBeVisible()
    await toggle(page, false)
    await expect(page.getByTestId("pc-wait")).toBeVisible()
    await page.reload()
    await expect(page.getByTestId("pc-wait")).toBeVisible()
    await expect(chat(page)).toHaveCount(0)
  } finally { await second.close() }
})

test("a connected account PC shows unread results even when the gateway roster is empty", async ({ page }) => {
  await hiddenGateway(page, true)
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.goto("/?mock=1&tick=0&history=unread-completion")
  const back = page.getByRole("button", { name: "Back", exact: true })
  await back.click()
  const attention = page.getByTestId("completion-attention")
  const tab = page.getByRole("tab", { name: "Walkthrough PC", selected: true })
  await expect(attention.getByTestId("row-state")).toHaveAttribute("data-state", "unread")
  await expect(tab.getByTestId("pc-unread")).toHaveText("1")
  await attention.getByRole("button", { name: /^Open / }).click()
  await expect(page.getByTestId("transcript")).toBeVisible()
  await back.click()
  await expect(attention).toHaveCount(0)
  await expect(tab).toBeVisible()
  await expect(tab.getByTestId("pc-unread")).toHaveCount(0)
})

test("switching PCs keeps timeout and retry on the selected computer", async ({ page }, info) => {
  await hiddenGateway(page, true)
  let handshakes = 0
  await page.routeWebSocket("wss://gateway.invalid/**", socket => {
    socket.onMessage(message => {
      if (typeof message !== "string" && unmarshalFrame(message).type === TYPE_HANDSHAKE) handshakes++
    })
  })
  await page.clock.install({ time: new Date("2026-10-12T00:00:00Z") })
  await page.goto("/?mock=1&tick=0")
  await page.getByRole("button", { name: "返回", exact: true }).click()
  const first = page.getByRole("tab", { name: "Walkthrough PC" })
  const next = page.getByRole("tab", { name: "实验室电脑" })
  const inbox = page.getByTestId("project-stack")
  const connection = page.getByTestId("pc-connection")
  const retry = connection.getByRole("button", { name: "重试连接", exact: true })
  await expect(inbox).toBeVisible()
  await expect(page.getByRole("tab", { name: "对话", exact: true })).toHaveCount(0)
  await page.clock.pauseAt(new Date((await page.evaluate(() => Date.now())) + 100))
  await page.evaluate(({ origin, user, device }) => {
    // Leave the first PC's existing mock connection alive. Only new dials use
    // the held Pairlink WebSocket until the test enables the mock again.
    history.replaceState(null, "", "/")
    const links = JSON.parse(localStorage.getItem("zwai.remote.links") || "[]")
    links.push({ hubURL: origin, ticket: "b".repeat(64), hostPub: "E".repeat(42) + "A",
      sessionID: "ab".repeat(16), fingerprint: "lab-fixture", label: "实验室电脑",
      gatewayOrigin: origin, gatewayOwnerID: user.id, gatewayMobileID: device.id, gatewayHostID: "lab" })
    localStorage.setItem("zwai.remote.links", JSON.stringify(links))
    window.dispatchEvent(new Event("zwai.gateway.account"))
  }, { origin, user, device })

  await next.click()
  await expect(next).toHaveAttribute("aria-selected", "true")
  await expect(connection.getByRole("status")).toHaveText("正在连接到实验室电脑…")
  await expect(page.getByRole("tab", { name: "对话", exact: true })).toHaveCount(0)
  await expect.poll(() => handshakes).toBe(1)
  await page.clock.runFor(5_000)
  await expect(connection.getByRole("alert")).toContainText("handshake timeout")
  await expect(retry).toBeEnabled()
  await expect(page.getByRole("button", { name: "退出登录", exact: true })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "刷新账号", exact: true })).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("selected-pc-timeout.png"), animations: "disabled" })

  await page.clock.runFor(1_000)
  await expect(connection.getByRole("status")).toHaveText("正在重试连接实验室电脑…")
  await expect(retry).toHaveCount(0)
  await expect.poll(() => handshakes).toBe(2)
  await first.click()
  await expect(inbox).toBeVisible()
  await page.clock.runFor(5_000)
  await expect(first).toHaveAttribute("aria-selected", "true")
  await expect(inbox).toBeVisible()
  await expect(connection).toHaveCount(0)
  expect(handshakes).toBe(2)

  await next.click()
  await expect.poll(() => handshakes).toBe(3)
  await page.clock.runFor(5_000)
  await expect(retry).toBeEnabled()
  await page.evaluate(() => history.replaceState(null, "", "/?mock=1&tick=0"))
  await retry.click()
  await expect(inbox).toBeVisible()
  await expect(connection).toHaveCount(0)
  await expect(page.getByRole("tab", { selected: true })).toBeVisible()
  expect(await page.evaluate(() => localStorage.getItem("zwai.remote.active"))).toBe("lab-fixture")
  expect(handshakes).toBe(3)
})

test("Account streams a Gateway reply from the phone while all PCs are unavailable", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
  await hiddenGateway(page)
  await page.route(origin + "/v1/models", route => route.fulfill({ json: { data: [
    { id: "title", model_type: "chat" },
    { id: "conversation", model_type: "chat" },
  ] } }))
  const requests: Array<{ model: string; authorization?: string }> = []
  await page.route(origin + "/v1/chat/completions", async route => {
    const request = route.request()
    requests.push({ model: request.postDataJSON().model, authorization: request.headers().authorization })
    await route.fulfill({ contentType: "text/event-stream",
      body: 'data: {"choices":[{"delta":{"content":"Direct Gateway reply"}}]}\n\ndata: [DONE]\n\n' })
  })
  await page.goto("/")
  await expect(page.getByTestId("pc-wait")).toBeVisible()
  await page.getByRole("tab", { name: "对话", exact: true }).click()
  const input = page.getByRole("textbox", { name: "消息", exact: true })
  await expect(input).toBeEnabled()
  await input.fill("Routing fixture")
  await page.getByRole("button", { name: "发送", exact: true }).click()
  await expect(page.getByText("Direct Gateway reply", { exact: true })).toBeVisible()
  expect(requests).toEqual([{ model: "conversation", authorization: "Bearer " + token }])
})

test("Account direct chat animates live reasoning in a single collapsed row", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
  test.setTimeout(90_000)
  const fixture = await startAccountFixture(info)
  const control = async (query: string) => {
    expect((await page.request.get(fixture.origin + "/fixture/control?" + query)).ok()).toBe(true)
  }
  try {
    await control("review=approved&pc=hide&api=on&model=reasoning")
    await page.addInitScript((origin) => localStorage.setItem("zwai.phone.gateway.origin", origin), fixture.origin)
    await page.goto("/")
    const popup = page.waitForEvent("popup")
    await page.getByRole("button", { name: "登录", exact: true }).click()
    const browser = await popup
    await browser.getByRole("button", { name: "Sign in to test gateway", exact: true }).click()
    await browser.getByRole("button", { name: "Authorize test device", exact: true }).click()
    await expect(browser.getByRole("heading", { name: "Device authorized. Return to zwai.", exact: true })).toBeVisible()
    await browser.close()
    await page.getByRole("tab", { name: "对话", exact: true }).click()
    await page.getByRole("textbox", { name: "消息", exact: true }).fill("Check the current reasoning.")
    await page.getByRole("button", { name: "发送", exact: true }).click()

    const toggle = page.getByRole("button", { name: "思考", exact: true })
    const marquee = toggle.getByTestId("marquee")
    const body = page.getByTestId("phone-thought")
    await expect(toggle).toHaveAttribute("aria-expanded", "false")
    await expect(page.getByTestId("work-fold")).toHaveCount(0)
    await expect(body).toHaveCount(0)
    await expect(marquee).toHaveText("Check the evidence.")
    await expect(marquee).toHaveAttribute("data-marquee", "shimmer")
    await expect(marquee.locator("span")).toHaveCSS("animation-name", "shimmer")

    await control("reasoning_advance=1")
    await expect(marquee).toContainText("Compare each observation")
    await expect(marquee).not.toContainText("Check the evidence.")
    await expect(marquee).toHaveAttribute("data-marquee", "on")
    const track = marquee.locator(":scope > span")
    await expect(track).toHaveCSS("animation-name", "marquee")
    const start = await track.evaluate((node) => getComputedStyle(node).transform)
    await expect.poll(() => track.evaluate((node) => getComputedStyle(node).transform)).not.toBe(start)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await page.screenshot({ path: info.outputPath("direct-live-reasoning.png") })

    await page.emulateMedia({ reducedMotion: "reduce" })
    await expect(track).toHaveCSS("animation-name", "none")
    await toggle.click()
    await expect(marquee).toHaveCount(0)
    await expect(body).toContainText("Check the evidence.")
    await expect(body).toContainText("Compare each observation")
    await toggle.click()
    await expect(marquee).toHaveAttribute("data-marquee", "off")

    await control("reasoning_advance=1")
    await expect(page.getByText("Native reasoning answer", { exact: true })).toBeVisible()
    await expect(marquee).toHaveCount(0)
    await expect(toggle).toHaveAttribute("aria-expanded", "false")
    const state = await (await page.request.get(fixture.origin + "/fixture/state")).json()
    expect(state.data.counts).toMatchObject({ gateway_model_calls: 1, reasoning_frames: 2, model_successes: 1 })
    expect(state.data.counts.connect ?? 0).toBe(0)
  } finally {
    await fixture.cleanup()
  }
})

test("Account gateway tool cards fold multiple inputs and display public values beside their tool", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
  await hiddenGateway(page, false, "responses", true)
  await page.route(origin + "/v1/models", route => route.fulfill({ json: { data: [
    { id: "conversation", model_type: "chat" },
  ] } }))
  await page.route(origin + "/v1/responses", async (route) => {
    expect(route.request().postDataJSON().tool_events).toEqual({ version: "2" })
    const activity = (call_id: string, tool_name: string, body: object) => ({
      type: "aigateway.tool", version: "2", request_id: "mobile-tool-fixture", call_id, tool_name, ...body,
    })
    const lifecycle = (status: string) => ({ kind: "lifecycle", status })
    const events = [
      activity("lookup", "备案查询", lifecycle("started")),
      activity("review", "记录核验", { ...lifecycle("started"), description: "核验已授权资料" }),
      activity("lookup", "备案查询", {
        kind: "data", status: "running", schema: "tool_arguments.v2", default_display: true,
        data: { company: "示例公司", limit: 20, region: "示例地区" },
      }),
      activity("lookup", "备案查询", lifecycle("completed")),
      activity("review", "记录核验", lifecycle("completed")),
      activity("check", "结果检查", lifecycle("started")),
      activity("check", "结果检查", {
        kind: "data", status: "running", schema: "tool_arguments.v2", default_display: true,
        data: { progress_message: "核对日期" },
      }),
      activity("check", "结果检查", lifecycle("completed")),
      activity("company", "data_005", lifecycle("started")),
      activity("company", "data_005", {
        kind: "data", status: "running", schema: "tool_arguments.v2", default_display: true,
        data: { value: "example.org", extra: "omit-this" },
      }),
      activity("company", "data_005", lifecycle("completed")),
      { type: "response.output_text.delta", delta: "查询完成" },
      { type: "response.completed", response: { id: "reply-tool-fixture", status: "completed", output: [] } },
    ]
    await route.fulfill({ contentType: "text/event-stream", body: events.map((event) =>
      `event: ${event.type}\ndata: ${JSON.stringify(event)}\n\n`).join("") })
  })
  await page.goto("/")
  await page.getByRole("tab", { name: "对话", exact: true }).click()
  const input = page.getByRole("textbox", { name: "消息", exact: true })
  await expect(input).toBeEnabled()
  await input.fill("查找记录")
  await page.getByRole("button", { name: "发送", exact: true }).click()
  const transcript = page.getByTestId("transcript")
  await expect(transcript.getByText("查询完成", { exact: true })).toBeVisible()
  const process = transcript.getByRole("button", { name: "执行过程", expanded: false })
  await expect(process).toBeVisible()
  await expect(transcript.getByText("备案查询 · 已完成")).toHaveCount(0)
  await process.click()
  const lookup = transcript.getByRole("status").filter({ hasText: "备案查询 · 已完成" })
  await expect(transcript.getByText("记录核验 · 核验已授权资料 · 已完成")).toBeVisible()
  await expect(transcript.getByText("结果检查 · 核对日期 · 已完成")).toBeVisible()
  await expect(transcript.getByText("核对备案信息 · 查询 example.org 的 ICP 备案 · 已完成")).toBeVisible()
  await expect(transcript).not.toContainText(/progress_message|omit-this|data_005/)
  await expect(lookup.locator("pre")).not.toBeVisible()
  await lookup.getByText("工具输入").click()
  await expect(lookup.locator("pre")).toBeVisible()
  await expect(lookup.locator("pre")).toHaveText('{"company":"示例公司","limit":20,"region":"示例地区"}')
  await expect(transcript.getByText("查询完成", { exact: true })).toBeVisible()
  await page.screenshot({ path: info.outputPath("cloud-tool-cards.png"), animations: "disabled" })
})

test("Account gateway separates parallel delegated thoughts, tools and answers after reopening", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
  await hiddenGateway(page, false, "responses", true, true)
  await page.route(origin + "/client/models/v1/preset/models", route => {
    expect(route.request().headers().authorization).toBe("Bearer " + token)
    return route.fulfill({ json: { data: [{ id: "conversation", model_type: "chat" }] } })
  })
  await page.route(origin + "/v1/responses", async (route) => {
    expect(route.request().headers().authorization).toBe("Bearer " + token)
    expect(route.request().postDataJSON().tool_events).toEqual({ version: "2" })
    const counts = new Map<string, number>()
    const activity = (call_id: string, tool_name: string, body: object, parent_call_id?: string) => {
      const event_index = counts.get(call_id) ?? 0
      counts.set(call_id, event_index + 1)
      return { type: "aigateway.tool", version: "2", request_id: "parallel-delegation", call_id, tool_name,
        parent_call_id, event_index, ...body }
    }
    const agent = (id: string, body: object) => activity(id, "资料核验", { agent: true, ...body })
    const lifecycle = (status: string) => ({ kind: "lifecycle", status })
    const content = (schema: string, text: string) => ({ schema, data: { text }, kind: "data", status: "running" })
    const events = [
      { type: "response.reasoning_text.delta", delta: "主智能体思考" },
      agent("first", lifecycle("started")),
      agent("second", lifecycle("started")),
      agent("first", content("agent_reasoning.v2", "核对第一份")),
      agent("second", content("agent_reasoning.v2", "核对第二份资料")),
      agent("first", content("agent_reasoning.v2", "资料")),
      agent("first", content("agent_output.v2", "*先调取原始记录*")),
      activity("record-lookup", "查找原始记录", lifecycle("started"), "first"),
      activity("record-lookup", "查找原始记录", { kind: "data", status: "running", schema: "tool_arguments.v2",
        default_display: true, message: "核对已授权记录", data: { reference: "示例记录" } }, "first"),
      activity("record-compare", "比对摘要", lifecycle("started"), "second"),
      activity("record-compare", "比对摘要", lifecycle("completed"), "second"),
      agent("second", content("agent_output.v2", "**第二份回复**")),
      agent("second", lifecycle("completed")),
      activity("record-lookup", "查找原始记录", { ...lifecycle("failed"), error_code: "mcp_tool_timeout",
        message: "The tool service did not respond within 30 seconds." }, "first"),
      agent("first", content("agent_reasoning.v2", "核对原始记录结果")),
      agent("first", content("agent_output.v2", "\n\n**第一份")),
      agent("first", content("agent_output.v2", "回复**")),
      agent("first", lifecycle("completed")),
      { type: "response.output_text.delta", delta: "主智能体回答" },
      { type: "response.completed", response: { id: "reply-delegation", status: "completed", output: [] } },
    ]
    await route.fulfill({ contentType: "text/event-stream", body: events.map((event) =>
      `event: ${event.type}\ndata: ${JSON.stringify(event)}\n\n`).join("") })
  })
  await page.goto("/")
  const chat = page.getByRole("tab", { name: "对话", exact: true })
  await chat.click()
  const input = page.getByRole("textbox", { name: "消息", exact: true })
  await expect(input).toBeEnabled()
  await input.fill("并行核验两份资料")
  await page.getByRole("button", { name: "发送", exact: true }).click()

  const check = async () => {
    const transcript = page.getByTestId("transcript")
    await expect(transcript.getByText("主智能体回答", { exact: true })).toBeVisible()
    const process = transcript.getByRole("button", { name: "执行过程", expanded: false })
    await expect(process).toBeVisible()
    const delegates = transcript.getByTestId("gateway-agent")
    await expect(delegates).toHaveCount(0)
    await process.click()
    await expect(delegates).toHaveCount(2)
    const first = delegates.filter({ hasText: "查找原始记录" })
    const second = delegates.filter({ hasText: "比对摘要" })
    await expect(first.locator("em")).toHaveText("先调取原始记录")
    expect(await first.evaluate((group) => Array.from(group.querySelectorAll("em, [role=status] > span:first-child, strong"), node => node.textContent)))
      .toEqual(["资料核验 · 已完成", "先调取原始记录", "查找原始记录 · 核对已授权记录 · reference: 示例记录 · 失败", "第一份回复"])
    const failedLookup = first.getByRole("status").filter({ hasText: "查找原始记录 · 核对已授权记录 · reference: 示例记录 · 失败" })
    await expect(failedLookup.getByText("The tool service did not respond within 30 seconds.", { exact: true })).toBeVisible()
    for (const [child, answer, thought] of [[first, "第一份回复", "核对第一份资料"], [second, "第二份回复", "核对第二份资料"]] as const) {
      await expect(child.getByRole("status").filter({ hasText: "资料核验 · 已完成" })).toBeVisible()
      await expect(child.locator("strong")).toHaveText(answer)
      await child.getByTestId("phone-thought-toggle").first().click()
      await expect(child.getByTestId("phone-thought").first()).toHaveText(thought)
      await expect(child.getByTestId("phone-thought").first()).not.toContainText(answer)
    }
    await first.getByTestId("phone-thought-toggle").last().click()
    await expect(first.getByTestId("phone-thought").last()).toHaveText("核对原始记录结果")
    await expect(first).not.toContainText(/比对摘要|第二份/)
    await expect(second).not.toContainText(/查找原始记录|第一份/)
    const mainThought = transcript.getByTestId("phone-thought-toggle").first()
    await mainThought.click()
    await expect(transcript.getByTestId("phone-thought").first()).toHaveText("主智能体思考")
    await expect(transcript.getByText("主智能体回答", { exact: true })).toBeVisible()
    await expect(delegates.filter({ hasText: /主智能体/ })).toHaveCount(0)
  }
  await check()
  await page.reload()
  await chat.click()
  await page.getByRole("button", { name: /并行核验两份资料/ }).click()
  await check()
  await page.screenshot({ path: info.outputPath("parallel-gateway-agents.png"), animations: "disabled" })
})

test("Account Responses sends the previous reply after reopening a direct conversation", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
  await hiddenGateway(page, false, "responses")
  await page.route(origin + "/v1/models", route => route.fulfill({ json: { data: [
    { id: "conversation", model_type: "chat" },
  ] } }))
  const requests: unknown[] = []
  await page.route(origin + "/v1/responses", async route => {
    const request = route.request()
    const body = request.postDataJSON()
    expect(request.headers().authorization).toBe("Bearer " + token)
    expect(body.model).toBe("conversation")
    requests.push(body.input)
    // A real upstream rejected output_text in an assistant input message.
    // The Gateway can report that error after committing HTTP 200.
    const invalid = body.input.some((message: { role: string; content: unknown }) =>
      message.role === "assistant" && typeof message.content !== "string")
    const reply = requests.length === 1 ? "First reply" : "Follow-up reply"
    const events = invalid
      ? [{ type: "error", code: "server_error", message: "conversation agent execution failed" }]
      : [
          { type: "response.output_text.delta", delta: reply },
          { type: "response.completed", response: { id: "reply-" + requests.length, status: "completed", output: [] } },
        ]
    await route.fulfill({ contentType: "text/event-stream", body: events.map(event => `data: ${JSON.stringify(event)}\n\n`).join("") })
  })
  await page.goto("/")
  const chat = page.getByRole("tab", { name: "对话", exact: true })
  const input = page.getByRole("textbox", { name: "消息", exact: true })
  const send = page.getByRole("button", { name: "发送", exact: true })
  await chat.click()
  await input.fill("First request")
  await send.click()
  await expect(page.getByText("First reply", { exact: true })).toBeVisible()

  await page.reload()
  await chat.click()
  await page.getByRole("button", { name: /First request/ }).click()
  await expect(page.getByText("First reply", { exact: true })).toBeVisible()
  await input.fill("Follow-up request")
  await send.click()
  await expect.poll(() => requests).toEqual([
    [{ role: "user", content: [{ type: "input_text", text: "First request" }] }],
    [
      { role: "user", content: [{ type: "input_text", text: "First request" }] },
      { role: "assistant", content: "First reply" },
      { role: "user", content: [{ type: "input_text", text: "Follow-up request" }] },
    ],
  ])
  await expect(page.getByText("Follow-up reply", { exact: true })).toBeVisible()
})

test("Account Responses shows a hosted tool failure without sending the turn again", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
  await hiddenGateway(page, false, "responses")
  await page.route(origin + "/v1/models", route => route.fulfill({ json: { data: [{ id: "conversation", model_type: "chat" }] } }))
  const requests: string[] = []
  const failure = "Hosted tool result not found"
  await page.route(origin + "/v1/responses", async route => {
    requests.push("responses")
    const event = { type: "response.failed", response: { status: "failed", error: { code: "server_error", message: failure } } }
    await route.fulfill({ contentType: "text/event-stream", body: `event: ${event.type}\ndata: ${JSON.stringify(event)}\n\n` })
  })
  await page.route(origin + "/v1/chat/completions", async route => {
    requests.push("chat")
    await route.fulfill({ json: { choices: [{ message: { content: "Replay reply" } }] } })
  })
  await page.goto("/")
  await page.getByRole("tab", { name: "对话", exact: true }).click()
  await page.getByRole("textbox", { name: "消息", exact: true }).fill("Count the published examples")
  const send = page.getByRole("button", { name: "发送", exact: true })
  await send.click()
  await expect(page.getByText(failure, { exact: true })).toBeVisible()
  expect(requests).toEqual(["responses"])
})

for (const ending of ["explicit incomplete terminal", "clean EOF without a terminal"]) {
  test(`Account Responses keeps the incomplete reply after reopening on ${ending}`, async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
    await hiddenGateway(page, false, "responses", true)
    await page.route(origin + "/v1/models", route => route.fulfill({ json: { data: [{ id: "conversation", model_type: "chat" }] } }))
    const requests: string[] = []
    const partial = "The inventory lookup had only returned one page."
    const question = "Summarize the published inventory"
    const activity = {
      type: "aigateway.tool", version: "2", request_id: "published-inventory", call_id: "archive",
      tool_name: "核验公开记录", kind: "lifecycle",
    }
    await page.route(origin + "/v1/responses", async route => {
      requests.push("responses")
      const events = [
        { ...activity, status: "started" },
        { ...activity, status: "completed" },
        { type: "response.output_text.delta", delta: partial },
        ...(ending === "explicit incomplete terminal"
          ? [{ type: "response.incomplete", response: { status: "incomplete", output: [], incomplete_details: null, error: null } }]
          : []),
      ]
      await route.fulfill({
        contentType: "text/event-stream",
        body: events.map(event => `event: ${event.type}\ndata: ${JSON.stringify(event)}\n\n`).join(""),
      })
    })
    await page.route(origin + "/v1/chat/completions", async route => {
      requests.push("chat")
      await route.fulfill({ json: { choices: [{ message: { content: "Replay reply" } }] } })
    })
    await page.goto("/")
    const chat = page.getByRole("tab", { name: "对话", exact: true })
    const transcript = page.getByTestId("transcript")
    const assertIncompleteReply = async () => {
      await expect(transcript.getByRole("alert")).toContainText("模型返回的答复未完成。")
      await expect(transcript.getByText(partial, { exact: true })).toBeVisible()
      await expect(transcript.getByRole("status").filter({ hasText: "核验公开记录 · 已完成" })).toBeVisible()
      expect(requests).toEqual(["responses"])
    }
    await chat.click()
    await page.getByRole("textbox", { name: "消息", exact: true }).fill(question)
    await page.getByRole("button", { name: "发送", exact: true }).click()
    await assertIncompleteReply()
    await page.reload()
    await chat.click()
    await page.getByRole("button", { name: question }).click()
    await assertIncompleteReply()
  })
}

test("Account direct chat retries a Web tool failure and edits user history on the phone", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.showChatTab", "true"))
  await hiddenGateway(page, false, "responses")
  await page.route(origin + "/v1/models", route => route.fulfill({ json: { data: [{ id: "conversation", model_type: "chat" }] } }))
  const requests: unknown[] = []
  let searches = 0
  await page.route(origin + "/v1/web/search", async route => {
    expect(route.request().headers().authorization).toBe("Bearer " + token)
    searches++
    await route.fulfill({ status: 500, json: { success: false } })
  })
  await page.route(origin + "/v1/responses", async route => {
    const body = route.request().postDataJSON()
    expect(route.request().headers().authorization).toBe("Bearer " + token)
    expect(body.model).toBe("conversation")
    requests.push(body.input)
    const first = requests.length === 1
    const output = first ? [{
      type: "function_call", call_id: "search-failed", name: "web_search", arguments: '{"query":"example evidence"}',
    }] : []
    const events = [
      ...first ? [] : [{ type: "response.output_text.delta", delta: "Gateway answer " + requests.length }],
      { type: "response.completed", response: { id: "reply-" + requests.length, status: "completed", output } },
    ]
    await route.fulfill({ contentType: "text/event-stream", body: events.map(event => `data: ${JSON.stringify(event)}\n\n`).join("") })
  })

  const question = "Find supporting evidence"
  const replacement = "Summarize the evidence"
  await page.goto("/")
  const chat = page.getByRole("tab", { name: "对话", exact: true })
  await chat.click()
  const transcript = page.getByTestId("transcript")
  const input = page.getByRole("textbox", { name: "消息", exact: true })
  const send = page.getByRole("button", { name: "发送", exact: true })
  const userRow = transcript.locator("[data-phone-prompt]").first()
  await input.fill(question)
  await send.click()
  await expect(transcript.getByRole("alert")).toContainText("云端联网工具未能完成")
  await transcript.getByTestId("work-fold").click()
  await expect(transcript.getByRole("button", { name: /web_search/ })).toBeVisible()
  await expect(userRow.getByRole("button", { name: "复制消息" })).toBeVisible()
  await expect(userRow.getByRole("button", { name: "编辑消息" })).toBeEnabled()
  await page.screenshot({ path: info.outputPath("direct-web-error-actions.png") })

  await transcript.getByRole("button", { name: "重试", exact: true }).click()
  await expect(transcript.getByText("Gateway answer 2", { exact: true })).toBeVisible()
  await expect(transcript.getByText(question, { exact: true })).toHaveCount(1)
  await expect(transcript.getByRole("alert")).toHaveCount(0)
  expect(requests[1]).toEqual(requests[0])
  expect(searches).toBe(1)

  await input.fill("Later question")
  await send.click()
  await expect(transcript.getByText("Gateway answer 3", { exact: true })).toBeVisible()
  await userRow.getByRole("button", { name: "编辑消息" }).click()
  const editor = userRow.getByRole("textbox", { name: "编辑消息" })
  await expect(editor).toHaveValue(question)
  await editor.fill(replacement)
  await userRow.getByRole("button", { name: "重新发送" }).click()
  await expect(transcript.getByText("Gateway answer 4", { exact: true })).toBeVisible()
  await expect(transcript.getByText("Later question", { exact: true })).toHaveCount(0)
  expect(requests[3]).toEqual([{ role: "user", content: [{ type: "input_text", text: replacement }] }])
  await page.reload()
  await chat.click()
  await page.getByRole("button", { name: `打开 ${question}`, exact: true }).click()
  await expect(transcript.getByText(replacement, { exact: true })).toBeVisible()
  await expect(transcript.getByText("Gateway answer 4", { exact: true })).toBeVisible()
  expect(requests).toHaveLength(4)
})

test("debug mode switch works with a hidden Gateway catalog", async ({ page }, info) => {
  const modelRequests = await hiddenGateway(page)
  await page.goto("/")
  const portrait = page.getByTestId("account-portrait")
  await expect(portrait).toHaveAttribute("aria-label", user.username)
  await portrait.tap(); await portrait.tap(); await portrait.tap()
  await expect.poll(() => page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBe("local")
  await page.getByRole("dialog", { name: "用户中心", exact: true }).getByRole("button", { name: "关闭", exact: true }).click()
  await expect(page.getByText("无法加载服务器模型，可刷新重试。", { exact: true })).toHaveCount(0)
  await expect(page.getByRole("heading", { name: "服务器模型", exact: true })).toHaveCount(0)
  await page.getByRole("button", { name: "其他方式", exact: true }).click()
  await page.getByRole("button", { name: "连接模型", exact: true }).click()
  await expect(page.getByRole("dialog")).toBeVisible()
  expect(modelRequests()).toBeGreaterThan(0)
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem("zwai.phone.gateway.session") || "null")?.user.id)).toBe(user.id)
  await page.screenshot({ path: info.outputPath("local-hidden-catalog.png") })
})


test("debug mode switch keeps User center open until Close and preserves PC selection", async ({ page }, info) => {
  const modelRequests = await hiddenGateway(page, true)
  await page.goto("/?mock=1&tick=0")
  const input = page.getByLabel("消息", { exact: true })
  await expect(input).toBeVisible()
  const selectedPC = await page.evaluate(() => localStorage.getItem("zwai.remote.active"))
  for (const next of ["local", "account"]) {
    await page.getByRole("button", { name: "用户中心", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "用户中心", exact: true })
    if (next === "local") await expect(dialog.getByTestId("speech-status")).toHaveCount(0)
    const portrait = dialog.getByTestId("account-portrait")
    await portrait.tap(); await portrait.tap(); await portrait.tap()
    await expect.poll(() => page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBe(next)
    await expect(dialog).toBeVisible()
    await expect(page.getByRole("textbox", { name: "消息", exact: true })).toHaveCount(0)
    await dialog.getByRole("button", { name: "关闭", exact: true }).click()
    await expect(dialog).toHaveCount(0)
    await expect(input).toBeVisible()
    await expect(input).toBeInViewport()
    expect(await page.evaluate(() => localStorage.getItem("zwai.remote.active"))).toBe(selectedPC)
  }
  expect(modelRequests()).toBeGreaterThan(0)
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem("zwai.phone.gateway.session") || "null")?.user.id)).toBe(user.id)
  await input.fill("切换后的输入验证")
  await expect(input).toHaveValue("切换后的输入验证")
  // Capture the completed page transition, not its transparent starting frame.
  await page.locator(".screen-push").evaluate(async element => {
    await Promise.all(element.getAnimations().map(animation => animation.finished))
  })
  await page.screenshot({ path: info.outputPath("mode-switch-pc-selection.png") })
})

test("three avatar taps switch the selected PC and expose both interface groups in its composer", async ({ page }, info) => {
  await hiddenGateway(page, true)
  await page.goto("/?mock=1&tick=0&pc-models=managed")
  await expect(page.getByLabel("消息", { exact: true })).toBeVisible()
  await activateComposer(page)
  await expect(page.getByRole("button", { name: "模型", exact: true })).toHaveCount(0)
  const selected = await page.evaluate(() => localStorage.getItem("zwai.remote.active"))
  const toggle = async () => {
    await page.getByRole("button", { name: "用户中心", exact: true }).click()
    const portrait = page.getByRole("dialog", { name: "用户中心", exact: true }).getByTestId("account-portrait")
    await portrait.tap(); await portrait.tap(); await portrait.tap()
  }
  await toggle()
  await expect.poll(() => page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBe("local")
  await page.getByRole("dialog", { name: "用户中心", exact: true }).getByRole("button", { name: "关闭", exact: true }).click()
  await activateComposer(page)
  await page.getByRole("button", { name: "模型", exact: true }).click()
  const picker = page.getByRole("dialog", { name: "模型", exact: true })
  for (const name of ["Partner", "原始接口 · Main"]) await expect(picker.getByRole("group", { name, exact: true }).getByRole("radio", { name: "shared-model", exact: true })).toBeVisible()
  await page.screenshot({ path: info.outputPath("pc-local-interface-groups.png") })
  await picker.getByRole("group", { name: "原始接口 · Main", exact: true }).getByRole("radio", { name: "shared-model", exact: true }).click()
  await activateComposer(page)
  await page.getByRole("button", { name: "模型", exact: true }).click()
  await expect(picker.getByRole("group", { name: "原始接口 · Main", exact: true }).getByRole("radio", { name: "shared-model", exact: true })).toHaveAttribute("aria-checked", "true")
  await picker.getByRole("button", { name: "刷新模型", exact: true }).click()
  for (const name of ["Partner", "原始接口 · Main"]) await expect(picker.getByRole("group", { name, exact: true })).toBeVisible()
  await picker.getByRole("button", { name: "关闭", exact: true }).click()
  await toggle()
  await expect.poll(() => page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBe("account")
  await page.getByRole("dialog", { name: "用户中心", exact: true }).getByRole("button", { name: "关闭", exact: true }).click()
  await activateComposer(page)
  await expect(page.getByRole("button", { name: "模型", exact: true })).toHaveCount(0)
  expect(await page.evaluate(() => localStorage.getItem("zwai.remote.active"))).toBe(selected)
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem("zwai.phone.gateway.session") || "null")?.user.id)).toBe(user.id)
})

test("a PC mode refusal retains Account and offers an explicit retry without losing the PC", async ({ page }, info) => {
  await hiddenGateway(page, true)
  await page.goto("/?mock=1&tick=0&pc-models=managed&pc-mode-refusal=backup_busy")
  await expect(page.getByLabel("消息", { exact: true })).toBeVisible()
  await page.getByRole("button", { name: "用户中心", exact: true }).click()
  const portrait = page.getByTestId("account-portrait")
  await portrait.tap(); await portrait.tap(); await portrait.tap()
  await expect(page.getByRole("alert")).toHaveText("当前电脑正忙，请等待模型调用或恢复结束后重试切换。")
  expect(await page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBeNull()
  await page.evaluate(() => history.replaceState(null, "", "?mock=1&tick=0&pc-models=managed"))
  await portrait.tap(); await portrait.tap(); await portrait.tap()
  await expect.poll(() => page.evaluate(() => localStorage.getItem("zwai.phone.mode"))).toBe("local")
  await page.getByRole("dialog", { name: "用户中心", exact: true }).getByRole("button", { name: "关闭", exact: true }).click()
  await activateComposer(page)
  await expect(page.getByRole("button", { name: "模型", exact: true })).toBeVisible()
  await page.screenshot({ path: info.outputPath("pc-mode-retry.png") })
})
