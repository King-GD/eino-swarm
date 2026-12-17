import { describe, expect, it } from "vitest"

import { highlightLanguageFromPath } from "./highlighter"

describe("highlightLanguageFromPath", () => {
  it("maps JSON variants, common source extensions, and named files", () => {
    expect(highlightLanguageFromPath("work/report.json")).toBe("json")
    expect(highlightLanguageFromPath("tsconfig.jsonc")).toBe("jsonc")
    expect(highlightLanguageFromPath("logs/events.jsonl")).toBe("jsonl")
    expect(highlightLanguageFromPath("logs/events.ndjson")).toBe("jsonl")
    expect(highlightLanguageFromPath("src/app.ts")).toBe("typescript")
    expect(highlightLanguageFromPath("src/app.tsx")).toBe("tsx")
    expect(highlightLanguageFromPath("src/app.mts")).toBe("typescript")
    expect(highlightLanguageFromPath("src/app.mjs")).toBe("javascript")
    expect(highlightLanguageFromPath("cmd\\app\\main.go")).toBe("go")
    expect(highlightLanguageFromPath("README.md")).toBe("markdown")
    expect(highlightLanguageFromPath("Dockerfile")).toBe("dockerfile")
    expect(highlightLanguageFromPath("Makefile")).toBe("bash")
    expect(highlightLanguageFromPath(".env")).toBe("bash")
    expect(highlightLanguageFromPath(".env.local")).toBe("bash")
  })

  it("leaves unknown extensions, plain text, and prototype keys unhighlighted", () => {
    expect(highlightLanguageFromPath("notes.txt")).toBeUndefined()
    expect(highlightLanguageFromPath("output.log")).toBeUndefined()
    expect(highlightLanguageFromPath("README")).toBeUndefined()
    expect(highlightLanguageFromPath(".hidden")).toBeUndefined()
    expect(highlightLanguageFromPath("file.ansi")).toBeUndefined()
    expect(highlightLanguageFromPath("file.constructor")).toBeUndefined()
    expect(highlightLanguageFromPath("toString")).toBeUndefined()
  })
})
