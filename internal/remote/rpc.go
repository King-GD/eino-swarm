package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
)

// Handle runs one slim RPC against the local engine. Pairlink only
// transports the bytes; this is the application protocol.
func Handle(eng *engine.Engine, cfg config.RemoteConfig, req Request, path, sessionID string) Response {
	return HandleWith(eng, cfg, nil, req, path, sessionID)
}

// HandleWith is Handle plus the link's upload staging. A nil stage still
// serves every op that does not carry bytes; put and a send that names puts
// fail closed instead of pretending the file arrived.
func HandleWith(eng *engine.Engine, cfg config.RemoteConfig, stage *Staging, req Request, path, sessionID string) Response {
	resp := dispatch(eng, cfg, stage, req, path, sessionID)
	if resp.Code == "followup_changed" {
		resp = attachFollowups(eng, resp, req.ThreadID)
	}
	return withHost(resp, cfg)
}

func dispatch(eng *engine.Engine, cfg config.RemoteConfig, stage *Staging, req Request, path, sessionID string) Response {
	if req.V != 0 && req.V != ProtocolV {
		return fail(req.ID, path, sessionID, "bad_version", "unsupported protocol version")
	}
	if err := requireStartupReady(eng, req.Op); err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	if strings.TrimSpace(req.Op) == OpFollowupSelection {
		if !req.selectQueueItem() {
			return fail(req.ID, path, sessionID, "bad_request", "invalid queue selection")
		}
	} else if req.Selection != nil {
		return fail(req.ID, path, sessionID, "bad_request", "selection requires followup_selection")
	} else if strings.TrimSpace(req.Op) == OpPlanningInput {
		if !req.planningSubmission() {
			return fail(req.ID, path, sessionID, "bad_request", "planning_input requires a supported submission and thread_id")
		}
		req.Op = req.PlanningAction
		req.requirePlanning = true
	}
	if err := req.observeInputMode(eng); err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	switch strings.TrimSpace(req.Op) {
	case OpSetProductMode:
		return handleProductMode(eng, req, path, sessionID)
	case OpMeta:
		resp := okBase(req.ID, path, sessionID)
		state, progress := eng.StartupStatus()
		resp.Startup, resp.Restore = state, &progress
		generation, genErr := eng.DataGeneration()
		if genErr != nil {
			return mapErr(req.ID, path, sessionID, genErr)
		}
		resp.DataGeneration = &generation
		swarm := eng.Config().SwarmSnapshot()
		resp.GraphAvailable = swarm.Graph
		resp.GraphCorrectionAvailable = swarm.Graph
		resp.GraphBasicAvailable = swarm.Graph
		resp.ComposerPredictions = &swarm.ComposerPredictions
		resp.ProductMode = eng.Config().Snapshot().Product.Resolved()
		policy := eng.ModelPolicyView()
		resp.ModelPolicy = &policy
		resp.WebExecutionSupported = true
		webStatus := tools.DescribeWebExecution(eng.Config())
		resp.WebExecutionStatus = &webStatus
		resp.Speech = speechSnapshot(eng)
		return boundSpeechResponse(resp, false)
	case OpSideChat, OpSideChatCancel:
		return fail(req.ID, path, sessionID, "link_required", "side chat requires a paired link")
	case OpSideChatHistory:
		return handleSideChatHistory(eng, req, path, sessionID)
	case OpTranslateSelection:
		return handleSelectionTranslation(context.Background(), eng, req, path, sessionID)
	case OpRefreshCapabilities:
		ctx, cancel := context.WithTimeout(context.Background(), config.DefaultDiscoverTimeout)
		defer cancel()
		if err := eng.Providers().RefreshCapabilities(ctx); err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		return handleCatalog(eng, req, path, sessionID)
	case OpSpeechConfig:
		resp := okBase(req.ID, path, sessionID)
		resp.Speech = speechSnapshot(eng)
		return boundSpeechResponse(resp, true)
	case OpList, OpMore:
		return handleList(eng, cfg, req, path, sessionID)
	case OpInboxCheck:
		return handleInboxCheck(eng, req, path, sessionID)
	case OpClients:
		// Older phones use this reply to clear their cached Clients section.
		resp := okBase(req.ID, path, sessionID)
		resp.Clients = &ClientCatalog{}
		return resp
	case OpClientRead:
		if req.Before < 0 {
			return fail(req.ID, path, sessionID, "bad_request", "before must be a byte offset")
		}
		return fail(req.ID, path, sessionID, "not_found", "task not found")
	case OpGraph:
		return handleGraph(eng, req, path, sessionID)
	case OpGraphMerge:
		return handleGraphMerge(eng, req, path, sessionID)
	case OpGraphExtract:
		return handleGraphReplay(eng, req, false, path, sessionID)
	case OpGraphEnrich:
		return handleGraphReplay(eng, req, true, path, sessionID)
	case OpGraphCorrect:
		return handleGraphCorrection(eng, req, path, sessionID)
	case OpTaskPanels:
		return handleTaskPanels(eng, req, path, sessionID)
	case OpTaskPanelRead, OpTaskPanelCancel, OpTaskPanelClose:
		return fail(req.ID, path, sessionID, "link_required", "panel transfers require a paired link")
	case OpFiles:
		return handleFiles(eng, req, path, sessionID)
	case OpFileChunk:
		return handleFileChunk(eng, req, path, sessionID)
	case OpOCRCheck:
		return okBase(req.ID, path, sessionID)
	case OpOCRText:
		return handleOCRText(eng.Store(), req, path, sessionID)
	case OpInputImageChunk:
		return handleImageChunk(eng.OpenInputImage, req, path, sessionID)
	case OpGeneratedImageChunk:
		return handleImageChunk(eng.OpenGeneratedImage, req, path, sessionID)
	case OpOpen:
		return handleOpen(eng, cfg, req, path, sessionID)
	case OpRead:
		if err := eng.Store().MarkThreadRead(req.ThreadID, req.CompletedSeq); err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		return handleOpen(eng, cfg, req, path, sessionID)
	case OpStart:
		return composeStart(eng, cfg, stage, req, path, sessionID)
	case OpSend:
		return composeSend(eng, stage, req, path, sessionID)
	case OpEditInput:
		return editInput(eng, cfg, req, path, sessionID)
	case OpRetryFailed:
		threadID, turnID := strings.TrimSpace(req.ThreadID), strings.TrimSpace(req.ExpectedTurn)
		if threadID == "" || turnID == "" {
			return fail(req.ID, path, sessionID, "bad_request", "thread_id and expected_turn_id are required")
		}
		turn, err := eng.RetryFailedTurn(threadID, turnID)
		if err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		resp := okBase(req.ID, path, sessionID)
		resp.TurnID = turn.ID
		return resp
	case OpDeliver:
		return composeDelivery(eng, stage, req, path, sessionID)
	case OpSteer:
		return composeSteer(eng, stage, req, path, sessionID)
	case OpGetTimeouts, OpSetTimeouts:
		return handleTimeoutSettings(eng, req, path, sessionID)
	case OpGetCompletionLimit, OpSetCompletionLimit:
		return handleCompletionLimit(eng, req, path, sessionID)
	case OpProjectGet, OpProjectCreate, OpProjectUpdate:
		return handleProjectSettings(eng, req, path, sessionID)
	case OpCatalog:
		return handleCatalog(eng, req, path, sessionID)
	case OpRefreshCatalog:
		ctx, cancel := context.WithTimeout(context.Background(), config.DefaultDiscoverTimeout)
		defer cancel()
		return handleCatalogRefresh(ctx, eng, req, path, sessionID)
	case OpTune:
		return handleTune(eng, req, path, sessionID)
	case OpPut:
		if req.Purpose != "" {
			return fail(req.ID, path, sessionID, "bad_request", "audio uploads require a live link")
		}
		return acceptPut(stage, req, path, sessionID)
	case OpFollowupDrop:
		if err := eng.DeleteFollowupRevision(req.ThreadID, req.FollowupID, req.selectedSeq); err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		return attachFollowups(eng, okBase(req.ID, path, sessionID), req.ThreadID)
	case OpFollowupSteer:
		_, err := eng.SteerFollowupRevision(req.ThreadID, req.FollowupID, req.requirePlanning, req.selectedSeq)
		if err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		return attachFollowups(eng, okBase(req.ID, path, sessionID), req.ThreadID)
	case OpPreempt:
		return opErr(req.ID, path, sessionID, eng.Preempt(req.ThreadID))
	case OpStop:
		err := eng.Interrupt(req.ThreadID)
		return opErr(req.ID, path, sessionID, err)
	case OpContinue:
		if req.Continue == nil {
			return fail(req.ID, path, sessionID, "bad_request", "continue required")
		}
		return opErr(req.ID, path, sessionID, eng.ContinueTurnTarget(req.ThreadID, *req.Continue, engine.ContinueTarget{
			TurnID: req.ExpectedTurn, PauseID: req.ContinuePauseID,
		}))
	case OpAnswer:
		return handleAnswer(eng, req, path, sessionID)
	case OpLog:
		return handleLog(eng, cfg, req, path, sessionID)
	case OpGoalVerificationReceipt:
		return handleGoalVerificationReceipt(eng.Store(), req, path, sessionID)
	case OpRunNow:
		return handleRunNow(eng, req, path, sessionID)
	case OpCancelWait:
		return handleCancelWait(eng, req, path, sessionID)
	case OpResumeGoal:
		_, err := eng.ResumeThreadGoal(req.ThreadID)
		return opErr(req.ID, path, sessionID, err)
	default:
		return fail(req.ID, path, sessionID, "unknown_op", "unknown op")
	}
}

