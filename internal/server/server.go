// Package server is the HTTP surface both front ends run on. The desktop
// window and the browser load the same origin and use the same endpoints, so
// uploads, downloads and the event stream have exactly one implementation
// rather than one per shell.
package server

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/backup"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/conversationdoc"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/search"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/terminal"
	"github.com/LubyRuffy/eino-swarm/internal/update"
	"github.com/gin-gonic/gin"
)

// Mode says which shell is in front of this server, which the UI uses to
// decide whether to offer native affordances.
const (
	ModeWeb     = "web"
	ModeDesktop = "desktop"
	// ModeEngine is the shared process shells attach to. Chrome (traffic
	// lights, drag) is decided by the shell, not by this value, because one
	// process serves every window.
	ModeEngine = "engine"
)

// Options configures a server.
type Options struct {
	Engine  *engine.Engine
	Logger  *slog.Logger
	Version string
	// Mode is ModeWeb, ModeDesktop, or ModeEngine.
	Mode string
	// Assets serves the built front end. When nil the API still works, which
	// is what the handler tests and `zwai trace` rely on.
	Assets fs.FS
	// Reveal shows a path in the platform file manager. Only the desktop shell
	// supplies it; in a browser the download endpoint is the way to get a file
	// out, so the UI hides the affordance when this is absent.
	Reveal func(path string) error
	// OpenURL opens an http(s) URL in the platform browser. A loopback engine
	// supplies it so the desktop window can leave the webview. A browser tab
	// on that same process does not call it.
	OpenURL func(url string) error
	// Updater checks and installs desktop releases.
	// Nil means this process does not offer desktop updates.
	Updater update.Checker
}

// Server owns the router.
type Server struct {
	voiceCalls   voiceSessions
	opts         Options
	engine       *engine.Engine
	log          *slog.Logger
	router       *gin.Engine
	terminals    *terminal.Hub
	remote       *remote.Host
	search       *search.Service
	presence     *presence
	updater      update.Checker
	translations chan struct{}
	imageOCR     chan struct{}
	audioCalls   chan struct{}
	pdfExports   chan struct{}
}

