import type { RemoteLink } from "./link"
import type { RPCOptions } from "./client"
import { OpFileChunk, OpFiles, OpGeneratedImageChunk, OpGoalVerificationReceipt, OpInputImageChunk, type RemoteRequest, type WorkspaceFile } from "./rpc"
import type { GoalVerification } from "../../../frontend/src/lib/goal-verification"
import { documentFormat, hasDuckDBHeader, isDatabasePath } from "../../../frontend/src/lib/documents/kind"
import { audioPreviewMime } from "../../../frontend/src/lib/audio-preview"
import type { FileLocation, FileView } from "../../../frontend/src/lib/types"

// One response is one directory or one search. A long path may leave room for
// only one entry per sealed frame, so the phone follows every page. A listing
// that never finishes is an error, not a shorter tree.
const maxListPages = 2000
const maxListRestarts = 2
export const maxPhoneFileBytes = 32 * 1024 * 1024
export const maxInlinePreviewBytes = 8 * 1024 * 1024

export class RemoteFileError extends Error {
  constructor(readonly code: string, message: string) {
    super(message)
  }
}

export async function listWorkspaceFiles(
  link: RemoteLink,
  threadId: string,
  directory = "",
  query = "",
): Promise<WorkspaceFile[]> {
  return (await listWorkspaceView(link, threadId, directory, query)).files
}

export async function listWorkspaceView(
  link: RemoteLink, threadId: string, directory = "", query = "", location?: FileLocation,
  signal?: AbortSignal,
): Promise<{ files: WorkspaceFile[]; view?: FileView }> {
  const files: WorkspaceFile[] = []
  const seen = new Set<string>()
  let cursor = ""
  let view: FileView | undefined
  let root = location?.root
  let pages = 0
  let restarts = 0
  while (pages < maxListPages) {
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError")
    const req: Omit<RemoteRequest, "v" | "id"> = {
      op: OpFiles,
      thread_id: threadId,
      cursor: cursor || undefined,
      directory: directory || undefined,
      text: query || undefined,
      ...(location?.scope === "project" ? { file_scope: location.scope } : {}),
      ...(root ? { file_root: root } : {}),
    }
    const resp = await (signal ? link.rpc(req, { signal }) : link.rpc(req))
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError")
    if (!resp.ok && resp.code === "file_listing_changed" && cursor && restarts < maxListRestarts) {
      // A later page found a different inventory. Start again with the same
      // root and scope, including paths before the old continuation cursor.
      files.length = 0
      seen.clear()
      cursor = ""
      pages = 0
      restarts++
      continue
    }
    if (!resp.ok) throw new RemoteFileError(resp.code || "remote_error", resp.error || "file listing failed")
    pages++
    if ((resp.file_view && !validRoot(resp.file_view.root)) || (location?.scope === "project" && !resp.file_view) ||
      ((root || cursor) && resp.file_view?.root !== root)) {
      throw new RemoteFileError("file_root_changed", "File directory changed; refresh the file list")
    }
    view = resp.file_view
    root = view?.root
    for (const file of resp.files ?? []) {
      if (seen.has(file.path)) throw new Error("file listing repeated an entry")
      seen.add(file.path)
      files.push(file)
    }
    if (!resp.more) return { files, view }
    if (!resp.next || resp.next === cursor) throw new Error("file listing cursor did not advance")
    cursor = resp.next
  }
  throw new Error("file listing has too many pages")
}

export async function readWorkspaceFile(
  link: RemoteLink,
  threadId: string,
  path: string,
  options?: {
    signal: AbortSignal
    onProgress?: (loaded: number, total: number) => void
    onSlow?: () => void
  },
  location?: FileLocation,
): Promise<{ bytes: Uint8Array<ArrayBuffer>; mime: string }> {
  return readFileChunks(link, path, workspaceFileRequest(threadId, path, location), maxPhoneFileBytes, options)
}

