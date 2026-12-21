package server

import (
	"errors"
	"net/http"

	"github.com/LubyRuffy/eino-swarm/internal/update"
	"github.com/gin-gonic/gin"
)

type updateRequest struct {
	Version string `json:"version"`
}

// DesktopPIDs returns only the old engine's currently attached desktop windows.
// An update requester cannot supply process IDs.
func (s *Server) DesktopPIDs() []int {
	return s.presence.desktopPIDs()
}

func (s *Server) getUpdate(c *gin.Context) {
	if s.updater == nil {
		c.JSON(http.StatusOK, update.Result{
			Status: "unsupported",
		})
		return
	}
	c.JSON(http.StatusOK, s.updater.Check(c.Request.Context(), c.Query("fresh") == "1"))
}

func (s *Server) getUpdateProgress(c *gin.Context) {
	if reporter, ok := s.updater.(update.ProgressReporter); ok {
		c.JSON(http.StatusOK, reporter.Progress())
		return
	}
	c.JSON(http.StatusOK, update.Progress{Stage: "idle"})
}

func (s *Server) postUpdate(c *gin.Context) {
	if s.updater == nil {
		c.JSON(http.StatusNotImplemented, gin.H{
			"error": "desktop updates are unavailable on this host",
		})
		return
	}
	var req updateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	pids := s.DesktopPIDs()
	if err := s.updater.Apply(c.Request.Context(), req.Version, pids); err != nil {
		if errors.Is(err, update.ErrTemporaryMacApp) {
			c.JSON(http.StatusConflict, gin.H{"code": update.TemporaryMacApp, "error": err.Error()})
			return
		}
		if errors.Is(err, update.ErrBusy) {
			s.fail(c, err)
			return
		}
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "restarting"})
}