func withHost(resp Response, cfg config.RemoteConfig) Response {
	if !resp.OK {
		return resp
	}
	name := strings.TrimSpace(cfg.DisplayName)
	if name == "" {
		return resp
	}
	resp.Host = config.SeedRemoteDisplayName(name)
	return resp
}

func handleList(eng *engine.Engine, cfg config.RemoteConfig, req Request, path, sessionID string) Response {
	resp := okBase(req.ID, path, sessionID)
	if req.Group == GroupAttention {
		if req.Op == OpMore && req.CountOnly {
			count, err := eng.Store().CountIdleUnreadThreads(eng.Running())
			if err != nil {
				return mapErr(req.ID, path, sessionID, err)
			}
			resp.AttentionCount = &count
			return resp
		}
		return packAttention(eng, cfg, req, resp)
	}
	ps, err := listProjects(eng)
	if err != nil {
		return fail(req.ID, path, sessionID, "", fmtErr(err))
	}
	resp.Projects = ps
	resp.Running = runningViews(eng, cfg)
	all, err := sortedThreads(eng)
	if err != nil {
		return fail(req.ID, path, sessionID, "", fmtErr(err))
	}
	resp.InboxRevision = inboxRevision(all)
	idle := excludeLiveThreads(all, runningIDs(resp.Running))
	bucket := idle
	if req.Group != "" {
		bucket = threadsInGroup(idle, req.Group)
	}
	page, next, more := pageThreads(bucket, req.Cursor, cfg.ThreadLimit)
	for _, th := range page {
		resp.Threads = append(resp.Threads, threadView(eng, th, cfg))
	}
	resp.More = more
	resp.Next = next
	// The first page names every section. A later page is one section, and
	// an old phone never sends Group, so its global cursor is unchanged.
	if req.Op == OpList && req.Group == "" && req.Cursor == "" {
		resp.Groups = inboxGroups(eng, cfg, ps, idle)
		return packAttention(eng, cfg, req, resp)
	}
	return resp
}

