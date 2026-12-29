// Package store is zwai's persistence layer: conversations, their transcripts,
// the event timeline the UI replays, and the model-call records that make a
// turn reconstructible after the fact.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
)

// Turn status values.
const (
	TurnRunning   = "running"
	TurnDone      = "done"
	TurnError     = "error"
	TurnCancelled = "cancelled"
)

// Project groups conversations that share a working directory, a system prompt
// and a memory store. Its ID names directories, so it must stay
// filesystem-safe.
type Project struct {
	ID   string `gorm:"primaryKey;size:64" json:"id"`
	Name string `gorm:"size:200" json:"name"`
	// SystemPrompt is added to the manager's prompt for every conversation in
	// this project. It is the user's text, verbatim.
	SystemPrompt        string               `json:"system_prompt"`
	InstructionRevision int64                `gorm:"not null;default:0" json:"instruction_revision"`
	InstructionProposal *InstructionProposal `gorm:"type:text;serializer:json" json:"-"`
	// Workdir is the directory the agents work in. Empty means the managed one
	// under the data directory, so a project is usable before anyone has a
	// path in mind.
	Workdir string `gorm:"size:1000" json:"workdir"`
	// MemoryEnabled lets one project opt out of memory while the rest keep it.
	MemoryEnabled bool `json:"memory_enabled"`
	// SortRank is the sidebar's manual order. Zero means "never dragged":
	// those rows interleave by UpdatedAt with ranked rows, so an idle
	// unranked project cannot sit above one that was just used.
	SortRank  int       `json:"sort_rank"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Thread is one conversation. Its ID also names its workspace directory, so it
// must stay filesystem-safe.
type Thread struct {
	ScheduleSource   *ScheduleSource `gorm:"-" json:"-"`
	CompletedSeq     int64           `gorm:"not null;default:0" json:"completed_seq"`
	ReadCompletedSeq int64           `gorm:"not null;default:0" json:"-"`
	// Rewind may remove the terminal row, but a delayed read still names it.
	TerminalSeqHighWater int64 `gorm:"not null;default:0" json:"-"`
	// TaskMessageThroughSeq is a read cursor, not peer acknowledgement.
	TaskMessageThroughSeq int64  `gorm:"not null;default:0" json:"task_message_through_seq"`
	ID                    string `gorm:"primaryKey;size:64" json:"id"`
	Title                 string `gorm:"size:400" json:"title"`
	// TitleAuto is true while the engine still owns the title: empty or the
	// first-message placeholder. A user rename or a landed generated name
	// clears it so a later namer cannot overwrite the sidebar.
	TitleAuto     bool   `json:"title_auto"`
	ProjectID     string `gorm:"index;size:64" json:"project_id"`
	TaskWorkspace string `gorm:"not null;default:''" json:"-"`
	ProviderID    string `gorm:"size:64" json:"provider_id"`
	// Model is the name this conversation sends. Empty follows a user-configured
	// default (the account model, or the provider's own model field), so a
	// Settings change still applies. An account catalog's first name is not a
	// setting: it is written here once, and a later catalog reorder leaves it.
	Model string `gorm:"size:200" json:"model"`
	// ReasoningEffort is this conversation's thinking level ("", none, low, medium,
	// high). Empty means the model's own default. It applies from the next turn.
	ReasoningEffort string `gorm:"size:16" json:"reasoning_effort"`
	// WebExecution overrides the PC Web tool location from the next turn.
	// Empty inherits the PC setting; otherwise auto, local, or cloud.
	WebExecution string `gorm:"size:16" json:"web_execution,omitempty"`
	// Goal is a standing objective the human set with /goal. Empty means none.
	// It is injected into later turns until they change or clear it.
	Goal string `json:"goal"`
	// GoalComplete is true after the manager called complete_goal (or the
	// human cleared and reset). A completed goal stays on the thread so the
	// banner can show what was achieved; it is no longer pursued.
	GoalComplete bool `json:"goal_complete"`
	// GoalBlocked is true after the manager called block_goal: progress
	// needs the human or an external change. Auto-continue stops until
	// they explicitly resume. Ordinary messages retain the pause.
	GoalBlocked bool `json:"goal_blocked"`
	// GoalBlockReason is the optional one-line reason from block_goal.
	GoalBlockReason string `json:"goal_block_reason"`
	// GoalStartedAt is when the current objective was set (not edited).
	// Nil when there is no goal. The banner uses it as an elapsed clock.
	GoalStartedAt *time.Time `json:"goal_started_at,omitempty"`
	// GoalRevisionSeq survives a rewind of the edit event. The current
	// objective remains on the thread, so earlier evidence must stay retired.
	GoalRevisionSeq int64 `gorm:"not null;default:0" json:"-"`
	// GoalVerificationSeq is the thread event sequence at which the human
	// last defined the required local check. Older and ordinary goals use zero.
	GoalVerificationSeq int64 `gorm:"not null;default:0" json:"-"`
	// GoalAutoTurns counts consecutive runtime-started turns that kept
	// pursuing an open goal. Human messages reset it only while unpaused.
	// Hitting the cap sets GoalCapped until an explicit human goal resume.
	// A human interrupt of a pursuing turn also sets GoalCapped (paused).
	GoalAutoTurns int  `json:"goal_auto_turns"`
	GoalCapped    bool `json:"goal_capped"`
	// GoalIdle is true after an engine-started continuation finished with
	// no counted activity or repeated unchanged results. Auto-continue stops until explicit resume;
	// ordinary messages retain the hold and the objective stays open.
	GoalIdle        bool   `json:"goal_idle"`
	GoalPauseReason string `json:"goal_pause_reason,omitempty"`
	// PlanMode is true while /plan is open: the manager explores and drafts,
	// and write/edit/exec are not mounted.
	PlanMode bool `json:"plan_mode"`
	// PlanMarkdown is the current plan body. The file under the data directory
	// is the on-disk copy; this column is what GET returns.
	PlanMarkdown string `json:"plan_markdown"`
	// CompactSummary replaces earlier replay messages (seq <= CompactThroughSeq)
	// in the next turn's prompt. The event log is untouched: compacting is
	// what the model sees, not what the transcript shows.
	CompactSummary    string `json:"compact_summary"`
	CompactThroughSeq int64  `json:"compact_through_seq"`
	// SessionMemory is a rolling briefing of this conversation, updated from
	// the event log before compact. CompactSummary is what later turns see;
	// this field is the source of that briefing and of the post-turn review.
	SessionMemory           string `json:"session_memory"`
	SessionMemoryThroughSeq int64  `json:"session_memory_through_seq"`
	SessionMemoryTokens     int    `json:"session_memory_tokens"`
	SessionMemoryAttemptSeq int64  `gorm:"not null;default:0" json:"-"`
	Archived                bool   `json:"archived"`
	// Pinned is a conversation the user is tracking at the top of the sidebar.
	// PinnedAt is when they pinned it; nil when they have not.
	Pinned   bool       `json:"pinned"`
	PinnedAt *time.Time `json:"pinned_at,omitempty"`
	// SortRank is the sidebar's manual order. Zero means "never dragged":
	// those rows interleave by LastActiveAt with ranked rows, so a stale
	// unranked conversation cannot sit above one that just ran.
	SortRank     int       `json:"sort_rank"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	LastActiveAt time.Time `gorm:"index" json:"last_active_at"`
}

