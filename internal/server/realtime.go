package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/gin-gonic/gin"
)

func (s *Server) realtimeModels(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"models": s.engine.Providers().RealtimeModels()})
}

func (s *Server) realtimeSecret(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var body struct{ ID string }
	input := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1024))
	input.DisallowUnknownFields()
	if c.ContentType() != "application/json" || input.Decode(&body) != nil || input.Decode(new(any)) != io.EOF || body.ID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid call selection.", "code": "invalid_realtime_model"})
		return
	}
	ticket, err := s.engine.Providers().RealtimeClientSecret(c.Request.Context(), body.ID)
	if errors.Is(err, provider.ErrModelPolicy) {
		c.JSON(http.StatusForbidden, gin.H{"error": "This model is no longer available.", "code": "realtime_access_denied"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Unable to start this call.", "code": "realtime_unavailable"})
		return
	}
	c.JSON(http.StatusOK, ticket)
}
