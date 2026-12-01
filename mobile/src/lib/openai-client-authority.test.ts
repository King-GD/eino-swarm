import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { clearGatewaySession, loadGatewaySession, saveGatewaySession, type GatewaySession } from "./gateway-account"
import { discoverModels, streamCompletion } from "./openai-client"
import type { DirectProvider } from "./direct-provider"
import { saveWebExecution } from "./web-execution"
import type { StreamBodyPlugin } from "./stream-body"

const session: GatewaySession = {
  origin: "https://gateway.invalid", token: "agm_" + "a".repeat(64),
  user: { id: "owner", username: "owner", approval_status: "approved", enabled: true },
  device: { id: "phone", expires_at: "2099-01-01T00:00:00Z" },
}
const provider: DirectProvider = { id: "gateway:owner", sourceKind: "gateway", label: "Server", baseURL: session.origin + "/v1", apiKey: session.token, api: "chat", model: "model", catalog: ["model"], timeoutSeconds: 30 }
const request = (row = provider) => ({ provider: row, model: "model", reasoning: "", turns: [], onDelta: vi.fn() })
const denied = (status: number) => new Response(JSON.stringify({ error: { message: "Access refused" } }), { status })

beforeEach(() => { localStorage.clear(); saveGatewaySession(session); saveWebExecution("off") })
afterEach(() => { vi.unstubAllGlobals() })

