import { isModelRequestBlocked, MODEL_REQUEST_BLOCKED } from "../../../frontend/src/lib/model-request-blocked"
import { mergeOCR, settleOCR, type OCRPage } from "../../../frontend/src/lib/ocr"
import type { DirectProvider } from "./direct-provider"
import type { DirectMessage, StoredAttachment } from "./direct-threads"
import { loadGatewaySession } from "./gateway-account"
import { currentGatewayOCR, GATEWAY_CAPABILITIES_EVENT } from "./gateway-capabilities"
import { gatewayAuthorityCurrent } from "./gateway-authority"
import { ResponsesTerminalError, ModelCallError } from "./openai-wire"
import { ModelHttpError, type streamCompletion } from "./openai-client"
import { phoneOCRLabel } from "./ocr"

export function ocrTarget(provider: DirectProvider): DirectProvider | undefined {
  if (provider.sourceKind !== "gateway") {
    if (provider.ocrModel?.trim()) return { ...provider, model: provider.ocrModel.trim() }
    return
  }
  const session = loadGatewaySession()
  if (!session || !gatewayAuthorityCurrent(session) || session.token !== provider.apiKey) return
  const target = currentGatewayOCR(session, provider.id)
  if (!target || target.baseURL !== provider.baseURL) return
  return { ...provider, model: target.model, api: target.methods.includes("chat_completions") ? "chat" : "responses" }
}

export function needsOCR(images: StoredAttachment[], pages: OCRPage[]) {
  return images.some((_, i) => !pages.some(page => page.index === i + 1 && !page.error))
}

export function missingOCRPages(images: StoredAttachment[], pages: OCRPage[]) {
  return images.flatMap((image, i) => !image.dataUrl && !pages.some(page => page.index === i + 1 && !page.error) ? [i] : [])
}

export async function directOCR(input: {
  provider: DirectProvider; model: string; reasoning: string; instruction: string; images: StoredAttachment[]
  assistant: DirectMessage; signal: AbortSignal; complete: typeof streamCompletion
  save: (message: DirectMessage) => void
}) {
  const { images, provider, assistant, signal, complete, save } = input
  let pages = assistant.ocr ?? []
  const controller = new AbortController()
  const target = ocrTarget(provider)
  const stop = () => controller.abort()
  const check = () => {
    const current = ocrTarget(provider)
    if (!current || current.model !== target?.model || current.api !== target.api) stop()
  }
  signal.addEventListener("abort", stop)
  if (signal.aborted) stop()
  if (target && needsOCR(images, pages)) window.addEventListener(GATEWAY_CAPABILITIES_EVENT, check)
  let failure = "ocr_failed"
  const publish = (page: OCRPage) => {
    pages = pages.filter(item => item.index !== page.index).concat(page).sort((a,b) => a.index - b.index)
    save({ ...assistant, ocr: pages })
  }
  try {
    for (const [i, image] of images.entries()) {
      if (pages.some(item => item.index === i + 1 && !item.error)) continue
      if (!target || !image.dataUrl || image.kind !== "image") throw new Error("missing input")
      check()
      if (controller.signal.aborted) throw new Error("cancelled")
      const page = { index: i + 1, total: images.length, text: "", seq: i + 1 }
      publish({ ...page, error: "ocr_running" })
      let text = ""
      try {
        await complete({ provider: target, model: target.model, reasoning: "", signal: controller.signal,
          isolatedOCR: "extract", turns: [{ role: "user", parts: [{ kind: "image", mediaType: image.mediaType!, dataUrl: image.dataUrl }] }],
          onDelta: piece => { text = piece.text } })
      } catch (err) {
        if (controller.signal.aborted) throw err
        if (err instanceof Error && isModelRequestBlocked(err.message)) {
          publish({ ...page, error: MODEL_REQUEST_BLOCKED })
          throw err
        }
        const status = err instanceof ModelHttpError ? err.status : 0
        const error = [408, 504].includes(status) || err instanceof ModelCallError && err.kind === "timeout" ? "ocr_timeout"
          : [401, 403].includes(status) || err instanceof ModelCallError && ["gateway_login_required", "gateway_access_denied"].includes(err.message) ? "ocr_access"
          : [429, 503].includes(status) ? "ocr_busy"
          : err instanceof ResponsesTerminalError || err instanceof ModelCallError && err.kind === "parse" ? "ocr_incomplete" : "ocr_failed"
        publish({ ...page, error, text: error === "ocr_incomplete" ? text : "" })
        if (error === "ocr_access") {
          failure = error
          throw err
        }
        continue
      }
      if (controller.signal.aborted) throw new Error("cancelled")
      publish({ ...page, text: text.trim() ? text : "" })
    }
    if (pages.some(page => page.error)) throw new Error("incomplete")
    let answer = ""
    const raw = mergeOCR(pages)
    if (input.instruction && raw) {
      failure = "ocr_processing_failed"
      await complete({ provider, model: input.model, reasoning: input.reasoning, signal: controller.signal, isolatedOCR: "process",
        turns: [{ role: "user", parts: [{ kind: "text", text: input.instruction }] },
          { role: "user", parts: [{ kind: "text", text: raw }] }],
        onDelta: piece => { answer = piece.text } })
      if (!answer.trim()) throw new Error("missing result")
    }
    if (controller.signal.aborted) throw new Error("cancelled")
    save({ ...assistant, ocr: pages, ocrPending: false, text: answer })
  } catch (err) {
    const code = signal.aborted ? "ocr_stopped" : controller.signal.aborted ? "ocr_access" : failure
    const error = err instanceof Error && isModelRequestBlocked(err.message) ? MODEL_REQUEST_BLOCKED : phoneOCRLabel(code)
    save({ ...assistant, ocr: settleOCR(pages, signal.aborted), ocrPending: false, error })
  } finally {
    signal.removeEventListener("abort", stop)
    window.removeEventListener(GATEWAY_CAPABILITIES_EVENT, check)
  }
}
