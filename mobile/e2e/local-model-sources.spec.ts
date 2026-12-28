import { activateComposer } from "./composer-controls"
import { fixtureSourceCapabilities } from "../src/test/capabilities"
import { expect, test } from "@playwright/test"

const origin = "https://sources.invalid"
const token = "agm_" + "a".repeat(64)
const user = { id: "owner", username: "Owner", approval_status: "approved", enabled: true }
const device = { id: "phone", expires_at: "2099-01-01T00:00:00Z" }
const preset = "/client/models/v1/preset/models"
const gateway = "/client/models/v1/gateway"

// Identical names in all three sources must preserve their routing identities.
test("LOCAL groups both catalogs, routes duplicates and drops only a revoked source", async ({ page }, info) => {
  await page.addInitScript(({ origin, token, user, device }) => {
    localStorage.setItem("zwai.phone.mode", "local")
    localStorage.setItem("zwai.phone.gateway.origin", origin)
    localStorage.setItem("zwai.phone.gateway.session", JSON.stringify({ origin, token, user, device }))
    localStorage.setItem("zwai.phone.showChatTab", "true")
    localStorage.setItem("zwai.phone.providers", JSON.stringify([{ id: "personal", label: "个人接口", baseURL: "https://personal.invalid/v1", apiKey: "personal-key", api: "chat", model: "conversation", catalog: ["conversation"], timeoutSeconds: 300 }]))
  }, { origin, token, user, device })
  const bootstrap = {
    user, device,
    capabilities_url: origin + "/client/capabilities",
    models: { source_id: "gateway:preset", source_kind: "gateway", execution: "phone", label: "Partner", api_base_url: origin + "/v1", catalog_url: origin + "/v1/models", client_catalog_url: origin + preset, api_access_enabled: true, configurable: false },
    gateway_models: { source_id: "gateway:global", source_kind: "gateway", execution: "phone", label: "Main", api_base_url: origin + gateway, catalog_url: origin + gateway + "/models", api_access_enabled: true },
    pairlink: { enabled: false, hub_url: origin, redeem_url: origin + "/pairlink/v1/pairings/redeem", info_url: origin + "/pairlink/v1/info", websocket_url: origin.replace("https:", "wss:") + "/pairlink/v1/ws" }, heartbeat_interval: 30, presence_ttl: 90,
  }
  const presetCapabilities = fixtureSourceCapabilities()
  presetCapabilities.capabilities.conversation!.endpoints = ["chat_completions", "responses"]
  const gatewayCapabilities = fixtureSourceCapabilities()
  gatewayCapabilities.capabilities.conversation!.endpoints = ["chat_completions"]
  let revoked = false
  const inference: { path: string; model: string }[] = []
  const web: string[] = []
  const searchCall = { name: "web_search", arguments: '{"query":"available sources"}' }
  const fetchCall = { name: "web_fetch", arguments: '{"url":"https://public.invalid/"}' }
  await page.route(origin + "/**", async route => {
    const request = route.request(), path = new URL(request.url()).pathname
    expect(request.headers().authorization).toBe("Bearer " + token)
    if (path.startsWith(gateway) && revoked) { await route.fulfill({ status: 403, json: { error: { code: "permission_denied" } } }); return }
    if (path.includes("/web/")) {
      web.push(path)
      if (path === "/v1/web/search") {
        await route.fulfill({ status: 402, json: { success: false, error: { code: "insufficient_balance", message: "Business authorization denied" } } })
      } else if (path === gateway + "/web/search") {
        await route.fulfill({ json: { success: true, data: { results: [{ title: "Gateway search result", url: "https://public.invalid/" }] } } })
      } else {
        expect(path).toBe(gateway + "/web/fetch")
        await route.fulfill({ json: { success: true, data: { markdown: "Gateway page evidence" } } })
      }
      return
    }
    if (path.endsWith("/responses")) {
      expect(request.method()).toBe("POST")
      const body = request.postDataJSON()
      expect(body.tools).toBeDefined()
      inference.push({ path, model: body.model })
      if (body.previous_response_id) expect(body.input).toContainEqual(expect.objectContaining({ call_id: "preset-search", output: expect.stringContaining("insufficient_balance") }))
      const events = body.previous_response_id ? [
        { type: "response.output_text.delta", delta: "PRESET REPLY" },
        { type: "response.completed", response: { id: "fixture", status: "completed", output: [] } },
      ] : [{ type: "response.completed", response: {
        id: "preset-round", status: "completed", output: [{ type: "function_call", call_id: "preset-search", ...searchCall }],
      } }]
      await route.fulfill({ contentType: "text/event-stream", body: events.map(event => `data: ${JSON.stringify(event)}\n\n`).join("") })
      return
    }
    if (path.endsWith("/chat/completions")) {
      expect(path).toBe(gateway + "/chat/completions")
      const body = request.postDataJSON()
      expect(body.tools).toBeDefined()
      inference.push({ path, model: body.model })
      const outputs = body.messages.filter((message: { role: string }) => message.role === "tool")
      if (outputs.length) expect(outputs).toEqual([
        expect.objectContaining({ tool_call_id: "native-0", content: expect.stringContaining("Gateway search result") }),
        expect.objectContaining({ tool_call_id: "native-1", content: "Gateway page evidence" }),
      ])
      const choice = outputs.length
        ? { delta: { content: "GATEWAY REPLY" }, finish_reason: "stop" }
        : { delta: { tool_calls: [searchCall, fetchCall].map((fn, index) => ({ index, id: "native-" + index, type: "function", function: fn })) }, finish_reason: "tool_calls" }
      await route.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ choices: [choice] })}\n\ndata: [DONE]\n\n` }); return
    }
    const data = path === "/client/capabilities" ? { version: 1, model_roles_version: 3, sources: { preset: presetCapabilities, gateway: { ...gatewayCapabilities, gateway_web_tools: true } } } : path.endsWith("/auth/me") ? { user, device } : path.endsWith("/bootstrap") ? bootstrap
      : path === preset ? ["compact", "title", "translation", "conversation"].map(id => ({ id, model_type: "chat" }))
      : path === gateway + "/models" ? [{ id: "conversation" }] : {}
    expect(path).not.toBe("/v1/models")
    await route.fulfill({ json: { data } })
  })
  await page.route("https://personal.invalid/**", async route => {
    expect(route.request().headers().authorization).toBe("Bearer personal-key")
    inference.push({ path: "personal", model: route.request().postDataJSON().model })
    await route.fulfill({ contentType: "text/event-stream", body: 'data: {"choices":[{"delta":{"content":"PERSONAL REPLY"}}]}\n\ndata: [DONE]\n\n' })
  })
  await page.goto("/")
  const openPicker = async () => {
    await activateComposer(page)
    await page.getByRole("button", { name: "模型", exact: true }).click()
    return page.getByRole("dialog", { name: "模型", exact: true })
  }
  let picker = await openPicker()
  for (const name of ["个人接口", "Partner", "网关 · Main"]) await expect(picker.getByRole("group", { name, exact: true }).getByRole("radio", { name: "conversation", exact: true })).toBeVisible()
  await expect(picker.getByRole("group", { name: "Partner", exact: true }).getByRole("radio")).toHaveCount(1)
  await page.screenshot({ path: info.outputPath("local-three-source-groups.png") })
  await picker.getByRole("button", { name: "关闭", exact: true }).click()
  for (const [group, reply] of [["个人接口", "PERSONAL REPLY"], ["Partner", "PRESET REPLY"], ["网关 · Main", "GATEWAY REPLY"], ["Partner", "PRESET REPLY"]]) {
    picker = await openPicker()
    await picker.getByRole("group", { name: group, exact: true }).getByRole("radio", { name: "conversation", exact: true }).click()
    await page.getByLabel("消息", { exact: true }).fill("source routing fixture")
    await page.getByRole("button", { name: "发送", exact: true }).click()
    await expect(page.getByText(reply, { exact: true })).toBeVisible()
    await page.getByRole("button", { name: "返回", exact: true }).click()
  }
  expect(inference).toEqual(["personal", "/v1/responses", "/v1/responses", gateway + "/chat/completions", gateway + "/chat/completions", "/v1/responses", "/v1/responses"].map(path => ({ path, model: "conversation" })))
  expect(web).toEqual(["/v1/web/search", gateway + "/web/search", gateway + "/web/fetch", "/v1/web/search"])
  revoked = true
  picker = await openPicker()
  await picker.getByRole("button", { name: "刷新模型", exact: true }).click()
  await expect(picker.getByRole("group", { name: "网关 · Main", exact: true })).toHaveCount(0)
  for (const name of ["Partner", "个人接口"]) await expect(picker.getByRole("group", { name, exact: true })).toBeVisible()
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem("zwai.phone.gateway.session") || "null")?.user.id)).toBe(user.id)
  const settings = await page.evaluate(() => localStorage.getItem("zwai.phone.providers"))
  expect(settings).toContain("personal-key"); expect(settings).not.toContain(token); expect(settings).not.toContain("gateway:")
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath("local-gateway-revoked.png") })
})
