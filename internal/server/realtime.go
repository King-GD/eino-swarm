package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/gin-gonic/gin"
)

func (s *Server) realtimeModels(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"models": s.engine.Providers().RealtimeModels()})
}

func (s *Server) realtimeSecret(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var body struct {
		ID        string `json:"id"`
		ThreadID  string `json:"thread_id"`
		ProjectID string `json:"project_id"`
	}
	input := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1024))
	input.DisallowUnknownFields()
	if c.ContentType() != "application/json" || input.Decode(&body) != nil || input.Decode(new(any)) != io.EOF || body.ID == "" || (body.ThreadID != "" && body.ProjectID != "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid call selection.", "code": "invalid_realtime_model"})
		return
	}
	pool := s.engine.Providers()
	account, err := pool.RealtimeInstruction(body.ID)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"code": "realtime_access_denied"})
		return
	}
	instructions, err := s.callInstructions(body.ThreadID, body.ProjectID, account)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_call_scope"})
		return
	}
	// The duplex adapter accepts one initial system prompt, up to 4096
	// UTF-8 bytes. Never truncate a policy or silently drop a project rule.
	if len(instructions) > 4096 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"code": "call_instructions_too_long"})
		return
	}
	ticket, err := pool.RealtimeClientSecret(c.Request.Context(), body.ID)
	if errors.Is(err, provider.ErrModelPolicy) {
		c.JSON(http.StatusForbidden, gin.H{"error": "This model is no longer available.", "code": "realtime_access_denied"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Unable to start this call.", "code": "realtime_unavailable"})
		return
	}
	current, err := pool.RealtimeInstruction(body.ID)
	if err != nil || current != account {
		c.JSON(http.StatusForbidden, gin.H{"code": "realtime_access_denied"})
		return
	}
	c.JSON(http.StatusOK, struct {
		provider.RealtimeTicket
		Instructions string `json:"instructions,omitempty"`
	}{ticket, instructions})
}

// Keep the same precedence as an ordinary turn. A call receives only
// published instructions, never a pending edit, workspace files or notes.
func (s *Server) callInstructions(threadID, projectID, account string) (string, error) {
	st := s.engine.Store()
	if threadID != "" {
		thread, err := st.GetThread(threadID)
		if err != nil {
			return "", err
		}
		projectID = thread.ProjectID
	}
	var project string
	if projectID != "" {
		p, err := st.GetProject(projectID)
		if err != nil {
			return "", err
		}
		project = memory.PromptSections(p.SystemPrompt, memory.Snapshot{}, nil, 0, false)
	}
	return engine.JoinPromptSections(engine.AccountInstructionPrompt(account),
		engine.PersonalityPrompt(s.engine.Config().Snapshot().Personality.Instructions), project), nil
}

// A confirmed call task is a regular conversation turn. Return only its
// terminal public answer. Never forward events, tool arguments or errors.
func (s *Server) realtimeResult(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if s.rejectSignedOut(c) {
		return
	}
	turn, err := s.engine.Store().GetTurnContext(c.Request.Context(), c.Param("turn"))
	if err != nil || turn.ThreadID != c.Param("id") || turn.Quiet || turn.GoalContinue || turn.ScheduleContinue {
		c.JSON(http.StatusNotFound, gin.H{"code": "call_task_missing"})
		return
	}
	out := gin.H{"status": turn.Status}
	if turn.Status == store.TurnDone {
		out["answer"] = turn.Final
	}
	c.JSON(http.StatusOK, out)
}
