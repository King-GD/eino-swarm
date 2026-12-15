package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// KindMemoryReview is recorded once per review, under the turn's id.
//
// It is stored even when nothing was learned. A review that left no trace
// could not be told apart from one that never ran, and "why did it not
// remember that" is the first question anyone asks of a memory feature.
const KindMemoryReview = "memory_review"

// ReviewAgentID is who the review's events and model calls are attributed to,
// so a trace shows the reviewer's cost separately from the turn's.
const ReviewAgentID = "memory-reviewer"

// reviewCapNote is the trace line when the reviewer spent its tool-round
// budget before a closing sentence. The cap is that budget. It is not a
// failed review, and the transcript must not show the graph error.
const reviewCapNote = "Stopped at the review tool-round cap."

// How much of a conversation the reviewer is shown. A turn can contain a whole
// file or a whole web page in a tool result, and replaying all of it would
// make the review cost more than the turn it is reviewing.
const (
	reviewMaxCharsPerMessage = 2000
	reviewMaxChars           = 24000
)

// reviewPool owns the reviews in flight.
type reviewPool struct {
	mu        sync.Mutex
	stopped   bool
	dreamCtx  context.Context
	stopDream context.CancelFunc
	// gates serializes the reviews of one project. Two turns finishing
	// together would otherwise read the same bounded store, each decide there
	// is room, and one of them would lose its entry. The Memory panel's tidy
	// takes the same gate so a click cannot fold while a reviewer is writing.
	gates map[string]chan struct{}
	wg    sync.WaitGroup
}

func newReviewPool() reviewPool {
	ctx, cancel := context.WithCancel(context.Background())
	return reviewPool{gates: map[string]chan struct{}{}, dreamCtx: ctx, stopDream: cancel}
}

// begin registers a review and returns the gate to hold while it runs, or nil
// when the engine is shutting down and nothing new should start.
func (p *reviewPool) begin(projectID string) chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return nil
	}
	gate, ok := p.gates[projectID]
	if !ok {
		gate = make(chan struct{}, 1)
		p.gates[projectID] = gate
	}
	p.wg.Add(1)
	return gate
}

func (p *reviewPool) done() { p.wg.Done() }

// stop refuses new reviews and waits for the ones already running. Bounded:
// a wedged endpoint must not keep the app from exiting, and a review that is
// cut off loses a note rather than a conversation.
func (p *reviewPool) stop(wait time.Duration) bool {
	p.mu.Lock()
	p.stopped = true
	p.stopDream()
	p.mu.Unlock()

	finished := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
		return true
	case <-time.After(wait):
		return false
	}
}

type reviewHistory struct {
	input            reviewSourceInput
	events           []store.Event
	withinDreamLimit bool
	queuedAt         time.Time
}

func (e *Engine) readReviewHistory(threadID string, turn *store.Turn, final string, automatic bool) (reviewHistory, error) {
	ctx, cancel := context.WithTimeout(context.Background(), e.sessionMemoryRefreshTimeout())
	defer cancel()
	var history reviewHistory
	err := e.store.ReadSessionMemorySnapshot(ctx, threadID, func(reader *store.Store, th *store.Thread, snapshot store.SessionMemorySnapshot) error {
		kinds := []string{KindUser, KindSteer, KindSteerRetracted, KindSteerRevised}
		if turn.Status != store.TurnError {
			kinds = append(kinds, KindGoalContinued, KindCleanup, swarm.NotifyAgentMessage.String(),
				swarm.NotifyToolCall.String(), swarm.NotifyToolResult.String(), swarm.NotifySpawned.String(), swarm.NotifyFinished.String())
		}
		events, err := reader.ListReviewSourceEvents(ctx, threadID, turn.ID, snapshot.ThroughSeq, kinds)
		if err != nil {
			return err
		}
		if turn.Status == store.TurnError {
			history.events = reviewHumanEvents(events)
			history.input = selectReviewInput(history.events, "", "")
			return nil
		}
		facts, err := e.workerLifecycleFactsAt(ctx, reader, threadID, snapshot.ThroughSeq, workerFactTurns(events))
		if err != nil {
			return err
		}
		if automatic {
			history.withinDreamLimit, err = reader.ReviewTurnWithinDreamLimit(ctx, threadID, turn.ID, snapshot.ThroughSeq)
			if err != nil {
				e.log.Warn("could not check the memory verification evidence limit", "turn", turn.ID, "err", err)
			}
		}
		history.events = events
		history.input = selectReviewSources(events, acceptBriefing(th.SessionMemory, ""), final, facts)
		return nil
	})
	return history, err
}

