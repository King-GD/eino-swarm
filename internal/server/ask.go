package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/gin-gonic/gin"
)

type answerRequest struct {
	PlanningOnly   bool              `json:"planning_only"`
	ExpectedTurnID string            `json:"expected_turn_id"`
	CallID         string            `json:"call_id"`
	Text           string            `json:"text"`
	Answers        engine.AskAnswers `json:"answers"`
}

func (s *Server) answerTurn(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	var req answerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	if len(req.Answers) == 0 {
		req.Answers = nil
	}
	err := s.engine.AnswerTurnInput(th.ID, engine.AskInput{
		RequirePlanning: th.PlanMode || req.PlanningOnly,
		ExpectedTurnID:  req.ExpectedTurnID, CallID: req.CallID, Answers: req.Answers, Text: req.Text,
	})
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"answered": true})
}

func (s *Server) implementPlan(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}
	if s.rejectSignedOut(c) {
		return
	}
	var reviewed *string
	if c.Request.ContentLength != 0 {
		// A non-BMP rune can use two six-byte JSON escapes.
		body := http.MaxBytesReader(c.Writer, c.Request.Body, 12*engine.PlanMaxRunes+1024)
		var valid bool
		if reviewed, valid = reviewedPlan(body); !valid {
			badRequest(c, "expected one nonempty expected_plan_markdown string")
			return
		}
	}
	turn, err := s.engine.ImplementPlanIfCurrent(th.ID, reviewed)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"turn": turn})
}

// No body and {} are legacy requests to implement the latest saved plan.
// A malformed, null or duplicate field must never select that fallback.
func reviewedPlan(body io.Reader) (*string, bool) {
	dec := json.NewDecoder(body)
	first, err := dec.Token()
	if err != nil || first != json.Delim('{') {
		return nil, false
	}
	var reviewed *string
	if dec.More() {
		name, err := dec.Token()
		if err != nil || name != "expected_plan_markdown" || dec.Decode(&reviewed) != nil ||
			reviewed == nil || strings.TrimSpace(*reviewed) == "" || dec.More() {
			return nil, false
		}
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') {
		return nil, false
	}
	_, err = dec.Token()
	return reviewed, err == io.EOF
}
