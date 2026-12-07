import { t, readLocalePref, resolveLocale } from "./i18n"
import { refreshCapabilities } from "./refresh-capabilities"
import { ApiError } from "./api"
import { speechAudioResponse, type SpeechAudio } from "./speech-stream"
import { transcriptionText } from "./speech-text"
import type { SpeechLanguage } from "./speech-types"

async function speechResponse(path: string, init: RequestInit): Promise<Response> {
  const response = await fetch(path, { ...init, cache: "no-store", redirect: "error" })
  if (response.ok) return response
  if ([401, 403].includes(response.status)) window.dispatchEvent(new Event("zwai.capabilities.rejected"))
  let message = `Speech request failed (${response.status}).`
  let code: string | undefined
  try {
    const body = await response.json()
    if (typeof body?.error === "string") message = body.error
    if (typeof body?.code === "string") code = body.code
  } catch { /* The HTTP status remains useful when no safe JSON error exists. */ }
  if (code === "invalid_audio_parameter" || code === "audio_parameters_changed") {
    message = t(resolveLocale(readLocalePref()), "speech.audioInvalid")
    void refreshCapabilities().catch(() => undefined)
  }
  throw new ApiError(message, response.status, code)
}

export interface SpeechConversation {
  threadId: string
  providerId: string
}

function speechPath(path: string, conversation?: SpeechConversation): string {
  if (!conversation) return path
  const query = new URLSearchParams({ thread_id: conversation.threadId, provider_id: conversation.providerId })
  return path + "?" + query
}

export async function transcribeSpeech(blob: Blob, signal: AbortSignal, conversation?: SpeechConversation): Promise<string> {
  const form = new FormData()
  const extension = blob.type.includes("wav") ? "wav" : blob.type.includes("mp4") ? "m4a" : blob.type.includes("ogg") ? "ogg" : "webm"
  form.append("file", blob, `recording.${extension}`)
  const response = await speechResponse(speechPath("/api/audio/transcriptions", conversation), { method: "POST", body: form, signal })
  const body: unknown = await response.json()
  const text = body && typeof body === "object" && "text" in body && typeof body.text === "string" ? transcriptionText(body.text) : ""
  if (!text.trim()) {
    throw new Error("No speech was recognized. Try recording again.")
  }
  return text
}

export async function synthesizeSpeech(text: string, signal: AbortSignal, maxBytes: number, conversation?: SpeechConversation, language?: SpeechLanguage): Promise<SpeechAudio> {
  const response = await speechResponse(speechPath("/api/audio/speech", conversation), {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ text, language }), signal,
  })
  return speechAudioResponse(response, signal, maxBytes)
}
