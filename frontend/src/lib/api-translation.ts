import { ApiError } from "./api-error"
import { readSSE } from "./api-event-stream"

export async function readTranslation(res: Response, preview?: (text: string) => void): Promise<{ text: string }> {
  if (!res.headers.get("Content-Type")?.startsWith("text/event-stream")) return res.json()
  let text = ""
  let result: string | undefined
  let failure: ApiError | undefined
  await readSSE(res, (kind, data) => {
    if (!data || typeof data !== "object") return
    if (kind === "error") {
      const code = "code" in data && typeof data.code === "string" ? data.code : undefined
      const status = "status" in data && typeof data.status === "number" ? data.status : 502
      failure = new ApiError("Translation failed", status, code, data as Record<string, unknown>)
      return false
    }
    if (!("text" in data) || typeof data.text !== "string") return
    if (kind === "delta") {
      text = "replace" in data && data.replace === true ? data.text : text + data.text
      preview?.(text)
    }
    if (kind === "done") {
      result = data.text
      return false
    }
  })
  if (failure) throw failure
  if (result === undefined) throw new ApiError("Incomplete translation", 502, "selection_translation_unavailable", {
    translation_failure: { reason: "connection" },
  })
  return { text: result }
}
