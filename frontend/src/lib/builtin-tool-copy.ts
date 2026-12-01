import type { Locale } from "./i18n"
import type { ToolDescriptor } from "./types"

const chineseGroups = new Map([
  ["files", "文件"],
  ["shell", "命令行"],
  ["web", "联网"],
])

type ToolCopy = Pick<ToolDescriptor, "title" | "summary">

const chineseTools = new Map<string, ToolCopy>([
  ["read", {
    title: "读取文件",
    summary: "读取文本文件，较大的文件可分页读取。",
  }],
  ["write", {
    title: "写入文件",
    summary: "创建文件或覆盖现有文件。",
  }],
  ["edit", {
    title: "编辑文件",
    summary: "通过查找替换或应用补丁编辑文件。",
  }],
  ["exec", {
    title: "运行命令",
    summary: "运行 Shell 命令，支持管道和重定向。也可以列出目录、查找文件及搜索文件内容。",
  }],
  ["python_runner", {
    title: "运行 Python",
    summary: "运行一段 Python 代码。需要在 PATH 中能找到 Python。",
  }],
  ["screenshot", {
    title: "截图",
    summary: "截取屏幕画面。需要平台支持屏幕捕获。",
  }],
  ["web_search", {
    title: "网页搜索",
    summary: "在网上搜索信息。",
  }],
  ["web_fetch", {
    title: "获取网页",
    summary: "获取网页并提取其中的文本。",
  }],
])

export function builtinToolCopy(tool: ToolDescriptor, locale: Locale): ToolCopy {
  return (locale === "zh" ? chineseTools.get(tool.name) : undefined) ?? tool
}

export function builtinToolGroupTitle(group: string, locale: Locale): string {
  return (locale === "zh" ? chineseGroups.get(group) : undefined)
    ?? group.charAt(0).toUpperCase() + group.slice(1)
}
