import { ChevronLeft, ChevronRight, Database as DatabaseIcon, Loader2 } from "lucide-react"
import { Button } from "../ui/button"
import { Textarea } from "../ui/textarea"
import { nullRate } from "../../lib/documents/duckdb-sql"
import { useDuckDBPage } from "../../lib/documents/use-duckdb-page"
import type { duckdbEn } from "../../lib/messages-duckdb"

type Label = "files.loading" | keyof typeof duckdbEn

type Props = {
  source: string | Uint8Array
  t: (key: Label, vars?: Record<string, string | number>) => string
}

export function DuckDBPreview({ source, t }: Props) {
  const preview = useDuckDBPage(source)
  const { catalog: db, table, page, error, offset, goTo, retry, sql, stats, editorOpen } = preview

  const canRun = preview.editor.trim() !== "" && error !== "files.dbMissingTable"
  const button = "inline-flex size-8 items-center justify-center rounded-md border bg-background hover:bg-muted disabled:opacity-40"
  return (
    <div className="@container flex min-h-0 min-w-0 flex-1 flex-col text-sm">
      {db?.tables.length ? (
        <div className="flex shrink-0 items-center gap-2 border-b px-2 py-2">
          <DatabaseIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          <span className="hidden text-xs font-medium @sm:inline">DuckDB</span>
          <select aria-label={t("files.dbTable")} value={table}
            onChange={(e) => preview.reset(Number(e.target.value))}
            className="h-8 min-w-0 flex-1 truncate rounded-md border bg-background px-2 text-sm">
            {db.tables.map(({ schema, name }, i) => <option key={i} value={i}>{schema}.{name}</option>)}
          </select>
          <Button type="button" size="sm" variant={sql ? "default" : "outline"} aria-expanded={editorOpen}
            onClick={() => preview.setEditorOpen(!editorOpen)}>SQL</Button>
          <Button type="button" size="sm" variant={stats ? "default" : "outline"} aria-pressed={stats}
            title={t("files.dbStatsHint")} disabled={error === "files.dbMissingTable"} onClick={preview.toggleStats}>{t("files.dbStats")}</Button>
        </div>
      ) : null}
      {editorOpen && db?.tables.length ? (
        <div className="shrink-0 space-y-2 border-b p-2">
          <Textarea aria-label={t("files.dbQuery")} value={preview.editor} rows={3}
            className="thin-scrollbar font-mono text-xs" spellCheck={false} autoCapitalize="off" autoCorrect="off"
            onChange={event => preview.setDraft(event.target.value)}
            onKeyDown={event => {
              if (event.key === "Enter" && (event.metaKey || event.ctrlKey) && !event.nativeEvent.isComposing) {
                event.preventDefault()
                if (canRun) preview.run()
              }
            }} />
          <div className="flex items-center gap-2">
            <span className="mr-auto text-xs text-muted-foreground">{t("files.dbHint")}</span>
            <Button type="button" size="sm" variant="outline" onClick={() => preview.reset()}>{t("files.dbClear")}</Button>
            <Button type="button" size="sm" disabled={!canRun} onClick={preview.run}>{t("files.dbRun")}</Button>
          </div>
        </div>
      ) : null}
      {error ? (
        <div className="min-h-0 space-y-2 overflow-auto p-3">
          <p role="alert" className="text-destructive">{t(error)}</p>
          {preview.detail ? <pre className="whitespace-pre-wrap break-all text-xs">{preview.detail}</pre> : null}
          <button type="button" className="rounded-md border px-3 py-1" onClick={retry}>{t("files.dbRetry")}</button>
        </div>
      ) : db && !db.tables.length ? <p className="p-3 text-muted-foreground">{t("files.dbEmpty")}</p>
        : !page ? <p role="status" className="flex items-center gap-2 p-3 text-muted-foreground"><Loader2 aria-hidden className="size-4 animate-spin" />{t("files.loading")}</p>
        : <>
          {db?.limited ? <p className="px-2 text-xs">{t("files.dbTablesLimit", { count: db.tables.length })}</p> : null}
          {page.wide ? <p className="px-2 text-xs">{t("files.dbColumnsLimit", { count: page.columns.length })}</p> : null}
          <div key={JSON.stringify([table, offset])} className="thin-scrollbar min-h-0 flex-1 overflow-auto">
            <table className="w-max min-w-full border-separate border-spacing-0 text-left text-xs">
              <thead className="sticky top-0 bg-muted">
                <tr>{page.columns.map(({ name, type }, i) => (
                  <th key={i} scope="col" className="max-w-80 border-r border-b px-3 py-2 align-top wrap-anywhere font-medium">
                    {name}<span className="block font-mono text-[11px] font-normal text-muted-foreground">{type}</span>
                    {page.nulls && <span className="block whitespace-nowrap font-normal tabular-nums">
                      NULL {page.nulls[i].toLocaleString()} · {nullRate(page.nulls[i], page.total)}
                    </span>}
                  </th>
                ))}</tr>
              </thead>
              <tbody>{page.rows.map((row, i) => (
                <tr key={i} className="hover:bg-muted/50">
                  {row.map((value, j) => <td key={j} className="max-w-80 border-r border-b px-3 py-2 align-top tabular-nums">
                    <Cell value={value} />
                  </td>)}
                </tr>
              ))}</tbody>
            </table>
            {!page.rows.length ? <p className="p-3 text-muted-foreground">{t(sql ? "files.dbNoResults" : "files.dbEmptyTable")}</p> : null}
          </div>
          <div className="flex shrink-0 items-center gap-2 border-t p-2">
            <span aria-live="polite" className="mr-auto text-xs text-muted-foreground tabular-nums">
              {page.rows.length ? t(sql ? "files.dbResults" : "files.dbRows", {
                start: (offset + 1).toLocaleString(), end: (offset + page.rows.length).toLocaleString(),
                total: page.total.toLocaleString(),
              }) : t("files.dbZero")}
              {sql && <span className="block">{t("files.dbTableTotal", { total: page.tableTotal.toLocaleString() })}</span>}
            </span>
            <button type="button" className={button} aria-label={t("files.dbPrevious")} disabled={!offset}
              onClick={() => goTo(table, page.previous)}><ChevronLeft className="size-4" /></button>
            <button type="button" className={button} aria-label={t("files.dbNext")} disabled={!page.more}
              onClick={() => goTo(table, offset + page.rows.length)}><ChevronRight className="size-4" /></button>
          </div>
        </>}
    </div>
  )
}

function Cell({ value }: { value: string | null }) {
  if (value === null) return <i className="text-muted-foreground">NULL</i>
  if (value.length <= 48 && !value.includes("\n")) {
    return <span className="whitespace-pre-wrap wrap-anywhere">{value}</span>
  }
  return (
    <details className="group/cell max-w-64">
      <summary className="cursor-pointer list-inside truncate group-open/cell:whitespace-pre-wrap group-open/cell:wrap-anywhere">
        {value}
      </summary>
    </details>
  )
}