// scheduleReview starts the post-turn review, if this turn is one worth
// reviewing, and always folds leftover skill families on a finished turn
// with memory on. The fold is the quality guarantee that does not wait for
// anyone to ask: a catalog that grew chapter-skills still collapses.
//
// Error turns may retain explicit human requirements, but never procedures
// from the failed work. Cancellation does not start another model call.
func (e *Engine) scheduleReview(threadID string, turn *store.Turn, status string,
	pc *projectContext, final string,
) {
	if status != store.TurnDone && status != store.TurnError {
		return
	}
	// FinishTurn updates storage, not the runtime pointer. Capture the terminal
	// state before the background review can wait for the project gate.
	snapshot := *turn
	snapshot.Status = status
	turn = &snapshot
	autoReview := e.cfg.Snapshot().Memory.AutoReview
	if status == store.TurnError && (pc == nil || !pc.memoryLive() || pc.library || !autoReview) {
		return
	}
	// A conversation in no project has no project memory. Its procedures
	// still land, in the shared library, so they can be copied later.
	if !pc.memoryLive() {
		// Moving a conversation after a project turn cannot make its
		// previously disabled sources eligible for the shared library.
		if turn.ProjectID != "" || pc != nil && pc.project != nil {
			return
		}
		pc = e.libraryContextForThread(threadID)
	}
	if !pc.memoryLive() {
		return
	}
	skipLLM := !autoReview || e.pool.RouteUnavailable(turn.ProviderID)
	var history reviewHistory
	if !skipLLM {
		var err error
		history, err = e.readReviewHistory(threadID, turn, final, true)
		if err != nil {
			// Missing learning evidence must not prevent a deterministic catalog fold.
			e.log.Warn("could not read evidence for the memory review", "turn", turn.ID, "err", err)
			skipLLM = true
		}
	}
	if status == store.TurnError && (skipLLM || len(history.events) == 0) {
		return
	}
	if strings.TrimSpace(history.input.Transcript) == "" {
		skipLLM = true
	}
	gate := e.reviews.begin(pc.reviewKey())
	if gate == nil {
		return
	}
	history.queuedAt = time.Now()
	go func() {
		defer e.reviews.done()
		gate <- struct{}{}
		defer func() { <-gate }()
		if !skipLLM && e.pool.RouteUnavailable(turn.ProviderID) {
			skipLLM = true
		}
		defer func() {
			if r := recover(); r != nil {
				// A review is an extra; it must never take the process with it.
				e.log.Error("memory review panicked", "turn", turn.ID, "panic", r)
			}
		}()
		if skipLLM {
			if status == store.TurnDone {
				e.foldSkillsAfterTurn(threadID, turn, pc)
			}
			return
		}
		e.runReviewInput(threadID, turn, pc, history, true)
	}()
}