func handleOpen(eng *engine.Engine, cfg config.RemoteConfig, req Request, path, sessionID string) Response {
	d, err := openDetail(eng, req.ThreadID, cfg)
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	resp := okBase(req.ID, path, sessionID)
	// Recheck on the visible completion acknowledgement. A phone may
	// have received the error without its watch eligibility hint.
	if req.Op == OpRead && d.Running == nil && req.CompletedSeq == d.CompletedSeq {
		d.RetryableTurnID = eng.RetryableFailureID(req.ThreadID, nil)
	}
	resp.Detail = d
	return resp
}

func handleAnswer(eng *engine.Engine, req Request, path, sessionID string) Response {
	in := engine.AskInput{ExpectedTurnID: req.ExpectedTurn, CallID: req.CallID, Text: req.Text, RequirePlanning: req.requirePlanning}
	if len(req.Answers) > 0 && string(req.Answers) != "null" {
		if err := json.Unmarshal(req.Answers, &in.Answers); err != nil {
			return fail(req.ID, path, sessionID, "bad_request", "could not read answers")
		}
	}
	return opErr(req.ID, path, sessionID, eng.AnswerTurnInput(req.ThreadID, in))
}

func handleRunNow(eng *engine.Engine, req Request, path, sessionID string) Response {
	row, err := parkedWake(eng, req.ThreadID)
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	_, err = eng.RunScheduleNow(row.ID)
	return opErr(req.ID, path, sessionID, err)
}

func handleCancelWait(eng *engine.Engine, req Request, path, sessionID string) Response {
	row, err := parkedWake(eng, req.ThreadID)
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	return opErr(req.ID, path, sessionID, eng.CancelSchedule(row.ID))
}

func parkedWake(eng *engine.Engine, threadID string) (*store.Schedule, error) {
	row, err := eng.Store().ActiveThreadWake(threadID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, engine.ErrIdle
	}
	return row, nil
}

