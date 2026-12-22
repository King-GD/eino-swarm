package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/LubyRuffy/eino-swarm/internal/update"
	"github.com/gin-gonic/gin"
)

type windowsDesktopUpdater interface {
	WindowsDesktopEnabled() bool
	CheckWindowsDesktop(context.Context, bool) update.Result
}

func (s *Server) windowsDesktopUpdater() windowsDesktopUpdater {
	if updater, ok := s.updater.(windowsDesktopUpdater); ok && updater.WindowsDesktopEnabled() {
		return updater
	}
	return nil
}

func (s *Server) localWindowsUpdate(r *http.Request) bool {
	host := (&url.URL{Host: r.Host}).Hostname()
	return (s.opts.Mode == ModeDesktop || s.opts.Mode == ModeEngine) &&
		isLoopbackHostname(host) && remoteIsLoopback(r) && sameOrigin(r)
}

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
	fresh := c.Query("fresh") == "1"
	if updater := s.windowsDesktopUpdater(); updater != nil {
		c.Header("Cache-Control", "no-store")
		if !s.localWindowsUpdate(c.Request) {
			c.JSON(http.StatusOK, update.Result{Status: "unsupported"})
			return
		}
		c.JSON(http.StatusOK, updater.CheckWindowsDesktop(c.Request.Context(), fresh))
		return
	}
	c.JSON(http.StatusOK, s.updater.Check(c.Request.Context(), fresh))
}

func (s *Server) getUpdateProgress(c *gin.Context) {
	if s.windowsDesktopUpdater() != nil {
		c.Header("Cache-Control", "no-store")
		if !s.localWindowsUpdate(c.Request) {
			c.JSON(http.StatusOK, update.Progress{Stage: "idle"})
			return
		}
	}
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
	windows := s.windowsDesktopUpdater() != nil
	if windows && !s.localWindowsUpdate(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Windows updates require a local desktop engine"})
		return
	}
	var req updateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	var pids []int
	if windows {
		release, err := s.HoldHostUpdate()
		if err != nil {
			s.fail(c, err)
			return
		}
		defer release()
	} else {
		pids = s.DesktopPIDs()
	}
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
	result := gin.H{"status": "restarting"}
	if windows {
		result["restart_version"] = req.Version
	}
	c.JSON(http.StatusOK, result)
}
