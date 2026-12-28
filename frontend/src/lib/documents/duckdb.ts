import { AsyncDuckDB, DuckDBDataProtocol, VoidLogger } from "@duckdb/duckdb-wasm"
import workerURL from "@duckdb/duckdb-wasm/dist/duckdb-browser-base.worker.js?url"
import wasmURL from "@duckdb/duckdb-wasm/dist/duckdb-base.wasm?url"
import { identifier, querySource, tableName } from "./duckdb-sql"

const maxTables = 1000
const maxColumns = 64
const maxCharacters = 512
const pageSize = 50

export async function openDatabase(source: string | Uint8Array, signal: AbortSignal) {
  signal.throwIfAborted()
  const worker = new Worker(workerURL)
  const db = new AsyncDuckDB(new VoidLogger(), worker)
  signal.addEventListener("abort", () => { void db.terminate() }, { once: true })
  await db.instantiate(new URL(wasmURL, window.location.href).href)
  await db.open({
    spill: false,
    opfs: { disabled: true },
    // Both switches matter. Leaving forceFullHTTPReads at its default skips the range probe.
    filesystem: { forceFullHTTPReads: false, allowFullHTTPReads: false, reliableHeadRequests: true },
  })
  if (typeof source === "string") {
    const url = new URL(source, window.location.href)
    if (url.origin !== window.location.origin) throw new Error("Invalid workspace URL")
    await db.registerFileURL("preview.duckdb", url.href, DuckDBDataProtocol.HTTP, false)
  } else {
    // The worker takes ownership of the buffer. Keep the phone download intact.
    await db.registerFileBuffer("preview.duckdb", source.slice())
  }
  const connection = await db.connect()
  await connection.query(`
    SET memory_limit='128MB';
    SET autoinstall_known_extensions=false;
    SET autoload_known_extensions=false;
    SET allowed_paths=['preview.duckdb', 'preview.duckdb.wal'];
    SET enable_external_access=false;
    ATTACH 'preview.duckdb' AS preview (READ_ONLY);
    USE preview;
    SET lock_configuration=true
  `)
  const catalog = await connection.query(`
    SELECT schema_name, table_name FROM duckdb_tables()
    WHERE database_name='preview' AND NOT internal
    ORDER BY schema_name, table_name LIMIT ${maxTables + 1}
  `)
  const tables = catalog.toArray().slice(0, maxTables).map((row) => ({
    schema: String(row.schema_name), name: String(row.table_name),
  }))

  async function page(index: number, offset: number, sql = "", stats = false) {
    const table = tables[index]
    const base = tableName(table)
    const from = sql ? querySource(table, sql) : base
    const description = await connection.query(`DESCRIBE SELECT * FROM ${from}`)
    const columns = description.toArray().slice(0, maxColumns).map((row) => ({
      name: String(row.column_name), type: String(row.column_type),
    }))
    // One aggregate over the entire result, before any display limits or
    // string conversion. Keep 64-bit counts exact across the Arrow boundary.
    const counts = ["count(*)::VARCHAR AS n"]
    if (sql) counts.push(`(SELECT count(*) FROM ${base})::VARCHAR AS original`)
    if (stats) columns.forEach(({ name }, i) => {
      counts.push(`(count(*) - count(${identifier(name)}))::VARCHAR AS n${i}`)
    })
    const summary = (await connection.query(`SELECT ${counts.join(", ")} FROM ${from}`)).get(0)!
    const total = BigInt(summary.n)
    const tableTotal = sql ? BigInt(summary.original) : total
    const nulls = stats ? columns.map((_, i) => BigInt(summary[`n${i}`])) : undefined
    // Convert before Arrow serialization to keep exact decimal and integer text.
    // Synthetic aliases avoid collisions with JavaScript object properties.
    const fields = columns.map(({ name }, i) =>
      `left(CAST(${identifier(name)} AS VARCHAR), ${maxCharacters + 1}) AS c${i}`)
    const result = await connection.query(`
      SELECT ${fields.join(", ")} FROM ${from} LIMIT ${pageSize} OFFSET ${offset}
    `)
    const rows = result.toArray().map((row) => columns.map((_, i) => {
      const value: string | null = row[`c${i}`]
      if (value === null || value.length <= maxCharacters) return value
      const chars = Array.from(value)
      return chars.length > maxCharacters ? chars.slice(0, maxCharacters).join("") + "…" : value
    }))
    return {
      columns, rows, total, tableTotal, nulls, previous: Math.max(0, offset - pageSize),
      more: BigInt(offset + rows.length) < total, wide: description.numRows > maxColumns,
    }
  }
  return { tables, limited: catalog.numRows > maxTables, page }
}

export type Database = Awaited<ReturnType<typeof openDatabase>>
export type DatabasePage = Awaited<ReturnType<Database["page"]>>
