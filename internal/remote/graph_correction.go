package remote

import (
	"context"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func handleGraphCorrection(eng *engine.Engine, req Request, path, sessionID string) Response {
	if req.ThreadID == "" || req.ProjectID != "" || req.GraphOwner != req.ThreadID ||
		req.GraphCorrection == nil || req.DataGeneration == nil || *req.DataGeneration < 0 {
		return fail(req.ID, path, sessionID, "bad_request", "graph correction needs a confirmed task owner, data generation, and correction")
	}
	result, err := eng.ApplyGraphCorrection(context.Background(), req.ThreadID, *req.GraphCorrection, *req.DataGeneration)
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	resp := okBase(req.ID, path, sessionID)
	resp.DataGeneration = req.DataGeneration
	resp.ThreadID = req.ThreadID
	resp.GraphCorrection = &result
	return resp
}

// Only an unchanged, durable message can supply original source text to the
// phone editor. The correction transaction revalidates the quote and owner.
func exactPhoneCorrectionSource(ev store.Event, viewText string) bool {
	if ev.Seq <= 0 || ev.TurnID == "" || ev.Err != "" || ev.WorkRecordPayload ||
		(ev.SourceThreadID != "" && ev.SourceThreadID != ev.ThreadID) || viewText == "" || viewText != ev.Text || !utf8.ValidString(viewText) {
		return false
	}
	switch ev.Kind {
	case engine.KindUser, engine.KindSteer, "agent_message":
		return true
	default:
		return false
	}
}