// ReviewTurn runs a review of a conversation's most recent completed turn on
// demand, for the "Review now" control. It reports ErrIdle when there is
// nothing to review, which is the same answer steering an idle conversation
// gives: not an error, just nothing to do.
func (e *Engine) ReviewTurn(threadID string) (*store.Turn, error) {
	th, err := e.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	pc, err := e.projectContextFor(th)
	if err != nil {
		return nil, err
	}
	if !pc.memoryLive() && strings.TrimSpace(th.ProjectID) == "" {
		pc = e.libraryContextForThread(th.ID)
	}
	if !pc.memoryLive() {
		return nil, ErrIdle
	}
	ctx, cancel := context.WithTimeout(context.Background(), e.sessionMemoryRefreshTimeout())
	defer cancel()
	latest, err := e.store.LatestReviewTurn(ctx, threadID)
	if err != nil {
		return nil, err
	}
	if latest.ID == "" {
		return nil, ErrIdle
	}
	// Replayed from the stored event log rather than from compacted ADK
	// state, so a conversation can be reviewed again long after its turn
	// ended and after compact has folded what the model sees.
	history, err := e.readReviewHistory(threadID, &latest, latest.Final, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(history.input.Transcript) == "" {
		return nil, ErrIdle
	}
	gate := e.reviews.begin(pc.reviewKey())
	if gate == nil {
		return nil, ErrIdle
	}
	go func() {
		defer e.reviews.done()
		gate <- struct{}{}
		defer func() { <-gate }()
		defer func() {
			if r := recover(); r != nil {
				e.log.Error("memory review panicked", "turn", latest.ID, "panic", r)
			}
		}()
		e.runReviewInput(threadID, &latest, pc, history, false)
	}()
	return &latest, nil
}

// reviewOutcome is the payload of the memory_review event, and what the UI
// turns into one line saying what was learned.
type reviewOutcome struct {
	Trigger         string          `json:"trigger,omitempty"`
	Catalog         string          `json:"catalog,omitempty"`
	StaleCandidates []string        `json:"stale_candidates,omitempty"`
	Changed         bool            `json:"changed"`
	Notes           map[string]int  `json:"notes,omitempty"`
	Skills          []memory.Change `json:"skills,omitempty"`
	// Library is true when the writes landed in the shared skill library
	// rather than a project's memory. Stamped here so a replay does not
	// have to guess from the conversation's project.
	Library bool `json:"library,omitempty"`
	// ProjectID binds an eligible skill patch or verification to its project.
	ProjectID string        `json:"project_id,omitempty"`
	Dream     *dreamReceipt `json:"dream,omitempty"`
	// Changes describes writes that landed. Available before/after snapshots
	// keep transcript details tied to this review rather than later file edits.
	Changes []memory.Change `json:"changes,omitempty"`
	Note    string          `json:"note,omitempty"`
	Err     string          `json:"err,omitempty"`
	failure error
	// Notify is how chatty this review should be in the transcript, stamped
	// at record time so a later settings change does not rewrite history.
	Notify       string           `json:"notify,omitempty"`
	Evidence     []reviewEvidence `json:"evidence,omitempty"`
	Refused      []reviewRefusal  `json:"refused,omitempty"`
	StopReason   string           `json:"stop_reason,omitempty"`
	AttemptCount int              `json:"attempt_count"`
	Attempts     []reviewAttempt  `json:"attempts,omitempty"`
	Timing       *reviewTiming    `json:"timing,omitempty"`
}

type reviewTiming struct {
	QueueUS int64 `json:"queue_us"`
	RunUS   int64 `json:"run_us"`
	started time.Time
}

// reviewRun is one reviewer agent: post-turn extraction or the Memory panel's
// catalog tidy. Same agent id so a trace still names the cost memory-reviewer.
type reviewRun struct {
	ctx        context.Context
	recorder   provider.Recorder
	threadID   string
	turnID     string
	providerID string
	model      string
	effort     string
	// optionalEffort marks effort as the background default rather than a
	// chosen level; an endpoint without reasoning control may reject it.
	optionalEffort bool
	dream          *dreamReview
	ordinaryBatch  *schema.ToolInfo
	description    string
	instruction    string
	userMsg        string
	maxIter        int
	tools          []tool.BaseTool
	// onText is the assistant prose so far, one call per streamed chunk.
	// Tool-call frames are not prose. Nil on the post-turn review, which
	// only keeps the finished line.
	onText     func(full string)
	sequential bool
	completed  func() (string, bool)
	scope      *memoryWriteScope
}

func collectReviewChange(outcome *reviewOutcome, c memory.Change) {
	outcome.Changed = true
	outcome.Changes = append(outcome.Changes, c)
	if c.Target == memory.ToolSkillManage {
		outcome.Skills = append(outcome.Skills, c)
		return
	}
	if outcome.Notes == nil {
		outcome.Notes = map[string]int{}
	}
	outcome.Notes[c.Action]++
}

// runReview drives one post-turn reviewer to completion.
func (e *Engine) runReview(threadID string, turn *store.Turn, pc *projectContext, transcript string) {
	history, err := e.readReviewHistory(threadID, turn, turn.Final, false)
	if err != nil {
		e.finishReview(threadID, turn, pc, reviewOutcome{Trigger: "manual", Err: publicTurnError(err)})
		return
	}
	if history.input.Transcript != transcript {
		// Private callers may supply diagnostic text. It is not an authority
		// for creating writable source references into a different transcript.
		history.input = reviewSourceInput{Transcript: transcript}
	}
	e.runReviewInput(threadID, turn, pc, history, false)
}

func (e *Engine) runReviewInput(threadID string, turn *store.Turn, pc *projectContext, history reviewHistory, automatic bool) {
	input, sourceEvents := history.input, history.events
	var mu sync.Mutex
	outcome := reviewOutcome{Trigger: "manual", Notes: map[string]int{}}
	if automatic {
		outcome.Trigger = "automatic"
		if !history.queuedAt.IsZero() {
			started := time.Now()
			outcome.Timing = &reviewTiming{QueueUS: started.Sub(history.queuedAt).Microseconds(), started: started}
		}
	}
	scope := e.turnMemoryScope(threadID, turn.ID, pc, automatic)
	if err := scope.check(context.Background()); err != nil {
		if automatic && errors.Is(err, errReviewScopeChanged) {
			if turn.Status == store.TurnDone {
				e.foldSkillsAfterTurn(threadID, turn, pc)
			}
			return
		}
		outcome.Err = (&reviewTerminalError{cause: err}).Error()
		outcome.StopReason = "error"
		e.finishReview(threadID, turn, pc, outcome)
		return
	}
	var notes *memory.Snapshot
	if !pc.library {
		snapshot, err := pc.memory.Read()
		if err != nil {
			outcome.Err = reviewRefusalReason("storage")
			outcome.StopReason = "error"
			e.finishReview(threadID, turn, pc, outcome)
			return
		}
		notes = &snapshot
	}
	memorySettings := e.cfg.Snapshot().Memory
	deduplicateFeedback := memorySettings.ReviewDeduplicateFeedback
	instruction := memory.ReviewPromptWithFeedback(deduplicateFeedback, e.cfg.SwarmSnapshot().Graph)
	description := "curates this project's memory after a conversation"
	batch := &reviewBatchTool{store: pc.memory, scope: scope, sources: reviewEvidenceSources(sourceEvents, input.Events),
		humanOnly: turn.Status == store.TurnError, library: pc.library, mu: &mu, outcome: &outcome,
		deduplicateFeedback: deduplicateFeedback, finish: finishReviewBatch}
	batch.notesBase = notes
	tools := append(memory.InspectTools(pc.memory), batch)
	if turn.Status == store.TurnError {
		instruction += "\nThis turn failed. Retain only explicit durable requirements stated by the human. Do not infer preferences from the task itself, and do not record procedures or conclusions from failed work.\n"
		tools = []tool.BaseTool{batch}
	}
	if pc.library {
		instruction = memory.LibraryReviewPrompt()
		if deduplicateFeedback {
			instruction += "\n" + memory.DeduplicatedReviewFeedbackInstruction
		}
		description = "records reusable procedures from a conversation that belongs to no project"
	}
	if turn.Status != store.TurnError {
		instruction += "\n" + workerLifecycleGuidance + "\n"
	}
	userMsg := e.reviewUserMessageWithNotes(pc, input.Transcript, notes)
	if automatic && history.withinDreamLimit {
		batch.dream = e.prepareDream(turn, pc, sourceEvents, input.Events)
	}
	effort, optionalEffort := memorySettings.ReviewEffort(turn.ReasoningEffort)
	e.driveReviewer(reviewRun{
		scope:          scope,
		threadID:       threadID,
		turnID:         turn.ID,
		providerID:     turn.ProviderID,
		model:          turn.Model,
		effort:         effort,
		optionalEffort: optionalEffort,
		dream:          batch.dream,
		ordinaryBatch:  batch.toolInfo(nil),
		description:    description,
		instruction:    instruction,
		userMsg:        userMsg,
		maxIter:        memorySettings.ReviewIterations(),
		tools:          tools,
		sequential:     true,
		completed: func() (string, bool) {
			mu.Lock()
			defer mu.Unlock()
			return outcome.Note, batch.complete
		},
	}, &mu, &outcome)
	mu.Lock()
	if !batch.complete && outcome.Err == "" {
		outcome.Err = "The review ended without submitting a complete memory proposal."
		if outcome.StopReason == "iteration_limit" {
			outcome.Err = "The review exhausted its tool-round budget without submitting a complete memory proposal."
		}
	}
	if !batch.complete {
		outcome.Note = "No complete memory proposal was submitted."
	}
	if len(outcome.Notes) == 0 {
		outcome.Notes = nil
	}
	result := outcome
	if batch.complete && batch.dream != nil {
		batch.dream.receipt.Status = batch.dreamStatus
		batch.dream.receipt.InvalidReason = batch.dreamInvalidReason
		batch.dream.receipt.Selected = batch.dreamRefs
	}
	mu.Unlock()
	e.finishReviewWithDream(threadID, turn, pc, result, batch.dream)
}

func (e *Engine) reviewerModel(ctx context.Context, run reviewRun) (model.BaseChatModel, error) {
	rec := run.recorder
	if rec == nil {
		rec = e.callRecorder(run.threadID, run.turnID)
	}
	modelBuilder := e.pool.ReviewModelBuilder
	if run.optionalEffort {
		modelBuilder = e.pool.AuxiliaryModelBuilder
	}
	build, err := modelBuilder(ctx, run.providerID, run.model, run.effort, rec)
	if err != nil {
		return nil, err
	}
	ordinary := build(ReviewAgentID, ReviewAgentID)
	if run.dream == nil {
		return ordinary, nil
	}
	auditEffort := run.effort
	if run.optionalEffort {
		auditEffort = config.ReviewReasoningNone
	}
	// This builder cannot retry an optional effort with the audit still attached.
	audit, err := e.pool.ReviewModelBuilder(ctx, run.providerID, run.model, auditEffort, rec)
	if err != nil {
		return nil, err
	}
	ordinaryBatch := run.ordinaryBatch
	if ordinaryBatch == nil {
		ordinaryBatch = (&reviewBatchTool{}).toolInfo(nil)
	}
	return &dreamReviewModel{
		ordinary: ordinary, first: audit(ReviewAgentID, ReviewAgentID),
		dream: run.dream, ordinaryBatch: ordinaryBatch, optional: run.optionalEffort,
	}, nil
}

// driveReviewer runs one ChatModelAgent with the memory tools. The caller
// owns the outcome lock for onChange; this function writes Err and Note.
func (e *Engine) driveReviewer(run reviewRun, mu *sync.Mutex, outcome *reviewOutcome) {
	parent := run.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, e.cfg.SwarmSnapshot().AgentTimeout())
	defer cancel()
	ctx = provider.WithChatDiscoveryRecovery(provider.WithoutRouteRecovery(ctx))

	if run.maxIter <= 0 {
		run.maxIter = e.cfg.MemorySnapshot().ReviewIterations()
	}
	if strings.TrimSpace(run.description) == "" {
		run.description = "curates this project's memory"
	}
	reviewer, err := e.reviewerModel(ctx, run)
	if err != nil {
		mu.Lock()
		outcome.failure = err
		outcome.Err = publicTurnError(err)
		outcome.StopReason = "error"
		mu.Unlock()
		return
	}
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        ReviewAgentID,
		Description: run.description,
		Instruction: run.instruction,
		Model:       &reviewStreamModel{inner: reviewer, completed: run.completed, scope: run.scope},
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: swarm.RegisteredToolsNode(run.tools, run.sequential),
		},
		MaxIterations: run.maxIter,
	})
	if err != nil {
		mu.Lock()
		outcome.failure = err
		outcome.Err = publicTurnError(err)
		outcome.StopReason = "error"
		mu.Unlock()
		return
	}

	// Always stream. A one-shot completion holds response headers until the
	// JSON body exists, and the configured first-byte cap then fails the review
	// after a turn that itself streamed for minutes. The finished line is
	// the assembled stream; a tool-call frame is not the conclusion.
	// onText only paints when a panel is waiting.
	runnerCfg := adk.RunnerConfig{Agent: agent, EnableStreaming: true}
	iter := adk.NewRunner(ctx, runnerCfg).
		Run(ctx, []adk.Message{schema.UserMessage(run.userMsg)})
	final := ""
	capped := false
	for {
		ev, ok := iter.Next()
		if !ok {
			break
		}
		if ev == nil {
			continue
		}
		if ev.Err != nil {
			if isMaxIterations(ev.Err) {
				capped = true
				break
			}
			mu.Lock()
			outcome.failure = ev.Err
			outcome.Err = publicTurnError(ev.Err)
			outcome.StopReason = "error"
			mu.Unlock()
			break
		}
		if text := reviewAssistantText(ev, run.onText); text != "" {
			final = text
		}
		if ev.Action != nil && ev.Action.Exit {
			break
		}
	}

	if run.completed != nil {
		if note, done := run.completed(); done {
			final = note
		}
	}
	mu.Lock()
	if final != "" || outcome.Note == "" {
		outcome.Note = oneLine(final)
	}
	if outcome.Err != "" {
		outcome.StopReason = "error"
	} else if outcome.StopReason != "completed" {
		switch {
		case capped:
			outcome.StopReason = "iteration_limit"
		case run.completed != nil:
			outcome.StopReason = "proposal_missing"
		default:
			outcome.StopReason = "completed"
		}
	}
	if capped && outcome.Note == "" {
		outcome.Note = reviewCapNote
	}
	mu.Unlock()
}

