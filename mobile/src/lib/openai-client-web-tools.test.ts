import { beforeEach, describe, expect, it, vi } from "vitest"
import { clearGatewaySession, saveGatewaySession, type GatewaySession } from "./gateway-account"
import { streamCompletion } from "./openai-client"
import type { DirectProvider } from "./direct-provider"
import { saveWebExecution } from "./web-execution"
import { fixtureSourceCapabilities } from "../test/capabilities"

const origin = "https://gateway.invalid"
const session: GatewaySession = {
  origin, token: "agm_" + "a".repeat(64),
  user: { id: "owner", username: "owner", enabled: true, approval_status: "approved" },
  device: { id: "phone", expires_at: "2099-01-01T00:00:00Z" },
}
const provider: DirectProvider = { id: "personal", label: "Personal", baseURL: "https://model.invalid/v1", apiKey: "personal-secret", api: "chat", model: "model", catalog: ["model"], timeoutSeconds: 30 }
const sse = (...events: unknown[]) => new Response(events.map((event) => "data: " + (typeof event === "string" ? event : JSON.stringify(event)) + "\n\n").join(""), { headers: { "Content-Type": "text/event-stream" } })

beforeEach(() => localStorage.clear())

describe("approved account cloud web execution", () => {
  it.each([
    ["chat", "personal"], ["responses", "personal"],
    ["chat", "gateway"], ["responses", "gateway"],
  ] as const)("executes %s function calls on the account origin and continues the %s model", async (api, source) => {
    saveGatewaySession(session)
    const selected: DirectProvider = source === "gateway"
      ? { ...provider, api, baseURL: origin + "/v1", apiKey: session.token, sourceKind: "gateway" }
      : { ...provider, api }
    const requests: { url: string; init?: RequestInit; body: Record<string, unknown> }[] = []
    let modelCalls = 0
    const transport = vi.fn(async (resource: RequestInfo | URL, init?: RequestInit) => {
      const url = String(resource)
      requests.push({ url, init, body: JSON.parse(String(init?.body ?? "{}")) })
      if (url === origin + "/v1/web/search") return new Response(JSON.stringify({ success: true, data: { provider: "fixture", query: "current information", results: [{ title: "Result", url: "https://public.invalid/", snippet: "Evidence", position: 1 }] } }))
      modelCalls++
      if (modelCalls > 1) return api === "chat"
        ? sse({ choices: [{ delta: { content: "Answer from evidence" }, finish_reason: "stop" }] }, "[DONE]")
        : sse({ type: "response.output_text.delta", delta: "Answer from evidence" }, { type: "response.completed", response: { id: "response-2", status: "completed", output: [] } })
      return api === "chat"
        ? sse({ choices: [{ delta: { tool_calls: [{ index: 0, id: "call-1", type: "function", function: { name: "web_search", arguments: '{"query":"current information"}' } }] }, finish_reason: "tool_calls" }] }, "[DONE]")
        : sse({ type: "response.output_item.added", output_index: 0, item: { type: "function_call", id: "item-1", call_id: "call-1", name: "web_search", arguments: "" } }, { type: "response.function_call_arguments.delta", item_id: "item-1", output_index: 0, delta: '{"query":"current information"}' }, { type: "response.completed", response: { id: "response-1", status: "completed", output: [{ type: "function_call", id: "item-1", call_id: "call-1", name: "web_search", arguments: '{"query":"current information"}' }] } })
    })
    const onDelta = vi.fn()
    await streamCompletion({ provider: selected, model: "model", reasoning: "", turns: [{ role: "user", parts: [{ kind: "text", text: "Use current information" }] }], fetchImpl: transport, onDelta })
    expect(requests.filter((request) => request.url === origin + "/v1/web/search")).toHaveLength(1)
    expect(modelCalls).toBe(2)
    const cloud = requests.find((request) => request.url === origin + "/v1/web/search")!
    expect(new Headers(cloud.init?.headers).get("Authorization")).toBe("Bearer " + session.token)
    expect(cloud.init).toMatchObject({ redirect: "error", credentials: "omit", cache: "no-store" })
    const models = requests.filter((request) => request.url === selected.baseURL + (api === "chat" ? "/chat/completions" : "/responses"))
    expect(models).toHaveLength(2)
    expect(models.every((request) => new Headers(request.init?.headers).get("Authorization") === "Bearer " + selected.apiKey)).toBe(true)
    if (source === "personal") expect(JSON.stringify(models)).not.toContain(session.token)
    expect(JSON.stringify(models.map((request) => request.body))).not.toContain(session.token)
    expect(models[0].body.tools).toEqual(expect.arrayContaining([expect.objectContaining({ type: "function" })]))
    expect(JSON.stringify(models[1].body)).toContain("call-1")
    expect(JSON.stringify(models[1].body)).toContain("Evidence")
    expect(onDelta).toHaveBeenLastCalledWith({ text: "Answer from evidence", reasoning: "" })
  })

  it.each(["chat", "responses"] as const)("streams %s planning text and continues after an exhausted fetch", async (api) => {
    saveGatewaySession(session)
    const selected: DirectProvider = { ...provider, api, baseURL: origin + "/v1", apiKey: session.token, sourceKind: "gateway" }
    const planningText = "I will check the available sources. "
    const answer = "The available sources support this answer."
    const toolCalls = [
      { id: "first", name: "web_search", arguments: '{"query":"first source"}' },
      { id: "failed", name: "web_fetch", arguments: '{"url":"https://public.invalid/"}' },
      { id: "last", name: "web_search", arguments: '{"query":"last source"}' },
    ]
    const requestOrder: string[] = []
    let modelCalls = 0
    let continuation: Record<string, unknown> | undefined
    let planningStream!: ReadableStreamDefaultController<Uint8Array>
    const planning = new ReadableStream<Uint8Array>({ start: (stream) => { planningStream = stream } })
    const pushPlanning = (event: object | string) => planningStream.enqueue(new TextEncoder().encode(
      "data: " + (typeof event === "string" ? event : JSON.stringify(event)) + "\n\n",
    ))
    const transport = vi.fn(async (resource: RequestInfo | URL, init?: RequestInit) => {
      const url = String(resource)
      const body = JSON.parse(String(init?.body ?? "{}"))
      if (url === origin + "/v1/web/search") {
        requestOrder.push(body.query)
        return Response.json({ success: true, data: { results: [{ title: body.query, url: "https://public.invalid/evidence" }] } })
      }
      if (url === origin + "/v1/web/fetch") {
        requestOrder.push("fetch")
        return Response.json({ success: false, error: { code: "fetch_timeout", message: "private upstream failure details" } }, { status: 504 })
      }
      requestOrder.push("model")
      if (++modelCalls === 1) return new Response(planning, { headers: { "Content-Type": "text/event-stream" } })
      continuation = body
      return api === "chat"
        ? sse({ choices: [{ delta: { content: answer }, finish_reason: "stop" }] }, "[DONE]")
        : sse({ type: "response.output_text.delta", delta: answer }, { type: "response.completed", response: { id: "final", status: "completed", output: [] } })
    })
    const onDelta = vi.fn()
    const onTool = vi.fn()
    const completion = streamCompletion({ provider: selected, model: "model", reasoning: "", turns: [], fetchImpl: transport, onDelta, onTool })
    void completion.catch(() => undefined)
    try {
      pushPlanning(api === "chat"
        ? { id: "plan", choices: [{ delta: { content: planningText } }] }
        : { type: "response.output_text.delta", delta: planningText })
      await vi.waitFor(() => expect(onDelta).toHaveBeenLastCalledWith({ text: planningText, reasoning: "" }))
      expect(requestOrder).toEqual(["model"])
      expect(onTool).not.toHaveBeenCalled()
      if (api === "chat") {
        pushPlanning({ id: "plan", choices: [{ delta: { tool_calls: toolCalls.map(({ id, name, arguments: args }, index) => ({
          index, id, type: "function", function: { name, arguments: args },
        })) }, finish_reason: "tool_calls" }] })
        pushPlanning("[DONE]")
      } else {
        pushPlanning({ type: "response.completed", response: { id: "plan", status: "completed", output: toolCalls.map(({ id, ...call }) => ({
          type: "function_call", call_id: id, ...call,
        })) } })
      }
    } finally {
      planningStream.close()
    }
    await completion
    expect(requestOrder).toEqual(["model", "first source", "fetch", "fetch", "last source", "model"])
    expect(onTool.mock.calls.map(([event]) => [event.callId, event.status])).toEqual([
      ["first", "running"], ["first", "completed"], ["failed", "running"], ["failed", "failed"], ["last", "running"], ["last", "completed"],
    ])
    const outputs = api === "chat"
      ? (continuation?.messages as Record<string, unknown>[]).filter((message) => message.role === "tool")
        .map((message) => [message.tool_call_id, message.content])
      : (continuation?.input as Record<string, unknown>[]).map((item) => [item.call_id, item.output])
    expect(outputs).toEqual([
      ["first", expect.stringContaining("first source")],
      ["failed", expect.any(String)],
      ["last", expect.stringContaining("last source")],
    ])
    expect(JSON.parse(String(outputs[1][1]))).toEqual({
      error: { code: "fetch_timeout", message: "The cloud Web tool could not retrieve evidence." },
    })
    expect(continuation?.stream).toBe(true)
    if (api === "responses") expect(continuation?.previous_response_id).toBe("plan")
    else expect(continuation?.messages).toContainEqual(expect.objectContaining({ role: "assistant", content: planningText }))
    expect(JSON.stringify(continuation)).not.toContain("private upstream failure details")
    expect(onDelta).toHaveBeenLastCalledWith({ text: planningText + answer, reasoning: "" })
  })

  it.each(["chat", "responses"] as const)("continues %s when Fetch exceeds its own deadline before headers", async (api) => {
    saveGatewaySession(session)
    vi.useFakeTimers()
    try {
      const selected: DirectProvider = { ...provider, api, timeoutSeconds: 1, baseURL: origin + "/v1", apiKey: session.token, sourceKind: "gateway" }
      const args = '{"url":"https://public.invalid/"}'
      const call = { call_id: "fetch-call", name: "web_fetch", arguments: args }
      let startFetch!: (signal: AbortSignal) => void
      const started = new Promise<AbortSignal>((resolve) => { startFetch = resolve })
      const requests: string[] = []
      let continuation: Record<string, unknown> | undefined
      const fetcher = vi.fn(async (resource: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(resource))
        requests.push(url.pathname)
        if (url.pathname === "/v1/web/fetch") {
          const signal = init!.signal!
          return new Promise<Response>((_resolve, reject) => {
            signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true })
            startFetch(signal)
          })
        }
        const body = JSON.parse(String(init?.body))
        if (requests.length === 1) {
          return api === "chat"
            ? sse({ choices: [{ delta: { tool_calls: [{ index: 0, id: call.call_id, type: "function", function: { name: call.name, arguments: args } }] }, finish_reason: "tool_calls" }] }, "[DONE]")
            : sse({ type: "response.completed", response: { id: "plan", status: "completed", output: [{ type: "function_call", ...call }] } })
        }
        continuation = body
        return api === "chat"
          ? sse({ choices: [{ delta: { content: "Answer with limited evidence" }, finish_reason: "stop" }] }, "[DONE]")
          : sse({ type: "response.output_text.delta", delta: "Answer with limited evidence" }, { type: "response.completed", response: { id: "final", status: "completed", output: [] } })
      })
      const onDelta = vi.fn()
      const onTool = vi.fn()
      const completion = streamCompletion({ provider: selected, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta, onTool })
      void completion.catch(() => undefined)
      const toolSignal = await Promise.race([started, completion.then(() => { throw new Error("model completed before Fetch") })])
      // Let Chat's zero-delay rendering yield finish after the 1s tool timer.
      await vi.advanceTimersByTimeAsync(1001)
      await completion
      const modelPath = api === "chat" ? "/v1/chat/completions" : "/v1/responses"
      expect(requests).toEqual([modelPath, "/v1/web/fetch", modelPath])
      expect(toolSignal.aborted).toBe(true)
      expect(onTool.mock.calls.map(([event]) => [event.callId, event.status])).toEqual([["fetch-call", "running"], ["fetch-call", "failed"]])
      const output = api === "chat"
        ? (continuation?.messages as Record<string, unknown>[]).find((item) => item.tool_call_id === call.call_id)?.content
        : (continuation?.input as Record<string, unknown>[]).find((item) => item.call_id === call.call_id)?.output
      expect(JSON.parse(String(output))).toEqual({
        error: { code: "web_tool_timeout", message: "The cloud Web tool could not retrieve evidence." },
      })
      expect(onDelta).toHaveBeenLastCalledWith({ text: "Answer with limited evidence", reasoning: "" })
    } finally {
      vi.useRealTimers()
    }
  })

  it.each([
    ["responses", "web_search", '{"query":"source evidence"}'],
    ["chat", "web_fetch", '{"url":"https://public.invalid/"}'],
  ] as const)("continues %s on the same model when %s is denied for insufficient balance", async (api, name, args) => {
    saveGatewaySession(session)
    const baseURL = origin + "/client/models/v1/gateway"
    const selected: DirectProvider = {
      ...provider, api, baseURL, apiKey: session.token, sourceKind: "gateway", gatewayScope: "gateway",
      capabilities: { ...fixtureSourceCapabilities(), gateway_web_tools: true },
    }
    const modelURL = baseURL + (api === "chat" ? "/chat/completions" : "/responses")
    const toolURL = baseURL + "/web/" + (name === "web_search" ? "search" : "fetch")
    const call = { call_id: "call-1", name, arguments: args }
    const bodies: Record<string, unknown>[] = []
    const fetcher = vi.fn(async (resource: RequestInfo | URL, options?: RequestInit) => {
      if (String(resource) === toolURL) {
        return Response.json({ success: false, error: { code: "insufficient_balance", message: "private billing diagnostic" } }, { status: 402 })
      }
      expect(String(resource)).toBe(modelURL)
      bodies.push(JSON.parse(String(options?.body)))
      if (bodies.length === 1) return api === "chat"
        ? sse({ choices: [{ delta: { tool_calls: [{ index: 0, id: call.call_id, type: "function", function: { name, arguments: args } }] }, finish_reason: "tool_calls" }] }, "[DONE]")
        : sse({ type: "response.completed", response: { id: "prior", status: "completed", output: [{ type: "function_call", ...call }] } })
      return api === "chat"
        ? sse({ choices: [{ delta: { content: "Answer with available evidence" }, finish_reason: "stop" }] }, "[DONE]")
        : sse({ type: "response.output_text.delta", delta: "Answer with available evidence" }, { type: "response.completed", response: { id: "final", status: "completed", output: [] } })
    })
    const onDelta = vi.fn()
    const onTool = vi.fn()
    await streamCompletion({ provider: selected, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta, onTool })
    expect(fetcher.mock.calls.map(([url]) => url)).toEqual([modelURL, toolURL, modelURL])
    expect(bodies[1]).toMatchObject({ model: "model", tools: bodies[0].tools })
    const output = api === "chat"
      ? (bodies[1].messages as Record<string, unknown>[]).find((item) => item.tool_call_id === call.call_id)?.content
      : (bodies[1].input as Record<string, unknown>[]).find((item) => item.call_id === call.call_id)?.output
    if (api === "responses") expect(bodies[1].previous_response_id).toBe("prior")
    expect(JSON.parse(String(output))).toEqual({
      error: { code: "insufficient_balance", message: expect.stringContaining("Continue with available evidence") },
    })
    expect(JSON.stringify(bodies[1])).not.toContain("private billing diagnostic")
    expect(onTool.mock.calls.map(([event]) => [event.callId, event.status, event.errorCode])).toEqual([
      ["call-1", "running", undefined], ["call-1", "failed", "insufficient_balance"],
    ])
    expect(onDelta).toHaveBeenLastCalledWith({ text: "Answer with available evidence", reasoning: "" })
  })

  it.each(["auto", "cloud"] as const)("keeps an older gateway's native source off the public Web routes in %s mode", async (mode) => {
    saveGatewaySession(session)
    saveWebExecution(mode)
    const baseURL = origin + "/client/models/v1/gateway"
    const selected: DirectProvider = {
      ...provider, baseURL, apiKey: session.token, sourceKind: "gateway", gatewayScope: "gateway",
      capabilities: fixtureSourceCapabilities(),
    }
    const fetcher = vi.fn(async (url: RequestInfo | URL, init?: RequestInit) => {
      expect(String(url)).toBe(baseURL + "/chat/completions")
      expect(JSON.parse(String(init?.body)).tools).toBeUndefined()
      return sse({ choices: [{ delta: { content: "Answer" }, finish_reason: "stop" }] }, "[DONE]")
    })
    const completion = streamCompletion({ provider: selected, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })
    if (mode === "cloud") await expect(completion).rejects.toMatchObject({ message: "cloud_tools_source_unavailable" })
    else await completion
    expect(fetcher).toHaveBeenCalledTimes(mode === "cloud" ? 0 : 1)
  })

  it.each(["anonymous", "off"])("keeps ordinary direct model chat for %s use", async (mode) => {
    if (mode === "off") { saveGatewaySession(session); saveWebExecution("off") }
    const fetcher = vi.fn(async (_resource: RequestInfo | URL, options?: RequestInit) => {
      expect(JSON.parse(String(options?.body)).tools).toBeUndefined()
      return sse({ choices: [{ delta: { content: "Ordinary answer" }, finish_reason: "stop" }] }, "[DONE]")
    })
    await streamCompletion({ provider, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it("does not dispatch a model request for an already stopped turn", async () => {
    saveGatewaySession(session)
    const controller = new AbortController(); controller.abort("stop")
    const fetcher = vi.fn(async () => sse("[DONE]"))
    await expect(streamCompletion({ provider, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, signal: controller.signal, onDelta: vi.fn() })).rejects.toMatchObject({ kind: "abort" })
    expect(fetcher).not.toHaveBeenCalled()
  })

  it("validates the entire model round before any external cloud call", async () => {
    saveGatewaySession(session)
    const fetcher = vi.fn(async () => sse({ choices: [{ delta: { tool_calls: [
      { index: 0, id: "one", type: "function", function: { name: "web_search", arguments: '{"query":"valid"}' } },
      { index: 1, id: "two", type: "function", function: { name: "web_search", arguments: '{"query":1}' } },
    ] }, finish_reason: "tool_calls" }] }, "[DONE]"))
    await expect(streamCompletion({ provider, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ message: "cloud_tools_arguments" })
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it.each([
    [403, "permission_denied", "cloud_tools_denied"],
    [400, "unsafe_url", "cloud_tools_unavailable"],
    [402, "unknown_billing_failure", "cloud_tools_unavailable"],
    [503, "insufficient_balance", "cloud_tools_unavailable"],
    [503, "logging_unavailable", "cloud_tools_unavailable"],
  ] as const)("stops on cloud %s %s without local work or another model request", async (status, code, message) => {
    saveGatewaySession(session)
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => String(resource) === origin + "/v1/web/fetch"
      ? Response.json({ success: false, error: { code, message: status === 403 ? session.token : code } }, { status })
      : sse({ choices: [{ delta: { tool_calls: [{ index: 0, id: "one", type: "function", function: { name: "web_fetch", arguments: '{"url":"https://public.invalid/"}' } }] }, finish_reason: "tool_calls" }] }, "[DONE]"))
    await expect(streamCompletion({ provider, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ message })
    expect(fetcher).toHaveBeenCalledTimes(2)
  })

  it.each(["Stop", "logout", "account replacement", "location change"])("cancels a pending cloud call on %s and does not continue the model", async (cause) => {
    saveGatewaySession(session)
    const controller = new AbortController()
    let opened!: () => void
    const started = new Promise<void>((resolve) => { opened = resolve })
    let cloudSignal: AbortSignal | undefined
    const fetcher = vi.fn((resource: RequestInfo | URL, options?: RequestInit): Promise<Response> => {
      if (!String(resource).includes("/web/search")) return Promise.resolve(sse({ choices: [{ delta: { tool_calls: [{ index: 0, id: "one", type: "function", function: { name: "web_search", arguments: '{"query":"x"}' } }] }, finish_reason: "tool_calls" }] }, "[DONE]"))
      return new Promise((_resolve, reject) => {
        cloudSignal = options?.signal ?? undefined; opened()
        cloudSignal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")))
      })
    })
    const onTool = vi.fn()
    const result = streamCompletion({ provider, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, signal: controller.signal, onDelta: vi.fn(), onTool })
    const assertion = expect(result).rejects.toMatchObject({ kind: "abort" })
    await started
    if (cause === "Stop") controller.abort("stop")
    else if (cause === "logout") clearGatewaySession()
    else if (cause === "account replacement") saveGatewaySession({ ...session, token: "agm_" + "b".repeat(64), user: { ...session.user, id: "other" } })
    else saveWebExecution("off")
    await assertion
    expect(cloudSignal?.aborted).toBe(true)
    expect(fetcher).toHaveBeenCalledTimes(2)
    expect(onTool).toHaveBeenLastCalledWith(expect.objectContaining({ status: "cancelled" }))
  })

  it("stops before the last allowed model round can execute unconsumable tool output", async () => {
    saveGatewaySession(session)
    let models = 0, tools = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { tools++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      models++
      return sse({ choices: [{ delta: { tool_calls: [{ index: 0, id: "call-" + models, type: "function", function: { name: "web_search", arguments: '{"query":"x"}' } }] }, finish_reason: "tool_calls" }] }, "[DONE]")
    })
    await expect(streamCompletion({ provider, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ message: "cloud_tools_limit" })
    expect(models).toBe(8)
    expect(tools).toBe(7)
  })

  it("does not switch Responses to Chat after a cloud tool has executed", async () => {
    saveGatewaySession(session)
    let models = 0
    const urls: string[] = []
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      const url = String(resource); urls.push(url)
      if (url.includes("/web/search")) return new Response(JSON.stringify({ success: true, data: { results: [] } }))
      models++
      if (models > 1) return new Response("Not Found", { status: 404 })
      return sse({ type: "response.completed", response: { id: "response-1", output: [{ type: "function_call", call_id: "call-1", name: "web_search", arguments: '{"query":"x"}' }] } })
    })
    await expect(streamCompletion({ provider: { ...provider, api: "responses" }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ kind: "http" })
    expect(models).toBe(2)
    expect(urls.some((url) => url.endsWith("/chat/completions"))).toBe(false)
  })
})

describe("cloud tool terminal and replay receipts", () => {
  function frame(api: "chat" | "responses", responseID: string, callID: string, query = "x") {
    return api === "chat"
      ? { ...(responseID ? { id: responseID } : {}), choices: [{ delta: { tool_calls: [{ index: 0, id: callID, type: "function", function: { name: "web_search", arguments: JSON.stringify({ query }) } }] }, finish_reason: "tool_calls" }] }
      : { type: "response.completed", response: { ...(responseID ? { id: responseID } : {}), status: "completed", output: [{ type: "function_call", call_id: callID, name: "web_search", arguments: JSON.stringify({ query }) }] } }
  }

  it.each(["chat", "responses"] as const)("does not execute a replayed %s response receipt twice", async (api) => {
    saveGatewaySession(session)
    let cloud = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      return sse(frame(api, "same-response", "same-call"), "[DONE]")
    })
    await expect(streamCompletion({ provider: { ...provider, api }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ message: "cloud_tools_replay" })
    expect(cloud).toBe(1)
  })

  it.each(["chat", "responses"] as const)("allows an identical call id in distinct %s responses and keeps separate UI receipts", async (api) => {
    saveGatewaySession(session)
    let cloud = 0, models = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      models++
      if (models < 3) return sse(frame(api, "response-" + models, "same-call", "query-" + models), "[DONE]")
      return api === "chat" ? sse({ id: "response-3", choices: [{ delta: { content: "Done" }, finish_reason: "stop" }] }, "[DONE]") : sse({ type: "response.output_text.delta", delta: "Done" }, { type: "response.completed", response: { id: "response-3", output: [] } })
    })
    const onTool = vi.fn()
    await streamCompletion({ provider: { ...provider, api }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn(), onTool })
    expect(cloud).toBe(2)
    const receipts = onTool.mock.calls.map(([event]) => event).filter((event) => event.status === "completed")
    expect(new Set(receipts.map((event) => event.id)).size).toBe(2)
    expect(receipts.map((event) => event.callId)).toEqual(["same-call", "same-call"])
  })

  it("refuses ambiguous reuse of a call id when the Chat provider omits completion identity", async () => {
    saveGatewaySession(session)
    let cloud = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      return sse(frame("chat", "", "same-call"), "[DONE]")
    })
    await expect(streamCompletion({ provider, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ message: "cloud_tools_replay" })
    expect(cloud).toBe(1)
  })

  for (const api of ["chat", "responses"] as const) {
    it.each(["known-to-missing", "missing-to-known"])(`${api}: does not lose receipt ambiguity across %s response identity`, async (mode) => {
      saveGatewaySession(session)
      let cloud = 0, models = 0
      const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
        if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
        models++
        const responseID = mode === "known-to-missing" ? models === 1 ? "known" : "" : models === 1 ? "" : "known"
        return sse(frame(api, responseID, "same-call"), "[DONE]")
      })
      await expect(streamCompletion({ provider: { ...provider, api }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ message: "cloud_tools_replay" })
      expect(cloud).toBe(1)
    })
  }

  it.each(["chat", "responses"] as const)("does not execute %s function data after DONE", async (api) => {
    saveGatewaySession(session)
    let cloud = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      return sse("[DONE]", frame(api, "late-response", "late-call"))
    })
    await streamCompletion({ provider: { ...provider, api }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })
    expect(cloud).toBe(0)
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it.each(["chat", "responses"] as const)("never adds %s calls after the model's endpoint terminal", async (api) => {
    saveGatewaySession(session)
    let cloud = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      const terminal = api === "chat" ? { id: "response", choices: [{ delta: {}, finish_reason: "stop" }] } : { type: "response.completed", response: { id: "response", status: "completed", output: [] } }
      return sse(terminal, frame(api, "response", "late-call"), "[DONE]")
    })
    const result = streamCompletion({ provider: { ...provider, api }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })
    if (api === "chat") await expect(result).rejects.toMatchObject({ message: "cloud_tools_incomplete" })
    else await result
    expect(cloud).toBe(0)
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it("does not execute a Responses call omitted from its authoritative terminal output", async () => {
    saveGatewaySession(session)
    let cloud = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      return sse({ type: "response.output_item.added", output_index: 0, item: { type: "function_call", id: "item", call_id: "call", name: "web_search", arguments: '{"query":"x"}' } }, { type: "response.completed", response: { id: "response", status: "completed", output: [] } })
    })
    await expect(streamCompletion({ provider: { ...provider, api: "responses" }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ message: "cloud_tools_incomplete" })
    expect(cloud).toBe(0)
  })

  it("does not execute a Responses call whose terminal identity conflicts with its streamed identity", async () => {
    saveGatewaySession(session)
    let cloud = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      return sse({ type: "response.output_item.added", output_index: 0, item: { type: "function_call", id: "item", call_id: "original", name: "web_search", arguments: '{"query":"x"}' } }, frame("responses", "response", "changed"))
    })
    await expect(streamCompletion({ provider: { ...provider, api: "responses" }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ kind: "parse" })
    expect(cloud).toBe(0)
  })

  it.each(["name", "call_id"])("does not borrow a missing Responses terminal %s from earlier streamed data", async (field) => {
    saveGatewaySession(session)
    let cloud = 0
    const fetcher = vi.fn(async (resource: RequestInfo | URL) => {
      if (String(resource).includes("/web/search")) { cloud++; return new Response(JSON.stringify({ success: true, data: { results: [] } })) }
      const final = { type: "function_call", call_id: "call", name: "web_search", arguments: '{"query":"x"}' } as Record<string, unknown>
      delete final[field]
      return sse({ type: "response.output_item.added", output_index: 0, item: { ...final, name: "web_search", call_id: "call" } }, { type: "response.completed", response: { id: "response", status: "completed", output: [final] } })
    })
    await expect(streamCompletion({ provider: { ...provider, api: "responses" }, model: "model", reasoning: "", turns: [], fetchImpl: fetcher, onDelta: vi.fn() })).rejects.toMatchObject({ message: "cloud_tools_arguments" })
    expect(cloud).toBe(0)
  })
})
