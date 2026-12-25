// Package engine is the runtime that sits between the HTTP layer and the
// swarm library. It owns one live runtime per conversation, turns swarm
// notifications into the persisted event stream the UI replays, and manages
// each conversation's workspace directory.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/backup"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/mcpclient"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/timing"
	"github.com/cloudwego/eino/components/tool"
)

// Errors callers are expected to distinguish.
var (
	// ErrBusy means the conversation is already running a turn. The UI queues
	// a follow-up instead of starting a second one.
	ErrBusy = errors.New("engine: the conversation is already running a turn")
	// ErrSkippedBusy means a scheduled check did not start because the
	// target conversation is already running, or a fire is already claimed.
	ErrSkippedBusy = errors.New("engine: the scheduled check was skipped because the conversation is busy")
	// ErrIdle means there is nothing running to steer or interrupt.
	ErrIdle = errors.New("engine: the conversation is not running")
	// ErrNoPendingSteer means Interrupt was asked with nothing unread in
	// the manager inbox — the pin is gone, so there is nothing to inject.
	ErrNoPendingSteer = errors.New("engine: there is no unread steering to inject")
	// ErrNotFound means no such conversation.
	ErrNotFound = store.ErrNotFound
	// ErrNotRewindable means the named event is not a user_message.
	ErrNotRewindable = errors.New("engine: only a user message can be edited and resent")
	// ErrNoFailedTurn means Retry was asked for a conversation whose latest
	// turn is not a failed human turn, or the named turn is not that one.
	ErrNoFailedTurn = errors.New("engine: there is no failed turn to continue")
)

// Engine is the process-wide runtime.
type Engine struct {
	generations    generationLogs
	configUpdateMu sync.Mutex
	workspaceMu    sync.Mutex
	cfg            *config.Config
	store          *store.Store
	pool           *provider.Pool
	log            *slog.Logger
	mcp            *mcpclient.Manager

	projectsRevision atomic.Pointer[string]
	sideChats        chan struct{}
	followupReads    followupSnapshotReader

	mu               sync.Mutex
	accumulators     map[string]*accumulator
	runtimes         map[string]*runtime
	subs             map[string]map[int]*subscriber
	nextSub          int
	restart          restartState
	startupRestoring bool
	idleStopping     bool
	admissionEpoch   uint64
	// backupRunning is the exclusive backup or restore. New turns, schedule
	// fires and another transfer wait until it finishes; the data directory
	// is being snapshotted or replaced. backupGen drops a progress report
	// that arrives after this transfer has finished.
	backupRunning bool
	// sourceSwitching is the debug source write. Backup and restore wait,
	// and it does not stop a turn or appear as backup progress.
	sourceSwitching bool
	backupGen       uint64
	backupPhase     backup.Phase
	backupDone      int64
	backupTotal     int64
	restoreProgress RestoreProgress
	restoreMu       sync.Mutex
	desktopPeerTool func(*store.Turn, bool) tool.BaseTool
	peerStartMu     sync.Mutex // admission of one initial turn per incoming peer request

	// recordMu keeps a stored event's sequence number and its delivery in the
	// same order. See record. Graph ref aliases below are read and written
	// only while this lock is held.
	recordMu sync.Mutex
	// graphRefs remembers a ref the model used for a subject, so a later call
	// in this process can link to that ref instead of only the stored id.
	graphRefs map[string]map[string]string
	// graphPreview is the uncommitted in-progress frame. It is not guarded by
	// recordMu: a reader has to see it while the writer holds that lock.
	graphPreview graphPreview
	graphLocal   graphLocalProjection
	// goalWakeMu orders the three manager lifecycle tools. Store transactions
	// also recheck human edits, which do not acquire this tool-only lock.
	goalWakeMu sync.Mutex
	// armChipMu serializes the "already armed this turn" check with the
	// chip write. schedule_wake and report_schedule next_in_s both arm,
	// and they run as parallel tool calls.
	armChipMu sync.Mutex
	// scheduleViews orders transcript observation with scheduled turn creation
	// and terminal disposition, independently of the event subscription lock.
	scheduleViews scheduleTranscriptViews
	// droppedTurns are turn ids removed by a rewind. Late title/review
	// events for those ids must not land after the cut. Guarded by recordMu.
	droppedTurns map[string]struct{}

	// memory holds one store per project, shared so its lock means something.
	memory projectMemory
	// noteRetentionChanged coalesces live policy changes before the next sweep.
	noteRetentionChanged chan struct{}
	// reviews tracks the post-turn memory reviews still running, so shutdown
	// can wait for a write instead of killing it halfway.
	reviews reviewPool

	distillMu  sync.Mutex
	distilling map[string]activeDistillation
	// titles tracks the conversation namers still running, for the same
	// reason: a title call that is cut off just leaves the placeholder, and
	// one that never finishes must not keep the window open.
	titles      titlePool
	compacts    compactPool
	sessions    sessionMemoryPool
	predictions predictionPool
	// composerPredictionsInTest opts one engine into the extra call.
	// Production and go run stay on; ordinary go test stays off.
	composerPredictionsInTest atomic.Bool
	// remoteRoutes holds this turn's progressive catalog names until the
	// manager run copies them into its context. They are not persisted.
	remoteRoutes sync.Map
	panelRuns    sync.Map // panel instance → registered source cancel function

	// now is the wall clock the ticker reads. Tests install a fake so a
	// wait does not sleep a real cadence. Default is time.Now.
	now func() time.Time
	// Separate from scheduler time and actual request-duration telemetry.
	answerRecoveryClock timing.Clock

	schedMu       sync.Mutex
	schedStop     chan struct{}
	schedWG       sync.WaitGroup
	fireMu        sync.Mutex
	oneShotClaims map[string]string // schedule ID to the preparing run ID, guarded by fireMu

	index ThreadIndex

	// fileScans is the Files panel's completed workspace listing. scanWorkspace
	// replaces the walk in tests. Production leaves it nil.
	fileScans     workspaceScans
	scanWorkspace func(context.Context, string) (workspaceListing, error)

	// Frozen while the ticker is live so fireDueSchedules, inbox
	// create/resume/patch, and schedule-claim default-provider reads
	// never touch e.cfg (Replace copies the whole struct and races
	// the tick). PUT /settings refreshes the atomics after Replace via
	// ApplyLiveSwarmLimits. Tests without a ticker still read cfg.
	schedCapsFrozen      atomic.Bool
	schedMaxActive       atomic.Int32
	schedMinIntervalS    atomic.Int32
	schedDefaultProvider atomic.Pointer[string]
}