func opErr(id, path, sessionID string, err error) Response {
	if err != nil {
		return mapErr(id, path, sessionID, err)
	}
	return okBase(id, path, sessionID)
}

func mapErr(id, path, sessionID string, err error) Response {
	switch {
	case errors.Is(err, engine.ErrFileScope):
		return fail(id, path, sessionID, "file_scope", err.Error())
	case errors.Is(err, engine.ErrFileRoot):
		return fail(id, path, sessionID, "file_root_changed", err.Error())
	case errors.Is(err, provider.ErrModelPolicy):
		return fail(id, path, sessionID, "custom_models_disabled", err.Error())
	case errors.Is(err, provider.ErrReasoningEffortUnsupported):
		return fail(id, path, sessionID, "reasoning_effort_unsupported", err.Error())
	case errors.Is(err, provider.ErrAccountLoginRequired):
		return fail(id, path, sessionID, "login_required", err.Error())
	case errors.Is(err, engine.ErrRestoring):
		return fail(id, path, sessionID, "restoring", err.Error())
	case errors.Is(err, engine.ErrEngineStopping):
		return fail(id, path, sessionID, "engine_stopping", err.Error())
	case errors.Is(err, engine.ErrBackupBusy):
		return fail(id, path, sessionID, "backup_busy", err.Error())
	case errors.Is(err, engine.ErrGraphDisabled):
		return fail(id, path, sessionID, "graph_disabled", err.Error())
	case errors.Is(err, graph.ErrConflict):
		return fail(id, path, sessionID, "graph_conflict", err.Error())
	case errors.Is(err, graph.ErrInvalid):
		return fail(id, path, sessionID, "graph_invalid", err.Error())
	case errors.Is(err, engine.ErrOCRImages), errors.Is(err, engine.ErrOCRUnavailable), errors.Is(err, engine.ErrOCRAccess):
		return fail(id, path, sessionID, err.Error(), err.Error())
	case errors.Is(err, engine.ErrImageUnavailable):
		return fail(id, path, sessionID, "image_generation_unavailable", err.Error())
	case errors.Is(err, engine.ErrImagePrompt):
		return fail(id, path, sessionID, "image_generation_invalid_prompt", err.Error())
	case errors.Is(err, engine.ErrImageTextOnly):
		return fail(id, path, sessionID, "image_generation_text_only", err.Error())
	case errors.Is(err, engine.ErrImageReadOnly):
		return fail(id, path, sessionID, "image_generation_read_only", err.Error())
	case errors.Is(err, engine.ErrNoFailedTurn):
		return fail(id, path, sessionID, "no_failed_turn", err.Error())
	case errors.Is(err, engine.ErrBusy):
		return fail(id, path, sessionID, "busy", err.Error())
	case errors.Is(err, engine.ErrIdle):
		return fail(id, path, sessionID, "idle", err.Error())
	case errors.Is(err, engine.ErrInvalidContinueTarget):
		return fail(id, path, sessionID, "bad_request", err.Error())
	case errors.Is(err, engine.ErrAskMismatch):
		return fail(id, path, sessionID, "ask_mismatch", err.Error())
	case errors.Is(err, store.ErrPlanChanged):
		return fail(id, path, sessionID, "plan_changed", err.Error())
	case errors.Is(err, store.ErrGoalAdmissionChanged):
		return fail(id, path, sessionID, "goal_changed", err.Error())
	case errors.Is(err, store.ErrDraftFollowupChanged):
		return fail(id, path, sessionID, "followup_changed", err.Error())
	case errors.Is(err, store.ErrFollowupPlanning):
		return fail(id, path, sessionID, "followup_planning_required", err.Error())
	case errors.Is(err, engine.ErrDeliveryTurnChanged):
		return fail(id, path, sessionID, "delivery_turn_changed", err.Error())
	case errors.Is(err, engine.ErrInvalidDelivery):
		return fail(id, path, sessionID, "invalid_delivery", err.Error())
	case errors.Is(err, engine.ErrSkippedBusy):
		return fail(id, path, sessionID, "skipped_busy", err.Error())
	case errors.Is(err, store.ErrScheduleFireChanged):
		return fail(id, path, sessionID, "schedule_changed", err.Error())
	case errors.Is(err, store.ErrNotFound):
		return fail(id, path, sessionID, "not_found", err.Error())
	case errors.Is(err, store.ErrInvalidCompletionSeq):
		return fail(id, path, sessionID, "bad_request", err.Error())
	default:
		return fail(id, path, sessionID, "", fmtErr(err))
	}
}
