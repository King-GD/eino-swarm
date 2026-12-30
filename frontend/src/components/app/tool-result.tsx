import { useRef } from "react"

import { CopyButton } from "@/components/app/copy-button"
import { EditDiffView } from "@/components/app/edit-diff"
import { MemoMarkdown } from "@/components/app/markdown"
import { ShellCommand } from "@/components/app/shell-command"
import { SourceListing } from "@/components/app/source-code"
import { applyCarriageReturns } from "@/lib/carriage"
import { useOutputTail } from "@/lib/output-scroll"
import { isMarkdownPath, parseReadResult, type ReadListing } from "@/lib/read-result"
import { execCommand, viewTool, type SearchHit, type ToolView } from "@/lib/tool-view"
import { useT } from "@/lib/use-t"

/** Expanded tool output. Built-in tools are shown as what they did — a
 *  command, a query, a file — not the JSON envelope the model spoke. */
export function ToolResultBody({
  name,
  args,
  result,
  failed,
  pending,
  mcpProgress,
  view: given,
}: {
  name: string
  args: string
  result?: string
  failed?: boolean
  pending?: boolean
  mcpProgress?: string
  view?: ToolView
}) {
  const t = useT()
  const listing = name === "read" && result ? parseReadResult(result) : undefined
  const view = given ?? viewTool(name, args, result, failed)
  const diff = view.diff
  const command = name === "exec" ? execCommand(args) : ""
  const waiting =
    (result === undefined && !diff) ||
    (Boolean(pending) && !listing && !view.body && !view.hits && !view.error && !diff)
  return (
    <div
      className={`space-y-2 border-l-2 pl-3 text-[12px] ${
        view.failed ? "border-destructive" : "border-border"
      }`}
    >
      {command.trim() ? (
        <div className="flex flex-wrap items-start gap-1 [&>[role=alert]]:basis-full">
          <div className="min-w-0 flex-1"><ShellCommand command={command} /></div>
          <CopyButton text={command} aria-label={t("tool.copyCommand")} />
        </div>
      ) : null}
      {mcpProgress !== undefined ? (
        <div data-testid="mcp-tool-progress" className="space-y-2">
          <p className="text-muted-foreground">
            {t(mcpProgress.trim() ? "mcp.toolProgress" : "mcp.toolWaiting")}
          </p>
          {mcpProgress.trim() ? <OutputPre text={mcpProgress} follow /> : null}
        </div>
      ) : waiting ? (
        <p className="text-muted-foreground">{t("tool.running")}</p>
      ) : listing ? (
        <FileBody listing={listing} failed={view.failed} />
      ) : (
        <ParsedBody view={view} follow={Boolean(pending)} />
      )}
    </div>
  )
}

function ParsedBody({
  view,
  follow,
}: {
  view: ToolView
  follow: boolean
}) {
  const t = useT()
  const diff = view.diff
  return (
    <div className="space-y-2">
      {view.failed && view.error ? (
        <p
          role="alert"
          className="rounded-md bg-destructive/10 px-2 py-1.5 text-destructive"
        >
          {view.errorKey ? t(view.errorKey) : view.error}
        </p>
      ) : null}
      {view.noticeKey ? <p className="text-muted-foreground">{t(view.noticeKey)}</p> : null}
      {view.hits ? <SearchHits hits={view.hits} /> : null}
      {diff ? <EditDiffView diff={diff} /> : view.body ? (
        <OutputPre text={applyCarriageReturns(view.body)} failed={view.failed && !view.error} follow={follow} />
      ) : null}
      {!view.body && !view.hits && !view.error && !diff && !view.noticeKey ? (
        <p className="text-muted-foreground">{t("tool.noOutput")}</p>
      ) : null}
    </div>
  )
}

function OutputPre({
  text,
  failed,
  follow,
}: {
  text: string
  failed?: boolean
  follow: boolean
}) {
  const ref = useRef<HTMLPreElement>(null)
  useOutputTail(ref, text, follow)
  return (
    <pre
      ref={ref}
      data-testid="tool-output"
      className={`thin-scrollbar max-h-72 overflow-auto whitespace-pre-wrap wrap-break-word rounded bg-muted p-2 font-mono [overflow-anchor:none] ${
        failed ? "text-destructive" : ""
      }`}
    >
      {text}
    </pre>
  )
}

function SearchHits({ hits }: { hits: SearchHit[] }) {
  return (
    <ul className="space-y-2">
      {hits.map((hit, i) => (
        <li key={`${hit.url || hit.title}:${i}`} className="min-w-0">
          <p className="truncate font-medium text-foreground">{hit.title}</p>
          {hit.url ? (
            <p className="truncate font-mono text-[11px] text-muted-foreground">{hit.url}</p>
          ) : null}
          {hit.snippet ? <p className="text-muted-foreground">{hit.snippet}</p> : null}
        </li>
      ))}
    </ul>
  )
}

function FileBody({ listing, failed }: { listing: ReadListing; failed?: boolean }) {
  const t = useT()
  const empty = listing.lines.length === 0
  return (
    <div
      className={`overflow-hidden rounded bg-muted ${failed ? "text-destructive" : ""}`}
      data-testid="file-body"
    >
      <p className="truncate border-b border-border px-2 py-1 text-[11px] text-muted-foreground">
        {listing.path}
        <span className="opacity-70"> · {listing.encoding}</span>
      </p>
      {empty ? (
        <p className="px-2 py-2 text-muted-foreground">{t("tool.emptyFile")}</p>
      ) : isMarkdownPath(listing.path) ? (
        <div className="md thin-scrollbar max-h-72 overflow-auto px-3 py-2 *:first:mt-0">
          <MemoMarkdown text={listing.body} />
        </div>
      ) : (
        <SourceListing path={listing.path} lines={listing.lines} body={listing.body} />
      )}
    </div>
  )
}
