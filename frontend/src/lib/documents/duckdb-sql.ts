export type DuckDBTable = { schema: string; name: string }

export function identifier(value: string): string {
  return '"' + value.replaceAll('"', '""') + '"'
}

export function tableName(table: DuckDBTable): string {
  return `${identifier(table.schema)}.${identifier(table.name)}`
}

export function defaultSQL(table: DuckDBTable): string {
  return `SELECT * FROM ${tableName(table)}`
}

// Pass SQL as one string to DuckDB's single-SELECT parser. Never splice user
// statements into the outer DESCRIBE, aggregate or bounded page query.
export function querySource(table: DuckDBTable, sql: string): string {
  if (sql.includes("\0")) throw new Error("Invalid SQL")
  const query = /^where\b/i.test(sql) ? `${defaultSQL(table)} ${sql}` : sql
  return `query('${query.replaceAll("'", "''")}')`
}

export function nullRate(count: bigint, total: bigint): string {
  if (!total) return "—"
  const rounded = (count * 10000n + total / 2n) / total
  if (rounded === 0n && count) return "<0.01%"
  if (rounded === 10000n && count < total) return ">99.99%"
  return `${Number(rounded) / 100}%`
}
