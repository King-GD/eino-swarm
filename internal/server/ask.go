package server

import (
	"net/http"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/gin-gonic/gin"
)

type answerRequest struct {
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
		ExpectedTurnID: req.ExpectedTurnID, CallID: req.CallID, Answers: req.Answers, Text: req.Text,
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
	turn, err := s.engine.ImplementPlan(th.ID)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"turn": turn})
}
