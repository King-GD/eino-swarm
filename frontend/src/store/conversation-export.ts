import { create } from "zustand"

// Only the target lives outside the dialog. Closing it discards all preview,
// account and read-link data, including when it was opened from the sidebar.
export const useConversationExport = create<{ target?: { threadID?: string } }>(() => ({}))

export function openConversationExport(threadID: string) {
  if (threadID) useConversationExport.setState({ target: { threadID } })
}

export function manageConversationShares() {
  useConversationExport.setState({ target: {} })
}

export function closeConversationExport() {
  useConversationExport.setState({ target: undefined })
}