// reviewUserMessage is the conversation plus the live skills index. The
// instruction is fixed; the index has to ride on the user turn or the
// reviewer cannot merge a family it cannot see.
func (e *Engine) reviewUserMessage(pc *projectContext, transcript string) string {
	return e.reviewUserMessageWithNotes(pc, transcript, nil)
}

func (e *Engine) reviewUserMessageWithNotes(pc *projectContext, transcript string, notes *memory.Snapshot) string {
	if pc == nil || pc.memory == nil {
		return transcript
	}
	if !pc.library {
		if notes == nil {
			if snapshot, err := pc.memory.Read(); err == nil {
				notes = &snapshot
			}
		}
		if notes != nil {
			transcript += fmt.Sprintf("\nCurrent project notes (existing claims may need correction) [%d/%d characters; per-note limit %d]:\n", notes.Chars, notes.Limit, pc.memory.EntryMax())
			if len(notes.Entries) == 0 {
				transcript += "(none)\n"
			} else {
				for _, entry := range notes.Entries {
					transcript += "- " + entry + "\n"
				}
			}
		}
	}
	skills, err := pc.memory.ListSkills()
	if err != nil {
		if pc.library {
			return memory.LibraryReviewMessage(transcript, "")
		}
		return transcript
	}
	families, err := pc.memory.SkillFamilyNames()
	if err != nil {
		families = nil
	}
	if pc.library {
		return memory.LibraryReviewMessage(transcript, memory.LibraryCatalog(skills, families))
	}
	return memory.AttachReviewCatalog(transcript, memory.ReviewCatalog(skills, families))
}

