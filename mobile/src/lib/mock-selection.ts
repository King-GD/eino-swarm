import type { RPCOptions } from "./client"
import { OpTranslationDelta, PROTOCOL_V, type RemoteRequest } from "./rpc"

export async function mockSelectionTranslation(req: RemoteRequest, options?: RPCOptions) {
  const mode = req.translation_mode
  const translation = mode === "en" ? "Offline translation."
    : mode === "bilingual" ? "离线双语释义。\n\nEnglish: Offline explanation." : "离线选区翻译。"
  if (req.translation_stream && options?.onTranslationDelta) {
    for (const text of translation.split(/(?=\n\nEnglish:)/)) {
      options.onTranslationDelta({ v: PROTOCOL_V, id: req.id, op: OpTranslationDelta, ok: true,
        thread_id: req.thread_id, translation_mode: mode, translation_delta: { text } })
      if (mode === "bilingual" && !text.includes("English:") && new URLSearchParams(location.search).has("holdTranslation")) {
        await new Promise<void>(resolve => window.addEventListener("resume-translation", () => resolve(), { once: true }))
      }
    }
  }
  return translation
}
