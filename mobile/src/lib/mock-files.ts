import type { FileChunk } from "./rpc"
import { previewAudioBytes } from "../../../frontend/e2e/fixtures/preview-audio"
import { zipStore } from "../../../frontend/src/lib/documents/zip-store"

// The same decodable 1200×800 PNG used by the desktop file-preview E2E.
// Keep this binary intact: a text encoder would corrupt the downloaded image.
const landscapeBase64 = [
  "iVBORw0KGgoAAAANSUhEUgAABLAAAAMgCAIAAAC8ggxVAAAPeElEQVR42u3XMRHAIBAAQaQgJCUaEIGYVChBSDSkpUUBNn7md2YVXHfl3wcAAICEigQAAACG",
  "EAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQA",
  "AMAQAgAAYAgBAAAwhAAAABhCAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAM",
  "IQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAgCFUAQAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBAC",
  "AABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAGAIAQAAMIQAAAAYQgAAAAwhAAAA",
  "hhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEE",
  "AAAwhCoAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAA",
  "AAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQ",
  "AgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAA",
  "AIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAgCEEAADAEAIAAGAI",
  "AQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAA",
  "AAwhAAAAhhAAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAAIQYwrk+AAAAEjKEAAAAhhAAAABDCAAAgCEE",
  "AADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAA",
  "MIQAAAAYQgAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMI",
  "AACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAIAhlAAAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAA",
  "ABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAh",
  "BAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAMIQqAAAAGEIA",
  "AAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAA",
  "QwgAAIAhBAAAwBACAABgCAEAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQA",
  "AAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAACGUAUAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAA",
  "gCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAACAIQQAAMAQAgAAYAgBAAAwhAAAABhC",
  "AAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAA",
  "wBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAxBjCNl4AAAASMoQAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgB",
  "AAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAA",
  "QwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBAC",
  "AABgCAEAADCEAAAAGEIAAAAMIQAAgCGUAAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAA",
  "AIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAI",
  "AQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAAAwhCoAAAAYQgAAAAwhAAAAhhAA",
  "AABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADA",
  "EAIAAGAIAQAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEA",
  "AACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAAIZQBQAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAA",
  "YAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQ",
  "AAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAADAEAIAAGAIAQAA",
  "MIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAADEGML6dAAAABIyhAAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIA",
  "AAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAABDCAAAgCEEAADA",
  "EAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQA",
  "AAAYQgAAAAwhAACAIZQAAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAA",
  "gCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhC",
  "AAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAADCEKgAAABhCAAAADCEAAACGEAAAAEMIAACAIQQA",
  "AMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAABhCAAAADCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAM",
  "IQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgA",
  "AIAhBAAAwBACAABgCAEAADCEAAAAhlAFAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAA",
  "GEIAAAAMIQAAAIYQAAAAQwgAAIAhBAAAwBACAABgCAEAADCEAAAAGEIAAAAMIQAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEE",
  "AADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAABDCAAAgCEEAADAEAIAAGAIAQAAMIQAAAAYQgAAAAwhAAAAhhAAAMAQAgAAYAgBAAAwhAAAABhCAAAA",
  "DCEAAACGEAAAAEMIAACAIQQAAMAQAgAAYAgBAAAwhAAAAIRwAZ1FlbP291N3AAAAAElFTkSuQmCC",
].join("")
const landscapeBytes = Uint8Array.from(atob(landscapeBase64), (char) => char.charCodeAt(0))

