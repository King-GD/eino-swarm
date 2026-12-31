package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/gin-gonic/gin"
)

func (s *Server) realtimeModels(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"models": s.engine.Providers().RealtimeModels()})
}

func (s *Server) realtimeSecret(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var body struct {
		Direct    bool   `json:"direct_tools"`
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
	instructions, project, err := s.callInstructions(body.ThreadID, body.ProjectID, account)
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
	var defs []engine.VoiceTool
	var token string
	if body.Direct {
		defs, _ = s.engine.VoiceTools(c.Request.Context(), body.ID, body.ThreadID, project)
		if len(defs) > 0 {
			token = s.voiceCalls.open(body.ID, body.ThreadID, project, defs)
			if token == "" {
				defs = nil
			}
		}
	}
	c.JSON(http.StatusOK, struct {
		provider.RealtimeTicket
		Instructions string             `json:"instructions,omitempty"`
		Tools        []engine.VoiceTool `json:"tools,omitempty"`
		ToolSession  string             `json:"tool_session,omitempty"`
	}{ticket, instructions, defs, token})
}

// Keep the same precedence as an ordinary turn. A call receives only
// published instructions, never a pending edit, workspace files or notes.
func (s *Server) callInstructions(threadID, projectID, account string) (instructions, scope string, err error) {
	st := s.engine.Store()
	if threadID != "" {
		thread, err := st.GetThread(threadID)
		if err != nil {
			return "", "", err
		}
		projectID = thread.ProjectID
	}
	var project string
	if projectID != "" {
		p, err := st.GetProject(projectID)
		if err != nil {
			return "", "", err
		}
		project = memory.PromptSections(p.SystemPrompt, memory.Snapshot{}, nil, 0, false)
	}
	return engine.JoinPromptSections(engine.AccountInstructionPrompt(account),
		engine.PersonalityPrompt(s.engine.Config().Snapshot().Personality.Instructions), project), projectID, nil
}
