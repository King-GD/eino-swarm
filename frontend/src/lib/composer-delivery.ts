import type { ComposerDraftSession, DraftSend } from "./composer-draft"
import type { DeliveryOptions } from "./delivery-mode"
import type { PasteImage } from "./paste-image"

// Keep the mode the user saw when submitting, even across draft storage,
// attachments, a thread refresh or an idle queue fallback.
export function composerDelivery(planning?: boolean) {
  let refused = false
  const options: DeliveryOptions = planning
    ? { planningOnly: true, onPlanningRefused: () => { refused = true } }
    : {}
  return {
    refused() { refused = true },
    options,
    async failed(session?: ComposerDraftSession | null, receipt?: DraftSend) {
      if (!session || !receipt) return
      const action = refused ? session.rejectSend(receipt) : session.markUncertain()
      await action.catch(() => undefined)
    },
  }
}

export function filesForSend(session: ComposerDraftSession | null | undefined, pending: File[], pasted: PasteImage[]) {
  const owned = session?.getSnapshot().draft.files
  if (!owned) return { uploadList: pending, imageList: pasted }
  return {
    uploadList: owned.filter((file) => file.kind === "file" && !file.uploaded).map((file) => file.file),
    imageList: owned.filter((file) => file.kind === "image").map((file) => ({
      id: file.id, name: file.name, mime: file.mime, file: file.file, previewUrl: file.previewUrl || "",
    })),
  }
}