// New builds an engine over an already-open store and provider pool.
func New(cfg *config.Config, st *store.Store, pool *provider.Pool, log *slog.Logger) *Engine {
	return NewWithAnswerRecoveryClock(cfg, st, pool, log, nil)
}

// NewWithAnswerRecoveryClock injects only durable answer-verification retry
// timing. A nil clock keeps real time, including all normal production callers.
func NewWithAnswerRecoveryClock(cfg *config.Config, st *store.Store, pool *provider.Pool, log *slog.Logger, clock timing.Clock) *Engine {
	if log == nil {
		log = slog.Default()
	}
	e := &Engine{
		cfg:                  cfg,
		store:                st,
		pool:                 pool,
		log:                  log,
		mcp:                  mcpclient.NewManager(log),
		runtimes:             map[string]*runtime{},
		subs:                 map[string]map[int]*subscriber{},
		droppedTurns:         map[string]struct{}{},
		memory:               projectMemory{stores: map[string]*memory.Store{}},
		noteRetentionChanged: make(chan struct{}, 1),
		reviews:              newReviewPool(),
		titles:               newTitlePool(),
		compacts:             newCompactPool(),
		sessions:             newSessionMemoryPool(),
		predictions:          newPredictionPool(),
		answerRecoveryClock:  timing.OrReal(clock),
		sideChats:            make(chan struct{}, sideChatConcurrency),
	}
	if cfg != nil {
		e.mcp.SetCatalogDir(cfg.DataDir())
	}
	e.markProjectsChanged()
	e.mcp.UseRemoteSwitches(func() []config.MCPServer {
		if e.cfg == nil {
			return nil
		}
		return e.cfg.Snapshot().MCP.Servers
	})
	return e
}

// Config exposes the live configuration, which the settings endpoints mutate.
func (e *Engine) Config() *config.Config { return e.cfg }

