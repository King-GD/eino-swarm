export interface DesktopPeer {
  id: string
  name: string
  pub: string
  online: boolean
}

export interface DesktopPeerRoster {
  enabled: boolean
  online: boolean
  state: string
  devices: DesktopPeer[]
}

export interface PeerProject {
  id: string
  name: string
}

export type PeerTaskStatus = "idle" | "running" | "done" | "error" | "cancelled"

export interface PeerTask {
  status?: PeerTaskStatus
  id: string
  title: string
  project_id?: string
  archived: boolean
  last_active_at?: string
}

export interface PeerHistoryEntry {
  event_id?: number
  seq: number
  turn_id?: string
  kind: string
  text: string
  created_at?: string
  content_bytes?: number
  next_offset?: number
}

export interface PeerFileScope {
  scope: "project" | "task" | "inbox"
  project_id?: string
  thread_id?: string
}

export interface PeerFile {
  name: string
  path: string
  directory?: boolean
  size: number
  modified?: string
}

export interface PeerTransferredFile extends PeerFile {
  id: string
  sha256: string
  offset: number
  done: boolean
}

export interface PeerMessage {
  id: string
  source_device: string
  thread_id?: string
  text: string
  created_at?: string
}

export interface PeerDelegation {
  id: string
  status: string
  thread_id?: string
  turn_id?: string
  result?: string
  result_truncated?: boolean
  error?: string
}

export interface PeerDraft {
  id: string
  thread_id: string
  device_id: string
  device_name?: string
  title: string
  text: string
  project_id?: string
  created_at: string
  sent_at?: string
  sent?: boolean
}

export interface PeerCommandResults {
  projects: { projects: PeerProject[]; next_cursor?: string }
  tasks: { tasks: PeerTask[]; next_cursor?: string }
  history: { thread_id: string; events: PeerHistoryEntry[]; next_before?: number }
  files: { files: PeerFile[]; next_cursor?: string }
  message: { id: string; thread_id?: string; status: "stored" }
  delegate: PeerDelegation
  delegation: PeerDelegation
}

export function peerAPIPath(device: string) {
  return `/api/peers/${encodeURIComponent(device)}`
}

export function peerDownloadPath(device: string, scope: PeerFileScope, path: string) {
  const query = new URLSearchParams({ scope: scope.scope, path })
  if (scope.project_id) query.set("project_id", scope.project_id)
  if (scope.thread_id) query.set("thread_id", scope.thread_id)
  return `${peerAPIPath(device)}/file?${query}`
}

export function peerInboxDownloadPath(path: string) {
  return `/api/peers/inbox/file?${new URLSearchParams({ path })}`
}