// finishReview folds leftover skill families, then records the outcome. The
// fold runs even when the model never started: catalog hygiene is not a
// function of whether this turn had something new to extract.
func (e *Engine) finishReview(threadID string, turn *store.Turn, pc *projectContext, outcome reviewOutcome) {
	e.finishReviewWithDream(threadID, turn, pc, outcome, nil)
}

func (e *Engine) finishReviewWithDream(threadID string, turn *store.Turn, pc *projectContext, outcome reviewOutcome, dream *dreamReview) {
	if pc != nil {
		outcome.Catalog = pc.reviewKey()
		outcome.Library = pc.library
		if !pc.library && pc.project != nil && outcome.StopReason == "completed" && outcome.Err == "" {
			for _, change := range outcome.Changes {
				if change.Target == memory.ToolSkillManage && change.Action == "patch" && change.Before != nil && change.After != nil {
					outcome.ProjectID = pc.project.ID
					break
				}
			}
		}
	}
	if turn.Status != store.TurnError {
		e.applySkillFold(threadID, turn.ID, pc, &outcome)
	}
	if outcome.StopReason == "completed" && outcome.Err != "" {
		outcome.StopReason = "error"
	}
	if len(outcome.Notes) == 0 {
		outcome.Notes = nil
	}
	if outcome.Timing != nil {
		outcome.Timing.RunUS = time.Since(outcome.Timing.started).Microseconds()
	}
	if outcome.StopReason != "completed" || dream == nil || dream.receipt.Status == "" || !e.commitDream(turn, pc, dream.candidate, &dream.receipt, &outcome) {
		e.recordReview(threadID, turn.ID, outcome)
	}
}

