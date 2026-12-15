package engine

import (
	"errors"
	"fmt"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Capture actual admission, live master switch and write lock outcomes.
// No graph fact is submitted by the matrix.
func TestHistoricalAuthorityMatrix(t *testing.T) {
	e := newTestEngine(t)
	for _, mode := range []string{"ordinary", "plan", "replay"} {
		for start := 0; start < 4; start++ {
			for end := 0; end < 4; end++ {
				turn := &store.Turn{ID: "historical", GraphReplay: mode == "replay"}
				e.configUpdateMu.Lock()
				e.cfg.Swarm.Graph, e.cfg.Swarm.GraphAutoRecord = start&1 != 0, start&2 != 0
				e.configUpdateMu.Unlock()
				e.freezeGraph(turn, mode == "plan")
				e.configUpdateMu.Lock()
				e.cfg.Swarm.Graph, e.cfg.Swarm.GraphAutoRecord = end&1 != 0, end&2 != 0
				e.configUpdateMu.Unlock()
				outcome := "unavailable"
				if turn.GraphTools && !turn.GraphReadOnly {
					outcome = "revoked"
					if e.graphEnabled(turn) {
						unlock, err := e.lockGraphWrite(t.Context(), turn.ID, turn.GraphReplay)
						switch {
						case err == nil:
							unlock()
							outcome = "write"
						case !errors.Is(err, ErrGraphDisabled):
							t.Fatal(err)
						}
					}
				}
				fmt.Println("permission", mode, start, end, outcome)
			}
		}
	}
}
