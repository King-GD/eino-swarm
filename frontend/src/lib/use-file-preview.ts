import { useEffect, useReducer, useState } from "react"

import { api } from "@/lib/api"
import { previewMedia } from "@/lib/audio-preview"
import { readFilePreview, type FilePreview } from "@/lib/file-preview"
import type { FileLocation } from "@/lib/types"

type PreviewState = { key: string; file?: FilePreview; url?: string; error?: string }

/** Each selection owns its request and Blob URL. Closing or changing the
 * conversation must not let a late file replace the currently visible one. */
export function useFilePreview(threadId: string, path: string, location?: FileLocation) {
  const [revision, refresh] = useReducer((n: number) => n + 1, 0)
  const { scope, root } = location ?? {}
  const key = JSON.stringify([threadId, path, scope, root, revision])
  const media = previewMedia(path)
  const [state, setState] = useState<PreviewState>()

  useEffect(() => {
    if (previewMedia(path)) return
    const controller = new AbortController()
    let url: string | undefined
    const load = scope
      ? readFilePreview(threadId, path, controller.signal, { scope, root })
      : readFilePreview(threadId, path, controller.signal)
    void load.then((file) => {
      if (controller.signal.aborted) return
      if (file.kind === "image" || file.kind === "audio") url = URL.createObjectURL(file.blob)
      setState({ key, file, url })
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) {
        setState({ key, error: cause instanceof Error ? cause.message : String(cause) })
      }
    })
    return () => {
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [threadId, path, scope, root, key])

  const current = state?.key === key ? state : undefined
  if (media) return { file: undefined, error: undefined, media, url: api.downloadURL(threadId, path, location, true), loading: false, refresh, key }
  return { ...current, media, loading: !current, refresh, key }
}
