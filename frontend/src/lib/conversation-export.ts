import { request, requestResponse } from "./api"
import type { Locale } from "./i18n"
import { nativeTitlebarInvoke } from "./titlebar"

export type DocumentFormat = "markdown" | "pdf"

export interface ConversationPreview {
  title: string
  revision: string
  messages: { role: "user" | "assistant"; text: string }[]
}

export interface ConversationSelection {
  indices: number[]
  revision: string
  hide_title: boolean
}

export interface ShareSummary {
  id: string
  title: string
  created_at: string
  expires_at: string
}

export interface ShareAccount {
  username: string
  display_name?: string
  origin: string
  account: string
  shares: ShareSummary[]
}

export interface CreatedLink extends ShareSummary {
  url: string
}

const threadPath = (id: string) => `/api/threads/${encodeURIComponent(id)}`
const privateRequest = { cache: "no-store", redirect: "error" } as const

export const conversationAPI = {
  preview(id: string, signal: AbortSignal) {
    return request<ConversationPreview>(`${threadPath(id)}/export`, { ...privateRequest, signal })
  },
  async file(id: string, selection: ConversationSelection, format: DocumentFormat, locale: Locale) {
    const response = await requestResponse(`${threadPath(id)}/export`, {
      ...privateRequest, method: "POST", body: JSON.stringify({ ...selection, format, locale }),
    })
    const contentType = response.headers.get("Content-Type")?.split(";")[0]
    if (contentType !== (format === "pdf" ? "application/pdf" : "text/markdown")) throw new Error("Invalid export")
    return response.blob()
  },
  list(signal: AbortSignal) {
    return request<ShareAccount>("/api/conversation-shares", { ...privateRequest, signal })
  },
  publish(id: string, selection: ConversationSelection, account: string, days: number, confirmed: true) {
    return request<CreatedLink>(`${threadPath(id)}/shares`, {
      ...privateRequest, method: "POST",
      body: JSON.stringify({ ...selection, account, expires_in_days: days, confirmed }),
    })
  },
  revoke(id: string, account: string) {
    return request<void>(`/api/conversation-shares/${encodeURIComponent(id)}`, {
      ...privateRequest, method: "DELETE", body: JSON.stringify({ account }),
    })
  },
}

export function conversationFilename(title: string, format: DocumentFormat): string {
  let stem = Array.from(title.trim().replace(/[<>:"/\\|?*\p{Cc}\p{Cf}]/gu, "-"))
    .slice(0, 60).join("").replace(/^[. ]+|[. ]+$/g, "")
  if (!stem || /^(con|nul|prn|aux|com\d|lpt\d)(\.|$)/i.test(stem)) stem = "conversation"
  return stem + (format === "pdf" ? ".pdf" : ".md")
}

interface FileOptions {
  title: string
  buttonText: string
  filename: string
}

function encodedBytes(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = reader.onabort = () => reject(new Error("Document unavailable"))
    reader.onload = () => resolve(String(reader.result).split(",")[1])
    reader.readAsDataURL(blob)
  })
}

// In WebKit a blob download does not establish a successful save. Wait for
// the desktop host to acknowledge the final write or an explicit cancellation.
export async function saveConversationFile(blob: Blob, options: FileOptions): Promise<"saved" | "cancelled" | "download"> {
  const invoke = nativeTitlebarInvoke()
  if (!invoke) {
    const link = document.createElement("a")
    const url = URL.createObjectURL(blob)
    link.download = options.filename
    link.href = url
    document.body.append(link)
    try {
      link.click()
    } finally {
      link.remove()
      window.setTimeout(() => URL.revokeObjectURL(url), 30000)
    }
    return "download"
  }
  const data = await encodedBytes(blob)
  const requestId = crypto.randomUUID()
  return new Promise((resolve, reject) => {
    const eventName = "zwai:conversation-file-result"
    const clear = () => {
      window.removeEventListener(eventName, receive)
      window.clearTimeout(timer)
    }
    const receive = (event: Event) => {
      const reply = (event as CustomEvent).detail
      if (reply?.requestId !== requestId) return
      clear()
      if (reply.failed !== false || typeof reply.saved !== "boolean") reject(new Error("Save failed"))
      else resolve(reply.saved ? "saved" : "cancelled")
    }
    const timer = window.setTimeout(() => {
      clear()
      reject(new Error("No save receipt"))
    }, 300000)
    window.addEventListener(eventName, receive)
    try {
      invoke("wails:runtime:ready")
      invoke(JSON.stringify({ type: "zwai:conversation-file", requestId, ...options, data }))
    } catch (error) {
      clear()
      reject(error)
    }
  })
}
