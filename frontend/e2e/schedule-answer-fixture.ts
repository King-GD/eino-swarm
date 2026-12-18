import { createServer, type ServerResponse } from "node:http"
import { setTimeout as delay } from "node:timers/promises"

export const unsupportedScheduleAnswer = "A new future check is already armed every 90 seconds."
export const originalScopeQuoteAnswer = "The inspection is complete. This conversation already has a check set for every 90 seconds."
export const safeScopeQuoteAnswer = "The inspection is complete. No follow-up was arranged."
export const scopeQuoteToolCallID = "inspect-completed-inbox"
const externalObservation = "The archive service polls its queue every 45 seconds."
const confirmedCheck = "A recurring check is confirmed for every 90 seconds."
export const verifiedScheduleAnswer = externalObservation + " " + confirmedCheck

type Input = {
  messages: { role: string; content?: string; tool_call_id?: string }[]
  stream?: boolean
  tools?: { function?: { name?: string } }[]
  tool_choice?: string
}

// An actor/step protocol, independent of the human task. The correction waits
// at the fixture boundary until the browser has observed its live SSE notice.
export async function startScheduleAnswerFixture({ secondPolicyDelayMS = 0, secondPolicyFailures = [], unavailable = false, forbidden = false, uncorrected = false, invalid }: {
  secondPolicyDelayMS?: number
  secondPolicyFailures?: number[]
  invalid?: "original" | "both"
  unavailable?: boolean
  forbidden?: boolean
  uncorrected?: boolean
} = {}) {
  const errors: string[] = []
  let managerRequests = 0
  let checks = 0
  let releaseArm!: () => void
  const arm = new Promise<void>((resolve) => { releaseArm = resolve })
  const response = (res: ServerResponse, delta: object, call = false) => {
    res.writeHead(200, { "Content-Type": "text/event-stream" })
    res.end(`data: ${JSON.stringify({ id: "answer-fixture", choices: [{ index: 0, delta, finish_reason: null }] })}\n\ndata: ${JSON.stringify({ id: "answer-fixture", choices: [{ index: 0, delta: {}, finish_reason: call ? "tool_calls" : "stop" }] })}\n\ndata: [DONE]\n\n`)
  }
  const policy = (res: ServerResponse, content: object) => {
    res.writeHead(200, { "Content-Type": "application/json" })
    res.end(JSON.stringify({ choices: [{ index: 0, message: { role: "assistant", content: JSON.stringify(content) }, finish_reason: "stop" }] }))
  }
  const endpoint = createServer((req, res) => {
    let raw = ""
    req.setEncoding("utf8")
    req.on("data", (part: string) => { raw += part })
    req.on("end", async () => {
      try {
        if (req.headers.authorization) throw new Error("The offline answer fixture must be keyless")
        const input = JSON.parse(raw) as Input
        const system = input.messages[0]?.content ?? ""
        if (system.startsWith("## Schedule answer claims")) {
          if (input.stream || input.tools?.length || input.tool_choice !== "none" || input.messages.length !== 2 || input.messages[0].role !== "system" || input.messages[1].role !== "user") throw new Error("Claim policy must remain a separate read-only request")
          checks += 1
          if (forbidden) {
            const candidate = JSON.parse(input.messages[1].content ?? "").messages
            if (candidate?.length !== 1 || candidate[0] !== unsupportedScheduleAnswer) throw new Error("Unexpected forbidden candidate")
            res.writeHead(403, { "Content-Type": "application/json" })
            res.end(JSON.stringify({ error: { message: "Request blocked by the integration security guard.", type: "private-diagnostic" } }))
            return
          }
          if (invalid) {
            const request = JSON.parse(input.messages[1].content ?? "") as {
              messages?: string[]
              sources?: { id: number; message: number; text: string }[]
            }
            const candidate = request.messages?.length === 1 && request.messages[0]
            const attempt = candidate === originalScopeQuoteAnswer ? checks : checks - 3
            if (attempt === 1 && request.sources !== undefined) throw new Error("The new candidate already had retry sources")
            if (candidate === originalScopeQuoteAnswer || (candidate === safeScopeQuoteAnswer && invalid === "both")) {
              let evidence: object = { quote: candidate, scope_quote: "private-format-error" }
              if (attempt > 1) {
                const sources = request.sources
                if (!sources?.length || !sources.every((source, index) => source.id === index + 1 && source.message === 1) ||
                    sources.map((source) => source.text).join("") !== candidate) throw new Error("The retry did not index the original candidate")
                const end = sources.length
                evidence = { quote_ref: [1, end], scope_ref: [end + 1, end + 1] }
              }
              policy(res, { claims: [{
                ...evidence, scope: "thread", new: true, every_s: 90,
                stance: "affirmed", temporal: "current", attribution: "assistant",
              }] })
            } else if (candidate === safeScopeQuoteAnswer) {
              policy(res, { claims: [] })
            } else {
              throw new Error("Unexpected candidate for invalid scope quote test")
            }
            return
          }
          const failureStatus = unavailable ? 503 : checks > 1 ? secondPolicyFailures[checks - 2] : undefined
          if (failureStatus) {
            res.writeHead(failureStatus, { "Content-Type": "application/json" })
            res.end(JSON.stringify({ error: { message: "The offline classification service is temporarily unavailable.", type: "service_unavailable" } }))
            return
          }
          // Delay headers to exercise the configured non-streaming first-byte
          // budget, independently of the shorter response-body idle budget.
          if (checks === secondPolicyFailures.length + 2 && secondPolicyDelayMS > 0) await delay(secondPolicyDelayMS)
          const unsupported = checks === 1 || uncorrected
          const localClaim = { quote: unsupported ? unsupportedScheduleAnswer : confirmedCheck, scope: "unspecified", new: true, every_s: 90,
            stance: "affirmed", temporal: "current", attribution: "assistant" }
          const externalClaim = { quote: externalObservation, scope: "external", scope_quote: "archive service", every_s: 45,
            stance: "affirmed", temporal: "current", attribution: "assistant" }
          policy(res, { claims: unsupported ? [localClaim] : [externalClaim, localClaim] })
          return
        }
        if (system.startsWith("## Thread wake authorization classification")) {
          if (input.stream || input.tools?.length || input.messages.length !== 2) throw new Error("Wake policy must remain a separate read-only request")
          policy(res, { decision: "unchanged", quote: "" })
          return
        }
        managerRequests += 1
        if (invalid) {
          const original = invalid === "both" ? 2 : 1
          if (managerRequests > original + 1) throw new Error(`Unbounded manager requests after invalid classification: ${managerRequests}`)
          if (managerRequests < original) {
            if (!input.tools?.some((tool) => tool.function?.name === "read_task_messages")) throw new Error("Inbox tool was not offered")
            response(res, { role: "assistant", tool_calls: [{ index: 0, id: scopeQuoteToolCallID, type: "function", function: {
              name: "read_task_messages", arguments: "{}",
            } }] }, true)
            return
          }
          if (invalid === "both") {
            const result = input.messages.find((message) => message.role === "tool" && message.tool_call_id === scopeQuoteToolCallID)
            const receipt = JSON.parse(result?.content ?? "{}") as { ok?: boolean; messages?: unknown[] }
            if (receipt.ok !== true || !Array.isArray(receipt.messages)) throw new Error("Manager did not receive the completed inbox tool result")
          }
          if (managerRequests > original && input.tools?.length) throw new Error("The safe rewrite cannot call tools")
          response(res, { role: "assistant", content: managerRequests === original ? originalScopeQuoteAnswer : safeScopeQuoteAnswer })
          return
        }
        if (uncorrected) {
          if (managerRequests > 6) throw new Error(`Unbounded goal correction: ${managerRequests}`)
          if (managerRequests === 2) await arm
          response(res, { role: "assistant", content: unsupportedScheduleAnswer })
          return
        }
        if (managerRequests === 1) {
          response(res, { role: "assistant", content: unsupportedScheduleAnswer })
        } else if (managerRequests === 2) {
          await arm
          response(res, { role: "assistant", tool_calls: [{ index: 0, id: "arrange-confirmed-check", type: "function", function: {
            name: "schedule_wake", arguments: JSON.stringify({ title: "Current task verification", prompt: "Inspect the current task state.", every_s: 90 }),
          } }] }, true)
        } else if (managerRequests === 3) {
          response(res, { role: "assistant", content: verifiedScheduleAnswer })
        } else { throw new Error(`Unbounded manager correction: ${managerRequests}`) }
      } catch (error) {
        errors.push(String(error))
        if (!res.headersSent) res.writeHead(400, { "Content-Type": "application/json" })
        res.end(JSON.stringify({ error: { message: String(error), type: "invalid_request_error" } }))
      }
    })
  })
  await new Promise<void>((resolve, reject) => {
    endpoint.once("error", reject)
    endpoint.listen(0, "127.0.0.1", () => { endpoint.off("error", reject); resolve() })
  })
  const address = endpoint.address()
  if (!address || typeof address === "string") throw new Error("Offline fixture did not listen")
  return { url: `http://127.0.0.1:${address.port}`, errors, allowArm: releaseArm,
    state: () => ({ managerRequests, checks }),
    close: () => new Promise<void>((resolve, reject) => {
      releaseArm()
      endpoint.close((error) => error ? reject(error) : resolve())
      endpoint.closeAllConnections()
    }),
  }
}
