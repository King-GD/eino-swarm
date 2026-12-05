package remote

import (
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
)

func handleCompletionLimit(e *engine.Engine, req Request, path, sessionID string) Response {
	op := strings.TrimSpace(req.Op)
	resp := okBase(req.ID, path, sessionID)
	capture := func(c *config.Config) {
		n := c.Swarm.CompletionTokenLimit()
		resp.MaxCompletionTokens = &n
	}
	if op == OpSetCompletionLimit {
		if req.MaxCompletionTokens == nil || *req.MaxCompletionTokens < 1 {
			return fail(req.ID, path, sessionID, "bad_request", "invalid completion limit")
		}
		next := *req.MaxCompletionTokens
		if err := e.UpdateConfig(func(cfg *config.Config) error {
			cfg.Swarm.MaxCompletionTokens = next
			capture(cfg)
			return nil
		}); err != nil {
			return fail(req.ID, path, sessionID, "save_failed", "could not save completion limit")
		}
		return resp
	}
	capture(e.Config())
	return resp
}
