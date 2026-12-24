export const duckdbEn = {
  "files.dbTable": "Table",
  "files.dbPrevious": "Previous page",
  "files.dbNext": "Next page",
  "files.dbRows": "Rows {start}–{end}",
  "files.dbEmptyTable": "This table is empty.",
  "files.dbEmpty": "No stored tables in this database.",
  "files.dbTablesLimit": "Showing the first {count} tables.",
  "files.dbColumnsLimit": "Showing the first {count} columns.",
  "files.dbError": "Cannot preview this DuckDB file. Check that it is complete, unencrypted and saved in a compatible format.",
  "files.dbRetry": "Retry",
  "files.dbTimeout": "DuckDB took too long to respond. Retry or open a smaller extract.",
  "files.dbPageError": "Could not read this table. Choose another table or retry.",
} as const

export const duckdbZh: Record<keyof typeof duckdbEn, string> = {
  "files.dbTable": "数据表",
  "files.dbPrevious": "上一页",
  "files.dbNext": "下一页",
  "files.dbRows": "第 {start}–{end} 行",
  "files.dbEmptyTable": "这张表没有数据。",
  "files.dbEmpty": "此数据库没有实体表。",
  "files.dbTablesLimit": "仅显示前 {count} 张表。",
  "files.dbColumnsLimit": "仅显示前 {count} 列。",
  "files.dbError": "无法预览此 DuckDB 文件。请检查文件是否完整、未加密且存储版本兼容。",
  "files.dbRetry": "重试",
  "files.dbTimeout": "DuckDB 读取超时。请重试或打开较小的数据子集。",
  "files.dbPageError": "无法读取这张表。请选择其他表或重试。",
}
