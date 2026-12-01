import { useApp } from "@/store/app"
import type { SpeechConversation } from "./speech-api"

export function useConversationSpeech(threadId?: string) {
  const providerId = useApp((state) => state.threads.find((row) => row.id === threadId)?.provider_id)
  const snapshot = useApp((state) =>
    (providerId && state.meta?.speech_by_source?.[providerId]) || state.meta?.speech,
  )
  const conversation: SpeechConversation | undefined =
    threadId && providerId !== undefined ? { threadId, providerId } : undefined
  return { snapshot, conversation, providerId }
}
