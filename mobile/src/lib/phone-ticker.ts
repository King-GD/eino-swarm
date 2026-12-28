import type { CompactBlock, PhoneTicker } from "./transcript"
import { flatten, jsonPreview } from "./tool-preview"
import { PROJECT_TOPIC_TOOL } from "./inbox-preview"
import { t } from "./i18n"

export function formatPhoneTicker(frame: PhoneTicker): string {
  switch (frame.kind) {
    case "planning":
      return t("thread.planningMoves")
    case "thinking":
      return frame.detail.trim() || t("thread.thinking")
    case "editing":
      return t("thread.workEditing", { name: frame.detail })
    case "reading":
      return t("thread.workReading", { name: frame.detail })
    case "exec":
      return t("thread.workExec", { name: frame.detail })
    default:
      return frame.detail
  }
}

export function toolTicker(block: CompactBlock): PhoneTicker {
  if (block.toolName === PROJECT_TOPIC_TOOL) return { kind: "using", detail: PROJECT_TOPIC_TOOL }
  if (block.toolProgress) return { kind: "using", detail: lastLine(block.toolProgress) }
  const name = block.toolName || ""
  const preview = jsonPreview(block.args) || jsonPreview(block.text)
  if (name === "read") {
    return { kind: "reading", detail: fileLeaf(preview) || name }
  }
  if (name === "edit" || name === "write") {
    return { kind: "editing", detail: fileLeaf(preview) || name }
  }
  if (name === "exec" || name === "python_runner") {
    return { kind: "exec", detail: flatten(preview) || name }
  }
  const detail = preview && preview !== name ? `${name}  ${preview}` : name
  return { kind: "using", detail }
}

function fileLeaf(path: string): string {
  const s = path.trim().replace(/\\/g, "/")
  if (!s) return ""
  const i = s.lastIndexOf("/")
  return i >= 0 ? s.slice(i + 1) : s
}

export function lastLine(text: string): string {
  const lines = text.split("\n").map((row) => row.trim()).filter(Boolean)
  return lines[lines.length - 1] ?? ""
}
