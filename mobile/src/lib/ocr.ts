import { ocrLabel, type OCRPage } from "../../../frontend/src/lib/ocr"
import { OpOCRText } from "./rpc"
import { getLocale } from "./i18n"
import type { RemoteLink } from "./link"

export function phoneOCRLabel(code?: string) {
  return ocrLabel(getLocale(), code)
}

export async function readOCRPage(link: RemoteLink, threadId: string, turnId: string, page: OCRPage) {
  let text = "", offset = 0
  for (;;) {
    const response = await link.rpc({ op: OpOCRText, thread_id: threadId, expected_turn_id: turnId, from_event_seq: page.seq, offset })
    const chunk = response.ocr_text
    if (!response.ok || !chunk || !chunk.text || offset + Array.from(chunk.text).length !== chunk.next) throw new Error("ocr_failed")
    text += chunk.text
    if (!chunk.more) return text
    offset = chunk.next
  }
}
