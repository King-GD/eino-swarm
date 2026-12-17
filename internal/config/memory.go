package config

import (
	"strings"
	"time"
)

const (
	DefaultDreamTimeout    = 15 * time.Second
	DefaultDreamInputBytes = 6000
	DefaultNotePruneDays   = 90
	NotePruneInterval      = 24 * time.Hour
)

// ReviewReasoningNone explicitly disables thinking for the turn review.
const ReviewReasoningNone = ReasoningNone

// MemoryConfig governs a project's memory: the notes carried into every turn
// and the skill documents the agents write for themselves.
//
// The character limit is the reason the rest of it works. Memory is injected
// into the system prompt, so an unbounded store would grow the prompt of every
// turn forever; a limit forces the agent to consolidate instead of accumulate.
type MemoryConfig struct {
	// Enabled turns the memory tools and the prompt sections on. Projects can
	// still opt out one at a time.
	Enabled bool `yaml:"enabled" json:"enabled"`
	// AutoReview runs a review after each completed turn, which is what makes
	// memory grow without anyone being asked to maintain it.
	AutoReview bool `yaml:"auto_review" json:"auto_review"`
	// AutoDream verifies a previously learned skill against later task receipts.
	AutoDream bool `yaml:"auto_dream" json:"auto_dream"`
	// Save false explicitly so a reload cannot undo a user opt-out.
	RelevantContext bool `yaml:"relevant_context" json:"relevant_context"`
	// CharLimit bounds MEMORY.md. A write that would exceed it fails with the
	// current entries attached, rather than silently dropping the oldest.
	CharLimit int `yaml:"char_limit" json:"char_limit"`
	// EntryMax bounds one always-loaded note: a durable fact, preference,
	// constraint or pointer. Workflow-specific prerequisites and execution
	// knowledge belong in skills.
	// Zero is repaired to the default; a value above CharLimit is clamped.
	EntryMax int `yaml:"entry_max" json:"entry_max"`
	// ReviewMaxIterations caps the reviewer's ReAct loop. It reads one
	// conversation and writes a handful of files; a high cap only buys a
	// runaway. The Memory panel's catalog tidy uses TidyIterations instead:
	// a whole index is more than one conversation.
	ReviewMaxIterations int `yaml:"review_max_iterations" json:"review_max_iterations"`
	// ReviewReasoningEffort is post-turn extraction's thinking level: blank
	// (the background default), inherit (the original turn's level), none
	// (disable thinking), low, medium or high. Unknown values are repaired to blank.
	ReviewReasoningEffort string `yaml:"review_reasoning_effort" json:"review_reasoning_effort"`
	// ReviewDeduplicateFeedback omits repeated fields from the turn reviewer's
	// aggregate refusal feedback. The experiment is off unless explicitly enabled.
	ReviewDeduplicateFeedback bool `yaml:"review_deduplicate_feedback,omitempty" json:"review_deduplicate_feedback,omitempty"`
	// SkillsIndexMax is how many skills the prompt lists. Only the name and
	// the one-line summary are listed, so the agent pays for the index and not
	// for every procedure it might not need.
	SkillsIndexMax int `yaml:"skills_index_max" json:"skills_index_max"`
	// SkillStaleDays marks a skill as a catalog-tidy candidate after this many
	// days without a view. It never deletes skills automatically.
	SkillStaleDays int `yaml:"skill_stale_days" json:"skill_stale_days"`
	// AutoPruneNotes archives inactive, low-use generated project notes.
	AutoPruneNotes bool `yaml:"auto_prune_notes" json:"auto_prune_notes"`
	// NotePruneInactiveDays is the minimum time since creation, edit or use.
	NotePruneInactiveDays int `yaml:"note_prune_inactive_days" json:"note_prune_inactive_days"`
	// NotePruneMaxUses is the inclusive lifetime sum of activations and views.
	NotePruneMaxUses int64 `yaml:"note_prune_max_uses" json:"note_prune_max_uses"`
	// Notifications is how chatty a completed review is in the transcript:
	// off (nothing), on (one line naming what changed), verbose (the line
	// plus a preview of the written text).
	Notifications string `yaml:"notifications" json:"notifications"`
}