// Decodable 512×4096 PNG with alternating bands for the long-image scroll case.
const tallImageBase64 = [
  "iVBORw0KGgoAAAANSUhEUgAAAgAAABAAAQMAAAA+98teAAAABlBMVEUML19Um9qdXDDiAAADBElEQVR42u3aQQ0AMAwDsfInvUHY",
  "49TPZAM4AFFmAAAAAAAAAAAAAAAAlp1IQEBAQEBAQEBAQEBAQEDg/wAAAADAiw1FQEBAQEBAQEBAQEBAQEDA/wAAAACobCgCAgIC",
  "AgICAgICAgICAgL+BwAAAEBlQxEQEBAQEBAQEBAQEBAQEPA/AAAAACobioCAgICAgICAgICAgICAgP8BAAAAUNlQBAQEBAQEBAQE",
  "BAQEBAQE/A8AAACAyoYiICAgICAgICAgICAgICDgfwAAAABUNhQBAQEBAQEBAQEBAQEBAQH/AwAAAKCyoQgICAgICAgICAgICAgI",
  "CPgfAAAAAJUNRUBAQEBAQEBAQEBAQEBAwP8AAAAAqGwoAgICAgICAgICAgICAgIC/gcAAABAZUMREBAQEBAQEBAQEBAQEBDwPwAA",
  "AAAqG4qAgICAgICAgICAgICAgID/AQAAAFDZUAQEBAQEBAQEBAQEBAQEBPwPAAAAgMqGIiAgICAgICAgICAgICAg4H8AAAAAVDYU",
  "AQEBAQEBAQEBAQEBAQEB/wMAAACgsqEICAgICAgICAgICAgICAj4HwAAAACVDUVAQEBAQEBAQEBAQEBAQMD/AAAAAKhsKAICAgIC",
  "AgICAgICAgICAv4HAAAAQGVDERAQEBAQEBAQEBAQEBAQ8D8AAAAAKhuKgICAgICAgICAgICAgICA/wEAAABQ2VAEBAQEBAQEBAQE",
  "BAQEBAT8DwAAAIDKhiIgICAgICAgICAgICAgIOB/AAAAAFQ2FAEBAQEBAQEBAQEBAQEBAf8DAAAAoLKhCAgICAgICAgICAgICAgI",
  "+B8AAAAAlQ1FQEBAQEBAQEBAQEBAQEDA/wAAAACobCgCAgICAgICAgICAgICAgL+BwAAAEBlQxEQEBAQEBAQEBAQEBAQEPA/AAAA",
  "ACobioCAgICAgICAgICAgICAgP8BAAAAUNlQBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBASW",
  "Axfzcx3jJP7QngAAAABJRU5ErkJggg==",
].join("")

const inspection = [
  "# Inspection document",
  "",
  "Readable paragraph with **important conditions** and `inline code`.",
  "",
  "| State | Observation |",
  "| --- | --- |",
  "| Ready | Original content remains unchanged |",
  "",
  "```go",
  'const value = "preserved"',
  "```",
  "",
  ...Array.from({ length: 40 }, (_, i) => `Paragraph ${i + 1}: ${"This document stays readable when its text is enlarged. ".repeat(3)}`),
].join("\n")
const textFile = (text: string, mime: string) => ({ bytes: new TextEncoder().encode(text), mime })

type MockFile = { bytes: Uint8Array; mime: string; fixture?: URL }

const outputFiles: Record<string, MockFile> = {
  "outputs/report.md": textFile("# Verified output\n\n> A finding\n\n- First result\n", "text/markdown"),
  "outputs/sample.go": textFile('package main\n\nconst value = "hello"\n', "text/plain"),
  "outputs/inspection.md": textFile(inspection, "text/markdown"),
  "outputs/landscape.png": { bytes: landscapeBytes, mime: "image/png" },
}

const mockFileChunkBytes = 36 * 1024
export const largeLandscapePath = "outputs/large-landscape.png"
export const epubPath = "outputs/reading-test.epub"

function mockEpub() {
  const titles = ["The arrival", "The garden", "The lantern"]
  return zipStore([
    { name: "mimetype", data: "application/epub+zip" },
    { name: "META-INF/container.xml", data: '<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>' },
    {
      name: "book.opf",
      data: `<package xmlns="http://www.idpf.org/2007/opf"><manifest>${titles.map((_, i) => `<item id="chapter${i}" href="chapter${i}.xhtml" media-type="application/xhtml+xml"/>`).join("")}</manifest><spine>${titles.map((_, i) => `<itemref idref="chapter${i}"/>`).join("")}</spine></package>`,
    },
    ...titles.map((title, i) => ({
      name: `chapter${i}.xhtml`,
      data: `<html><head><title>${title}</title><style>p { font-size: 18px; line-height: 29.7px }</style></head><body><h1>${title}</h1>${i === 0
        ? Array.from({ length: 35 }, (_, n) => `<p>Passage ${n + 1}. The train followed the river into the valley while the afternoon light faded from the fields.</p>`).join("")
        : `<p>From the window, they could see the old road.</p>`}</body></html>`,
    })),
  ])
}

