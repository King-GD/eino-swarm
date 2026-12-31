import { expect, test, type Page } from "@playwright/test"
import { callFixture, callSession, realtimeCapability, sampleTicket } from "../../frontend/e2e/realtime-media"

async function prepareCall(page: Page, waiting: boolean, searches?: string[]) {
  const origin = "https://phone-calls.invalid", token = "agm_" + "e".repeat(64)
  const user = { id: "test", username: "caller", enabled: true, approval_status: "approved" }
  const device = { id: "phone", expires_at: "2099-01-01T00:00:00Z" }
  const cors = { "access-control-allow-origin": "*", "access-control-allow-headers": "authorization,content-type,x-aigateway-model-roles", "access-control-allow-methods": "GET, POST, OPTIONS" }
  const verify = searches ? async (_mobile: boolean) => {} : await callFixture(page, expect, origin)
  await page.addInitScript(({session,waiting}) => {
    localStorage.setItem("zwai.phone.showChatTab", waiting ? "false" : "true")
    localStorage.setItem("zwai.phone.gateway.origin", session.origin)
    localStorage.setItem("zwai.phone.gateway.session", JSON.stringify(session))
    localStorage.setItem("zwai.phone.locale", "zh")
  }, { session: {origin, token, user, device}, waiting })
  await page.route(origin + "/**", async route => {
    const req = route.request(), path = new URL(req.url()).pathname
    if (req.method() === "OPTIONS") return route.fulfill({ headers: cors })
    expect(req.headers().authorization).toBe("Bearer " + token)
    const data = (value: unknown) => route.fulfill({ headers: cors, json: { data: value } })
    if (path.endsWith("/auth/me")) return data({ user, device })
    if (path.endsWith("/bootstrap") || path.endsWith("/capabilities")) {
      expect(req.headers()["x-aigateway-model-roles"]).toBe("4")
      if (path.endsWith("/bootstrap")) return data({
        user, device, capabilities_url: origin + "/client/models/v1/capabilities",
        models: { ...(searches && { profile: { label: "Call", instruction: "请用中文回答", tools: ["web_search", "read"] } }), source_kind: "gateway", source_id: "gateway:voice", label: "通话测试", api_base_url: origin + "/v1",
          catalog_url: origin + "/v1/models", execution: "phone", api_access_enabled: true, configurable: true, defaults: { conversation: "chat", realtime: "video-call" } },
        pairlink: { enabled: false, hub_url: origin, redeem_url: origin + "/pairlink/v1/pairings/redeem",
          websocket_url: origin.replace("https:", "wss:") + "/pairlink/v1/ws", info_url: origin + "/pairlink/v1/info" },
        heartbeat_interval: 30, presence_ttl: 90,
      })
      return data({ version: 1, model_roles_version: 4, sources: {
        preset: { authorized: true, available: true, configurable: true, capabilities: {
          conversation: { ...realtimeCapability, endpoints: ["chat_completions"] }, realtime: realtimeCapability,
        } },
        gateway: { authorized: false, available: false, configurable: false, capabilities: {} },
      } })
    }
    if (path === "/v1/models") return data([{ id: "chat", model_type: "chat" }, { id: "video-call", model_type: "realtime" }])
    if (path === "/v1/realtime/client_secrets") {
      expect(req.postDataJSON()).toEqual({ session: callSession })
      return route.fulfill({ headers: cors, json: sampleTicket() })
    }
    if (searches && path === "/v1/web/search") {
      searches.push(req.postDataJSON().query)
      return route.fulfill({ headers: cors, json: { success: true, data: { results: [{ title: "预报", url: "https://test.invalid", snippet: "晴天" }] } } })
    }
    if (searches && !path.endsWith("/heartbeat")) throw new Error("Unexpected request: " + path)
    return data({})
  })
  if (waiting) await page.addInitScript(() => {
    localStorage.setItem("zwai.phone.mode", "account")
  })
  await page.goto("/")
  return verify
}

test("phone uses its own granted call model for simultaneous talking, camera and screen", async ({ page }) => {
  const verify = await prepareCall(page, false)
  await expect(page.getByLabel("消息")).toBeEnabled()
  await verify(true)
})