function validRoot(root: unknown): root is string {
  return typeof root === "string" && root.length > 0
}

function workspaceFileRequest(threadId: string, path: string, location?: FileLocation) {
  return {
    op: OpFileChunk, thread_id: threadId, file_path: path,
    ...(location?.scope === "project" ? { file_scope: location.scope } : {}),
    ...(location?.root ? { file_root: location.root } : {}),
  }
}

export function readWorkspaceFileChunk(link: RemoteLink, threadId: string, path: string, offset: number,
  location: FileLocation, signal: AbortSignal) {
  return readValidatedChunk(link, path, workspaceFileRequest(threadId, path, location), offset, { signal })
}

async function readValidatedChunk(link: RemoteLink, id: string, request: Omit<RemoteRequest, "before" | "v" | "id">,
  offset: number, options?: RPCOptions, maxBytes = Infinity) {
  options?.signal?.throwIfAborted()
  const resp = await link.rpc({ ...request, before: offset }, options)
  options?.signal?.throwIfAborted()
  const chunk = resp.file_chunk
  if (!resp.ok || !chunk) throw new RemoteFileError(resp.code || "remote_error", resp.error || "file read failed")
  const root = resp.file_view?.root
  if ((resp.file_view && !validRoot(root)) || (request.file_scope === "project" && !root) ||
    (request.file_root && root !== request.file_root)) {
    throw new RemoteFileError("file_root_changed", "File directory changed; refresh the file list")
  }
  if (chunk.path !== id || chunk.offset !== offset || !Number.isSafeInteger(offset) || offset < 0 ||
    !Number.isSafeInteger(chunk.size) || chunk.size < 0 ||
    (chunk.modified !== undefined && typeof chunk.modified !== "string")) {
    throw new Error("file changed while reading")
  }
  if (chunk.size > maxBytes) throw new RemoteFileError("file_too_large", "file exceeds the phone read limit")
  if (typeof chunk.data !== "string" || chunk.data.length > 48 * 1024 || typeof chunk.mime !== "string") {
    throw new Error("file chunk is incomplete")
  }
  const bytes = base64Bytes(chunk.data)
  if (chunk.next_offset !== offset + bytes.length || chunk.next_offset > chunk.size ||
    chunk.more !== (chunk.next_offset < chunk.size)) throw new Error("file chunk is incomplete")
  if (chunk.more && bytes.length === 0) throw new Error("file chunk made no progress")
  return { ...chunk, bytes, root }
}

export async function readGeneratedImage(link: RemoteLink, threadId: string, imageId: string, signal: AbortSignal): Promise<Blob> {
  const { bytes, mime } = await readFileChunks(link, imageId,
    { op: OpGeneratedImageChunk, thread_id: threadId, image_id: imageId }, maxInlinePreviewBytes, { signal })
  if (!["image/png", "image/jpeg", "image/webp"].includes(mime) || bytes.length === 0) {
    throw new RemoteFileError("image_invalid_response", "invalid generated image")
  }
  return new Blob([bytes], { type: mime })
}

export async function readInputImage(link: RemoteLink, threadId: string, imageId: string, signal: AbortSignal): Promise<Blob> {
  const { bytes, mime } = await readFileChunks(link, imageId,
    { op: OpInputImageChunk, thread_id: threadId, image_id: imageId }, maxInlinePreviewBytes, { signal })
  if (!bytes.length || previewKind("", mime, bytes.length) !== "image") {
    throw new RemoteFileError("image_invalid_response", "invalid input image")
  }
  return new Blob([bytes], { type: mime })
}

export type GoalReceiptReference = GoalVerification & { threadId: string; turnId: string; completionSeq: number }

