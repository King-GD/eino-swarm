package server

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/gin-gonic/gin"
)

func (s *Server) deliverComposer(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok || s.rejectSignedOut(c) {
		return
	}
	var req struct {
		turnRequest
		Mode         engine.DeliveryMode `json:"mode"`
		ExpectedTurn string              `json:"expected_turn_id"`
		FollowupID   string              `json:"followup_id"`
		Revision     *int64              `json:"expected_followup_seq"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	in, err := req.turnRequest.input(th.PlanMode)
	if err != nil {
		s.fail(c, err)
		return
	}
	if rev, err := c.Cookie("draft_rev"); err == nil && req.FollowupID == "" {
		http.SetCookie(c.Writer, &http.Cookie{Name: "draft_rev", Path: c.Request.URL.Path, MaxAge: -1, HttpOnly: true})
		if revision, err := strconv.ParseInt(rev, 10, 64); err == nil {
			draft, err := s.engine.Store().GetComposerDraft(c.Request.Context(), "thread:"+th.ID)
			if err != nil {
				s.fail(c, err)
				return
			}
			if text, paths, ok := draft.LegacyDelivery(revision, in.Text); ok {
				in.Text = text
				in.Files = append(paths, in.Files...)
			}
		}
	}
	in.ExpectedFollowupSeq = req.Revision
	receipt, err := s.engine.DeliverComposerInput(th.ID, req.Mode, req.ExpectedTurn, req.FollowupID, in)
	if err != nil {
		if req.FollowupID != "" && errors.Is(err, store.ErrNotFound) {
			s.missingRecord(c, "followup_unavailable", "This message is no longer in the waiting queue.",
				gin.H{"thread_id": th.ID, "followup_id": req.FollowupID})
			return
		}
		s.fail(c, err)
		return
	}
	if receipt.Followup != nil {
		c.JSON(http.StatusAccepted, struct {
			engine.DeliveryReceipt
			Followup queueItem `json:"followup"`
		}{receipt, presentFollowup(receipt.Followup)})
		return
	}
	c.JSON(http.StatusAccepted, receipt)
}

// PlanningOnly describes the stored request. A client cannot clear it
// by sending false. Unknown older entries also require planning.
type queueItem struct {
	*store.Followup
	PlanningOnly bool `json:"planning_only"`
}

func presentFollowup(item *store.Followup) queueItem {
	return queueItem{Followup: item, PlanningOnly: !item.ExecutionAllowed}
}

type followupRequest struct {
	Text         string `json:"text"`
	PlanningOnly bool   `json:"planning_only"`
}

func (s *Server) listFollowups(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	list, err := s.engine.ListFollowups(th.ID)
	if err != nil {
		s.fail(c, err)
		return
	}
	items := make([]queueItem, len(list))
	for i := range list {
		items[i] = presentFollowup(&list[i])
	}
	c.JSON(http.StatusOK, gin.H{"followups": items})
}

func (s *Server) enqueueFollowup(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var req followupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	if s.rejectSignedOut(c) {
		return
	}
	f, err := s.engine.EnqueueFollowupWithScope(th.ID, req.Text, th.PlanMode || req.PlanningOnly)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"followup": presentFollowup(f)})
}

func (s *Server) deleteFollowup(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var expected *int64
	params, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		badRequest(c, "invalid queue revision query")
		return
	}
	if values, ok := params["expected_seq"]; ok {
		if len(values) != 1 {
			badRequest(c, "expected_seq must be a single revision")
			return
		}
		n, err := strconv.ParseInt(values[0], 10, 64)
		if err != nil {
			badRequest(c, "invalid expected_seq")
			return
		}
		expected = &n
	}
	if err := s.engine.DeleteFollowupRevision(th.ID, c.Param("fid"), expected); err != nil {
		s.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) requeueFollowup(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var req followupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	f, err := s.engine.RequeueFollowupWithScope(th.ID, c.Param("fid"), req.Text, th.PlanMode || req.PlanningOnly)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"followup": presentFollowup(f)})
}

func (s *Server) steerFollowup(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	if s.rejectSignedOut(c) {
		return
	}
	planning := th.PlanMode
	var revision *int64
	if c.Request.ContentLength != 0 {
		var req struct {
			Mode         engine.DeliveryMode `json:"mode"`
			ExpectedTurn string              `json:"expected_turn_id"`
			PlanningOnly bool                `json:"planning_only"`
			Revision     *int64              `json:"expected_followup_seq"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "could not read the request body: %v", err)
			return
		}
		planning = planning || req.PlanningOnly
		revision = req.Revision
		if req.Mode != "" || req.ExpectedTurn != "" || (!req.PlanningOnly && revision == nil) {
			_, err := s.engine.DeliverComposerInput(th.ID, req.Mode, req.ExpectedTurn, c.Param("fid"), engine.UserInput{
				RequirePlanning: planning, ExpectedFollowupSeq: revision,
			})
			s.completeFollowupSteer(c, th.ID, nil, err)
			return
		}
	}
	turn, err := s.engine.SteerFollowupRevision(th.ID, c.Param("fid"), planning, revision)
	s.completeFollowupSteer(c, th.ID, turn, err)
}

func (s *Server) completeFollowupSteer(c *gin.Context, threadID string, turn *store.Turn, err error) {
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.missingRecord(c, "followup_unavailable",
				"This message is no longer in the waiting queue. It may already have been sent or removed. Refresh the queue before trying again.",
				gin.H{"thread_id": threadID, "followup_id": c.Param("fid")})
			return
		}
		s.fail(c, err)
		return
	}
	if turn == nil {
		c.JSON(http.StatusAccepted, gin.H{"steered": true})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"steered": false, "turn": turn})
}