func (e *Engine) foldSkillsAfterTurn(threadID string, turn *store.Turn, pc *projectContext) {
	outcome := reviewOutcome{Trigger: "automatic_fold"}
	if pc != nil {
		outcome.Catalog = pc.reviewKey()
		outcome.Library = pc.library
	}
	e.applySkillFold(threadID, turn.ID, pc, &outcome)
	if !outcome.Changed && outcome.Err == "" {
		return
	}
	if outcome.Note == "" && outcome.Changed {
		outcome.Note = "Folded overlapping skills."
	}
	e.recordReview(threadID, turn.ID, outcome)
}

func (e *Engine) applySkillFold(threadID, turnID string, pc *projectContext, outcome *reviewOutcome) {
	if pc == nil || pc.memory == nil || outcome == nil {
		return
	}
	// Consolidation remains eligible when only automatic extraction is off.
	scope := e.turnMemoryScope(threadID, turnID, pc, false)
	var changes []memory.Change
	var err error
	if denied := scope.publish(context.Background(), func() { changes, err = pc.memory.FoldSkillFamilies() }); denied != nil {
		if !errors.Is(denied, errReviewScopeChanged) && outcome.Err == "" {
			outcome.Err = reviewRefusalReason("storage")
		}
		return
	}
	for _, c := range changes {
		outcome.Changed = true
		outcome.Changes = append(outcome.Changes, c)
		if c.Target == memory.ToolSkillManage {
			outcome.Skills = append(outcome.Skills, c)
		}
	}
	if err != nil {
		if outcome.Err == "" {
			outcome.Err = err.Error()
			if outcome.StopReason != "" {
				outcome.Err = "Recorded skills could not be consolidated."
			}
		}
		return
	}
}

