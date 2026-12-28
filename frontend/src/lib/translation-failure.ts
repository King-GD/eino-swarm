export const translationFailureEn = {
  "translation.firstByte": "The model sent no response within {seconds}s. Increase the first-byte timeout or choose a faster model.",
  "translation.idle": "The model stopped sending data for {seconds}s. Check the connection or increase the idle timeout.",
  "translation.deadline": "Translation exceeded the {seconds}s limit. Select less text or choose a faster model.",
  "translation.timeout": "The translation request timed out. Check the model service and its timeout settings.",
  "translation.busy": "Another translation is running. Wait for it to finish, then retry.",
  "translation.disabled": "Selection translation is off. Enable Translation in model settings.",
  "translation.invalid": "The selection could not be read. Select the text again.",
  "translation.missing": "This conversation is no longer available. Reopen it or choose another one.",
  "translation.restoring": "The engine is restoring conversations. Retry when it finishes.",
  "translation.cancelled": "Translation was cancelled.",
  "translation.login": "Sign in again to use translation.",
  "translation.model": "No translation model is available for this conversation. Check the model settings and access permissions.",
  "translation.format": "The model did not return the Chinese translation followed by an English explanation. Retry or choose another model.",
  "translation.empty": "The model returned no usable translation. Retry or choose another model.",
  "translation.connection": "Could not reach the model service. Check its address and connection.",
  "translation.blocked": "A content filter blocked this translation. Select different text.",
  "translation.auth": "Model authentication failed (HTTP 401). Check your credentials.",
  "translation.forbidden": "The model service denied access (HTTP 403). Check your model permissions.",
  "translation.limit": "The model service is rate limiting requests (HTTP 429). Retry later.",
  "translation.http": "The model service returned HTTP {status}. Check its settings and service logs.",
  "translation.engine": "No valid reply from the engine. Check the connection and retry.",
  "translation.pcTimeout": "The paired computer did not reply in time. Check its connection and retry.",
  "translation.unknown": "The translation service gave no specific reason. Check the model service logs.",
}

export const translationFailureZh: Record<keyof typeof translationFailureEn, string> = {
  "translation.firstByte": "模型在 {seconds} 秒内未返回首字节。请调大首字节等待时间，或换用更快的模型。",
  "translation.idle": "模型已连续 {seconds} 秒未返回新数据。请检查连接或调大空闲超时时间。",
  "translation.deadline": "翻译超过了 {seconds} 秒的总时限。请缩短选区或换用更快的模型。",
  "translation.timeout": "翻译请求超时。请检查模型服务和超时设置。",
  "translation.busy": "已有翻译正在进行，请等它完成后再试。",
  "translation.disabled": "选区翻译已关闭，请在模型设置中开启翻译。",
  "translation.invalid": "无法读取选区，请重新选中文字。",
  "translation.missing": "会话已不可用，请重新打开或选择其他会话。",
  "translation.restoring": "引擎正在恢复会话，请稍后再试。",
  "translation.cancelled": "翻译已取消。",
  "translation.login": "请重新登录后再翻译。",
  "translation.model": "当前会话没有可用的翻译模型，请检查模型设置和使用权限。",
  "translation.format": "模型未按顺序返回中文译文和英文释义，请重试或更换翻译模型。",
  "translation.empty": "模型没有返回可用的译文，请重试或更换模型。",
  "translation.connection": "无法连接模型服务，请检查服务地址和网络连接。",
  "translation.blocked": "内容过滤器拦截了这次翻译，请重新选择文字。",
  "translation.auth": "模型服务认证失败（HTTP 401），请检查登录状态或密钥。",
  "translation.forbidden": "模型服务拒绝访问（HTTP 403），请检查模型权限。",
  "translation.limit": "模型服务已限流（HTTP 429），请稍后再试。",
  "translation.http": "模型服务返回 HTTP {status}，请检查模型配置和服务日志。",
  "translation.engine": "没有收到引擎的有效回复，请检查连接后重试。",
  "translation.pcTimeout": "配对电脑未及时回复，请检查连接后重试。",
  "translation.unknown": "翻译服务未提供具体原因，请查看模型服务日志。",
}

// Both transports can carry private messages. Only render known codes and bounded numbers.
export function translationFailureMessage(
  t: (key: keyof typeof translationFailureEn, vars?: Record<string, number>) => string,
  code: string | undefined, detail?: unknown,
): string {
  switch (code) {
    case "selection_translation_busy": return t("translation.busy")
    case "selection_translation_disabled": return t("translation.disabled")
    case "selection_translation_cancelled": return t("translation.cancelled")
    case "selection_translation_invalid":
    case "bad_request": return t("translation.invalid")
    case "thread_not_found":
    case "not_found": return t("translation.missing")
    case "restoring": return t("translation.restoring")
    case "login_required": return t("translation.login")
    case "selection_translation_timeout":
    case "selection_translation_unavailable": break
    default: return t("translation.unknown")
  }
  const { reason, seconds, http_status: status } = (detail ?? {}) as Record<string, unknown>
  switch (reason) {
    case "first_byte":
    case "idle":
    case "deadline":
      if (typeof seconds !== "number" || !Number.isSafeInteger(seconds) || seconds <= 0) return t("translation.timeout")
      return t(reason === "first_byte" ? "translation.firstByte" : reason === "idle" ? "translation.idle" : "translation.deadline", { seconds })
    case "timeout": return t("translation.timeout")
    case "format": return t("translation.format")
    case "empty": return t("translation.empty")
    case "connection": return t("translation.connection")
    case "blocked": return t("translation.blocked")
    case "login": return t("translation.login")
    case "model": return t("translation.model")
    case "http":
      if (status === 401) return t("translation.auth")
      if (status === 403) return t("translation.forbidden")
      if (status === 429) return t("translation.limit")
      if (typeof status === "number" && Number.isInteger(status) && status >= 400 && status <= 599) return t("translation.http", { status })
  }
  return t(code === "selection_translation_timeout" ? "translation.timeout" : "translation.unknown")
}
