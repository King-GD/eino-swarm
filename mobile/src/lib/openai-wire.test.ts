import { describe, expect, it } from "vitest"

import {
  absorbChunk,
  catalogModels,
  chatRequestBody,
  completionURL,
  decodeCompletionData,
  errorText,
  httpBaseURL,
  ModelCallError,
  modelsURL,
  normalizeApiStyle,
  normalizeReasoning,
  peelThought,
  redact,
  replyFromJSON,
  responsesRequestBody,
  takeSSE,
  type WireTurn,
} from "./openai-wire"

const pieceFromData = (...args: Parameters<typeof decodeCompletionData>) => decodeCompletionData(...args).piece

const turns: WireTurn[] = [
  { role: "user", parts: [{ kind: "text", text: "hello" }] },
  { role: "assistant", parts: [{ kind: "text", text: "hi" }] },
]

describe("openai wire", () => {
  it("keeps only http(s) base URLs", () => {
    expect(httpBaseURL("  https://endpoint.invalid/v1/ ")).toBe("https://endpoint.invalid/v1")
    expect(httpBaseURL("http://endpoint.invalid/v1")).toBe("http://endpoint.invalid/v1")
    expect(httpBaseURL("javascript:alert(1)")).toBeNull()
    expect(httpBaseURL("file:///tmp/x")).toBeNull()
    expect(httpBaseURL("not a url")).toBeNull()
    expect(httpBaseURL("")).toBeNull()
  })

  it("appends the resource the style asks for", () => {
    expect(modelsURL("https://endpoint.invalid/v1/")).toBe("https://endpoint.invalid/v1/models")
    expect(completionURL("https://endpoint.invalid/v1", "chat")).toBe(
      "https://endpoint.invalid/v1/chat/completions",
    )
    expect(completionURL("https://endpoint.invalid/v1", "responses")).toBe(
      "https://endpoint.invalid/v1/responses",
    )
    expect(normalizeApiStyle("responses")).toBe("responses")
    expect(normalizeApiStyle("nope")).toBe("chat")
  })

  it("omits thinking unless it is a known level, and adds no system turn", () => {
    expect(normalizeReasoning(" HIGH ")).toBe("high")
    expect(normalizeReasoning("max")).toBe("")
    const plain = chatRequestBody("m", turns, "")
    expect(plain).not.toHaveProperty("reasoning_effort")
    expect(plain.messages).toEqual([
      { role: "user", content: "hello" },
      { role: "assistant", content: "hi" },
    ])
    expect(JSON.stringify(plain)).not.toContain("system")
    const effort = chatRequestBody("m", turns, "low")
    expect(effort.reasoning_effort).toBe("low")
  })

  it("sends an image as image_url and a file as file_data", () => {
    const body = chatRequestBody(
      "m",
      [
        {
          role: "user",
          parts: [
            { kind: "text", text: "see" },
            { kind: "image", mediaType: "image/png", dataUrl: "data:image/png;base64,aa" },
            {
              kind: "file",
              name: "a.bin",
              mediaType: "application/octet-stream",
              dataUrl: "data:application/octet-stream;base64,bb",
            },
          ],
        },
      ],
      "",
    )
    const messages = body.messages as { content: { type: string }[] }[]
    expect(messages[0].content.map((part) => part.type)).toEqual(["text", "image_url", "file"])
  })

  it.each([
    ["https://api.z.ai/api/paas/v4", { thinking: { type: "disabled" } }],
    ["https://open.bigmodel.cn/api/paas/v4", { thinking: { type: "disabled" } }],
    ["https://openrouter.ai/api/v1", { reasoning: { enabled: false } }],
    ["https://dashscope-intl.aliyuncs.com/compatible-mode/v1", { enable_thinking: false }],
    ["https://gateway.invalid/v1", { reasoning_effort: "none" }],
  ])("sends one explicit off field at %s", (url, field) => {
    expect(chatRequestBody("m", turns, " NONE ", url)).toEqual({
      model: "m", stream: true, messages: chatRequestBody("m", turns, "").messages, ...field,
    })
    expect(responsesRequestBody("m", turns, "none").reasoning).toEqual({ effort: "none" })
  })

  it("rejects reported reasoning tokens in a streamed or JSON reply only when thinking was off", () => {
    const usage = { output_tokens_details: { reasoning_tokens: 1 } }
    const frame = JSON.stringify({ type: "response.completed", response: { usage } })
    expect(() => pieceFromData(frame, true)).toThrow("thinking_off_ignored")
    expect(() => replyFromJSON({ usage }, true)).toThrow("thinking_off_ignored")
    expect(pieceFromData(frame)).toBeNull()
    expect(pieceFromData(JSON.stringify({ usage: { output_tokens_details: { reasoning_tokens: 0 } } }), true)).toBeNull()
  })

  it("puts a plain assistant reply back into Responses as a string", () => {
    const body = responsesRequestBody(
      "m",
      [
        ...turns,
        {
          role: "user",
          parts: [{ kind: "image", mediaType: "image/png", dataUrl: "data:image/png;base64,aa" }],
        },
      ],
      "medium",
    )
    expect(body.reasoning).toEqual({ effort: "medium", summary: "auto" })
    expect(body.input).toEqual([
      { role: "user", content: [{ type: "input_text", text: "hello" }] },
      { role: "assistant", content: "hi" },
      { role: "user", content: [{ type: "input_image", image_url: "data:image/png;base64,aa" }] },
    ])
    expect(responsesRequestBody("m", turns, "")).not.toHaveProperty("reasoning")
    expect(responsesRequestBody("m", turns, "high", { summary: false }).reasoning).toEqual({
      effort: "high",
    })
  })

  it("retains text order and legacy rich assistant parts as Responses input", () => {
    const image = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAIAAAA2iEnWAAAAEklEQVR4nGP4bySgcOYDAwoFAF/KCVhRsx0PAAAAAElFTkSuQmCC"
    const file = "data:text/plain;base64,YQ=="
    expect(responsesRequestBody("m", [
      { role: "assistant", parts: [
        { kind: "text", text: "line one\n " },
        { kind: "text", text: "" },
        { kind: "text", text: "line two" },
      ] },
      { role: "assistant", parts: [
        { kind: "text", text: "before" },
        { kind: "image", mediaType: "image/png", dataUrl: image },
        { kind: "text", text: "after" },
        { kind: "file", mediaType: "text/plain", dataUrl: file, name: "a.txt" },
      ] },
      { role: "assistant", parts: [] },
    ], "").input).toEqual([
      { role: "assistant", content: "line one\n \n\nline two" },
      { role: "assistant", content: [
        { type: "input_text", text: "before" },
        { type: "input_image", image_url: image },
        { type: "input_text", text: "after" },
        { type: "input_file", filename: "a.txt", file_data: file },
      ] },
      { role: "assistant", content: "" },
    ])
  })

  it("keeps a duplicate model selectable without trusting its ambiguous efforts", () => {
    expect(
      catalogModels({
        data: [
          { id: "one", reasoning_efforts: ["none"] }, { id: "one", reasoning_efforts: ["low"] },
          { id: "  " }, { id: "two", reasoning_efforts: [] }, { nope: true },
        ],
      }),
    ).toEqual([{ id: "one", reasoningEfforts: undefined }, { id: "two", reasoningEfforts: [] }])
    expect(catalogModels({})).toEqual([])
  })

  it("appends chat deltas and stops on DONE", () => {
    const taken = takeSSE(
      'data: {"choices":[{"delta":{"content":"ab","reasoning_content":"th"}}]}\n\n' +
        "data: [DONE]\n\n" +
        "data: tr",
    )
    expect(taken.events).toHaveLength(2)
    expect(pieceFromData(taken.events[0].data)).toEqual({ text: "ab", reasoning: "th" })
    expect(pieceFromData(taken.events[1].data)).toBe("done")
    expect(taken.rest).toBe("data: tr")
  })

  it("replaces a resent buffer and still appends a short token", () => {
    const sentence = "abcdefghijkl"
    expect(absorbChunk(sentence, sentence)).toBe(sentence)
    expect(absorbChunk(sentence, sentence + "m")).toBe(sentence + "m")
    expect(absorbChunk("ab", "ab")).toBe("abab")
    expect(absorbChunk("", "ab")).toBe("ab")
  })

  it("reads a content array and a completed response envelope", () => {
    expect(
      pieceFromData('{"choices":[{"delta":{"content":[{"type":"text","text":"ab"}]}}]}'),
    ).toEqual({ text: "ab", reasoning: "" })
    expect(
      replyFromJSON({
        type: "response.completed",
        response: {
          output: [{ type: "message", content: [{ type: "output_text", text: "pong" }] }],
        },
      }),
    ).toEqual({ text: "pong", reasoning: "" })
    expect(replyFromJSON({ type: "response.output_text.done", text: "yo" })).toEqual({
      text: "yo",
      reasoning: "",
    })
  })

  it("reads a thought part, a reasoning detail, and a wrapped thought", () => {
    expect(
      pieceFromData(
        '{"choices":[{"delta":{"content":[{"type":"reasoning_text","text":"th"},{"type":"text","text":"pong"}]}}]}',
      ),
    ).toEqual({ text: "pong", reasoning: "th" })
    expect(
      pieceFromData('{"choices":[{"delta":{"reasoning_details":[{"text":"th"}]}}]}'),
    ).toEqual({ text: "", reasoning: "th" })
    expect(peelThought("<think>th</think>pong")).toEqual({ text: "pong", reasoning: "th" })
    expect(peelThought("<thinking>th</thinking>pong")).toEqual({ text: "pong", reasoning: "th" })
    expect(peelThought("<think>th")).toEqual({ text: "", reasoning: "th" })
    expect(peelThought("a<thi")).toEqual({ text: "a", reasoning: "" })
    expect(peelThought("a<thi", true)).toEqual({ text: "a<thi", reasoning: "" })
    expect(peelThought("see <b>x</b>")).toEqual({ text: "see <b>x</b>", reasoning: "" })
  })

  it("reads responses deltas and skips the completed snapshot", () => {
    expect(
      pieceFromData('{"type":"response.output_text.delta","delta":"yo"}'),
    ).toEqual({ text: "yo", reasoning: "" })
    expect(
      pieceFromData('{"type":"response.reasoning_summary_text.delta","delta":"because"}'),
    ).toEqual({ text: "", reasoning: "because" })
    expect(pieceFromData('{"type":"response.output_text.done","text":"yo"}')).toBeNull()
  })

  it("reads a finished JSON body from either wire", () => {
    expect(
      replyFromJSON({ choices: [{ message: { content: "pong", reasoning_content: "think" } }] }),
    ).toEqual({ text: "pong", reasoning: "think" })
    expect(
      replyFromJSON({
        output: [
          { type: "reasoning", summary: [{ text: "think" }] },
          { type: "message", content: [{ type: "output_text", text: "pong" }] },
        ],
      }),
    ).toEqual({ text: "pong", reasoning: "think" })
  })

  it("surfaces an error payload and strips a key", () => {
    expect(() => pieceFromData('{"error":{"message":"nope secret"}}')).toThrow(ModelCallError)
    expect(errorText('{"error":{"message":"nope"}}', 400)).toBe("nope")
    expect(errorText("plain failure", 500)).toBe("plain failure")
    expect(redact("bearer secret-value refused", "secret-value")).toBe("bearer ••• refused")
    expect(redact("bearer secret-value refused", "")).toBe("bearer secret-value refused")
  })

  it("normalizes only confirmed filtered Responses terminals", () => {
    const error = { code: "server_error", message: "the model response was stopped by content filtering" }
    const details = { reason: "content_filter" }
    for (const frame of [
      { type: "error", ...error },
      { type: "response.failed", response: { error } },
      { type: "response.incomplete", response: { incomplete_details: details } },
    ]) expect(() => pieceFromData(JSON.stringify(frame), false)).toThrow("model_request_blocked")
    expect(() => replyFromJSON({ object: "response", status: "incomplete", incomplete_details: details })).toThrow("model_request_blocked")
    expect(() => pieceFromData(JSON.stringify({ type: "error", ...error, code: "other" }), false)).toThrow(error.message)
  })

  it("rejects a named incomplete event and a failed Responses snapshot", () => {
    const body = { response: { status: "incomplete", incomplete_details: { reason: "unspecified" } } }
    expect(() => pieceFromData(JSON.stringify(body), false, "response.incomplete")).toThrow("responses_incomplete")
    expect(() => replyFromJSON({ object: "response", status: "failed", output: [] })).toThrow("responses_failed")
  })
})