// recordReview stores the review's outcome on the turn it reviewed, so the one
// troubleshooting handle still reaches everything: a turn id in, the review
// out, alongside the model calls it made.
func (e *Engine) recordReview(threadID, turnID string, outcome reviewOutcome) {
	if outcome.Notify == "" {
		outcome.Notify = e.cfg.MemorySnapshot().NotifyLevel()
	}
	// Strings, counters and a slice of them: this cannot fail to encode, and
	// dropping the event would be the wrong answer if it somehow did.
	raw, _ := json.Marshal(outcome)
	e.record(store.Event{
		ThreadID: threadID, TurnID: turnID,
		Kind: KindMemoryReview, AgentID: ReviewAgentID,
		Text: string(raw), Err: outcome.Err,
	})
}

// reviewStreamModel makes the reviewer's HTTP call a stream even when a
// graph node still asks for Generate. Headers then arrive with the first
// token, and silence after that is the provider idle budget — the same
// split compact already uses. A non-streaming body would sit until the
// model finished thinking, which is longer than the first-byte cap.
type reviewStreamModel struct {
	inner     model.BaseChatModel
	completed func() (string, bool)
	scope     *memoryWriteScope
}

func (m *reviewStreamModel) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	if m.completed != nil {
		if note, done := m.completed(); done {
			return schema.AssistantMessage(note, nil), nil
		}
	}
	if err := m.scope.check(ctx); err != nil {
		return nil, err
	}
	return compactStream(ctx, m.inner, in, opts...)
}