// New builds the server and its routes.
func New(opts Options) (*Server, error) {
	if opts.Engine == nil {
		return nil, errors.New("server: an engine is required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Mode == "" {
		opts.Mode = ModeWeb
	}
	gin.SetMode(gin.ReleaseMode)

	s := &Server{
		opts: opts, engine: opts.Engine, log: opts.Logger,
		terminals:    terminal.NewHub(terminal.MaxSessions),
		presence:     newPresence(),
		updater:      opts.Updater,
		translations: make(chan struct{}, selectionTranslationConcurrency),
		imageOCR:     make(chan struct{}, imageOCRConcurrency),
		audioCalls:   make(chan struct{}, speechHTTPConcurrency),
		pdfExports:   make(chan struct{}, 1),
	}
	r := gin.New()
	r.Use(gin.CustomRecovery(recoverServerPanic), s.accessLog())
	// A local app has no cross-origin clients to serve, and a permissive CORS
	// policy on a loopback port is how a random web page in another tab gets
	// to read the user's conversations. Same-origin only, no exceptions.
	r.MaxMultipartMemory = maxUploadMemory

	api := r.Group("/api")
	api.Use(s.rejectForeignOrigin(), s.requireStartupReady())
	{
		s.registerTaskPanels(api)
		s.registerConversationExport(api)
		api.GET("/meta", s.getMeta)
		api.POST("/account/capabilities/refresh", s.refreshCapabilities)
		api.POST("/desktop/recovery", s.postDesktopRecovery)
		api.GET("/composer/drafts/:key", s.getComposerDraft)
		api.PUT("/composer/drafts/:key", s.putComposerDraft)
		api.DELETE("/composer/drafts/:key", s.clearComposerDraft)
		api.GET("/composer/drafts/:key/files/:file", s.getComposerDraftFile)
		api.GET("/engine/restart", s.restartStatus)
		api.POST("/engine/restart", s.prepareRestart)
		api.GET("/update", s.getUpdate)
		api.POST("/update", s.postUpdate)
		api.GET("/update/progress", s.getUpdateProgress)
		api.POST("/presence", s.postPresence)
		api.GET("/presence/:id", s.holdPresence)
		api.POST("/open", s.openURL)
		api.GET("/settings", s.getSettings)
		api.PUT("/settings", s.putSettings)
		api.POST("/audio/transcriptions", s.transcribeAudio)
		api.POST("/audio/speech", s.synthesizeAudio)
		api.POST("/audio/models", s.discoverAudioModels)
		api.GET("/realtime/models", s.realtimeModels)
		api.POST("/realtime/client_secrets", s.realtimeSecret)
		api.POST("/realtime/tools/invoke", s.invokeVoiceTool)
		api.POST("/realtime/tools/close", s.closeVoiceTools)
		api.POST("/backup", s.postBackup)
		api.GET("/backup/progress", s.getBackupProgress)
		api.POST("/backup/preview", s.postBackupPreview)
		api.POST("/backup/restore", s.postBackupRestore)
		api.GET("/clients", s.getClients)
		api.GET("/clients/task", s.getClientTask)
		api.GET("/search", s.getSearch)
		api.GET("/models", s.getModels)
		api.POST("/models/discover", s.discoverModels)
		api.POST("/models/refresh", s.refreshModelCatalogs)
		api.GET("/tools", s.getTools)
		api.GET("/mcp", s.getMCP)
		api.POST("/mcp/import", s.importMCP)
		api.PUT("/mcp/policy", s.putMCPPolicy)
		api.PUT("/mcp/:id", s.putMCP)
		api.DELETE("/mcp/:id", s.deleteMCP)
		api.POST("/mcp/:id/inspect", s.inspectMCP)

		api.GET("/projects", s.listProjects)
		api.POST("/projects", s.createProject)
		api.PUT("/projects/reorder", s.reorderProjects)
		api.GET("/projects/:id", s.getProject)
		api.GET("/projects/:id/graph", s.getProjectGraph)
		api.GET("/projects/:id/distill", s.getProjectDistillation)
		api.POST("/projects/:id/distill", s.startProjectDistillation)
		api.PATCH("/projects/:id", s.patchProject)
		api.DELETE("/projects/:id", s.deleteProject)
		api.GET("/projects/:id/memory", s.getMemory)
		api.PUT("/projects/:id/memory", s.putMemory)
		api.GET("/projects/:id/memory/knowledge", s.projectKnowledge)
		api.PUT("/projects/:id/memory/knowledge", s.projectKnowledge)
		api.POST("/projects/:id/memory/polish", s.previewNotePolish)
		api.POST("/projects/:id/memory/notes/:note_id/view", s.viewMemoryNote)
		api.POST("/projects/:id/memory/tidy-skills", s.tidySkills)
		api.POST("/projects/:id/skills/copy", s.copySkills)
		api.GET("/projects/:id/skills/:name", s.getSkill)
		api.DELETE("/projects/:id/skills/:name", s.deleteSkill)
		api.POST("/projects/:id/skills/:name/pull", s.pullSkill)
		api.GET("/projects/:id/installed-skills", s.listInstalledSkills)
		api.POST("/projects/:id/installed-skills", s.installSkill)
		api.GET("/projects/:id/installed-skills/:name", s.getInstalledSkill)
		api.DELETE("/projects/:id/installed-skills/:name", s.removeInstalledSkill)

		api.GET("/library", s.getLibrary)
		api.POST("/library/skills/copy", s.copyLibrarySkills)
		api.POST("/library/tidy-skills", s.tidyLibrary)
		api.GET("/library/skills/:name", s.getLibrarySkill)
		api.DELETE("/library/skills/:name", s.deleteLibrarySkill)

		api.GET("/threads", s.listThreads)
		api.POST("/threads", s.createThread)
		api.PUT("/threads/reorder", s.reorderThreads)
		api.GET("/threads/:id", s.getThread)
		api.POST("/threads/:id/read", s.readThread)
		api.GET("/threads/:id/schedules", s.listThreadSchedules)
		api.PATCH("/threads/:id", s.patchThread)
		api.POST("/threads/:id/worker-model-recovery", s.recoverWorkerModels)
		api.DELETE("/threads/:id", s.deleteThread)

		api.GET("/threads/:id/graph", s.getThreadGraph)
		api.POST("/threads/:id/graph/extract", s.extractThreadGraph)
		api.POST("/threads/:id/graph/enrich", s.enrichThreadGraph)
		api.POST("/threads/:id/graph/merge", s.mergeTaskGraph)
		api.POST("/threads/:id/graph/corrections", s.correctThreadGraph)
		api.GET("/graph/kinds", s.getGraphKinds)
		api.GET("/threads/:id/events", s.streamEvents)
		api.GET("/threads/:id/log", s.listLog)
		api.GET("/threads/:id/agents/:agent/log", s.listAgentLog)
		api.POST("/threads/:id/turns", s.startTurn)
		api.POST("/threads/:id/steer", s.steer)
		api.POST("/threads/:id/deliver", s.deliverComposer)
		api.GET("/threads/:id/side-chat", s.getSideChat)
		api.POST("/threads/:id/side-chat", s.askSideChat)
		api.POST("/threads/:id/translation", s.translateSelection)
		api.POST("/threads/:id/decision", s.decideThread)
		api.POST("/threads/:id/preempt", s.preempt)
		api.DELETE("/threads/:id/steers/:seq", s.retractSteer)
		api.PATCH("/threads/:id/steers/:seq", s.reviseSteer)
		api.GET("/threads/:id/followups", s.listFollowups)
		api.POST("/threads/:id/followups", s.enqueueFollowup)
		api.DELETE("/threads/:id/followups/:fid", s.deleteFollowup)
		api.PATCH("/threads/:id/followups/:fid", s.requeueFollowup)
		api.POST("/threads/:id/followups/:fid/steer", s.steerFollowup)
		api.POST("/threads/:id/interrupt", s.interrupt)
		api.POST("/threads/:id/continue", s.continueTurn)
		api.POST("/threads/:id/retry", s.retryFailedTurn)
		api.POST("/threads/:id/answers", s.answerTurn)
		api.POST("/threads/:id/plan/implement", s.implementPlan)
		api.POST("/threads/:id/review", s.reviewThread)
		api.POST("/threads/:id/compact", s.compactThread)
		api.GET("/threads/:id/turns", s.listTurns)

		api.GET("/threads/:id/files", s.listFiles)
		api.POST("/threads/:id/files", s.uploadFiles)
		api.GET("/threads/:id/download/*path", s.downloadFile)
		api.HEAD("/threads/:id/download/*path", s.downloadFile)
		api.DELETE("/threads/:id/download/*path", s.deleteFile)
		api.GET("/threads/:id/input-images/:image_id", s.getInputImage)
		api.POST("/threads/:id/input-images/:image_id/ocr", s.extractInputImageText)
		api.GET("/threads/:id/generated-images/:image_id", s.getGeneratedImage)
		api.POST("/threads/:id/reveal", s.reveal)
		api.GET("/threads/:id/terminal", s.threadTerminal)
		api.GET("/projects/:id/terminal", s.projectTerminal)

		api.GET("/trace/:turn", s.getTrace)

		api.GET("/remote/status", s.getRemoteStatus)
		api.POST("/remote/login", s.postRemoteLogin)
		api.POST("/remote/logout", s.postRemoteLogout)
		api.DELETE("/remote/login", s.deleteRemoteLogin)
		api.PUT("/remote/token", s.putRemoteToken)
		api.POST("/remote/offer", s.postRemoteOffer)
		api.GET("/remote/bindings", s.listRemoteBindings)
		api.POST("/remote/bindings/:id/revoke", s.revokeRemoteBinding)

		// /schedules/runs/:rid/read before /schedules/:id so gin does
		// not treat "runs" as an id.
		api.POST("/schedules/runs/:rid/read", s.markScheduleRunRead)
		api.GET("/schedules", s.listSchedules)
		api.POST("/schedules", s.createSchedule)
		api.GET("/schedules/:id", s.getSchedule)
		api.PATCH("/schedules/:id", s.patchSchedule)
		api.DELETE("/schedules/:id", s.deleteSchedule)
		api.POST("/schedules/:id/run", s.runScheduleNow)
	}

	if opts.Assets != nil {
		s.mountAssets(r, opts.Assets)
	}
	s.router = r
	return s, nil
}

// maxUploadMemory is how much of a multipart upload is buffered in memory
// before gin spills to a temp file.
const maxUploadMemory = 16 << 20

// Handler returns the http.Handler to serve.
func (s *Server) Handler() http.Handler { return s.router }

// SetRemote attaches the pairlink host so the desktop can mint a QR. Nil is fine:
// the endpoints then report remote as offline.
func (s *Server) SetRemote(h *remote.Host) { s.remote = h }

// SetSearch attaches conversation search. Nil is fine: GET /api/search
// then returns an empty hit list.
func (s *Server) SetSearch(svc *search.Service) { s.search = svc }

// accessLog logs one line per request at debug level, skipping the event
// stream because those requests last as long as the tab is open and would
// only ever be logged when they end.
func (s *Server) accessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasSuffix(path, "/events") || strings.HasSuffix(path, "/terminal") || strings.Contains(path, "/presence/") {
			c.Next()
			return
		}
		start := time.Now()
		c.Next()
		s.log.Debug("http",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds())
	}
}

