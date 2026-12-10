package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/windowbackground"
	"github.com/gin-gonic/gin"
)

func (s *Server) putDesktopWindowBackground(c *gin.Context) {
	req := c.Request
	scheme := "http"
	if req.TLS != nil {
		scheme = "https"
	}
	if !remoteIsLoopback(req) || !originMatchesLoopbackHost(req) ||
		!strings.EqualFold(req.Header.Get("Origin"), scheme+"://"+req.Host) {
		c.Status(http.StatusForbidden)
		return
	}

	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, req.Body, 256))
	decoder.DisallowUnknownFields()
	var input struct {
		Colour *windowbackground.RGB `json:"colour"`
	}
	if err := decoder.Decode(&input); err != nil || input.Colour == nil || decoder.Decode(new(any)) != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid window background colour"})
		return
	}
	if err := windowbackground.Save(s.engine.Config().DataDir(), *input.Colour); err != nil {
		s.log.Warn("save desktop window background", "err", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save window background colour"})
		return
	}
	c.Status(http.StatusNoContent)
}