// Message is one durable entry of the model transcript. Tool calls/results stay
// verbatim for same-turn recovery; later-turn replay loads user/assistant text
// and images, without previous tool calls or results.
type Message struct {
	ID       uint   `gorm:"primaryKey" json:"id"`
	ThreadID string `gorm:"index:idx_msg_thread_seq;index:idx_msg_thread_role_seq,priority:1;size:64" json:"thread_id"`
	TurnID   string `gorm:"index;size:64" json:"turn_id"`
	Seq      int64  `gorm:"index:idx_msg_thread_seq;index:idx_msg_thread_role_seq,priority:3" json:"seq"`
	Role     string `gorm:"index:idx_msg_thread_role_seq,priority:2;size:32" json:"role"`
	AgentID  string `gorm:"size:64" json:"agent_id"`
	// Source separates human input from transient runtime corrections. Empty is legacy.
	Source     string `gorm:"size:32" json:"source,omitempty"`
	Content    string `json:"content"`
	Reasoning  string `json:"reasoning,omitempty"`
	ToolCalls  string `json:"tool_calls,omitempty"` // JSON array, as received
	ToolCallID string `gorm:"size:128" json:"tool_call_id,omitempty"`
	// WorkRecordPayload carries host-tagged work tool arguments or results.
	WorkRecordPayload bool `gorm:"not null;default:false" json:"-"`
	// Images are pasted vision inputs, stored as files under the data
	// directory. The bytes do not live here: replaying a turn reloads them.
	Images []ImageRef `gorm:"serializer:json" json:"images,omitempty"`
	// EventSeq ties a stored [steer] user row to the timeline event so
	// retracting unread steering can drop that one message without
	// matching on caption text.
	EventSeq  int64     `json:"event_seq,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// ImageRef points to pixels held in a conversation's private media storage.
// Dimensions are present on generated images.
type ImageRef struct {
	SHA256 string `json:"sha256,omitempty"`
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	MIME   string `json:"mime"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// Turn is one user request and everything the swarm did to answer it. The ID
// is the handle a user pastes into `zwai trace` to replay the whole thing.
type Turn struct {
	// ProjectID freezes the workspace/evidence owner used by tagged workers.
	// Keep the SQL column nullable and without a default so legacy writers
	// omitting it can be distinguished from turns recording no project.
	ProjectID string   `gorm:"size:64" json:"project_id,omitempty"`
	ID        string   `gorm:"primaryKey;size:64" json:"id"`
	ThreadID  string   `gorm:"index;index:idx_turn_thread_seq,priority:1;size:64" json:"thread_id"`
	Seq       int64    `gorm:"index:idx_turn_thread_seq,priority:2" json:"seq"`
	Status    string   `gorm:"size:32" json:"status"`
	Uploads   []string `gorm:"serializer:json" json:"uploads,omitempty"`
	UserText  string   `json:"user_text"`
	Final     string   `json:"final"`
	Error     string   `json:"error,omitempty"`
	// Edits and retries reuse an already stored user event.
	UserEventStored bool   `gorm:"-" json:"-"`
	ProviderID      string `gorm:"size:64" json:"provider_id"`
	Model           string `gorm:"size:128" json:"model"`
	// WorkerModelRecovery is a human-authorized provider replacement for retained
	// workers. It never overwrites the historical model selection or credentials.
	WorkerModelRecovery map[string]swarm.ModelBinding `gorm:"serializer:json" json:"worker_model_recovery,omitempty"`
	// ReasoningEffort records the thinking level this turn actually ran with,
	// so a trace shows what produced the answer, not what is configured now.
	ReasoningEffort string `gorm:"size:16" json:"reasoning_effort,omitempty"`
	// WebExecution is the preference captured when this turn started, so a
	// later conversation/config edit cannot change its restart behavior.
	WebExecution string `gorm:"size:16" json:"web_execution,omitempty"`
	// PlanModeAtStart is the admitted mode, including for graph-free turns.
	// NULL denotes older rows. A later change to the conversation cannot
	// authorize execution of a planning request.
	PlanModeAtStart *bool `json:"-"`
	// ImplementationDigest binds the approved draft without copying the
	// plan into every turn, the transcript or public API responses.
	// It cannot authorize execution in place of the implementation event.
	ImplementationDigest string `gorm:"size:64" json:"-"`
	// NuwaEnabled only identifies turns recorded by the removed collaboration
	// mode so recovery can end them with a clear cause instead of running them
	// as ordinary turns. Nothing sets it any more.
	NuwaEnabled bool `json:"-"`
	// GraphTools and GraphReadOnly freeze whether this turn had the graph
	// tools and whether the manager can write, for later recovery. A saved
	// read-only turn keeps its original tool surface.
	// The columns keep the names they had when the same flags froze the work
	// tools, so an interrupted turn recovers with the graph tools.
	GraphTools    bool `gorm:"column:work_ledger;not null;default:false" json:"graph_tools"`
	GraphReadOnly bool `gorm:"column:work_ledger_read_only;not null;default:false" json:"graph_read_only"`
	// GraphLocalPending is set only at admission. A successful terminal turn
	// can finish projecting its durable tool receipts after an engine restart.
	GraphLocalPending bool `gorm:"not null;default:false;index:idx_graph_local_pending,where:graph_local_pending = 1 AND status = 'done'" json:"-"`
	// GraphReplay walks completed rounds into the graph. Recovery runs that
	// walk again instead of treating the caption as a new investigation.
	GraphReplay bool `gorm:"not null;default:false" json:"graph_replay,omitempty"`
	// Empty on historical replay turns, which retain their original model path.
	GraphReplayMode string `gorm:"size:16;not null;default:''" json:"graph_replay_mode,omitempty"`
	// GraphClear drops the working graph before the walk. Local replay records
	// the clear once so recovery retains the batches already applied.
	GraphClear bool `gorm:"not null;default:false" json:"graph_clear,omitempty"`
	// OCRCommand and ImageCommand resume only through their dedicated media paths.
	OCRCommand   bool `gorm:"not null;default:false" json:"ocr_command,omitempty"`
	ImageCommand bool `gorm:"not null;default:false" json:"image_command,omitempty"`
	// GoalContinue is true when the engine started this turn to keep pursuing
	// an open standing objective. The transcript records goal_continued, not
	// a human user_message.
	GoalContinue bool `json:"goal_continue,omitempty"`
	// ScheduleRunID is set when this turn is a scheduled fire. Empty for
	// every other origin. Trace uses it to join the run.
	ScheduleRunID string `gorm:"size:64" json:"schedule_run_id,omitempty"`
	// RetryTurnID is historical lineage from an older retry client. New turns
	// leave it empty, and failure Retry does not follow it.
	RetryTurnID string `gorm:"->;size:64" json:"retry_turn_id,omitempty"`
	// Quiet marks a completed scheduled turn hidden from Chat. Trace retains it.
	Quiet bool `json:"quiet,omitempty"`
	// Preserve a manually started or observed check across disconnects and restart.
	ScheduleResultVisible bool `gorm:"not null;default:false" json:"-"`
	// ScheduleContinue is true when the engine started this turn because a
	// schedule fired. The transcript records schedule_fired, not user_message.
	ScheduleContinue bool       `json:"schedule_continue,omitempty"`
	StartedAt        time.Time  `json:"started_at"`
	EndedAt          *time.Time `json:"ended_at,omitempty"`
	DurationMS       int64      `json:"duration_ms"`
}

// Event is one entry of the UI timeline. Seq increases per thread, so a
// reconnecting client asks for everything after the last seq it saw.
type Event struct {
	// WorkRecordPayload carries host-tagged work tool arguments or results.
	WorkRecordPayload bool `gorm:"not null;default:false" json:"-"`
	// GraphWrite is set on the tool result of an update_graph that committed.
	// A read or a refused write is still work-record traffic, but it is not a
	// receipt the unrecorded-result count can treat as caught up.
	GraphWrite bool `gorm:"not null;default:false" json:"-"`
	// Completion is persisted so quiet/rewind cannot revive pre-upgrade
	// history. SuppressCompletion is a runtime decision, never wire data.
	Completion         bool                `gorm:"not null;default:false" json:"-"`
	SuppressCompletion bool                `gorm:"-" json:"-"`
	SourceThreadID     string              `gorm:"size:64" json:"source_thread_id,omitempty"`
	SourceTurnID       string              `gorm:"size:64" json:"source_turn_id,omitempty"`
	ID                 uint                `gorm:"primaryKey" json:"-"`
	ThreadID           string              `gorm:"index:idx_evt_thread_seq;index:idx_evt_thread_kind_seq,priority:1;index:idx_evt_thread_turn_seq,priority:1;index:idx_evt_thread_turn_kind_seq,priority:1;size:64" json:"thread_id"`
	TurnID             string              `gorm:"index;index:idx_evt_thread_turn_seq,priority:2;index:idx_evt_thread_turn_kind_seq,priority:2;size:64" json:"turn_id"`
	Seq                int64               `gorm:"index:idx_evt_thread_seq;index:idx_evt_thread_kind_seq,priority:3;index:idx_evt_thread_turn_seq,priority:3;index:idx_evt_thread_turn_kind_seq,priority:4" json:"seq"`
	Kind               string              `gorm:"index:idx_evt_thread_kind_seq,priority:2;index:idx_evt_thread_turn_kind_seq,priority:3;size:32" json:"kind"`
	AgentID            string              `gorm:"size:64" json:"agent_id"`
	Role               string              `gorm:"size:64" json:"role,omitempty"`
	ModelBinding       *swarm.ModelBinding `gorm:"serializer:json" json:"model_binding,omitempty"`
	WorkerGeneration   int                 `json:"generation,omitempty"`
	ConfigTag          string              `json:"config_tag,omitempty"`
	Text               string              `json:"text"`
	ToolCallID         string              `gorm:"size:128;index:idx_evt_tool_receipt_scope,priority:2" json:"tool_call_id,omitempty"`
	ToolReceiptScope   string              `gorm:"size:64;index:idx_evt_tool_receipt_scope,priority:1,where:tool_receipt_scope <> ''" json:"-"`
	// SkillRead belongs to the durable result of a live skill_view. Older
	// results and maintenance reads have no task provenance.
	SkillRead *memory.TaskSkillRead `gorm:"serializer:json" json:"skill_read,omitempty"`
	MessageID string                `gorm:"size:64" json:"message_id,omitempty"`
	// ReasoningSegment distinguishes incremental thinking rows that share one
	// model-output identity across hosted-tool batches. Zero is the first
	// segment and every legacy row; later batches increment it.
	ReasoningSegment int        `json:"reasoning_segment,omitempty"`
	Err              string     `json:"err,omitempty"`
	Uploads          []string   `gorm:"serializer:json" json:"uploads,omitempty"`
	Images           []ImageRef `gorm:"serializer:json" json:"images,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	// RewindTurns identifies removed turns with events before the rewind cut.
	RewindTurns []string `gorm:"serializer:json" json:"rewind_turns,omitempty"`
	// The navigation list has turn ordinals even when its user rows are unloaded.
	RewindFromTurn       string `json:"rewind_from_turn,omitempty"`
	RewindFromTurnSeq    int64  `json:"rewind_from_turn_seq,omitempty"`
	RewindThroughTurnSeq int64  `json:"rewind_through_turn_seq,omitempty"`

	// ScheduleQuiet is the Chat disposition of a successful scheduled terminal.
	// Nil means that this terminal has no explicit disposition (including legacy events).
	ScheduleQuiet *bool `json:"schedule_quiet,omitempty"`
}

// MarshalJSON also protects events stored before graph tool text was scrubbed
// at the producer. The stored event remains available to internal recovery.
func (e Event) MarshalJSON() ([]byte, error) {
	type eventWire Event
	e.Text = e.DiagnosticText()
	return json.Marshal(eventWire(e))
}

func (e Event) DiagnosticText() string {
	// An empty checkpoint is the conversation projection. Redacting it would
	// replace that empty body with an omitted-payload marker.
	if e.WorkRecordPayload || (e.Kind == "engine_restart_checkpoint" && e.Text != "") {
		return graph.RedactToolText(e.Text)
	}
	return e.Text
}

// LLMCall records one model request. It carries sizes, token counts and
// timings rather than full prompts: enough to explain why a turn was slow,
// expensive or failed, without turning the database into a transcript archive.
type LLMCall struct {
	ID       uint   `gorm:"primaryKey" json:"id"`
	ThreadID string `gorm:"index;size:64" json:"thread_id"`
	TurnID   string `gorm:"index;size:64" json:"turn_id"`
	AgentID  string `gorm:"size:64" json:"agent_id"`
	// WorkerGeneration comes from the request's immutable runtime identity.
	// Zero is unknown or a non-worker call; legacy rows are not inferred.
	WorkerGeneration int    `gorm:"not null;default:0" json:"generation,omitempty"`
	ProviderID       string `gorm:"size:64" json:"provider_id"`
	Model            string `gorm:"size:128" json:"model"`
	InputMsgs        int    `json:"input_msgs"`
	InputChars       int    `json:"input_chars"`
	OutputChars      int    `json:"output_chars"`
	// PromptTokens and friends come from the endpoint's usage block. Zero
	// means the endpoint did not say; the UI must not invent a tokenizer.
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	TotalTokens      int       `json:"total_tokens"`
	CachedTokens     int       `json:"cached_tokens"`
	ReasoningTokens  int       `json:"reasoning_tokens"`
	FinishReason     string    `gorm:"size:32" json:"finish_reason,omitempty"`
	ResponseStatus   string    `gorm:"size:16" json:"response_status,omitempty"`
	ToolCallSignal   string    `gorm:"size:16" json:"tool_call_signal,omitempty"`
	RequestID        string    `gorm:"size:32" json:"request_id,omitempty"`
	DurationMS       int64     `json:"duration_ms"`
	Err              string    `json:"err,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// Attachment is a file the user uploaded into a conversation's workspace.
type Attachment struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ThreadID  string    `gorm:"index;size:64" json:"thread_id"`
	TurnID    string    `gorm:"size:64" json:"turn_id,omitempty"`
	Name      string    `gorm:"size:400" json:"name"`
	RelPath   string    `gorm:"size:800" json:"rel_path"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// Followup is a message typed while a turn was already running. It waits for
// that turn to finish; Steer pulls it into the current turn instead.
type Followup struct {
	// Only requests known to have been queued outside planning may enter
	// a write-capable turn. Pre-upgrade rows have no such evidence.
	ExecutionAllowed bool       `gorm:"not null;default:false" json:"-"`
	ID               string     `gorm:"primaryKey;size:64" json:"id"`
	ThreadID         string     `gorm:"index;size:64" json:"thread_id"`
	Seq              int64      `json:"seq"`
	Text             string     `json:"text"`
	Files            []string   `gorm:"serializer:json" json:"files,omitempty"`
	Images           []ImageRef `gorm:"serializer:json" json:"images,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

// NewID returns a short, filesystem- and URL-safe identifier. Thread ids name
// directories, so no separators or shell metacharacters are allowed in them.
func NewID(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failing is fatal-grade, but an id derived from the clock
		// still keeps the app usable instead of crashing a desktop session.
		now := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(now >> (8 * i))
		}
	}
	return prefix + hex.EncodeToString(b[:])
}
