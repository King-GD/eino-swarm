import { describe, expect, it } from "vitest"

import { selectionTranslationMode } from "./selection-language"

describe("selectionTranslationMode", () => {
  it("explains English in both languages in English UI and translates it in Chinese UI", () => {
    for (const text of ["Keep the service running while the check finishes.", "OK", "it's done", "Ready。", "Ｈｉ", "take off"]) {
      expect(selectionTranslationMode(text, "en"), text).toBe("bilingual")
      expect(selectionTranslationMode(text, "zh"), text).toBe("zh")
    }
  })

  it("offers English translations of Chinese, including mixed text and one Han character", () => {
    for (const text of ["行", "  這是中文  ", "check 这个", "请保留 PDF 和 /tmp/data。", "𠀀"]) {
      expect(selectionTranslationMode(text, "en"), text).toBe("en")
      expect(selectionTranslationMode(text, "zh"), text).toBeUndefined()
    }
  })

  it("hides translation for empty, numeric, isolated letter and unrelated script selections", () => {
    for (const text of ["", "   ", "I", "a1", "12345", "。", "🌍", "Привет", "Καλημέρα", "中文かな", "한글 ABC", "مرحبا hi", "語カナ"]) {
      expect(selectionTranslationMode(text, "en"), text).toBeUndefined()
      expect(selectionTranslationMode(text, "zh"), text).toBeUndefined()
    }
  })
})
