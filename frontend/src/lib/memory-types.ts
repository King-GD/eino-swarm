export interface MemoryEntries {
  text: string
  entries: string[]
  records?: NoteRecord[]
  chars: number
  /** The prompt budget. Memory rides in every turn's system prompt, so the
   *  panel shows how much of it is spent. */
  limit: number
  /** Identifies this exact content. The editor sends it back on save so a
   *  review that landed in between is refused rather than overwritten. */
  rev: string
}

export interface NoteRecord {
  id: string
  text: string
  generated: boolean
  created_at?: string
  updated_at?: string
  activations: number
  last_activated_at?: string
  views: number
  last_viewed_at?: string
}

export interface SkillOrigin {
  project_id: string
  name: string
  digest: string
  /** current, update, local, diverged, or missing. Filled by the server. */
  status?: "current" | "update" | "local" | "diverged" | "missing"
  project_name?: string
}

export interface SkillInfo {
  views?: number
  last_viewed_at?: string
  /** Characters this skill's index line adds to every prompt that lists it. */
  index_chars?: number
  /** Characters each skill_view of this skill adds. */
  body_chars?: number
  name: string
  description: string
  updated_at: string
  /** Set when this skill was copied from another project. */
  origin?: SkillOrigin
}

export interface ExternalSkillInfo {
  name: string
  description: string
  updated_at: string
}

export interface ExternalSkill extends ExternalSkillInfo {
  body: string
}

export interface SkillCopyHit {
  from: string
  name: string
  project_id: string
}

export interface SkillCopySkip {
  name: string
  error: string
  code?: string
}

export interface SkillIndexCost {
  listed: number
  chars: number
  /** The part of chars that comes from skills no agent has opened. */
  unviewed_chars: number
}

export interface SkillCopyResult {
  copied: SkillCopyHit[]
  skipped: SkillCopySkip[]
}

export interface Skill extends SkillInfo {
  body: string
}

export interface ProjectMemory {
  /** Supplied by the current memory configuration. */
  skill_stale_days?: number
  dir: string
  /** False when either the project or the global setting has memory off. */
  enabled: boolean
  memory: MemoryEntries
  skills: SkillInfo[]
  /** What the listed skills add to every prompt carrying the index. */
  skill_index?: SkillIndexCost
  /** True when a same-subject family is still on disk. Folding is a click,
   *  not a side effect of opening the tab. */
  needs_tidy?: boolean
}

export type MemoryNotify = "off" | "on" | "verbose"

export interface MemorySettings {
  relevant_context?: boolean
  enabled: boolean
  auto_review: boolean
  auto_dream?: boolean
  char_limit: number
  entry_max: number
  review_max_iterations: number
  /** Blank uses the background default. Other values are inherit, none, low, medium and high. */
  review_reasoning_effort?: string
  skills_index_max: number
  skill_stale_days?: number
  auto_prune_notes?: boolean
  note_prune_inactive_days?: number
  note_prune_max_uses?: number
  notifications: MemoryNotify | string
}
