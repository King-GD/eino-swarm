import { useEffect, useState } from "react"
import { ChevronLeft, ChevronRight, Database as DatabaseIcon, Loader2 } from "lucide-react"
import type { Database, DatabasePage } from "../../lib/documents/duckdb"
import type { duckdbEn } from "../../lib/messages-duckdb"

type Label = "files.loading" | keyof typeof duckdbEn
const readTimeout = 30000

type Props = {
  source: string | Uint8Array
  t: (key: Label, vars?: Record<string, number>) => string
}

export function DuckDBPreview({ source, t }: Props) {
  const [attempt, retry] = useState(0)
  const [session, setSession] = useState<{ db: Database; controller: AbortController }>()
  const db = session?.db
  const [table, setTable] = useState(0)
  const [page, setPage] = useState<DatabasePage>()
  const [error, setError] = useState<Label>()
  const [offset, setOffset] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    const fail = (message: Label) => {
      if (signal.aborted) return
      controller.abort()
      setError(message)
    }
    const timer = setTimeout(() => fail("files.dbTimeout"), readTimeout)
    import("../../lib/documents/duckdb").then(({ openDatabase }) => openDatabase(source, signal))
      .then((result) => { if (!signal.aborted) setSession({ db: result, controller }) })
      .catch(() => fail("files.dbError")).finally(() => clearTimeout(timer))
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [source, attempt])

  useEffect(() => {
    if (!session?.db.tables.length) return
    let active = true
    const timer = setTimeout(() => {
      active = false
      session.controller.abort()
      setSession(undefined)
      setError("files.dbTimeout")
    }, readTimeout)
    session.db.page(table, offset).then((data) => {
      if (active) setPage(data)
    }).catch(() => {
      if (active) setError("files.dbPageError")
    }).finally(() => clearTimeout(timer))
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [session, table, offset])

  function goTo(index: number, start: number) {
    setError(undefined)
    setPage(undefined)
    setTable(index)
    setOffset(start)
  }

  const button = "inline-flex size-8 items-center justify-center rounded-md border bg-background hover:bg-muted disabled:opacity-40"
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col text-sm">
      {db?.tables.length ? (
        <div className="flex shrink-0 items-center gap-2 border-b px-2 py-2">
          <DatabaseIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          <span className="text-xs font-medium">DuckDB</span>
          <select aria-label={t("files.dbTable")} value={table}
            onChange={(e) => goTo(Number(e.target.value), 0)}
            className="h-8 min-w-0 flex-1 truncate rounded-md border bg-background px-2 text-sm">
            {db.tables.map(({ schema, name }, i) => <option key={i} value={i}>{schema}.{name}</option>)}
          </select>
        </div>
      ) : null}
      {error ? (
        <div className="space-y-2 p-3">
          <p role="alert" className="text-destructive">{t(error)}</p>
          <button type="button" className="rounded-md border px-3 py-1" onClick={() => {
            setError(undefined)
            setSession(undefined)
            retry(attempt + 1)
          }}>{t("files.dbRetry")}</button>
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
            {!page.rows.length ? <p className="p-3 text-muted-foreground">{t("files.dbEmptyTable")}</p> : null}
          </div>
          {page.rows.length ? <div className="flex shrink-0 items-center gap-2 border-t p-2">
            <span aria-live="polite" className="mr-auto text-xs text-muted-foreground tabular-nums">
              {t("files.dbRows", { start: offset + 1, end: offset + page.rows.length })}
            </span>
            <button type="button" className={button} aria-label={t("files.dbPrevious")} disabled={!offset}
              onClick={() => goTo(table, page.previous)}><ChevronLeft className="size-4" /></button>
            <button type="button" className={button} aria-label={t("files.dbNext")} disabled={!page.more}
              onClick={() => goTo(table, offset + page.rows.length)}><ChevronRight className="size-4" /></button>
          </div> : null}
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
