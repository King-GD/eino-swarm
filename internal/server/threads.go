package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/gin-gonic/gin"
)

type createThreadRequest struct {
	store.ComposerSelection
	Title     string `json:"title"`
	ProjectID string `json:"project_id"`
}

type threadView struct {
	ScheduleSource *store.ScheduleSource `json:"schedule_source,omitempty"`
	ID             string                `json:"id"`
	Title          string                `json:"title"`
	// TitleAuto is always sent: a missing field is indistinguishable from
	// false, and the sidebar needs the true value to keep a generated name
	// across a listing fetch that still has the placeholder.
	TitleAuto       bool   `json:"title_auto"`
	ProjectID       string `json:"project_id"`
	ProviderID      string `json:"provider_id"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
	WebExecution    string `json:"web_execution,omitempty"`
	Goal            string `json:"goal"`
	GoalComplete    bool   `json:"goal_complete"`
	GoalBlocked     bool   `json:"goal_blocked"`
	GoalBlockReason string `json:"goal_block_reason,omitempty"`
	GoalCapped      bool   `json:"goal_capped"`
	GoalIdle        bool   `json:"goal_idle"`
	GoalPauseReason string `json:"goal_pause_reason,omitempty"`
	PlanMode        bool   `json:"plan_mode"`
	PlanMarkdown    string `json:"plan_markdown,omitempty"`
	GoalAutoTurns   int    `json:"goal_auto_turns,omitempty"`
	GoalStartedAt   string `json:"goal_started_at,omitempty"`
	Compacted       bool   `json:"compacted"`
	ContextChars    int    `json:"context_chars,omitempty"`
	ContextBudget   int    `json:"context_budget,omitempty"`
	Archived        bool   `json:"archived"`
	Pinned          bool   `json:"pinned"`
	PinnedAt        string `json:"pinned_at,omitempty"`
	SortRank        int    `json:"sort_rank"`
	CreatedAt       string `json:"created_at"`
	LastActiveAt    string `json:"last_active_at"`
	Running         bool   `json:"running"`
	Unread          bool   `json:"unread"`
	CompletedSeq    int64  `json:"completed_seq"`
	// Live only: ask_user is blocked waiting for the human. The turn is
	// still Running. Omitted when idle so a listing of finished rows
	// does not dump a field of falses.
	AwaitingAnswer bool `json:"awaiting_answer,omitempty"`
	// Parked thread wake: the next turn is that wait, not a live tool call.
	// Omitted when idle-without-a-wait so a listing of finished rows does
	// not dump a field of falses.
	Waiting bool `json:"waiting,omitempty"`
}

func viewThread(th *store.Thread, running, awaitingAnswer, waiting bool) threadView {
	v := threadView{
		ScheduleSource:  th.ScheduleSource,
		ID:              th.ID,
		Title:           th.Title,
		TitleAuto:       th.TitleAuto,
		ProjectID:       th.ProjectID,
		ProviderID:      th.ProviderID,
		Model:           th.Model,
		ReasoningEffort: th.ReasoningEffort,
		WebExecution:    th.WebExecution,
		Goal:            th.Goal,
		GoalComplete:    th.GoalComplete,
		GoalBlocked:     th.GoalBlocked,
		GoalBlockReason: th.GoalBlockReason,
		GoalCapped:      th.GoalCapped,
		GoalIdle:        th.GoalIdle,
		GoalPauseReason: th.GoalPauseReason,
		PlanMode:        th.PlanMode,
		PlanMarkdown:    th.PlanMarkdown,
		GoalAutoTurns:   th.GoalAutoTurns,
		Compacted:       strings.TrimSpace(th.CompactSummary) != "" && th.CompactThroughSeq > 0,
		Archived:        th.Archived,
		Pinned:          th.Pinned,
		SortRank:        th.SortRank,
		CreatedAt:       th.CreatedAt.Format(timeFormat),
		LastActiveAt:    th.LastActiveAt.Format(timeFormat),
		Running:         running,
		Unread:          th.CompletedSeq > th.ReadCompletedSeq,
		CompletedSeq:    th.CompletedSeq,
		AwaitingAnswer:  awaitingAnswer,
		Waiting:         waiting,
	}
	if th.GoalStartedAt != nil && !th.GoalStartedAt.IsZero() {
		v.GoalStartedAt = th.GoalStartedAt.Format(timeFormat)
	}
	if th.PinnedAt != nil && !th.PinnedAt.IsZero() {
		v.PinnedAt = th.PinnedAt.Format(timeFormat)
	}
	return v
}

func viewThreadWithUsage(th *store.Thread, running, awaitingAnswer, waiting bool, chars, budget int) threadView {
	v := viewThread(th, running, awaitingAnswer, waiting)
	v.ContextChars = chars
	v.ContextBudget = budget
	return v
}

func (s *Server) listThreads(c *gin.Context) {
	threads, err := s.engine.Store().ListThreadsWithScheduleSources(c.Query("archived") == "1", c.Query("project"))
	if err != nil {
		s.fail(c, err)
		return
	}
	// One pass over the live runtimes instead of a status lookup per row: the
	// sidebar renders every conversation, and most of them are idle.
	running := map[string]bool{}
	for _, id := range s.engine.Running() {
		running[id] = true
	}
	asking := map[string]bool{}
	for _, id := range s.engine.AwaitingAnswer() {
		asking[id] = true
	}
	waiting := map[string]bool{}
	for _, id := range s.engine.Waiting() {
		waiting[id] = true
	}
	out := make([]threadView, 0, len(threads))
	for i := range threads {
		out = append(out, viewThread(&threads[i], running[threads[i].ID], asking[threads[i].ID], waiting[threads[i].ID]))
	}
	c.JSON(http.StatusOK, gin.H{"threads": out})
}

const timeFormat = "2006-01-02T15:04:05.000Z07:00"

func (s *Server) createThread(c *gin.Context) {
	var req createThreadRequest
	if err := c.ShouldBindJSON(&req); err != nil && err.Error() != "EOF" {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	th, err := s.engine.CreateThreadWithSelection(req.Title, req.ProjectID, req.ComposerSelection)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"thread": viewThread(th, false, false, false)})
}

func (s *Server) getThread(c *gin.Context) {
	th, ok := s.lookupThread(c, s.engine.Store().GetThreadWithScheduleSource)
	if !ok {
		return
	}
	status := s.engine.Status(th.ID)
	status.GoalVerification = s.engine.GoalVerificationProgress(c.Request.Context(), th)
	chars, budget, err := s.engine.ContextUsage(th.ID)
	if err != nil {
		s.fail(c, err)
		return
	}
	usage, err := s.engine.Usage(th.ID, status.TurnID)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"thread": viewThreadWithUsage(th, status.Running, status.AwaitingAnswer, status.Waiting, chars, budget),
		"status": status,
		"usage":  usage,
	})
}

// An omitted comparison is the legacy unconditional edit. Explicit null,
// duplicate fields and wrong types must never select that behavior.
type planPatchText struct{ text *string }

func (v *planPatchText) UnmarshalJSON(data []byte) error {
	if v.text != nil || json.Unmarshal(data, &v.text) != nil || v.text == nil {
		return errors.New("plan fields require one string each")
	}
	return nil
}

type patchThreadRequest struct {
	Title           *string `json:"title"`
	ProviderID      *string `json:"provider_id"`
	Model           *string `json:"model"`
	ReasoningEffort *string `json:"reasoning_effort"`
	WebExecution    *string `json:"web_execution"`
	Goal            *string `json:"goal"`
	// GoalEdit, with goal, changes the objective text without reopening
	// pursuit. A completed goal is still reopened. Missing or false is a
	// full set/clear.
	GoalEdit *bool `json:"goal_edit"`
	// GoalResume starts the next turn for an open objective (blocked,
	// capped, or idle). Complete or missing goals are rejected.
	GoalResume           *bool         `json:"goal_resume"`
	PlanMode             *bool         `json:"plan_mode"`
	PlanMarkdown         planPatchText `json:"plan_markdown"`
	ExpectedPlanMarkdown planPatchText `json:"expected_plan_markdown"`
	Archived             *bool         `json:"archived"`
	Pinned               *bool         `json:"pinned"`
	// ProjectID moves a conversation into a project or, when empty, out of
	// every project. Its files stay where they are.
	ProjectID *string `json:"project_id"`
}

func (s *Server) patchThread(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var req patchThreadRequest
	dec := json.NewDecoder(c.Request.Body)
	if err := dec.Decode(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	if req.ExpectedPlanMarkdown.text != nil {
		// A failed condition cannot leave other fields partially changed.
		edit := patchThreadRequest{PlanMarkdown: req.PlanMarkdown, ExpectedPlanMarkdown: req.ExpectedPlanMarkdown}
		if req.PlanMarkdown.text == nil || req != edit || dec.Decode(new(any)) != io.EOF {
			badRequest(c, "send a conditional plan edit separately")
			return
		}
	}
	if req.WebExecution != nil {
		if _, err := config.ParseWebExecution(*req.WebExecution); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.Title != nil {
		if strings.TrimSpace(*req.Title) == "" {
			badRequest(c, "a conversation title cannot be empty")
			return
		}
		if err := s.engine.RenameThread(th.ID, *req.Title); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.ProviderID != nil || req.Model != nil {
		providerID := th.ProviderID
		if req.ProviderID != nil {
			providerID = *req.ProviderID
		}
		model := th.Model
		if req.Model != nil {
			model = *req.Model
		}
		if (providerID != th.ProviderID || model != th.Model) && s.rejectCustomModels(c) {
			return
		}
		if err := s.engine.SetThreadProvider(th.ID, providerID, model); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.ReasoningEffort != nil {
		if err := s.engine.SetThreadReasoning(th.ID, *req.ReasoningEffort); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.WebExecution != nil {
		if err := s.engine.SetThreadWebExecution(th.ID, *req.WebExecution); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.Goal != nil {
		var err error
		if req.GoalEdit != nil && *req.GoalEdit {
			err = s.engine.EditThreadGoal(th.ID, *req.Goal)
		} else {
			err = s.engine.SetThreadGoal(th.ID, *req.Goal)
		}
		if err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.GoalResume != nil && *req.GoalResume {
		if s.rejectSignedOut(c) {
			return
		}
		if _, err := s.engine.ResumeThreadGoal(th.ID); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.PlanMode != nil {
		if err := s.engine.SetPlanMode(th.ID, *req.PlanMode); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.PlanMarkdown.text != nil {
		if err := s.engine.SavePlanMarkdownIfCurrent(th.ID, *req.PlanMarkdown.text, req.ExpectedPlanMarkdown.text); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.Archived != nil {
		if err := s.engine.SetThreadArchived(th.ID, *req.Archived); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.Pinned != nil {
		if err := s.engine.SetThreadPinned(th.ID, *req.Pinned); err != nil {
			s.fail(c, err)
			return
		}
	}
	if req.ProjectID != nil {
		if err := s.engine.MoveThread(th.ID, *req.ProjectID); err != nil {
			s.fail(c, err)
			return
		}
	}
	s.getThread(c)
}

func (s *Server) deleteThread(c *gin.Context) {
	if _, ok := s.thread(c); !ok {
		return
	}
	if err := s.engine.DeleteThread(c.Param("id")); err != nil {
		s.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---------- turns ----------

type turnRequest struct {
	PlanningOnly   bool           `json:"planning_only"`
	Text           string         `json:"text"`
	Images         []rawImageJSON `json:"images"`
	Files          []string       `json:"files"`
	RemoveImageIDs []string       `json:"remove_image_ids"`
	FromEventSeq   int64          `json:"from_event_seq"`
	HistoryReport  bool           `json:"history_report"`
	// Model is the name the composer is showing. The engine remembers it only
	// when the conversation has no model and no user-configured default.
	Model string `json:"model"`
}

type rawImageJSON struct {
	Name string `json:"name"`
	MIME string `json:"mime"`
	Data string `json:"data"`
}

func (req turnRequest) input(planning bool) (engine.UserInput, error) {
	images, err := engine.DecodeImages(rawImages(req.Images))
	if err != nil {
		return engine.UserInput{}, err
	}
	return engine.UserInput{
		Text: req.Text, Images: images, Files: req.Files,
		RequirePlanning: planning || req.PlanningOnly,
		HistoryReport:   req.HistoryReport, ComposerModel: req.Model,
	}, nil
}

func rawImages(in []rawImageJSON) []engine.RawImage {
	out := make([]engine.RawImage, 0, len(in))
	for _, img := range in {
		out = append(out, engine.RawImage{Name: img.Name, MIME: img.MIME, Data: img.Data})
	}
	return out
}

func (s *Server) startTurn(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var req turnRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	in, err := req.input(th.PlanMode)
	if err != nil {
		s.fail(c, err)
		return
	}
	// Steer must not rewind: ordinary Enter while idle falls through to
	// StartTurn without this field. Only this endpoint is "edit and resend".
	in.FromEventSeq = req.FromEventSeq
	in.RemoveImageIDs = req.RemoveImageIDs
	if s.rejectSignedOut(c) {
		return
	}
	turn, err := s.engine.StartTurnInput(th.ID, in)
	if err != nil {
		s.fail(c, err)
		return
	}
	// 202: the turn is accepted and running. Its answer arrives on the event
	// stream, because a turn routinely outlives the request that started it.
	c.JSON(http.StatusAccepted, gin.H{"turn": turn})
}

// steer delivers guidance to a running turn. When nothing is running it starts
// a turn instead: from the user's side both are "I pressed Enter", and making
// the browser decide would race with the turn finishing.
func (s *Server) steer(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var req turnRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	if req.HistoryReport {
		badRequest(c, "history report requests must start a new turn")
		return
	}
	in, err := req.input(th.PlanMode)
	if err != nil {
		s.fail(c, err)
		return
	}
	if s.rejectSignedOut(c) {
		return
	}
	if engine.IsImageCommand(in.Text) || engine.IsOCRCommand(in.Text) {
		turn, err := s.engine.StartTurnInput(th.ID, in)
		if err != nil {
			s.fail(c, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"steered": false, "turn": turn})
		return
	}
	err = s.engine.SteerInput(th.ID, in)
	if err == nil {
		c.JSON(http.StatusAccepted, gin.H{"steered": true})
		return
	}
	if !isIdle(err) {
		s.fail(c, err)
		return
	}
	turn, startErr := s.engine.StartTurnInput(th.ID, in)
	if startErr != nil {
		s.fail(c, startErr)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"steered": false, "turn": turn})
}

func isIdle(err error) bool {
	return err != nil && errors.Is(err, engine.ErrIdle)
}

func (s *Server) interrupt(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	if err := s.engine.Interrupt(th.ID); err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"interrupted": true})
}

type continueRequest struct {
	engine.ContinueTarget
	Continue *bool `json:"continue"`
}

func (s *Server) continueTurn(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var req continueRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	if req.Continue == nil {
		badRequest(c, "continue must be true or false")
		return
	}
	if s.rejectSignedOut(c) {
		return
	}
	if err := s.engine.ContinueTurnTarget(th.ID, *req.Continue, req.ContinueTarget); err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"continued": *req.Continue})
}

type retryFailedRequest struct {
	TurnID string `json:"turn_id"`
}

func (s *Server) retryFailedTurn(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var req retryFailedRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	if strings.TrimSpace(req.TurnID) == "" {
		badRequest(c, "turn_id is required")
		return
	}
	if s.rejectSignedOut(c) {
		return
	}
	turn, err := s.engine.RetryFailedTurn(th.ID, strings.TrimSpace(req.TurnID))
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"turn": turn})
}

func (s *Server) listTurns(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	turns, err := s.engine.Store().ListTurnOpenings(th.ID)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"turns": turns})
}

func (s *Server) compactThread(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	if s.rejectSignedOut(c) {
		return
	}
	th, err := s.engine.CompactThread(th.ID)
	if err != nil {
		s.fail(c, err)
		return
	}
	status := s.engine.Status(th.ID)
	chars, budget, err := s.engine.ContextUsage(th.ID)
	if err != nil {
		s.fail(c, err)
		return
	}
	usage, err := s.engine.Usage(th.ID, status.TurnID)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"thread": viewThreadWithUsage(th, status.Running, status.AwaitingAnswer, status.Waiting, chars, budget),
		"status": status,
		"usage":  usage,
	})
}
