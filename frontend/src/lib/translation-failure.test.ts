import { describe, expect, it } from "vitest"
import { t } from "./i18n"
import { translationFailureMessage } from "./translation-failure"

describe("selection translation diagnostics", () => {
  const render = (detail?: unknown, code = "selection_translation_unavailable") =>
    translationFailureMessage((key, vars) => t("en", key, vars), code, detail)
  it.each([
    ["first_byte", "first-byte"], ["idle", "stopped sending"], ["deadline", "limit"],
  ])("uses the actual %s budget", (reason, label) => {
    expect(render({ reason, seconds: 21 })).toContain(label)
    expect(render({ reason, seconds: 21 })).toContain("21s")
  })
  it.each([401, 403, 429, 503])("shows only the verified provider status %i", status => {
    const result = render({ reason: "http", http_status: status, message: "private" })
    expect(result).toContain("HTTP " + status)
    expect(result).not.toContain("private")
    expect(result).not.toContain("content filter")
  })
  it("keeps untrusted strings out and supports legacy errors", () => {
    for (const detail of [{ reason: "private" }, { reason: "http", http_status: "private" }, { reason: "idle", seconds: "private" }]) {
      expect(render(detail)).not.toContain("private")
    }
    expect(render(undefined, "selection_translation_timeout")).toContain("timed out")
    expect(render({ reason: "blocked" })).toContain("content filter")
    expect(render({ reason: "format" })).toContain("Chinese translation")
    expect(render({ reason: "model" })).toContain("model settings")
    expect(render(undefined, "login_required")).toContain("Sign in")
  })
})