// Store exposes the persistence layer for read-only endpoints and tracing.
func (e *Engine) Store() *store.Store { return e.store }

// snapshotScheduleCaps copies the ticker caps and default provider out
// of cfg. Callers that already mutated cfg (StartScheduler, PUT
// /settings) do this so live schedule paths only ever Load() atomics.
func (e *Engine) snapshotScheduleCaps() {
	max := e.cfg.SwarmSnapshot().ScheduleMaxActive
	if max <= 0 {
		max = config.DefaultScheduleMaxActive
	}
	e.schedMaxActive.Store(int32(max))
	min := e.cfg.SwarmSnapshot().ScheduleMinIntervalSeconds
	if min <= 0 {
		min = config.DefaultScheduleMinIntervalSeconds
	}
	e.schedMinIntervalS.Store(int32(min))
	def := e.newConversationProvider()
	e.schedDefaultProvider.Store(&def)
}

func (e *Engine) maxActiveSchedules() int {
	if e.schedCapsFrozen.Load() {
		n := int(e.schedMaxActive.Load())
		if n <= 0 {
			return config.DefaultScheduleMaxActive
		}
		return n
	}
	n := e.cfg.SwarmSnapshot().ScheduleMaxActive
	if n <= 0 {
		return config.DefaultScheduleMaxActive
	}
	return n
}

func (e *Engine) scheduleMinInterval() time.Duration {
	if e.schedCapsFrozen.Load() {
		n := int(e.schedMinIntervalS.Load())
		if n <= 0 {
			n = config.DefaultScheduleMinIntervalSeconds
		}
		return time.Duration(n) * time.Second
	}
	n := e.cfg.SwarmSnapshot().ScheduleMinIntervalSeconds
	if n <= 0 {
		return config.DefaultScheduleMinIntervalSeconds * time.Second
	}
	return time.Duration(n) * time.Second
}

func (e *Engine) scheduleDefaultProvider() string {
	if e.schedCapsFrozen.Load() {
		if p := e.schedDefaultProvider.Load(); p != nil {
			return *p
		}
	}
	return e.newConversationProvider()
}

// newConversationProvider is the provider a run with no explicit choice uses:
// the signed-in account's models when that is the chosen source and they are
// available, otherwise the configured default provider.
func (e *Engine) newConversationProvider() string {
	if e.pool != nil {
		return strings.TrimSpace(e.pool.DefaultProviderID())
	}
	return strings.TrimSpace(e.cfg.ModelsSnapshot().Default)
}

// Providers exposes the model pool.
func (e *Engine) Providers() *provider.Pool { return e.pool }

// ---------- conversations ----------

// CreateThread opens a conversation with its own task directory.
func (e *Engine) CreateThread(title, providerID, projectID string) (*store.Thread, error) {
	return e.createThread(title, providerID, projectID, e.store.CreateThread)
}

// CreateThreadWithSelection saves the first send's model and reasoning in
// the original insert. No other client can observe a half-configured thread.
func (e *Engine) CreateThreadWithSelection(title, projectID string, choice store.ComposerSelection) (*store.Thread, error) {
	effort, err := threadReasoning(choice.ReasoningEffort)
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(choice.Model)
	if model == "" && effort == "" {
		return e.CreateThread(title, choice.ProviderID, projectID)
	}
	return e.createThread(title, choice.ProviderID, projectID, func(th *store.Thread) error {
		if model != "" {
			if err := e.pool.ValidateConversationSelection(th.ProviderID, model); err != nil {
				return err
			}
			th.Model = model
		}
		if effort != "" {
			prov, err := e.pool.StoredConversationModel(th.ProviderID, th.Model)
			if err != nil {
				return err
			}
			if err := provider.ValidateReasoningEffort(prov, effort); err != nil {
				return err
			}
			th.ReasoningEffort = effort
		}
		return e.store.CreateThread(th)
	})
}

func (e *Engine) createThread(title, providerID, projectID string, persist func(*store.Thread) error) (*store.Thread, error) {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	th, err := e.prepareThread(title, providerID, projectID)
	if err != nil {
		return nil, err
	}
	if err := persist(th); err != nil {
		if _, lookupErr := e.store.GetThread(th.ID); errors.Is(lookupErr, store.ErrNotFound) {
			if path, pathErr := e.validatedTaskWorkspace(th); pathErr == nil {
				return nil, errors.Join(err, os.RemoveAll(path))
			}
		}
		return nil, err
	}
	e.reindex(th.ID)
	return th, nil
}