func (m *reviewStreamModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	if m.completed != nil {
		if note, done := m.completed(); done {
			return schema.StreamReaderFromArray([]*schema.Message{schema.AssistantMessage(note, nil)}), nil
		}
	}
	if err := m.scope.check(ctx); err != nil {
		return nil, err
	}
	return m.inner.Stream(ctx, in, opts...)
}

// reviewAssistantText is the assistant prose of one event. A stream is
// drained here — the iterator's MessageStream is exclusive — and onText
// sees the text so far so a waiting panel is not a frozen bar. A tool
// call is not the review's conclusion.
func reviewAssistantText(ev *adk.AgentEvent, onText func(string)) string {
	if ev == nil || ev.Output == nil || ev.Output.MessageOutput == nil {
		return ""
	}
	out := ev.Output.MessageOutput
	if out.IsStreaming {
		return streamAssistantText(out.MessageStream, onText)
	}
	return messageText(ev)
}

// streamAssistantText reassembles content chunks. Each chunk is a delta;
// the callback gets the whole sentence so far, the same way a lost delta
// costs nothing on the conversation stream.
func streamAssistantText(sr *schema.StreamReader[*schema.Message], onText func(string)) string {
	if sr == nil {
		return ""
	}
	defer sr.Close()
	var b strings.Builder
	for {
		chunk, err := sr.Recv()
		if err != nil {
			break
		}
		// A delta often has an empty role after the first chunk. Requiring
		// assistant there drops the rest of the sentence. A tool frame is
		// still not the review.
		if chunk == nil || chunk.Content == "" || len(chunk.ToolCalls) > 0 {
			continue
		}
		if chunk.Role != "" && chunk.Role != schema.Assistant {
			continue
		}
		b.WriteString(chunk.Content)
		if onText != nil {
			onText(b.String())
		}
	}
	return strings.TrimSpace(b.String())
}

// messageText pulls the assistant text out of one finished agent event.
// Streamed halves are not a conclusion; the complete message is.
func messageText(ev *adk.AgentEvent) string {
	if ev.Output == nil || ev.Output.MessageOutput == nil {
		return ""
	}
	out := ev.Output.MessageOutput
	if out.IsStreaming || out.Message == nil {
		return ""
	}
	if out.Message.Role != schema.Assistant || len(out.Message.ToolCalls) > 0 {
		return ""
	}
	return strings.TrimSpace(out.Message.Content)
}

func clip(s string, max int) string {
	for offset := range s {
		if max == 0 {
			// Decode only the retained prefix. This also preserves replacement
			// runes for invalid UTF-8 in clipped legacy data.
			return strings.TrimSpace(string([]rune(s[:offset]))) + " …"
		}
		max--
	}
	return s
}

func oneLine(s string) string {
	flat := strings.Join(strings.Fields(s), " ")
	return clip(flat, 200)
}
