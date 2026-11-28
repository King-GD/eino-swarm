import { ArrowUp, Download, File, Folder } from "lucide-react"
import { useCallback, useState } from "react"

import { Button } from "@/components/ui/button"
import { api } from "@/lib/api"
import { peerDownloadPath, type PeerFile, type PeerFileScope } from "@/lib/desktop-peers"
import { useT } from "@/lib/use-t"
import { usePeerPage } from "./desktop-peer-query"

export function PeerFiles({ device, scope, title }: { device: string; scope: PeerFileScope; title: string }) {
  const t = useT()
  const [directory, setDirectory] = useState("")
  const { scope: scopeName, project_id, thread_id } = scope
  const load = useCallback(async (cursor: string | undefined, signal: AbortSignal) => {
    const data = await api.desktopPeerCommand(device, "files", {
      scope: scopeName,
      project_id,
      thread_id,
      directory: directory || undefined,
      cursor,
    }, signal)
    return { items: data.files ?? [], next: data.next_cursor }
  }, [device, directory, project_id, scopeName, thread_id])
  const page = usePeerPage(load)
  return (
    <section className="space-y-2" aria-label={title}>
      <h3 className="text-sm font-medium">{title}</h3>
      {directory && <div className="flex items-center gap-2">
        <Button type="button" variant="ghost" size="sm" title={t("peers.upDirectory")}
          onClick={() => setDirectory(directory.split("/").slice(0, -1).join("/"))}>
          <ArrowUp className="size-4" />{t("peers.upDirectory")}
        </Button>
        <span className="min-w-0 break-all text-xs text-muted-foreground">{directory}</span>
      </div>}
      <PeerFileList files={page.items} link={(path) => peerDownloadPath(device, scope, path)} open={setDirectory} />
      {page.pending && <p role="status" className="text-sm text-muted-foreground">{t("peers.loading")}</p>}
      {page.error && <p role="alert" className="text-sm text-destructive">{page.error}</p>}
      {!page.pending && !page.error && page.items.length === 0 && <p className="text-sm text-muted-foreground">{t("peers.noFiles")}</p>}
      {page.next && !page.pending && <Button type="button" variant="outline" size="sm" onClick={() => page.read(page.next)}>{t("peers.more")}</Button>}
      {page.error && !page.next && <Button type="button" variant="outline" size="sm" onClick={() => page.read()}>{t("peers.refresh")}</Button>}
    </section>
  )
}

export function PeerFileList({ files, link, open }: {
  files: PeerFile[]
  link: (path: string) => string
  open?: (path: string) => void
}) {
  const t = useT()
  return <ul className="divide-y rounded-md border empty:hidden">
    {files.map((file) => (
      <li key={file.path} className="flex min-w-0 items-center gap-2 px-3 py-2 text-sm">
        {file.directory ? <Folder className="size-4 shrink-0 text-muted-foreground" /> : <File className="size-4 shrink-0 text-muted-foreground" />}
        {file.directory ? (
          <button type="button" className="min-w-0 break-all text-left hover:underline"
            onClick={() => open?.(file.path)}>{file.name}</button>
        ) : (
          <>
            <div className="min-w-0 flex-1">
              <p className="break-all">{file.name}</p>
              <p className="text-xs text-muted-foreground">{formatSize(file.size)}
                {file.modified && <> · {t("peers.date", { date: new Date(file.modified).toLocaleString() })}</>}
              </p>
            </div>
            <Button asChild type="button" variant="ghost" size="icon-sm">
              <a href={link(file.path)} download={file.name} aria-label={t("peers.download", { name: file.name })}>
                <Download className="size-4" />
              </a>
            </Button>
          </>
        )}
      </li>
    ))}
  </ul>
}

function formatSize(size: number) {
  if (size >= 1024 * 1024) return `${(size / (1024 * 1024)).toFixed(1)} MiB`
  if (size >= 1024) return `${(size / 1024).toFixed(1)} KiB`
  return `${size} B`
}