// prepareThread creates the task directory. The caller holds workspaceMu and
// owns cleanup until the thread is inserted.
func (e *Engine) prepareThread(title, providerID, projectID string) (*store.Thread, error) {
	if providerID != "" && e.pool.OfficialOnly() {
		if err := e.pool.ValidateConversationSelection(providerID, ""); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(providerID) == "" {
		providerID = e.newConversationProvider()
	}
	if _, err := e.pool.Resolve(providerID); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	var project *store.Project
	if projectID != "" {
		p, err := e.store.GetProject(projectID)
		if err != nil {
			return nil, err
		}
		if err := e.prepareProjectDirs(p); err != nil {
			return nil, err
		}
		project = p
	}
	title = strings.TrimSpace(title)
	th := &store.Thread{
		ID:         store.NewID("th_"),
		Title:      title,
		TitleAuto:  title == "",
		ProviderID: providerID,
		ProjectID:  projectID,
	}
	// An account catalog's first name is not a setting. Remember it now so a
	// later refresh cannot retarget this conversation. A user-configured
	// default stays empty and keeps following Settings.
	if name, follows, ok := e.pool.ConversationDefault(providerID); ok && !follows && name != "" {
		th.Model = name
	}
	if err := e.initTaskWorkspace(th, project); err != nil {
		return nil, fmt.Errorf("engine: create workspace: %w", err)
	}
	return th, nil
}

func (e *Engine) discardPreparedThread(th *store.Thread) {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	if _, err := e.store.GetThread(th.ID); !errors.Is(err, store.ErrNotFound) {
		return
	}
	e.closeRuntime(th.ID)
	path, err := e.validatedTaskWorkspace(th)
	if err == nil {
		err = os.RemoveAll(path)
	}
	if err != nil {
		e.log.Warn("could not remove a rejected schedule workspace", "thread", th.ID, "err", err)
	}
}

// logPersistFailure keeps storage faults visible. Workers and a finishing turn
// can still write after their conversation was deleted; the store refuses
// those rows with ErrNotFound, which is the deletion working, not a fault.
func (e *Engine) logPersistFailure(msg string, err error, args ...any) {
	level := slog.LevelWarn
	if errors.Is(err, store.ErrNotFound) {
		level = slog.LevelDebug
	}
	e.log.Log(context.Background(), level, msg, append(args, "err", err)...)
}

// DeleteThread removes its own managed files, never shared or external files.
func (e *Engine) DeleteThread(id string) error {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	th, err := e.store.GetThread(id)
	if err != nil {
		return err
	}
	if err := e.Interrupt(id); err != nil && !errors.Is(err, ErrIdle) && !errors.Is(err, ErrNotFound) {
		return err
	}
	e.closeRuntime(id)
	e.generations.Lock()
	e.recordMu.Lock()
	err = e.store.DeleteThread(id)
	e.recordMu.Unlock()
	if err == nil {
		delete(e.generations.threads, id)
	}
	e.generations.Unlock()
	if err != nil {
		return err
	}
	e.dropIndex(id)
	e.removeManagedTaskWorkspace(th)
	e.removeInputImages(id)
	if path := e.threadPlanFile(id); path != "" {
		if err := os.RemoveAll(filepath.Dir(path)); err != nil {
			e.log.Warn("could not remove plan file", "thread", id, "path", path, "err", err)
		}
	}
	e.dropSubscribers(id)
	return nil
}

// RenameThread sets a conversation's title. It takes ownership: a namer
// still in flight must not put the generated name back afterwards.
func (e *Engine) RenameThread(id, title string) error {
	if err := e.store.UpdateThread(id, map[string]any{
		"title":      strings.TrimSpace(title),
		"title_auto": false,
	}); err != nil {
		return err
	}
	e.reindex(id)
	return nil
}

// rememberShownModel writes a concrete model onto a conversation that would
// otherwise follow the account catalog's current first name. A user-configured
// default stays empty, so changing it still applies. composerModel is the name
// on the button; without one, the current first conversation name is kept.
func (e *Engine) rememberShownModel(th *store.Thread, composerModel string) error {
	if th == nil || e.pool.OfficialOnly() || strings.TrimSpace(th.Model) != "" {
		return nil
	}
	name, follows, ok := e.pool.ConversationDefault(th.ProviderID)
	if !ok || follows {
		return nil
	}
	chosen := strings.TrimSpace(composerModel)
	if chosen == "" {
		chosen = name
	}
	if chosen == "" {
		return nil
	}
	if err := e.store.UpdateThread(th.ID, map[string]any{"model": chosen}); err != nil {
		return err
	}
	th.Model = chosen
	return nil
}

// SetThreadProvider switches which endpoint a conversation uses from its next
// turn on. An empty model follows that provider's user-configured default; a
// set model is the name the composer picked.
func (e *Engine) SetThreadProvider(id, providerID, model string) error {
	// Managed execution retains the historical binding for a later LOCAL session.
	if e.pool.OfficialOnly() {
		return e.pool.ValidateConversationSelection(providerID, model)
	}

	prov, err := e.pool.ResolveModel(providerID, model)
	if err != nil {
		return err
	}
	return e.store.UpdateThread(id, map[string]any{
		"provider_id": prov.ID,
		"model":       strings.TrimSpace(model),
	})
}

// SetThreadReasoning switches a conversation's thinking level from its next
// turn on. A blank level is the model's own default; any other unknown value
// is rejected rather than silently ignored, the same way an unknown provider
// is, so a typo in a hand-made request is a 400 and not a wrong-looking run.
func (e *Engine) SetThreadReasoning(id, effort string) error {
	normalized, err := threadReasoning(effort)
	if err != nil {
		return err
	}
	return e.store.UpdateThread(id, map[string]any{"reasoning_effort": normalized})
}

func threadReasoning(effort string) (string, error) {
	normalized := config.NormalizeReasoning(effort)
	if normalized == "" && strings.TrimSpace(effort) != "" {
		return "", fmt.Errorf("engine: unknown thinking level %q", effort)
	}
	return normalized, nil
}

// SetThreadArchived hides or restores a conversation in the sidebar.
func (e *Engine) SetThreadArchived(id string, archived bool) error {
	return e.store.UpdateThread(id, map[string]any{"archived": archived})
}

// SetThreadPinned tracks or drops a conversation at the top of the sidebar.
// The time is what orders the Pinned section; clearing the flag also
// clears the time so an old pin cannot float back.
func (e *Engine) SetThreadPinned(id string, pinned bool) error {
	fields := map[string]any{"pinned": pinned}
	if pinned {
		now := time.Now().UTC()
		fields["pinned_at"] = now
	} else {
		fields["pinned_at"] = nil
	}
	return e.store.UpdateThread(id, fields)
}

// WorkspaceDir is the working directory of the conversation's agents.
func (e *Engine) WorkspaceDir(threadID string) string {
	return e.threadDirectory(threadID, true)
}

func (e *Engine) TaskFileDir(threadID string) string {
	return e.threadDirectory(threadID, false)
}

func (e *Engine) threadDirectory(threadID string, working bool) string {
	th, err := e.store.GetThread(threadID)
	if err != nil {
		return e.cfg.WorkspaceDir(threadID)
	}
	root, _ := e.workspacePath(th)
	if working && root != "" && th.TaskWorkspace != "" {
		return filepath.Join(root, config.TaskWork)
	}
	return root
}

// ---------- status ----------

// Status is what the UI needs to render a conversation's header: whether it is
// working, on which turn, and for how long.
type Status struct {
	GoalVerificationUpdate
	ThreadID        string `json:"thread_id"`
	Running         bool   `json:"running"`
	TurnID          string `json:"turn_id,omitempty"`
	GraphReplayMode string `json:"-"`
	// A pointer because omitempty does nothing for a time.Time: a conversation
	// that has never run would otherwise report the year 1, and a client that
	// believes it computes an elapsed time two thousand years long.
	StartedAt *time.Time `json:"started_at,omitempty"`
	ElapsedMS int64      `json:"elapsed_ms,omitempty"`
	Workers   int        `json:"workers"`
	// AwaitingContinue is true when the manager hit its tool-round cap and
	// the turn is paused for the human to extend it. The turn is still
	// running: a second request is steering, not a new turn.
	AwaitingContinue bool   `json:"awaiting_continue,omitempty"`
	ContinuePauseID  string `json:"continue_pause_id,omitempty"`
	// AwaitingAnswer is true when ask_user is blocked waiting for the human.
	// Same rule as AwaitingContinue: the turn is still running.
	AwaitingAnswer bool `json:"awaiting_answer,omitempty"`
	// Waiting is true when a thread wake still owns the next turn. The
	// conversation can be idle: that parked wait is why /goal does not
	// auto-continue, and why the title bar must not say Idle.
	Waiting bool `json:"waiting,omitempty"`
}

// Status reports a conversation's live state.
func (e *Engine) Status(threadID string) Status {
	e.mu.Lock()
	rt := e.runtimes[threadID]
	e.mu.Unlock()
	st := Status{ThreadID: threadID}
	if rt != nil {
		st = rt.status()
	}
	st.Waiting = e.hasFutureWake(threadID)
	return st
}

func (e *Engine) snapshotRuntimes() []*runtime {
	e.mu.Lock()
	rts := make([]*runtime, 0, len(e.runtimes))
	for _, rt := range e.runtimes {
		rts = append(rts, rt)
	}
	e.mu.Unlock()
	return rts
}

// Running reports which conversations are mid-turn, so the sidebar can show a
// working indicator without polling each one.
func (e *Engine) Running() []string {
	var out []string
	for _, rt := range e.snapshotRuntimes() {
		if s := rt.status(); s.Running {
			out = append(out, s.ThreadID)
		}
	}
	return out
}

// AwaitingAnswer reports which conversations are blocked on ask_user. The
// sidebar paints those as "your turn" rather than the working pulse: the
// turn is still running, but the next move is the human's.
func (e *Engine) AwaitingAnswer() []string {
	var out []string
	for _, rt := range e.snapshotRuntimes() {
		if s := rt.status(); s.AwaitingAnswer {
			out = append(out, s.ThreadID)
		}
	}
	return out
}

// Waiting reports which conversations have a parked thread wake, so the
// sidebar can paint a clock without polling each row or trusting a stale
// schedule list in the client.
func (e *Engine) Waiting() []string {
	if e.store == nil {
		return nil
	}
	ids, err := e.store.PendingWakeThreadIDs()
	if err != nil {
		return nil
	}
	return ids
}

// Shutdown stops every in-memory run but leaves unfinished turns marked
// running, so the next start continues them. A user Interrupt is the only
// path that records cancelled.
//
// Memory reviews, conversation namers, compact, and session briefings are
// refused from here on and the ones already running are waited for, briefly:
// a review that is cut off mid-write would leave a note half stored, and a
// review that never finishes must not keep the app open.
func (e *Engine) Shutdown() {
	e.graphLocal.stop()
	e.fileScans.stop()
	if e.mcp != nil {
		defer e.mcp.Close()
	}
	if e.GetRestartStatus().Ready {
		e.StopScheduler()
		e.mu.Lock()
		targets := append([]*restartTarget(nil), e.restart.targets...)
		e.mu.Unlock()
		for _, target := range targets {
			target.reg.Close()
		}
		return
	}
	e.StopScheduler()
	// Wrappers register on sessions.wg at launch and scheduleReview after
	// the briefing. Wait for them before refusing new reviews, or a quit
	// drops the review that was about to start.
	e.sessions.stop()
	if !e.sessions.wait(reviewShutdownGrace) {
		e.log.Warn("a session briefing was still running at shutdown; later compact may be stale")
	}
	if !e.reviews.stop(reviewShutdownGrace) {
		e.log.Warn("a memory review was still running at shutdown; its notes may be incomplete")
	}
	if !e.titles.stop(reviewShutdownGrace) {
		e.log.Warn("a conversation was still being named at shutdown; it keeps its placeholder")
	}
	if !e.predictions.stop(reviewShutdownGrace) {
		e.log.Warn("a next-step suggestion was still running at shutdown")
	}
	if !e.compacts.stop(reviewShutdownGrace) {
		e.log.Warn("a compact was still running at shutdown; later turns keep the previous briefing")
	}
	e.mu.Lock()
	rts := make([]*runtime, 0, len(e.runtimes))
	for _, rt := range e.runtimes {
		rts = append(rts, rt)
	}
	e.mu.Unlock()
	for _, rt := range rts {
		rt.abandon()
	}
	for _, rt := range rts {
		rt.waitIdle(5 * time.Second)
		rt.close()
	}
}

// ---------- event bus ----------

// Subscription is one client's view of a conversation's live events.
//
// The channel is buffered and lossy by design: a streaming turn emits events
// far faster than a stalled browser tab reads them, and dropping events for a
// slow client is much better than stalling the run for everyone. Dropping a
// delta costs nothing — the complete text follows. Dropping a stored event
// would lose it for good, so those set Lagged instead, and the reader catches
// up from the database.
type Subscription struct {
	C <-chan store.Event

	lagged atomic.Bool
	once   sync.Once
	stop   func()
}

// Lagged reports, and clears, whether stored events were dropped because this
// client was not reading fast enough. A reader that sees it must replay from
// the last sequence number it received.
func (s *Subscription) Lagged() bool { return s.lagged.Swap(false) }

// Close unsubscribes. It is safe to call more than once.
func (s *Subscription) Close() { s.once.Do(s.stop) }

// Subscribe registers a client for this conversation's live events.
func (e *Engine) Subscribe(threadID string) *Subscription {
	ch := make(chan store.Event, subscriberBuffer)
	sub := &Subscription{C: ch}

	e.mu.Lock()
	id := e.nextSub
	e.nextSub++
	if e.subs[threadID] == nil {
		e.subs[threadID] = map[int]*subscriber{}
	}
	e.subs[threadID][id] = &subscriber{ch: ch, sub: sub}
	e.mu.Unlock()

	sub.stop = func() {
		e.mu.Lock()
		if m := e.subs[threadID]; m != nil {
			if s, ok := m[id]; ok {
				delete(m, id)
				close(s.ch)
			}
			if len(m) == 0 {
				delete(e.subs, threadID)
			}
		}
		e.mu.Unlock()
	}
	return sub
}

// subscriber pairs the delivery channel with the handle the reader watches for
// dropped events.
type subscriber struct {
	ch  chan store.Event
	sub *Subscription
}

// subscriberBuffer is deep enough to absorb a burst of streamed deltas while a
// client renders a frame.
const subscriberBuffer = 256

// reviewShutdownGrace is how long shutdown waits for a memory review. A review
// is one short model call and a file write; longer than this means the
// endpoint is not answering, and the user is waiting for a window to close.
const reviewShutdownGrace = 5 * time.Second

// Replay returns a conversation's persisted events after seq, for a client
// that is catching up.
func (e *Engine) Replay(threadID string, since int64) ([]store.Event, error) {
	return e.store.ListClientEvents(threadID, since, 0)
}

// broadcast fans one event out to the conversation's subscribers.
func (e *Engine) broadcast(ev store.Event) {
	// The send stays under the same lock that Subscribe/Close use, so a
	// subscriber cannot be closed between being chosen as a target and being
	// sent to — sending on that closed channel would panic. It is safe to hold
	// the lock here because the send is non-blocking: a slow client is flagged
	// and skipped rather than waited on.
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.subs[ev.ThreadID] {
		select {
		case s.ch <- ev:
		default:
			// Slow client. A delta is disposable; a stored event is not, so
			// flag the gap and let the reader replay it. See Subscription.
			if ev.Seq > 0 {
				s.sub.lagged.Store(true)
			}
		}
	}
}

func (e *Engine) dropSubscribers(threadID string) {
	e.mu.Lock()
	m := e.subs[threadID]
	delete(e.subs, threadID)
	e.mu.Unlock()
	for _, s := range m {
		close(s.ch)
	}
}

// ---------- runtime registry ----------

func (e *Engine) runtimeFor(threadID string) *runtime {
	e.mu.Lock()
	defer e.mu.Unlock()
	rt, ok := e.runtimes[threadID]
	if !ok {
		rt = newRuntime(e, threadID)
		e.runtimes[threadID] = rt
	}
	return rt
}

func (e *Engine) closeRuntime(threadID string) {
	e.mu.Lock()
	rt := e.runtimes[threadID]
	delete(e.runtimes, threadID)
	delete(e.accumulators, threadID)
	e.mu.Unlock()
	if rt != nil {
		rt.close()
	}
}
