import { api } from "@/lib/api"
import { officialModelLock } from "@/lib/account-models"
import { composerDraftKey, composerDraftSession } from "@/lib/composer-draft"
import { readLocalePref, resolveLocale, t } from "@/lib/i18n"
import type { Meta } from "@/lib/types"

/** Hang on to the initiating scope even if another conversation takes focus
 *  while its first Send is waiting on storage or the network. */
export async function createDraftThread(projectId: string | undefined, key: string, meta?: Meta) {
  if (key !== composerDraftKey(undefined, projectId)) throw new Error("The draft belongs to another project.")
  const source = composerDraftSession(key)
  const release = source.retain()
  try {
    await source.flush()
    const { draft, busy, conflict } = source.getSnapshot()
    if (busy || conflict || draft.state !== "editing") throw new Error("Check the draft before sending.")
    // The save can restore a restriction the initiating editor had not seen.
    // A new thread starts in direct mode, so it cannot take that draft.
    if (draft.planning_only) throw new Error(t(resolveLocale(readLocalePref()), "draft.planningOnly"))
    const choice = officialModelLock(meta?.account_models, meta?.model_policy)
      ? { reasoning_effort: draft.selection?.reasoning_effort }
      : draft.selection
    const thread = await api.createThread(undefined, choice?.provider_id, projectId, choice)
    // Keep the source recoverable until the actual send acknowledgement.
    await source.transferTo(composerDraftSession(composerDraftKey(thread.id)))
    return thread
  } finally {
    release()
  }
}
