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

  const responses = { ...provider, api: "responses" as const }
  const frame = (type: string, data: object) => `event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`
  const partial = frame("response.output_text.delta", { delta: "Partial reply" })
  const terminal = frame("response.completed", { response: { id: "reply", status: "completed", output: [] } })

  it.each(["", "data: [DONE]\n\n", terminal.trimEnd(), frame("response.completed", { response: { status: "in_progress" } })])(
    "requires the Gateway Responses terminal before accepting a partial reply followed by %j",
    async (suffix) => {
      const options = request(responses)
      const fetchImpl = vi.fn(async () => new Response(partial + suffix, { headers: { "Content-Type": "text/event-stream" } }))
      await expect(streamCompletion({ ...options, fetchImpl })).rejects.toMatchObject({ message: "responses_incomplete" })
      expect(options.onDelta).toHaveBeenLastCalledWith({ text: "Partial reply", reasoning: "" })
      expect(fetchImpl).toHaveBeenCalledTimes(1)
    },
  )

  it.each(["\n", "\r\n", "\r"])("releases the Gateway fetch reader after a complete terminal with %j line endings", async (lineBreak) => {
    const cancel = vi.fn()
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        const wire = (partial + terminal).replaceAll("\n", lineBreak)
        // Split every frame and CRLF pair to exercise transport boundaries.
        const encoder = new TextEncoder()
        for (const char of wire) controller.enqueue(encoder.encode(char))
      },
      cancel,
    })
    const options = request({ ...responses, timeoutSeconds: 0.1 })
    const fetchImpl = vi.fn(async () => new Response(body, { headers: { "Content-Type": "text/event-stream" } }))
    await streamCompletion({ ...options, fetchImpl })
    expect(options.onDelta).toHaveBeenLastCalledWith({ text: "Partial reply", reasoning: "" })
    expect(fetchImpl).toHaveBeenCalledTimes(1)
    expect(cancel).toHaveBeenCalledTimes(1)
  })

  it("completes a Gateway Responses turn and releases the native request before it closes", async () => {
    const listeners: Partial<Record<"status" | "chunk", (event: { id?: string; status?: number; text?: string }) => void>> = {}
    const remove = vi.fn(async () => {})
    let finish!: (result: { status: number; aborted: boolean }) => void
    const nativeStream: StreamBodyPlugin = {
      addListener: async (event, callback) => { listeners[event] = callback; return { remove } },
      open: vi.fn<StreamBodyPlugin["open"]>(({ id }) => new Promise((resolve) => {
        finish = resolve
        listeners.status?.({ id, status: 200 })
        listeners.chunk?.({ id, text: partial + terminal })
      })),
      cancel: vi.fn(async () => { finish({ status: 200, aborted: true }) }),
    }
    const options = request({ ...responses, timeoutSeconds: 0.1 })
    await streamCompletion({ ...options, nativeStream })
    expect(options.onDelta).toHaveBeenLastCalledWith({ text: "Partial reply", reasoning: "" })
    expect(nativeStream.open).toHaveBeenCalledTimes(1)
    expect(nativeStream.cancel).toHaveBeenCalledTimes(1)
    expect(remove).toHaveBeenCalledTimes(2)
  })

  it.each(["completed", "in_progress"])("requires completion evidence on a standalone Gateway Responses JSON body (%s)", async (status) => {
    const options = request(responses)
    const fetchImpl = vi.fn(async () => Response.json({
      id: "reply", object: "response", status,
      output: [{ type: "message", content: [{ type: "output_text", text: "Snapshot reply" }] }],
    }))
    const completion = streamCompletion({ ...options, fetchImpl })
    if (status === "completed") await completion
    else await expect(completion).rejects.toMatchObject({ message: "responses_incomplete" })
    expect(options.onDelta).toHaveBeenLastCalledWith({ text: "Snapshot reply", reasoning: "" })
    expect(fetchImpl).toHaveBeenCalledTimes(1)
  })

  it.each([
    ["", "Answer", "Answer"],
    ["An", "Answer", "Answer"],
    ["OK", "OK", "OK"],
    ["Visible prefix", "Conflicting snapshot", "Visible prefix"],
  ])("fills an answer from the Gateway completion snapshot after streaming %j", async (delta, snapshot, want) => {
    const options = request(responses)
    const activity = frame("response.reasoning_text.delta", { delta: "Plan" })
    const answer = delta ? frame("response.output_text.delta", { delta }) : ""
    const completed = frame("response.completed", { response: { id: "reply", status: "completed", output: [
      { type: "reasoning", summary: [{ type: "summary_text", text: "Plan" }] },
      { type: "message", content: [{ type: "output_text", text: snapshot }] },
    ] } })
    const fetchImpl = vi.fn(async () => new Response(activity + answer + completed))
    await streamCompletion({ ...options, fetchImpl })
    expect(options.onDelta).toHaveBeenLastCalledWith({ text: want, reasoning: "Plan" })
    expect(fetchImpl).toHaveBeenCalledTimes(1)
  })

  it("keeps the Gateway Responses turn on its original route when the connection drops before headers", async () => {
    const fetchImpl = vi.fn(async (url: RequestInfo | URL) => {
      if (String(url).endsWith("/responses")) throw new TypeError("connection closed after sending the request")
      return denied(500)
    })
    await expect(streamCompletion({ ...request(responses), fetchImpl })).rejects.toMatchObject({ message: "network" })
    expect(fetchImpl.mock.calls.map(([url]) => url)).toEqual([session.origin + "/v1/responses"])
  })

  it.each([404, 405, 501, 429, 500])("uses the HTTP status before falling back from a Gateway Responses refusal (%s)", async (status) => {
    const fetchImpl = vi.fn(async (url: RequestInfo | URL) => String(url).endsWith("/responses")
      ? new Response(JSON.stringify({ error: { message: "A dependency was not found" } }), { status })
      : new Response('data: {"choices":[{"delta":{"content":"Compatible reply"}}]}\n\ndata: [DONE]\n\n'))
    const options = request(responses)
    const result = streamCompletion({ ...options, fetchImpl })
    if (status === 429 || status === 500) {
      await expect(result).rejects.toMatchObject({ status, message: "A dependency was not found" })
      expect(fetchImpl).toHaveBeenCalledTimes(1)
    } else {
      await result
      expect(fetchImpl.mock.calls.map(([url]) => url)).toEqual([session.origin + "/v1/responses", session.origin + "/v1/chat/completions"])
      expect(options.onDelta).toHaveBeenLastCalledWith({ text: "Compatible reply", reasoning: "" })
    }
  })

  it.each([400, 422, 500])("renegotiates a rejected reasoning summary only on a Gateway request validation response (%s)", async (status) => {
    const requests: unknown[] = []
    const fetchImpl = vi.fn(async (_url: RequestInfo | URL, init?: RequestInit) => {
      requests.push(JSON.parse(String(init?.body)).reasoning)
      if (requests.length === 1) return Response.json({ error: { message: "reasoning summary has no Chat Completions equivalent" } }, { status })
      return new Response(partial + terminal)
    })
    const options = request(responses)
    const completion = streamCompletion({ ...options, reasoning: "low", fetchImpl })
    const initial = { effort: "low", summary: "auto" }
    if (status === 500) {
      await expect(completion).rejects.toMatchObject({ status })
      expect(requests).toEqual([initial])
    } else {
      await completion
      expect(requests).toEqual([initial, { effort: "low" }])
    }
  })

  it("preserves Stop intent when an unfinished Gateway body closes during cancellation", async () => {
    const stop = new AbortController()
    const cancel = vi.fn()
    const body = new ReadableStream<Uint8Array>({
      start(controller) { controller.enqueue(new TextEncoder().encode(partial + terminal)) },
      cancel,
    })
    const fetchImpl = vi.fn(async () => new Response(body))
    const onDelta = vi.fn(() => stop.abort("stop"))
    await expect(streamCompletion({ ...request(responses), signal: stop.signal, fetchImpl, onDelta })).rejects.toMatchObject({ kind: "abort" })
    expect(onDelta).toHaveBeenLastCalledWith({ text: "Partial reply", reasoning: "" })
    expect(cancel).toHaveBeenCalledTimes(1)
    expect(fetchImpl).toHaveBeenCalledTimes(1)
  })

  it.each(["answer callback", "reasoning paint"])("keeps a decoded Gateway terminal when Stop follows its %s", async (stage) => {
    const stop = new AbortController()
    const output = [
      ...(stage === "reasoning paint" ? [{ type: "reasoning", summary: [{ type: "summary_text", text: "Plan" }] }] : []),
      { type: "message", content: [{ type: "output_text", text: "Finished reply" }] },
    ]
    const snapshot = frame("response.completed", { response: { id: "reply", status: "completed", output } })
    const cancel = vi.fn()
    const body = new ReadableStream<Uint8Array>({
      start(controller) { controller.enqueue(new TextEncoder().encode(snapshot)) },
      cancel,
    })
    const fetchImpl = vi.fn(async () => new Response(body))
    const onDelta = vi.fn(({ text }: { text: string }) => {
      if (stage === "answer callback") stop.abort("stop")
      else if (!text) queueMicrotask(() => stop.abort("stop"))
    })
    await streamCompletion({ ...request(responses), signal: stop.signal, fetchImpl, onDelta })
    expect(stop.signal.aborted).toBe(true)
    expect(onDelta).toHaveBeenLastCalledWith({ text: "Finished reply", reasoning: stage === "reasoning paint" ? "Plan" : "" })
    expect(cancel).toHaveBeenCalledTimes(1)
    expect(fetchImpl).toHaveBeenCalledTimes(1)
  })

  it("does not admit another tool or model request when Stop follows a completed intermediate round", async () => {
    saveWebExecution("cloud")
    const stop = new AbortController()
    const snapshot = frame("response.completed", {
      response: { id: "plan", status: "completed", output: [
        { type: "message", content: [{ type: "output_text", text: "Checking the available records" }] },
        { type: "function_call", call_id: "lookup", name: "web_search", arguments: '{"query":"fixture records"}' },
      ] },
    })
    const fetchImpl = vi.fn(async () => new Response(snapshot))
    const onDelta = vi.fn(() => stop.abort("stop"))
    const onTool = vi.fn()
    await expect(streamCompletion({ ...request(responses), signal: stop.signal, fetchImpl, onDelta, onTool })).rejects.toMatchObject({ kind: "abort" })
    expect(onDelta).toHaveBeenCalledTimes(1)
    expect(onTool).not.toHaveBeenCalled()
    expect(fetchImpl).toHaveBeenCalledTimes(1)
  })

  it.each([false, true])("does not paint the decoded Gateway answer after its account is revoked (prior Stop: %s)", async (priorStop) => {
    const stop = new AbortController()
    const snapshot = frame("response.completed", { response: { id: "reply", status: "completed", output: [
      { type: "reasoning", summary: [{ type: "summary_text", text: "Plan" }] },
      { type: "message", content: [{ type: "output_text", text: "Finished reply" }] },
    ] } })
    const fetchImpl = vi.fn(async () => new Response(snapshot))
    const onDelta = vi.fn(() => {
      if (priorStop) stop.abort("stop")
      clearGatewaySession()
    })
    await expect(streamCompletion({ ...request(responses), signal: stop.signal, fetchImpl, onDelta })).rejects.toMatchObject({ kind: "abort" })
    expect(onDelta.mock.calls).toEqual([[{ text: "", reasoning: "Plan" }]])
    expect(fetchImpl).toHaveBeenCalledTimes(1)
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
