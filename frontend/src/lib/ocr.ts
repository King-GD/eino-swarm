const en = {
  ocr_images_required: "Attach 1–8 images to /ocr. Remove other files and quotes.",
  ocr_unavailable: "No OCR model available. Check Image text recognition in model settings or contact your administrator.",
  ocr_access: "This source does not allow OCR. Check sign-in and model permissions.",
  ocr_running: "Extracting text…",
  model_request_blocked: "The model service blocked this request.",
  ocr_incomplete: "Incomplete text. Retry this image or split it into smaller sections.",
  ocr_failed: "Text extraction failed. Retry the failed images.",
  ocr_busy: "The OCR service is busy. Retry the failed images later.",
  ocr_load_failed: "Could not load the complete text. Check the connection and try again.",
  ocr_timeout: "Text extraction timed out. Retry the failed images.",
  ocr_processing_failed: "Could not process the extracted text. Retry without repeating OCR, or use fewer pages.",
  ocr_unknown: "OCR was interrupted. Check the saved results before retrying.",
  ocr_upgrade: "Update the paired computer to use /ocr.",
  ocr_missing: "Attach the missing images again to retry OCR.",
  ocr_empty: "No text found",
  ocr_text: "Extracted text",
  ocr_copy: "Copy text",
  ocr_copied: "Copied",
  ocr_copy_failed: "Select the text to copy it manually.",
  ocr_load: "Load complete text",
  ocr_stopped: "Stopped",
}
const zh: typeof en = {
  ocr_images_required: "请为 /ocr 添加 1 至 8 张图片，并移除其他文件和引用。",
  ocr_unavailable: "没有可用的 OCR 模型。请在模型设置中配置「图片文字识别」，或联系管理员。",
  ocr_access: "当前来源未授权 OCR，请检查登录状态和模型权限。",
  ocr_running: "正在提取文字…",
  model_request_blocked: "模型服务已拦截本次请求。",
  ocr_incomplete: "识别结果不完整，请重试或将图片分段后识别。",
  ocr_failed: "文字提取失败，可重试失败的图片。",
  ocr_busy: "识别服务繁忙，请稍后重试失败的图片。",
  ocr_load_failed: "未能加载完整原文，请检查连接后重试。",
  ocr_timeout: "文字提取超时，可重试失败的图片。",
  ocr_processing_failed: "后续处理失败。可直接重试处理步骤，无需重新识别，也可以减少页数。",
  ocr_unknown: "识别中断，请核对已保存的结果后再重试。",
  ocr_upgrade: "请更新配对电脑上的应用以使用 /ocr。",
  ocr_missing: "请重新添加缺失的图片后再识别。",
  ocr_empty: "未识别到文字",
  ocr_text: "识别原文",
  ocr_copy: "复制原文",
  ocr_copied: "已复制",
  ocr_copy_failed: "请手动选择文字复制。",
  ocr_load: "加载完整原文",
  ocr_stopped: "已停止",
}

export function ocrLabel(locale: string, code?: string) {
  return code && Object.hasOwn(en, code) ? (locale === "zh" ? zh : en)[code as keyof typeof en] : undefined
}

// Clear only an earlier OCR refusal on successful admission. An unrelated
// error can arrive while image attachments are being read.
export function clearOCRRefusal(message?: string) {
  const codes = ["ocr_images_required", "ocr_unavailable", "ocr_access", "ocr_upgrade"]
  return codes.some(code => message === ocrLabel("en", code) || message === ocrLabel("zh", code)) ? undefined : message
}

export type OCRPage = { index: number; total: number; text: string; seq: number; error?: string; clipped?: boolean }
export function updateOCR(pages: OCRPage[] = [], event: {
  message_id?: string; seq: number; err?: string; text?: string; ocr_clipped?: boolean
}): OCRPage[] {
  const match = /^([1-8])\/([1-8])$/.exec(event.message_id ?? "")
  if (!match || Number(match[1]) > Number(match[2])) return pages
  const index = Number(match[1])
  const prior = pages.find(page => page.index === index)
  if (prior && prior.seq >= event.seq) return pages
  const page = { index, total: Number(match[2]), text: event.text ?? "", seq: event.seq, error: event.err, clipped: event.ocr_clipped }
  return [...pages.filter(item => item.index !== index), page].sort((a,b) => a.index - b.index)
}

export function mergeOCR(pages: OCRPage[]) {
  return pages.filter(page => !page.error && page.text).map(page => page.text).join("\n\n")
}

export function settleOCR(pages: OCRPage[], cancelled: boolean) {
  return pages.map(page => page.error === "ocr_running" ? { ...page, error: cancelled ? "ocr_stopped" : "ocr_unknown" } : page)
}