// rejectForeignOrigin blocks mutating requests whose Origin is not this
// loopback page. Non-browser clients may omit the header entirely.
func (s *Server) rejectForeignOrigin() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if len(c.Request.Header.Values("Origin")) != 0 && !originMatchesLoopbackHost(c.Request) {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
		}
		c.Next()
	}
}

// ---------- error plumbing ----------

// fail maps an error to a status code and a JSON body. Engine sentinels get
// the status the UI needs to react correctly: busy is not a server fault, and
// a missing conversation is not a bad request.
func (s *Server) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, store.ErrProjectDescriptionConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "instruction_conflict"})
	case errors.Is(err, remote.ErrShareLogin):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "share_login"})
	case errors.Is(err, remote.ErrShareChanged):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "share_changed"})
	case errors.Is(err, remote.ErrShareUnsupported):
		c.JSON(http.StatusNotImplemented, gin.H{"error": err.Error(), "code": "share_unsupported"})
	case errors.Is(err, remote.ErrShareUnavailable):
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "code": "share_unavailable"})
	case errors.Is(err, remote.ErrShareUncertain):
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "code": "share_uncertain"})
	case errors.Is(err, remote.ErrShareLimit):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "share_limit"})
	case errors.Is(err, remote.ErrShareSize):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": err.Error(), "code": "share_size"})
	case errors.Is(err, remote.ErrShareRequest):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "share_request"})
	case errors.Is(err, conversationdoc.ErrChanged):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "export_changed"})
	case errors.Is(err, conversationdoc.ErrSelection):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "invalid_selection"})
	case errors.Is(err, store.ErrExportTooLarge), errors.Is(err, conversationdoc.ErrPDFTooLong):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": err.Error(), "code": "export_too_large"})
	case errors.Is(err, engine.ErrFileScope):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "file_scope"})
	case errors.Is(err, engine.ErrFileRoot):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "file_root_changed"})
	case errors.Is(err, engine.ErrRestoring):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "restoring"})
	case errors.Is(err, provider.ErrReasoningEffortUnsupported):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "reasoning_effort_unsupported"})
	case errors.Is(err, store.ErrDraftFollowupChanged):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "draft_followup_changed"})
	case errors.Is(err, store.ErrDraftConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "draft_conflict"})
	case errors.Is(err, store.ErrInvalidDraft):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "invalid_draft"})
	case errors.Is(err, engine.ErrInvalidSideChat):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Side chat question or history is invalid.", "code": "invalid_side_chat"})
	case errors.Is(err, engine.ErrInvalidSelectionTranslation):
		c.JSON(http.StatusBadRequest, gin.H{"error": "The selection cannot be translated.", "code": "selection_translation_invalid"})
	case errors.Is(err, engine.ErrSelectionTranslationTooLong):
		c.JSON(http.StatusBadRequest, gin.H{"error": "The selection is too long to translate.", "code": "selection_translation_too_long"})
	case errors.Is(err, engine.ErrInvalidDesktopRecovery):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "invalid_desktop_recovery"})
	case errors.Is(err, ErrEngineStopping):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error(), "code": "engine_stopping"})
	case errors.Is(err, store.ErrNotFound):
		s.missingRecord(c, "not_found", "The requested record was not found. Refresh and try again.",
			gin.H{"record_id": c.Param("id")})
	case errors.Is(err, engine.ErrBackupBusy):
		body := gin.H{"error": err.Error(), "code": "backup_busy"}
		var busy *engine.BackupBusy
		if errors.As(err, &busy) && busy != nil && len(busy.Active) > 0 {
			body["active"] = busy.Active
			// Only a backup can leave those conversations out. Restore
			// would delete them from the machine, so it stays idle-only.
			if busy.Skippable && c.FullPath() == "/api/backup" {
				body["skippable"] = true
			}
		}
		c.JSON(http.StatusConflict, body)
	case errors.Is(err, backup.ErrConflict):
		body := gin.H{"error": err.Error(), "code": "backup_conflict"}
		if conflicts := backup.ConflictsOf(err); len(conflicts) > 0 {
			body["conflicts"] = conflicts
		}
		c.JSON(http.StatusConflict, body)
	case errors.Is(err, backup.ErrConfirm):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "confirmation_required"})
	case errors.Is(err, backup.ErrInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "backup_invalid"})
	case errors.Is(err, engine.ErrRestarting):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "restarting"})
	case errors.Is(err, engine.ErrOCRImages), errors.Is(err, engine.ErrOCRUnavailable), errors.Is(err, engine.ErrOCRAccess):
		c.JSON(http.StatusBadRequest, gin.H{"code": err.Error(), "error": err.Error()})
	case errors.Is(err, engine.ErrImageUnavailable):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error(), "code": "image_generation_unavailable"})
	case errors.Is(err, engine.ErrImagePrompt):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "image_generation_invalid_prompt"})
	case errors.Is(err, engine.ErrImageTextOnly):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "image_generation_text_only"})
	case errors.Is(err, engine.ErrImageReadOnly):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "image_generation_read_only"})
	case errors.Is(err, engine.ErrGraphDisabled):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "graph_disabled"})
	case errors.Is(err, engine.ErrBusy):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "busy"})
	case errors.Is(err, update.ErrBusy):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "update_busy"})
	case errors.Is(err, engine.ErrSkippedBusy):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "skipped_busy"})
	case errors.Is(err, store.ErrScheduleFireChanged):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "schedule_changed"})
	case errors.Is(err, engine.ErrIdle):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "idle"})
	case errors.Is(err, engine.ErrInvalidContinueTarget):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "bad_request"})
	case errors.Is(err, store.ErrFollowupPlanning):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "followup_planning_required"})
	case errors.Is(err, engine.ErrDeliveryTurnChanged):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "delivery_turn_changed"})
	case errors.Is(err, engine.ErrInvalidDelivery):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "invalid_delivery"})
	case errors.Is(err, engine.ErrNoFailedTurn):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "no_failed_turn"})
	case errors.Is(err, engine.ErrNoPendingSteer):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "no_steer"})
	case errors.Is(err, engine.ErrAskMismatch):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "ask_mismatch"})
	case errors.Is(err, store.ErrPlanChanged):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "plan_changed"})
	case errors.Is(err, engine.ErrPlanTooLong):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "plan_too_long", "limit": engine.PlanMaxRunes})
	case errors.Is(err, store.ErrGoalAdmissionChanged):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "goal_changed"})
	case errors.Is(err, engine.ErrNothingToCompact):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "nothing_to_compact"})
	case errors.Is(err, engine.ErrInvalidWorkdir):
		// Its own code so the project dialog can put the message under the
		// working directory field instead of somewhere the user has to hunt.
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "workdir"})
	case errors.Is(err, graph.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "graph_conflict"})
	case errors.Is(err, graph.ErrInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "graph_invalid"})
	case errors.Is(err, store.ErrInvalidReorder):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, store.ErrInvalidCompletionSeq):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "bad_request"})
	case errors.Is(err, errCustomModelsDisabled), errors.Is(err, provider.ErrModelPolicy):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error(), "code": "custom_models_disabled"})
	case errors.Is(err, config.ErrInvalidSpeech):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "invalid_speech"})
	case errors.Is(err, config.ErrInvalidProductMode):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "invalid_product_mode"})
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	}
}

func badRequest(c *gin.Context, format string, args ...any) {
	c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf(format, args...)})
}

// thread loads the conversation named in the path, answering 404 itself when
// there is none so every handler does not repeat the check.
func (s *Server) thread(c *gin.Context) (*store.Thread, bool) {
	return s.lookupThread(c, s.engine.Store().GetThread)
}

func (s *Server) lookupThread(c *gin.Context, lookup func(string) (*store.Thread, error)) (*store.Thread, bool) {
	th, err := lookup(c.Param("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.missingRecord(c, "thread_not_found", "This conversation no longer exists. Refresh the conversation list.",
				gin.H{"thread_id": c.Param("id")})
			return nil, false
		}
		s.fail(c, err)
		return nil, false
	}
	return th, true
}
