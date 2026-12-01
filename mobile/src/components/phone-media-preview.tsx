import { Capacitor } from "@capacitor/core"
import { useEffect, useState } from "react"
import { FilePreviewMedia } from "../../../frontend/src/components/app/file-preview-media"
import type { PreviewMedia } from "../../../frontend/src/lib/audio-preview"
import type { FileLocation } from "../../../frontend/src/lib/types"
import { t } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { openNativeMedia } from "@/lib/media-proxy-native"
import { openWebMedia } from "@/lib/media-proxy-web"
import { workspaceMediaReader } from "@/lib/media-range"

export function PhoneMediaPreview({ link, threadId, path, name, location, media }: {
  link: RemoteLink
  threadId: string
  path: string
  name: string
  location: FileLocation
  media: PreviewMedia
}) {
  const [url, setURL] = useState("")
  const [failed, setFailed] = useState(false)
  const { scope, root } = location
  const errorMessage = t(media.kind === "video" ? "files.videoError" : "files.audioError")

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    setURL("")
    setFailed(false)
    const token = crypto.randomUUID().replaceAll("-", "")
    const reader = workspaceMediaReader(link, threadId, path, { scope, root }, media.mime, signal)
    const open = Capacitor.isNativePlatform() ? openNativeMedia : openWebMedia
    void open(token, reader, signal).then((value) => {
      if (!signal.aborted) setURL(value)
    }).catch(() => {
      if (!signal.aborted) setFailed(true)
    })
    return () => controller.abort()
  }, [link, threadId, path, scope, root, media.mime])

  if (failed) return <p role="alert" className="text-sm text-destructive">{errorMessage}</p>
  if (!url) return <p role="status" className="text-sm text-muted-foreground">{t("files.loading")}</p>
  return <FilePreviewMedia key={url} kind={media.kind} src={url} name={name} playLabel={t("files.play")} errorMessage={errorMessage} />
}
