import { useEffect, useState } from "react"
import { defaultSQL } from "./duckdb-sql"
import type { Database, DatabasePage } from "./duckdb"

type Catalog = Pick<Database, "tables" | "limited">
type Selection = { target?: Catalog["tables"][number]; offset: number; sql: string; stats: boolean }
type View = {
  catalog?: Catalog
  table: number
  offset: number
  page?: DatabasePage
  detail?: string
  error?: "files.dbMissingTable" | "files.dbQueryError" | "files.dbTimeout" | "files.dbError" | "files.dbPageError" | "files.dbChanging"
}

const readTimeout = 30000
const initial: View = { table: 0, offset: 0 }

// The main header and both alternating checkpoint headers are each 4 KiB.
// A rewrite can preserve both file size and HTTP Last-Modified.
const headerSize = 3 * 4096

async function checkpoint(url: string, signal: AbortSignal) {
  const response = await fetch(url, {
    headers: { Range: `bytes=0-${headerSize - 1}` },
    cache: "no-store", mode: "same-origin", redirect: "error", signal,
  })
  if (response.status !== 206 || Number(response.headers.get("Content-Length")) !== headerSize) {
    await response.body?.cancel()
    throw new Error("Missing DuckDB headers")
  }
  const bytes = new Uint8Array(await response.arrayBuffer())
  if (bytes.length !== headerSize) throw new Error("Incomplete DuckDB headers")
  return { bytes, range: response.headers.get("Content-Range") }
}

async function readPage(source: string | Uint8Array, selection: Selection, signal: AbortSignal, show: (view: View) => void) {
  const { openDatabase } = await import("./duckdb")
  for (let attempt = 0; attempt < 2; attempt++) {
    signal.throwIfAborted()
    const url = typeof source === "string" ? new URL(source, window.location.href) : undefined
    // The worker makes its own HTTP requests outside fetch's no-store policy.
    url?.searchParams.set("duckdb_read", crypto.randomUUID())
    const before = url && await checkpoint(url.href, signal)
    signal.throwIfAborted()
    const worker = new AbortController()
    const stop = () => worker.abort()
    signal.addEventListener("abort", stop, { once: true })
    let view = initial
    try {
      const { tables, limited, page } = await openDatabase(url?.href ?? source, worker.signal)
      signal.throwIfAborted()
      const index = tables.findIndex(({ schema, name }) =>
        schema === selection.target?.schema && name === selection.target.name)
      const table = Math.max(0, index)
      const offset = index < 0 ? 0 : selection.offset
      view = { catalog: { tables, limited }, table, offset }
      if (tables.length && selection.sql && index < 0) {
        // A WHERE shorthand belongs to its original table, never the fallback.
        view = { ...view, error: "files.dbMissingTable" }
      } else if (tables.length) {
        // Phone bytes stay fixed for this read. A PC URL can still change, so
        // publish its catalog only after the rewrite check below.
        if (!url) show(view)
        const data = await page(table, offset, selection.sql, selection.stats)
        signal.throwIfAborted()
        // A shorter replacement can leave the requested page beyond the end.
        view = offset && !data.rows.length
          ? { ...view, offset: 0, page: await page(table, 0, selection.sql, selection.stats) }
          : { ...view, page: data }
      }
    } catch (cause) {
      if (selection.sql && view.catalog) {
        const detail = cause instanceof Error ? cause.message.slice(0, 500) : undefined
        view = { ...view, error: "files.dbQueryError", detail }
      } else {
        view = { ...view, error: view.catalog ? "files.dbPageError" : "files.dbError" }
      }
    } finally {
      signal.removeEventListener("abort", stop)
      stop()
    }
    signal.throwIfAborted()
    if (url && before) {
      const after = await checkpoint(url.href, signal)
      if (before.range !== after.range || before.bytes.some((value, i) => value !== after.bytes[i])) continue
    }
    return view
  }
  return { ...initial, error: "files.dbChanging" } as const
}

export function useDuckDBPage(source: string | Uint8Array) {
  const [selection, select] = useState<Selection>({ offset: 0, sql: "", stats: false })
  const [editorOpen, setEditorOpen] = useState(false)
  const [draft, setDraft] = useState<string>()
  const [view, setView] = useState<View>(initial)

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    const show = (next: View) => { if (!signal.aborted) setView(next) }
    const timer = setTimeout(() => {
      controller.abort()
      setView(current => ({ ...current, page: undefined, error: "files.dbTimeout" }))
    }, readTimeout)
    void readPage(source, selection, signal, show)
      .then(show, () => show({ ...initial, error: "files.dbError" }))
      .finally(() => clearTimeout(timer))
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [source, selection])

  const selected = view.catalog?.tables[view.table] ?? selection.target
  const editor = draft ?? (selected ? defaultSQL(selected) : "")

  function goTo(index: number, offset: number, sql = selection.sql, stats = selection.stats) {
    setView({ catalog: view.catalog, table: index, offset })
    select({ target: view.catalog?.tables[index] ?? selection.target, offset, sql, stats })
  }

  function reset(index = view.table) {
    setDraft(undefined)
    goTo(index, 0, "")
  }

  function retry() {
    setView({ ...view, error: undefined, detail: undefined })
    select({ ...selection })
  }

  return {
    ...view, goTo, retry, reset, editorOpen, setEditorOpen, editor, setDraft,
    sql: selection.sql, stats: selection.stats,
    run: () => goTo(view.table, 0, editor.trim()),
    toggleStats: () => goTo(view.table, view.offset, selection.sql, !selection.stats),
  }
}
