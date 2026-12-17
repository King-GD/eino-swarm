import { describe, expect, it } from "vitest"

import { cloudToolArguments, gatewayToolPublicInput, gatewayToolQuery } from "./cloud-tool-arguments"

describe("gatewayToolQuery", () => {
  it("interpolates the configured template and collapses embedded whitespace", () => {
    const display = {
      title: { zh: "核对备案信息", en: "Check ICP filing information" },
      parameter: "value",
      detail: { zh: "查询 {value} 的 ICP 备案", en: "Query ICP filing information for {value}" },
    }
    expect(gatewayToolQuery('{"value":"  example.com\\nline two  "}', display, "en"))
      .toBe("Query ICP filing information for example.com line two")
    expect(gatewayToolQuery('{"value":["a.example","b.example"]}', display, "zh"))
      .toBe("查询 a.example, b.example 的 ICP 备案")
  })

  it("falls back to the raw parameter value when no detail template is defined", () => {
    const display = {
      title: { zh: "核对参数", en: "Check parameter" },
      parameter: "target",
    }
    expect(gatewayToolQuery('{"target":"service-a"}', display, "en")).toBe("service-a")
    expect(gatewayToolQuery('{"target":0.75}', display, "zh")).toBe("0.75")
  })

  it("returns undefined when the configured parameter is missing or unsafe", () => {
    const display = {
      title: { zh: "核对参数", en: "Check parameter" },
      parameter: "id",
    }
    expect(gatewayToolQuery('{"other":"value"}', display, "en")).toBeUndefined()
    expect(gatewayToolQuery('{"id":"   "}', display, "en")).toBeUndefined()
    expect(gatewayToolQuery('{"id":9007199254740993}', display, "en")).toBeUndefined()
    expect(gatewayToolQuery('{"id":"1"}', { title: display.title }, "en")).toBeUndefined()
  })
})

describe("gatewayToolPublicInput", () => {
  it("shows progress without its key and folds lines longer than 120 characters", () => {
    const message = "进".repeat(120)
    expect(gatewayToolPublicInput('{"progress_message":"Checking"}')).toEqual({ inline: "Checking" })
    expect(gatewayToolPublicInput(JSON.stringify({ progress_message: message }))).toEqual({ inline: message })
    const query = "a".repeat(113)
    expect(gatewayToolPublicInput(JSON.stringify({ query }))).toEqual({ inline: `query: ${query}` })
    for (const args of [
      { progress_message: `${message}!` },
      { query: `${query}!` },
      { progress_message: "first\nsecond" },
      { progress_message: "Checking", limit: 3 },
    ]) {
      const raw = JSON.stringify(args)
      expect(gatewayToolPublicInput(raw)).toEqual({ expanded: raw })
    }
  })

  it("inlines a single short scalar and expands multiline or multi-key payloads", () => {
    expect(gatewayToolPublicInput('{"company":"Sample Co"}')).toEqual({ inline: "company: Sample Co" })
    expect(gatewayToolPublicInput('{"company":"Sample Co","limit":10}')).toEqual({
      expanded: '{"company":"Sample Co","limit":10}',
    })
    expect(gatewayToolPublicInput('{"id":9007199254740993}')).toEqual({
      expanded: '{"id":9007199254740993}',
    })
  })
})

describe("cloudToolArguments", () => {
  it("summarizes up to two safe public values, preferring strings", () => {
    expect(cloudToolArguments('{"limit":10,"query":"host:example.com","active":true}'))
      .toBe("query: host:example.com · limit: 10")
  })
})
