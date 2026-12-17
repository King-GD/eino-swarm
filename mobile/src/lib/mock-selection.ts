import type { RemoteRequest } from "./rpc"

export function mockSelectionTranslation(mode: RemoteRequest["translation_mode"]) {
  if (mode === "en") return "Offline translation."
  if (mode === "bilingual") return "Offline explanation.\n离线双语释义。"
  return "离线选区翻译。"
}
