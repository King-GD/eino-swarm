package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/gin-gonic/gin"
)

func (s *Server) previewNotePolish(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		Rev string `json:"rev" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "a notes revision is required")
		return
	}
	ctx := c.Request.Context()
	stream := wantsEventStream(c)
	started := time.Now()
	phase := engine.NotePolishReading
	preview, err := s.engine.PreviewNotePolishWatch(ctx, c.Param("id"), req.Rev, func(next engine.NotePolishPhase) {
		phase = next
		if stream {
			writeNotePolishEvent(c, "phase", gin.H{"phase": phase})
		}
	})
	if ctx.Err() != nil && !errors.Is(err, engine.ErrNotePolishTimeout) {
		return
	}
	if err != nil {
		status, body := s.notePolishFailure(c, err, phase, time.Since(started))
		if stream {
			body["status"] = status
			writeNotePolishEvent(c, "error", body)
		} else {
			c.JSON(status, body)
		}
		return
	}
	if stream {
		writeNotePolishEvent(c, "done", preview)
		return
	}
	c.JSON(http.StatusOK, preview)
}

func writeNotePolishEvent(c *gin.Context, kind string, payload any) {
	if !c.Writer.Written() {
		c.Header("Content-Type", "text/event-stream")
		c.Header("X-Accel-Buffering", "no")
	}
	writeSSE(c, kind, payload, 0)
	c.Writer.Flush()
}

func (s *Server) notePolishFailure(c *gin.Context, err error, phase engine.NotePolishPhase, elapsed time.Duration) (int, gin.H) {
	if body := noteConflictBody(err); body != nil {
		return http.StatusConflict, body
	}
	projectID := c.Param("id")
	switch {
	case errors.Is(err, engine.ErrNotePolishTimeout):
		s.log.Warn("note polish preview timed out", "project_id", projectID, "phase", phase, "ms", elapsed.Milliseconds())
		return http.StatusGatewayTimeout, gin.H{"code": "note_polish_timeout", "error": "The note preview timed out. Try again."}
	case errors.Is(err, engine.ErrNotePolishDisabled):
		return http.StatusConflict, gin.H{"code": "note_polish_disabled", "error": err.Error()}
	case errors.Is(err, store.ErrNotFound):
		requestID, body := s.missingRecordDetails(c, "not_found", "The requested record was not found. Refresh and try again.", gin.H{"record_id": projectID})
		if !c.Writer.Written() {
			c.Header("X-Request-ID", requestID)
		}
		return http.StatusNotFound, body
	case errors.Is(err, engine.ErrNotePolishInvalid):
		s.log.Warn("note polish preview rejected", "project_id", projectID, "reason", err)
		return http.StatusUnprocessableEntity, gin.H{"code": "note_polish_invalid", "error": engine.ErrNotePolishInvalid.Error()}
	default:
		s.log.Warn("note polish preview failed", "project_id", projectID, "provider_status", provider.HTTPStatus(err))
		return http.StatusBadGateway, gin.H{"code": "note_polish_failed", "error": "The model could not prepare a note preview."}
	}
}