// MemorySnapshot reads policy and limits consistently across live settings saves.
func (c *Config) MemorySnapshot() MemoryConfig {
	mu := c.mutex()
	mu.RLock()
	defer mu.RUnlock()
	return c.Memory
}

// NoteRetention returns the effective archive policy for enabled project memory.
func (m MemoryConfig) NoteRetention() NoteRetentionPolicy {
	days := m.NotePruneInactiveDays
	if days <= 0 {
		days = DefaultNotePruneDays
	}
	return NoteRetentionPolicy{Enabled: m.Enabled && m.AutoPruneNotes, InactiveDays: days, MaxUses: max(0, m.NotePruneMaxUses)}
}

// NoteRetentionPolicy is the normalized policy used by the retention worker.
type NoteRetentionPolicy struct {
	Enabled      bool
	InactiveDays int
	MaxUses      int64
}

func normalizeReviewReasoning(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), ReviewReasoningNone) {
		return ReviewReasoningNone
	}
	return NormalizeAuxiliaryReasoning(s)
}

// ReviewEffort is the review's level and whether it is the optional
// background default (see AuxiliaryEffort). Catalog tidy has its own policy.
func (m MemoryConfig) ReviewEffort(inherited string) (string, bool) {
	if normalizeReviewReasoning(m.ReviewReasoningEffort) == ReviewReasoningNone {
		return ReviewReasoningNone, false
	}
	return AuxiliaryEffort(m.ReviewReasoningEffort, inherited)
}

// ReviewIterations is the reviewer's iteration cap.
func (m MemoryConfig) ReviewIterations() int {
	if m.ReviewMaxIterations <= 0 {
		return DefaultReviewMaxIterations
	}
	return m.ReviewMaxIterations
}

// TidyIterations caps the Memory panel's catalog reviewer. A post-turn
// review reads one conversation; a tidy may open and merge many skills, so
// the conversation cap is a floor, not a ceiling.
func (m MemoryConfig) TidyIterations() int {
	n := m.ReviewMaxIterations
	if n <= 0 {
		n = DefaultReviewMaxIterations
	}
	if n < DefaultTidyMaxIterations {
		return DefaultTidyMaxIterations
	}
	return n
}

// Limit is the MEMORY.md character budget.
func (m MemoryConfig) Limit() int {
	if m.CharLimit <= 0 {
		return DefaultMemoryCharLimit
	}
	return m.CharLimit
}

// EntryLimit is the per-note cap the agent tools enforce. The Memory panel's
// editor still writes under the total budget: a person who pastes a longer
// note is spending their own prompt, not filling it by accident after a turn.
func (m MemoryConfig) EntryLimit() int {
	n := m.EntryMax
	if n <= 0 {
		n = DefaultMemoryEntryMax
	}
	if lim := m.Limit(); n > lim {
		return lim
	}
	return n
}

// IndexMax is how many skills the prompt lists.
func (m MemoryConfig) IndexMax() int {
	if m.SkillsIndexMax <= 0 {
		return DefaultSkillsIndexMax
	}
	return m.SkillsIndexMax
}

// StaleDays is the advisory inactivity threshold for catalog tidy.
func (m MemoryConfig) StaleDays() int {
	if m.SkillStaleDays <= 0 {
		return DefaultSkillStaleDays
	}
	return m.SkillStaleDays
}

const (
	MemoryNotifyOff     = "off"
	MemoryNotifyOn      = "on"
	MemoryNotifyVerbose = "verbose"
)

// NotifyLevel is how a completed review is announced. An unknown value is
// treated as the default rather than as silence: a typo in the config must
// not hide that something was stored.
func (m MemoryConfig) NotifyLevel() string {
	switch m.Notifications {
	case MemoryNotifyOff, MemoryNotifyOn, MemoryNotifyVerbose:
		return m.Notifications
	default:
		return DefaultMemoryNotifications
	}
}

// WithMemoryWrite orders a permitted note or skill change with settings
// publication. The callback must only do the local commit. It must not call
// back into Config, contact a provider or wait for a review to finish.
func (c *Config) WithMemoryWrite(automatic bool, save func()) bool {
	mu := c.mutex()
	mu.RLock()
	defer mu.RUnlock()
	if !c.Memory.Enabled || (automatic && !c.Memory.AutoReview) {
		return false
	}
	save()
	return true
}
