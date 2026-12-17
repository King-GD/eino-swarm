import type { Locale } from "./i18n"

export type SelectionTranslationMode = "zh" | "en" | "bilingual"

const otherWriting = /\p{Script=Hiragana}|\p{Script=Katakana}|\p{Script=Hangul}|\p{Script=Cyrillic}|\p{Script=Arabic}|\p{Script=Hebrew}|\p{Script=Greek}/u

/** Use the highlighted text alone. Its neighbours and the PC's own locale
 *  can differ from what the reader selected on a paired phone. */
export function selectionTranslationMode(text: string, locale: Locale): SelectionTranslationMode | undefined {
  const value = text.normalize("NFKC").trim()
  if (!value || otherWriting.test(value)) return
  // Keep embedded names, commands and abbreviations in a Chinese sentence.
  if (/\p{Script=Han}/u.test(value)) return locale === "en" ? "en" : undefined
  if ((value.match(/[A-Za-z]/g)?.length ?? 0) < 2) return
  return locale === "en" ? "bilingual" : "zh"
}