test("a signed-in phone can call from the PC waiting screen without enabling the direct chat tab", async ({ page }) => {
  const verify = await prepareCall(page, true)
  await expect(page.getByTestId("pc-wait")).toBeVisible()
  await expect(page.getByRole("button", {name:"实时通话", exact:true})).toBeVisible({timeout:5000})
  await verify(true)
  await expect(page.getByTestId("pc-wait")).toBeVisible()
  expect(await page.evaluate(() => localStorage.getItem("zwai.phone.showChatTab"))).toBe("false")
})

test("phone waiting screen approves a voice search once and declines the next without a chat turn", async ({ page }) => {
  const searches: string[] = [], outputs: { call_id: string; output: string }[] = []
  let resumes = 0
  await page.routeWebSocket("wss://phone-calls.invalid/v1/realtime?model=video-call", ws => {
    const send = (event: object) => ws.send(JSON.stringify(event))
    const request = (id: string) => {
      send({ type: "response.created", response: { id } })
      const item = { type: "function_call", status: "completed", call_id: id, name: "web_search", arguments: '{"query":"北京天气"}' }
      send({ type: "response.done", response: { id, status: "completed", output: [item, item] } })
    }
    ws.onMessage(raw => {
      const event = JSON.parse(raw.toString())
      if (event.type === "session.update") {
        expect(event.session.instructions).toBe("请用中文回答")
        expect(event.session.tools.map((t: { name: string }) => t.name)).toEqual(["web_search"])
        expect(event.session.tool_choice).toBe("auto")
        expect(raw.toString()).not.toMatch(/tool_session|agm_|gateway:voice/)
        send({ type: "session.updated", session: callSession })
        request("a")
      } else if (event.type === "conversation.item.create") {
        expect(event.item.type).toBe("function_call_output")
        outputs.push(event.item)
      } else if (event.type === "response.create") {
        expect(outputs).toHaveLength(++resumes)
        if (resumes === 1) request("b")
        else {
          send({ type: "response.created", response: { id: "answer" } })
          send({ type: "response.output_audio_transcript.delta", response_id: "answer", delta: "北京是晴天" })
        }
      }
    })
    send({ type: "session.created", session: { ...callSession, tools: [], tool_choice: "auto" } })
  })
  await prepareCall(page, true, searches)
  const button = (name: string) => page.getByRole("button", { name, exact: true })
  await button("实时通话").click()
  await button("开始通话").click()
  await expect(page.getByText('web_search {"query":"北京天气"}')).toBeVisible()
  expect(searches).toEqual([])
  await button("最小化").click()
  await button("工具调用待确认").click()
  await button("允许本次调用").click()
  await expect.poll(() => resumes).toBe(1)
  await button("拒绝").click()
  await expect(page.getByText("北京是晴天")).toBeVisible()
  expect(searches).toEqual(["北京天气"])
  expect(outputs.map(o => o.call_id)).toEqual(["a", "b"])
  expect(outputs[0].output).toContain("晴天")
  expect(outputs[1].output).toContain("declined")
  await button("挂断").click()
  await expect(page.getByTestId("pc-wait")).toBeVisible()
})

test("phone drops a disabled default, hides an empty call list and restores on refresh", async ({ page }) => {
  await prepareCall(page, true)
  const call = page.getByRole("button", { name: "实时通话", exact: true })
  await expect(call).toBeVisible()
  let rows = ["remaining"]
  await page.route("https://phone-calls.invalid/v1/models", async route => {
    if (route.request().method() === "OPTIONS") return route.fallback()
    await route.fulfill({ headers: { "access-control-allow-origin": "*" }, json: {
      data: [{ id: "chat", model_type: "chat" }, ...rows.map(id => ({ id, model_type: "realtime" }))],
    } })
  })
  await call.click()
  await expect(page.getByText(/video-call/)).toHaveCount(0)
  await expect(call).toBeVisible()
  await call.click()
  await expect(page.locator(".rt-source")).toContainText("remaining")
  rows = []
  const refresh = () => page.evaluate(() => window.dispatchEvent(new Event("zwai.gateway.capabilities.refresh")))
  await refresh()
  await expect(call).toHaveCount(0)
  await expect(page.locator(".rt-panel")).toHaveCount(0)
  rows = ["video-call"]
  await refresh()
  await expect(call).toBeVisible()
  await expect(page.getByTestId("pc-wait")).toBeVisible()
})