export async function readGoalVerificationReceipt(link: RemoteLink, ref: GoalReceiptReference, signal: AbortSignal) {
  const { bytes, mime } = await readFileChunks(link, `${ref.turnId}:${ref.completionSeq}`, {
    op: OpGoalVerificationReceipt, thread_id: ref.threadId,
    expected_turn_id: ref.turnId, from_event_seq: ref.completionSeq,
  }, maxInlinePreviewBytes, { signal, dropOnTimeout: false })
  if (mime !== "application/json") throw new Error("invalid goal verification receipt content type")
  const body = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(bytes)) as Record<string, unknown> | null
  if (body?.call_id !== ref.callId || body.result_seq !== ref.resultSeq || body.exit_code !== 0 ||
    typeof body.command !== "string" || !body.command.trim() ||
    (body.stdout !== undefined && typeof body.stdout !== "string") ||
    (body.stderr !== undefined && typeof body.stderr !== "string") ||
    (body.truncated !== undefined && typeof body.truncated !== "boolean")) {
    throw new Error("goal verification receipt does not match the saved completion")
  }
  return { command: body.command, stdout: body.stdout ?? "", stderr: body.stderr ?? "", truncated: body.truncated === true }
}

async function readFileChunks(link: RemoteLink, id: string, request: Omit<RemoteRequest, "before" | "v" | "id">, maxBytes: number, options?: {
  signal: AbortSignal
  onProgress?: (loaded: number, total: number) => void
  onSlow?: () => void
  dropOnTimeout?: boolean
}): Promise<{ bytes: Uint8Array<ArrayBuffer>; mime: string }> {
  const signal = options?.signal
  const rpcOptions = options && { signal, onSlow: options.onSlow,
    ...(options.dropOnTimeout === undefined ? {} : { dropOnTimeout: options.dropOnTimeout }) }
  let assembled: Uint8Array<ArrayBuffer> | undefined
  let modified: string | undefined
  let offset = 0
  let mime = "application/octet-stream"
  for (;;) {
    const chunk = await readValidatedChunk(link, id, request, offset, rpcOptions, maxBytes)
    signal?.throwIfAborted()
    if (assembled && (chunk.size !== assembled.length || chunk.mime !== mime || chunk.modified !== modified ||
      chunk.root !== request.file_root)) throw new Error("file changed while reading")
    if (!assembled) {
      if (chunk.root) request = { ...request, file_root: chunk.root }
      modified = chunk.modified
      assembled = new Uint8Array(chunk.size)
      mime = chunk.mime
    }
    assembled.set(chunk.bytes, offset)
    offset = chunk.next_offset
    options?.onProgress?.(offset, chunk.size)
    signal?.throwIfAborted()
    if (!chunk.more) return { bytes: assembled, mime }
  }
}

function base64Bytes(data: string): Uint8Array {
  const raw = atob(data)
  const out = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i)
  return out
}

export type PreviewKind = "text" | "image" | "audio" | "pdf" | "download" | "document" | "duckdb"

export function previewKind(name: string, mime: string, size: number, bytes?: Uint8Array): PreviewKind {
  if (isDatabasePath(name)) {
    return size <= maxPhoneFileBytes && bytes && hasDuckDBHeader(bytes) ? "duckdb" : "download"
  }
  if (documentFormat(name)) return size <= maxInlinePreviewBytes ? "document" : "download"
  const kind = mime.toLowerCase()
  if (audioPreviewMime(name, kind)) return size <= maxPhoneFileBytes ? "audio" : "download"
  if (["image/png", "image/jpeg", "image/gif", "image/webp"].includes(kind)) {
    return size <= maxPhoneFileBytes ? "image" : "download"
  }
  if (size > maxInlinePreviewBytes) return "download"
  if (kind === "application/pdf") return "pdf"
  if (kind.startsWith("text/") || ["application/json", "application/xml", "application/javascript"].includes(kind) ||
    /\.(md|markdown|mdx|csv|tsv|json|ya?ml|xml|svg|go|py|tsx?|jsx?|css|html?)$/i.test(name)) return "text"
  return "download"
}
