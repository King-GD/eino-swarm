import { AtSign, Download, FileText, FolderOpen, Loader2, Maximize2, RefreshCw, X } from "lucide-react"
import { useMemo, useState } from "react"

import { CopyButton } from "@/components/app/copy-button"
import { FilePreviewMedia } from "@/components/app/file-preview-media"
import { HtmlFilePreview, PackageFilePreview, TableFilePreview } from "@/components/app/document-preview"
import { MemoMarkdown } from "@/components/app/markdown"
import { SOURCE_KIND_CLASS } from "@/components/app/source-code"
import { WidePreviewDialog } from "@/components/app/wide-preview-dialog"
import { Button } from "@/components/ui/button"
import { DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { api } from "@/lib/api"
import type { FileLocation } from "@/lib/types"
import { isHtmlPreviewPath, tableDelimiter } from "@/lib/documents/kind"
import { MAX_RENDERED_PREVIEW_CHARS } from "@/lib/file-preview"
import { formatFileReference } from "@/lib/panel-width"
import { isMarkdownPath } from "@/lib/read-result"
import { desktopShell } from "@/lib/shell"
import { languageFromPath, tokenizeSource } from "@/lib/source-highlight"
import { useFilePreview } from "@/lib/use-file-preview"
import { FilePreviewImage } from "@/components/app/file-preview-image"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

export type FilePreviewPaneProps = {
  threadId: string
  path: string
  location?: FileLocation
  citeRoot?: string
  canReveal: boolean
  onReveal: (path: string) => void
  onExpand?: () => void
  onCite?: (path: string, location?: FileLocation, citeRoot?: string) => void
  onClose?: () => void
  showPathBar?: boolean
  testId?: string
  className?: string
}

/** Pure file preview toolbar + renderer. Reused by both the non-blocking
 *  right-panel workbench and the full-screen modal fallback. */
export function FilePreviewPane({
  threadId,
  path,
  location,
  citeRoot,
  canReveal,
  onReveal,
  onExpand,
  onCite,
  onClose,
  showPathBar = false,
  testId,
  className,
}: FilePreviewPaneProps) {
  const t = useT()
  const { file, url, error, loading, media, refresh, key } = useFilePreview(threadId, path, location)
  const [mode, setMode] = useState("preview")
  const [modePath, setModePath] = useState(path)
  if (modePath !== path) {
    setModePath(path)
    setMode("preview")
  }
  const markdown = file?.kind === "text" && isMarkdownPath(path) && file.text.length <= MAX_RENDERED_PREVIEW_CHARS
  const html = file?.kind === "text" && isHtmlPreviewPath(path) && file.text !== ""
  const delimiter = file?.kind === "text" && file.text !== "" ? tableDelimiter(path) : undefined
  const fill = file?.kind === "image" || (html && mode === "preview") || (file?.kind === "document" && file.format === "epub")
  const name = path.slice(path.lastIndexOf("/") + 1)
  const showDownload = !desktopShell()

  return (
    <div
      data-testid={testId}
      className={cn("flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden", className)}
    >
      {showPathBar ? (
        <div className="flex shrink-0 items-center gap-1.5 border-b border-border/70 bg-muted/20 px-3 py-1.5">
          <FileText className="size-3.5 shrink-0 text-file-doc" aria-hidden />
          <span
            data-testid="file-preview-path"
            title={path}
            className="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground"
          >
            {path}
          </span>
        </div>
      ) : null}
      <div className="flex shrink-0 flex-wrap items-center gap-1 border-b px-3 py-2">
        {markdown || html || delimiter ? (
          <div role="group" aria-label={t("files.content")} className="flex items-center gap-1">
            <Button size="sm" variant={mode === "preview" ? "secondary" : "ghost"} aria-pressed={mode === "preview"} onClick={() => setMode("preview")}>{t("files.preview")}</Button>
            <Button size="sm" variant={mode === "source" ? "secondary" : "ghost"} aria-pressed={mode === "source"} onClick={() => setMode("source")}>{t("files.source")}</Button>
          </div>
        ) : null}
        <div className="ml-auto flex flex-wrap items-center gap-1">
          {onCite && formatFileReference(path, location, citeRoot) ? (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              onClick={() => onCite(path, location, citeRoot)}
              title={t("files.citePath")}
              aria-label={t("files.citePath")}
            >
              <AtSign />
            </Button>
          ) : null}
          {file?.kind === "text" ? <CopyButton text={file.text} aria-label={t("files.copyContent")} /> : null}
          <Button type="button" variant="ghost" size="icon-sm" onClick={refresh} title={t("files.refresh")} aria-label={t("files.refresh")}>
            <RefreshCw />
          </Button>
          {canReveal ? (
            <Button type="button" variant="ghost" size="icon-sm" onClick={() => onReveal(path)} title={t("files.revealFile")} aria-label={t("files.revealFile")}>
              <FolderOpen />
            </Button>
          ) : null}
          {onExpand ? (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              data-testid="file-preview-expand"
              onClick={onExpand}
              title={t("files.expandPreview")}
              aria-label={t("files.expandPreview")}
            >
              <Maximize2 />
            </Button>
          ) : null}
          {showDownload ? (
            <Button variant="ghost" size="sm" className="gap-1.5" asChild>
              <a href={api.downloadURL(threadId, path, location)} download><Download />{t("files.download")}</a>
            </Button>
          ) : null}
          {onClose ? (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              onClick={onClose}
              title={t("files.closePreview")}
              aria-label={t("files.closePreview")}
            >
              <X />
            </Button>
          ) : null}
        </div>
      </div>
      <section aria-label={t("files.content")} aria-busy={loading} className={`thin-scrollbar min-h-0 min-w-0 flex-1 ${file?.kind === "image" ? "overflow-hidden" : fill ? "flex flex-col overflow-hidden" : "overflow-auto p-5"}`}>
        {loading ? <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground"><Loader2 className="size-4 animate-spin" />{t("files.loading")}</p> : null}
        {error ? <p role="alert" className="wrap-break-word text-sm text-destructive">{error}</p> : null}
        {file?.kind === "download" ? <p className="text-sm text-muted-foreground">{t(file.reason === "too-large" ? "files.tooLarge" : "files.unsupported")}</p> : null}
        {file?.kind === "image" && url ? <FilePreviewImage key={url} src={url} name={name} /> : null}
        {(media || file?.kind === "audio") && url ? <FilePreviewMedia key={key} kind={media?.kind ?? "audio"} src={url} name={name} playLabel={t("files.play")}
          errorMessage={t(media?.kind === "video" ? "files.videoError" : "files.audioError")} /> : null}
        {file?.kind === "document" ? <PackageFilePreview key={`${path}:${file.bytes.byteLength}`} format={file.format} bytes={file.bytes} /> : null}
        {file?.kind === "text" ? (
          file.text === "" ? <p className="text-sm text-muted-foreground">{t("files.emptyFile")}</p> : html && mode === "preview" ? (
            <HtmlFilePreview threadId={threadId} path={path} html={file.text} location={location} />
          ) : delimiter && mode === "preview" ? (
            <TableFilePreview text={file.text} delimiter={delimiter} />
          ) : markdown && mode === "preview" ? (
            <article className="md wrap-break-word wrap-anywhere *:first:mt-0"><MemoMarkdown text={file.text} /></article>
          ) : <FileSource path={path} text={file.text} />
        ) : null}
      </section>
    </div>
  )
}

export function FilePreviewDialog({
  threadId,
  path,
  location,
  citeRoot,
  canReveal,
  onReveal,
  onCite,
  onClose,
  onReturnFocus,
}: {
  threadId: string
  path: string
  location?: FileLocation
  citeRoot?: string
  canReveal: boolean
  onReveal: (path: string) => void
  onCite?: (path: string, location?: FileLocation, citeRoot?: string) => void
  onClose: () => void
  onReturnFocus: () => void
}) {
  const name = path.slice(path.lastIndexOf("/") + 1)
  return (
    <WidePreviewDialog testId="file-preview" onClose={onClose} onReturnFocus={onReturnFocus}>
      <header className="flex shrink-0 items-start gap-2 border-b px-5 py-4 pr-12">
        <FileText className="mt-0.5 size-4 shrink-0 text-file-doc" aria-hidden />
        <div className="min-w-0 flex-1">
          <DialogTitle className="truncate leading-5">{name}</DialogTitle>
          <DialogDescription className="mt-1 break-all text-xs">{path}</DialogDescription>
        </div>
      </header>
      <FilePreviewPane
        threadId={threadId}
        path={path}
        location={location}
        citeRoot={citeRoot}
        canReveal={canReveal}
        onReveal={onReveal}
        onCite={onCite}
        showPathBar={false}
      />
    </WidePreviewDialog>
  )
}

function FileSource({ path, text }: { path: string; text: string }) {
  const tokens = useMemo(() => {
    const lang = languageFromPath(path)
    return lang && text.length <= MAX_RENDERED_PREVIEW_CHARS
      ? tokenizeSource(text, lang)
      : [{ kind: "text" as const, text }]
  }, [path, text])
  return (
    <pre data-testid="file-source" className="min-w-0 whitespace-pre-wrap wrap-break-word font-mono text-sm wrap-anywhere">
      <code>{tokens.map((token, i) => <span key={i} className={SOURCE_KIND_CLASS[token.kind] || undefined}>{token.text}</span>)}</code>
    </pre>
  )
}
