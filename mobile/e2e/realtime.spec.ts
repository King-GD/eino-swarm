import { expect, test, type Page } from "@playwright/test"
import { callFixture, callSession, realtimeCapability, sampleTicket } from "../../frontend/e2e/realtime-media"

async function prepareCall(page: Page, waiting: boolean) {
  const origin = "https://phone-calls.invalid", token = "agm_" + "e".repeat(64)
  const user = { id: "test", username: "caller", enabled: true, approval_status: "approved" }
  const device = { id: "phone", expires_at: "2099-01-01T00:00:00Z" }
  const cors = { "access-control-allow-origin": "*", "access-control-allow-headers": "authorization,content-type,x-aigateway-model-roles", "access-control-allow-methods": "GET, POST, OPTIONS" }
  const verify = await callFixture(page, expect, origin)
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
        models: { source_kind: "gateway", source_id: "gateway:voice", label: "通话测试", api_base_url: origin + "/v1",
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
