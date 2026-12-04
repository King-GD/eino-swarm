package engine

import (
	"context"
	"fmt"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

// ApplyGraphCorrection commits an explicit human edit to the task's graph.
// Lifecycle admission keeps the data directory stable from the generation
// check through the store transaction. The write uses the ordinary graph
// revision stream and has no model or chat turn.
func (e *Engine) ApplyGraphCorrection(ctx context.Context, threadID string, in graph.Correction, expectedGeneration int64) (graph.CorrectionResult, error) {
	end, err := e.beginAdmission()
	if err != nil {
		return graph.CorrectionResult{}, err
	}
	defer end()

	unlock, err := e.lockGraphWrite(ctx, "")
	if err != nil {
		return graph.CorrectionResult{}, err
	}
	defer unlock()

	generation, err := e.DataGeneration()
	if err != nil {
		return graph.CorrectionResult{}, err
	}
	if expectedGeneration != generation {
		return graph.CorrectionResult{}, fmt.Errorf("%w: the data directory changed; reopen the work records before saving", graph.ErrConflict)
	}
	return e.store.ApplyGraphCorrection(ctx, threadID, in)
}
