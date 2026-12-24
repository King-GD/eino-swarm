package server

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/gin-gonic/gin"
)

type createScheduleRequest struct {
	Kind           string     `json:"kind"`
	ThreadID       string     `json:"thread_id"`
	OriginThreadID string     `json:"origin_thread_id"`
	ProjectID      string     `json:"project_id"`
	ProviderID     string     `json:"provider_id"`
	Model          string     `json:"model"`
	Title          string     `json:"title"`
	Prompt         string     `json:"prompt"`
	DelayS         int        `json:"delay_s"`
	EveryS         int        `json:"every_s"`
	Cron           string     `json:"cron"`
	MaxRuns        int        `json:"max_runs"`
	Until          *time.Time `json:"until"`
}

type patchScheduleRequest struct {
	Status    *string `json:"status"`
	Title     *string `json:"title"`
	Prompt    *string `json:"prompt"`
	DelayS    *int    `json:"delay_s"`
	EveryS    *int    `json:"every_s"`
	Cron      *string `json:"cron"`
	Kind      *string `json:"kind"`
	ThreadID  *string `json:"thread_id"`
	ProjectID *string `json:"project_id"`
}

func (s *Server) listThreadSchedules(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	got, err := s.engine.ListSchedulesForThread(th.ID)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"schedules":  got.Schedules,
		"created_by": got.CreatedBy,
	})
}

func (s *Server) listSchedules(c *gin.Context) {
	rows, err := s.engine.ListSchedulesWithState()
	if err != nil {
		s.fail(c, err)
		return
	}
	status := strings.TrimSpace(c.Query("status"))
	kind := strings.TrimSpace(c.Query("kind"))
	out := make([]store.Schedule, 0, len(rows))
	for i := range rows {
		if status != "" && rows[i].Status != status {
			continue
		}
		if kind != "" && rows[i].Kind != kind {
			continue
		}
		out = append(out, rows[i])
	}
	unread, err := s.engine.CountUnreadRuns()
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"schedules": out, "unread": unread})
}

func (s *Server) createSchedule(c *gin.Context) {
	var req createScheduleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	if s.rejectSignedOut(c) {
		return
	}
	row, err := s.engine.CreateSchedule(engine.ScheduleInput{
		Kind:           req.Kind,
		ThreadID:       req.ThreadID,
		OriginThreadID: req.OriginThreadID,
		ProjectID:      req.ProjectID,
		ProviderID:     req.ProviderID,
		Model:          req.Model,
		Title:          req.Title,
		Prompt:         req.Prompt,
		DelayS:         req.DelayS,
		EveryS:         req.EveryS,
		Cron:           req.Cron,
		MaxRuns:        req.MaxRuns,
		UntilAt:        req.Until,
		CreatedBy:      store.ScheduleCreatedHuman,
	})
	if err != nil {
		s.fail(c, err)
		return
	}
	s.writeScheduleMutation(c, http.StatusCreated, row)
}

func (s *Server) writeScheduleMutation(c *gin.Context, status int, row *store.Schedule) {
	current, err := s.engine.GetScheduleWithState(row.ID)
	if err != nil {
		// The mutation already committed. Preserve its acknowledgement if
		// a concurrent deletion or storage failure prevents enrichment.
		s.log.Warn("could not read committed schedule state", "schedule", row.ID, "err", err)
		current = row
	}
	c.JSON(status, gin.H{"schedule": current})
}

func (s *Server) getSchedule(c *gin.Context) {
	row, err := s.engine.GetScheduleWithState(c.Param("id"))
	if err != nil {
		s.fail(c, err)
		return
	}
	runs, err := s.engine.ListRuns(row.ID)
	if err != nil {
		s.fail(c, err)
		return
	}
	if len(runs) == 0 {
		runs = []store.ScheduleRun{}
	}
	c.JSON(http.StatusOK, gin.H{"schedule": row, "runs": runs})
}

func (s *Server) patchSchedule(c *gin.Context) {
	var req patchScheduleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	row, err := s.engine.PatchScheduleFields(c.Param("id"), engine.ScheduleFields{
		Status:    req.Status,
		Title:     req.Title,
		Prompt:    req.Prompt,
		DelayS:    req.DelayS,
		EveryS:    req.EveryS,
		Cron:      req.Cron,
		Kind:      req.Kind,
		ThreadID:  req.ThreadID,
		ProjectID: req.ProjectID,
	})
	if err != nil {
		s.fail(c, err)
		return
	}
	s.writeScheduleMutation(c, http.StatusOK, row)
}

func (s *Server) deleteSchedule(c *gin.Context) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		badRequest(c, "invalid query parameters: %v", err)
		return
	}
	hasKind := query.Has("expected_kind")
	hasThread := query.Has("expected_thread_id")
	hasProject := query.Has("expected_project_id")
	hasLive := query.Has("expected_live")
	if !hasKind && !hasThread && !hasProject && !hasLive {
		if err := s.engine.CancelSchedule(c.Param("id")); err != nil {
			s.fail(c, err)
			return
		}
		c.Status(http.StatusNoContent)
		return
	}
	expectedKind := strings.TrimSpace(query.Get("expected_kind"))
	expectedThread := strings.TrimSpace(query.Get("expected_thread_id"))
	expectedProject := strings.TrimSpace(query.Get("expected_project_id"))
	expectedLive := strings.TrimSpace(query.Get("expected_live"))
	if expectedKind != store.ScheduleStandalone && expectedKind != store.ScheduleThread {
		badRequest(c, "expected_kind must be standalone or thread")
		return
	}
	if expectedKind == store.ScheduleStandalone && expectedThread != "" {
		badRequest(c, "expected_thread_id must be empty for standalone schedules")
		return
	}
	if expectedKind == store.ScheduleThread && (expectedThread == "" || hasProject) {
		badRequest(c, "thread schedules require expected_thread_id and disallow expected_project_id")
		return
	}
	var requireLive bool
	switch {
	case !hasLive || expectedLive == "0" || expectedLive == "false":
		requireLive = false
	case expectedLive == "1" || expectedLive == "true":
		requireLive = true
	default:
		badRequest(c, "expected_live must be boolean")
		return
	}
	if err := s.engine.CancelScheduleIf(c.Param("id"), engine.CancelScheduleCondition{
		Kind:         expectedKind,
		ThreadID:     expectedThread,
		CheckProject: hasProject,
		ProjectID:    expectedProject,
		RequireLive:  requireLive,
	}); err != nil {
		s.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) runScheduleNow(c *gin.Context) {
	if s.rejectSignedOut(c) {
		return
	}
	turn, err := s.engine.RunScheduleNow(c.Param("id"))
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"turn": turn})
}

func (s *Server) markScheduleRunRead(c *gin.Context) {
	if err := s.engine.MarkRunRead(c.Param("rid")); err != nil {
		s.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
