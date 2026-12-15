package remote

import (
	"context"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The outer operation must never become a generic route around link
// admission. In particular, loading an existing message is a read.
func (req *Request) inputAction(op string) bool {
	switch op {
	case OpSend, OpSteer, OpDeliver, OpFollowupSteer, OpAnswer:
		return true
	case OpEditInput:
		return req.Replacement != nil
	}
	return false
}

func (req *Request) planningSubmission() bool {
	return strings.TrimSpace(req.ThreadID) != "" && req.inputAction(req.PlanningAction)
}

// Preserve the earliest restriction from the phone or the PC. The
// attachment check can tighten that restriction, never cancel it.
// Engine admission rechecks it even if the thread changed after staging.
func (req *Request) observeInputMode(eng *engine.Engine) error {
	if !req.inputAction(strings.TrimSpace(req.Op)) || strings.TrimSpace(req.ThreadID) == "" {
		return nil
	}
	planning, err := eng.Store().ThreadPlanMode(context.Background(), req.ThreadID)
	if err != nil {
		return err
	}
	if req.requirePlanning && !planning {
		return store.ErrPlanChanged
	}
	req.requirePlanning = planning
	return nil
}