describe("Gateway model authority independently of Web tools", () => {
  it("negotiates v2 and displays only public gateway activity and opted-in parameters", async () => {
    const responses: DirectProvider = { ...provider, api: "responses", capabilities: {
      authorized: true, available: true, configurable: false,
      capabilities: { conversation: { available: true, supported: true, configurable: false, endpoints: ["responses"], tool_events_version: "2" } },
    } }
    const event = (call_id: string, tool_name: string, body: object) =>
      `event: aigateway.tool\ndata: ${JSON.stringify({ type: "aigateway.tool", version: "2", request_id: "fixture-request", call_id, tool_name, ...body })}\n\n`
    const data = (schema: string, payload: object) => ({ kind: "data", status: "running", schema, ...payload })
    const fetcher = vi.fn(async (_url: RequestInfo | URL, init?: RequestInit) => {
      expect(JSON.parse(String(init?.body)).tool_events).toEqual({ version: "2" })
      return new Response(
        event("check", "Account review", { kind: "lifecycle", status: "started", description: "Checking the authorized record" }) +
        event("check", "Account review", data("agent_progress.v2", { data: { stage: "analyzing" } })) +
        event("check", "Account review", data("tool_arguments.v2", { data: { reference: "legacy-only" } })) +
        event("check", "Account review", { kind: "lifecycle", status: "completed", error_code: "mcp_tool_error", message: "Unrelated terminal text" }) +
        event("lookup", "Company lookup", { kind: "lifecycle", status: "started" }) +
        event("lookup", "Company lookup", data("tool_arguments.v2", { default_display: true, message: "Look up the organization", data: { organization: "Example Ltd" } })) +
        event("lookup", "Company lookup", { kind: "lifecycle", status: "failed", error_code: "mcp_tool_timeout", message: "The tool service did not respond within 30 seconds." }) +
        'event: response.output_text.delta\ndata: {"type":"response.output_text.delta","delta":"Finished"}\n\n' +
        'event: response.completed\ndata: {"type":"response.completed","response":{"status":"completed"}}\n\n',
        { headers: { "Content-Type": "text/event-stream" } },
      )
    })
    const onTool = vi.fn()
    await streamCompletion({ ...request(responses), fetchImpl: fetcher, onTool })
    expect(onTool.mock.calls.map(([tool]) => [tool.name, tool.status])).toEqual([
      ["Account review", "running"], ["Account review", "running"], ["Account review", "completed"],
      ["Company lookup", "running"], ["Company lookup", "running"], ["Company lookup", "failed"],
    ])
    expect(onTool.mock.calls[2][0]).toMatchObject({ args: "", text: "Checking the authorized record" })
    expect(onTool.mock.calls[2][0]).not.toHaveProperty("errorMessage")
    expect(onTool.mock.lastCall?.[0]).toMatchObject({ args: '{"organization":"Example Ltd"}', text: "Look up the organization",
      errorCode: "mcp_tool_timeout", errorMessage: "The tool service did not respond within 30 seconds." })
    expect(JSON.stringify(onTool.mock.calls)).not.toContain("legacy-only")
  })

  it.each(["models", "completion"])("a current %s 401 immediately expires only the Gateway session and retains HTTP status", async (mode) => {
    const fetcher = vi.fn(async () => denied(401))
    const result = mode === "models" ? discoverModels(provider, fetcher) : streamCompletion({ ...request(), fetchImpl: fetcher })
    await expect(result).rejects.toMatchObject({ kind: "http", status: 401 })
    expect(loadGatewaySession()).toBeNull()
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it.each(["models", "completion"])("a personal provider %s 401 leaves the Gateway account intact", async (mode) => {
    const row = { ...provider, id: "personal", sourceKind: "phone" as const, baseURL: "https://model.invalid/v1", apiKey: "personal-secret" }
    const fetcher = vi.fn(async () => denied(401))
    const result = mode === "models" ? discoverModels(row, fetcher) : streamCompletion({ ...request(row), fetchImpl: fetcher })
    await expect(result).rejects.toMatchObject({ kind: "http", status: 401 })
    expect(loadGatewaySession()?.token).toBe(session.token)
  })

  it("a late 401 cannot erase a newer login", async () => {
    let release!: (response: Response) => void
    const fetcher = vi.fn(() => new Promise<Response>((resolve) => { release = resolve }))
    const result = streamCompletion({ ...request(), fetchImpl: fetcher })
    const assertion = expect(result).rejects.toMatchObject({ kind: "abort" })
    saveGatewaySession({ ...session, token: "agm_" + "b".repeat(64) })
    release(denied(401))
    await assertion
    expect(loadGatewaySession()?.token).toBe("agm_" + "b".repeat(64))
  })

  it.each(["logout", "replacement"])("Web-off inference aborts its pending HTTP request on %s", async (cause) => {
    const stop = new AbortController()
    let modelSignal: AbortSignal | undefined
    const fetcher = vi.fn((_resource: RequestInfo | URL, init?: RequestInit) => new Promise<Response>((_resolve, reject) => {
      modelSignal = init?.signal ?? undefined
      modelSignal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")))
    }))
    const result = streamCompletion({ ...request(), signal: stop.signal, fetchImpl: fetcher }).catch((error: unknown) => error)
    try {
      if (cause === "logout") clearGatewaySession()
      else saveGatewaySession({ ...session, token: "agm_" + "b".repeat(64) })
      expect(modelSignal?.aborted).toBe(true)
      await expect(result).resolves.toMatchObject({ kind: "abort" })
    } finally { stop.abort("cleanup"); await result }
  })

  it("rejects a stale Gateway provider before disclosing its old token", async () => {
    saveGatewaySession({ ...session, token: "agm_" + "b".repeat(64) })
    const fetcher = vi.fn(async () => new Response(JSON.stringify({ choices: [{ message: { content: "ok" } }] })))
    await expect(streamCompletion({ ...request(), fetchImpl: fetcher })).rejects.toMatchObject({ message: "gateway_login_required" })
    expect(fetcher).not.toHaveBeenCalled()
  })

  it.each(["hosted tool failure", "invalid body"])("does not replay an admitted Gateway Responses request with %s", async (failure) => {
    const responses = { ...provider, api: "responses" as const }
    const hosted = failure === "hosted tool failure"
    const message = hosted ? "Hosted tool result not found" : "parse"
    const frame = { type: "response.failed", response: { status: "failed", error: { code: "server_error", message } } }
    const fetcher = vi.fn(async () => hosted
      ? new Response(`event: response.failed\ndata: ${JSON.stringify(frame)}\n\n`, { headers: { "Content-Type": "text/event-stream" } })
      : new Response("[invalid response body"))
    await expect(streamCompletion({ ...request(responses), fetchImpl: fetcher })).rejects.toMatchObject({ message })
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it.each([
    { web: "off", status: "incomplete", detail: "", partial: true, localCall: false },
    { web: "cloud", status: "incomplete", detail: "", partial: true, localCall: false },
    { web: "off", status: "failed", detail: "", partial: false, localCall: false },
    { web: "cloud", status: "incomplete", detail: "The hosted lookup failed.", partial: true, localCall: false },
    { web: "cloud", status: "incomplete", detail: "", partial: false, localCall: true },
  ] as const)("ends the current request on a $status Responses terminal with Web $web and local call $localCall", async ({ web, status, detail, partial, localCall }) => {
    saveWebExecution(web)
    const responses = { ...provider, api: "responses" as const }
    const options = request(responses)
    const text = "The inventory returned a partial result."
    const frames = [
      ...(partial ? [{ type: "response.output_text.delta", delta: text }] : []),
      ...(localCall ? [{
        type: "response.output_item.done", output_index: 0,
        item: { type: "function_call", name: "web_search", call_id: "call_fixture", arguments: '{"query":"fixture inventory"}' },
      }] : []),
      {
        type: `response.${status}`,
        response: { status, output: [], incomplete_details: null, error: detail ? { code: "server_error", message: detail } : null },
      },
    ]
    const fetcher = vi.fn(async (url: RequestInfo | URL, init?: RequestInit) => {
      expect(url).toBe(session.origin + "/v1/responses")
      const body = JSON.parse(String(init?.body))
      expect(Boolean(body.tools?.length)).toBe(web === "cloud")
      return new Response(frames.map(frame => `event: ${frame.type}\ndata: ${JSON.stringify(frame)}\n\n`).join(""), {
        headers: { "Content-Type": "text/event-stream" },
      })
    })
    const onTool = vi.fn()
    await expect(streamCompletion({ ...options, fetchImpl: fetcher, onTool })).rejects.toMatchObject({
      status, message: detail || `responses_${status}`,
    })
    if (partial) expect(options.onDelta).toHaveBeenLastCalledWith({ text, reasoning: "" })
    else expect(options.onDelta).not.toHaveBeenCalled()
    expect(onTool).not.toHaveBeenCalled()
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it("does not treat a personal provider's Responses terminal detail as a missing endpoint", async () => {
    const responses = { ...provider, sourceKind: "phone" as const, api: "responses" as const, baseURL: "https://model.invalid/v1", apiKey: "fixture" }
    const message = "The requested tool result was not found."
    const frame = { type: "response.failed", response: { status: "failed", error: { code: "server_error", message } } }
    const fetcher = vi.fn(async () => new Response(`data: ${JSON.stringify(frame)}\n\n`, {
      headers: { "Content-Type": "text/event-stream" },
    }))
    await expect(streamCompletion({ ...request(responses), fetchImpl: fetcher })).rejects.toMatchObject({ message })
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it("keeps the preset wire and delivers the answer after Gateway-owned tool execution", async () => {
    const responses = { ...provider, api: "responses" as const }
    const userTurn = { role: "user" as const, parts: [{ kind: "text" as const, text: "Count the published examples" }] }
    const answer = "The index contains 7 matching records."
    const frames = [
      { type: "response.created", response: { id: "resp_example", status: "in_progress" } },
      { type: "response.output_text.delta", delta: answer },
      { type: "response.completed", response: { id: "resp_example", status: "completed", output: [] } },
    ]
    const fetcher = vi.fn(async (url: RequestInfo | URL, init?: RequestInit) => {
      expect(url).toBe(session.origin + "/v1/responses")
      const body = JSON.parse(String(init?.body))
      expect(body).toMatchObject({ model: "model", input: [{ role: "user", content: [{ type: "input_text", text: userTurn.parts[0].text }] }] })
      expect(body).not.toHaveProperty("tools")
      return new Response(frames.map(frame => `event: ${frame.type}\ndata: ${JSON.stringify(frame)}\n\n`).join(""), {
        headers: { "Content-Type": "text/event-stream" },
      })
    })
    const onTool = vi.fn()
    const options = request(responses)
    await streamCompletion({ ...options, turns: [userTurn], fetchImpl: fetcher, onTool })
    expect(options.onDelta).toHaveBeenLastCalledWith({ text: answer, reasoning: "" })
    expect(onTool).not.toHaveBeenCalled()
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it.each(["models", "completion"])("a %s authentication refusal invalidates authority before an unbounded error body finishes", async (mode) => {
    let finish!: () => void
    let cancelled = false
    const body = new ReadableStream<Uint8Array>({ start(controller) { finish = () => controller.close() }, cancel() { cancelled = true } })
    const stop = new AbortController()
    const fetcher = vi.fn(async () => new Response(body, { status: 401 }))
    const result = (mode === "models" ? discoverModels(provider, fetcher) : streamCompletion({ ...request(), signal: stop.signal, fetchImpl: fetcher })).catch((error: unknown) => error)
    try {
      await Promise.resolve(); await Promise.resolve(); await Promise.resolve()
      expect(loadGatewaySession()).toBeNull()
      await expect(result).resolves.toMatchObject({ kind: "http", status: 401, message: "gateway_login_required" })
      expect(cancelled).toBe(true)
    } finally { stop.abort("cleanup"); if (!cancelled) finish(); await result }
  })

  it.each([
    [{ error: { param: "tools", code: "unsupported_parameter", message: "Unsupported parameter" } }, "cloud_tools_model_unsupported"],
    [{ error: { message: "This model does not support tool calling" } }, "cloud_tools_model_unsupported"],
    [{ error: { message: "tools contains an invalid schema" } }, "tools contains an invalid schema"],
  ])("only classifies explicit model tool capability errors and never retries without tools", async (body, message) => {
    saveWebExecution("auto")
    const personal = { ...provider, id: "personal", sourceKind: "phone" as const, baseURL: "https://model.invalid/v1", apiKey: "personal-secret" }
    const fetcher = vi.fn(async () => new Response(JSON.stringify(body), { status: 400 }))
    await expect(streamCompletion({ ...request(personal), fetchImpl: fetcher })).rejects.toMatchObject({ kind: "http", status: 400, message })
    expect(fetcher).toHaveBeenCalledTimes(1)
    expect(loadGatewaySession()?.token).toBe(session.token)
  })

  it.each([401, 403])("a native %s header releases the plugin before any error body and retains the HTTP refusal", async (status) => {
    const listeners: Partial<Record<"status" | "chunk", (event: { id?: string; status?: number; text?: string }) => void>> = {}
    const removed = vi.fn()
    let complete!: (result: { status: number; aborted: boolean }) => void
    const native: StreamBodyPlugin = {
      addListener: vi.fn<StreamBodyPlugin["addListener"]>(async (event, callback) => { listeners[event] = callback; return { remove: async () => { removed(event) } } }),
      open: vi.fn<StreamBodyPlugin["open"]>((options) => new Promise((resolve) => { complete = resolve; listeners.status?.({ id: options.id, status }) })),
      cancel: vi.fn(async () => { complete({ status, aborted: true }) }),
    }
    await expect(streamCompletion({ ...request(), nativeStream: native })).rejects.toMatchObject({ kind: "http", status, message: status === 401 ? "gateway_login_required" : "gateway_access_denied" })
    expect(native.cancel).toHaveBeenCalledTimes(1)
    expect(removed.mock.calls.map(([event]) => event).sort()).toEqual(["chunk", "status"])
    expect(loadGatewaySession()?.token ?? null).toBe(status === 401 ? null : session.token)
  })
})