export function mockOutputFiles(search = location.search): Record<string, MockFile> {
  const scenario = new URLSearchParams(search).get("file-preview")
  if (scenario === "duckdb") return {
    ...outputFiles,
    "outputs/records.duckdb": {
      bytes: new Uint8Array(), mime: "application/octet-stream",
      fixture: new URL("../../../frontend/e2e/fixtures/preview.duckdb", import.meta.url),
    },
  }
  if (scenario === "audio") return {
    ...outputFiles,
    "outputs/recording.wav": { bytes: previewAudioBytes(), mime: "application/octet-stream" },
    "outputs/broken.wav": textFile("Invalid recording", "audio/wav"),
  }
  if (scenario === "streaming") return {
    ...outputFiles,
    "outputs/中文朗读.m4a": {
      bytes: new Uint8Array(), mime: "video/mp4",
      fixture: new URL("../../../frontend/e2e/fixtures/preview-recording.m4a", import.meta.url),
    },
    "outputs/clip.mp4": {
      bytes: new Uint8Array(), mime: "video/mp4",
      fixture: new URL("../../../frontend/e2e/fixtures/preview-clip.mp4", import.meta.url),
    },
    "outputs/long-recording.wav": { bytes: previewAudioBytes(2250), mime: "audio/wav" },
  }
  if (scenario === "epub") return { ...outputFiles, [epubPath]: { bytes: mockEpub(), mime: "application/epub+zip" } }
  if (scenario === "tall-image") {
    const bytes = Uint8Array.from(atob(tallImageBase64), (char) => char.charCodeAt(0))
    return { ...outputFiles, "outputs/tall.png": { bytes, mime: "image/png" } }
  }
  if (scenario !== "large-image") return outputFiles

  // Insert a valid private ancillary PNG chunk before IEND. This crosses the
  // old inline size limit without requiring a multi-megabyte checked-in file.
  const padding = 9 * 1024 * 1024
  const iend = landscapeBytes.length - 12
  const bytes = new Uint8Array(landscapeBytes.length + padding + 12)
  const view = new DataView(bytes.buffer)
  bytes.set(landscapeBytes.subarray(0, iend))
  view.setUint32(iend, padding)
  bytes.set(new TextEncoder().encode("paDd"), iend + 4)
  view.setUint32(iend + 8 + padding, 0x3a0d188b) // CRC32 of "paDd" and the zero-filled payload.
  bytes.set(landscapeBytes.subarray(iend), iend + padding + 12)
  return { ...outputFiles, [largeLandscapePath]: { bytes, mime: "image/png" } }
}

export async function mockFileChunk(
  files: ReturnType<typeof mockOutputFiles>,
  path: string,
  offset: number,
): Promise<FileChunk | undefined> {
  const file = files[path]
  if (!file) return undefined
  if (path === largeLandscapePath && (offset === 16 * mockFileChunkBytes || offset === 128 * mockFileChunkBytes)) {
    // Leave time to observe both intermediate progress values on real screens.
    const delay = Number(new URLSearchParams(location.search).get("file-preview-delay")) || 1500
    await new Promise((resolve) => setTimeout(resolve, delay))
  }
  const contents = file.fixture ? new Uint8Array(await (await fetch(file.fixture)).arrayBuffer()) : file.bytes
  const bytes = contents.subarray(offset, offset + mockFileChunkBytes)
  const next = offset + bytes.length
  return {
    path, name: path.split("/").at(-1)!, size: contents.length, mime: file.mime,
    offset, next_offset: next, data: btoa(String.fromCharCode(...bytes)), more: next < contents.length,
  }
}

/** One complete directory, or every match. The root is only the outputs folder. */
export function mockListedFiles(
  files: ReturnType<typeof mockOutputFiles>,
  directory = "",
  text = "",
  folders = ["outputs"],
) {
  const rows = [
    ...folders.map((path) => ({ path, name: path, size: 0, dir: true, modified: "", uploaded: false })),
    ...Object.entries(files).map(([path, file]) => ({
      path, name: path.split("/").at(-1)!, size: file.bytes.length, dir: false, modified: "", uploaded: false,
    })),
  ]
  const query = text.trim().toLowerCase()
  if (query) return rows.filter((file) => file.path.toLowerCase().includes(query))
  const prefix = directory ? `${directory}/` : ""
  return rows.filter((file) => file.path.startsWith(prefix) && !file.path.slice(prefix.length).includes("/") && file.path.length > prefix.length)
}

export function mockScopedFiles(project: boolean, search: string) {
  const text = (value: string) => ({ bytes: new TextEncoder().encode(value), mime: "text/plain" })
  const files: ReturnType<typeof mockOutputFiles> = project
    ? { "report.txt": text("Shared project file") }
    : { "results/report.txt": text("Current task deliverable"), "work/draft.txt": text("Current task draft") }
  if (!project && new URLSearchParams(search).get("history") === "file-links") {
    files["work/report.txt"] = text("Working copy of report")
  }
  return {
    files,
    folders: project ? [".zwai-tasks"] : ["results", "work", "uploads"],
    view: { root: project ? "project-fixture-root" : "task-fixture-root", isolated: true, has_project: true },
  }
}
