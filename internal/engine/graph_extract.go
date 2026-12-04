package engine

import (
	"context"
	"fmt"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// GraphExtractText is the caption of a local graph replay. The program walks
// completed tool receipts itself. The text names no kind and no task.
func GraphExtractText() string {
	return `Replay this conversation into the working graph, one completed round at a time. Do not investigate again.`
}

const (
	graphReplayLocal    = "local"
	graphReplaySemantic = "semantic"
	graphReplayBasic    = store.GraphSemanticBasicMode
)

var (
	errGraphReplayReadOnly     = fmt.Errorf("%w: planning can read the graph but cannot replay into it", graph.ErrInvalid)
	errGraphReplayOwnerChanged = fmt.Errorf("%w: the graph owner changed; review the current graph before clearing it", graph.ErrConflict)
	errGraphReplayModeUnknown  = fmt.Errorf("%w: unknown graph replay mode", graph.ErrInvalid)
)

// ExtractGraph starts one turn that walks the conversation's completed rounds
// in order. Each round is recorded from the response already stored. The work
// itself is not run again. clear drops the working graph before the walk.
func (e *Engine) ExtractGraph(threadID string, clear bool, expectedOwner string) (*store.Turn, error) {
	return e.startGraphReplay(threadID, graphReplayLocal, clear, expectedOwner)
}

// EnrichGraph explicitly requests semantic addition to the current task graph.
func (e *Engine) EnrichGraph(threadID string) (*store.Turn, error) {
	return e.startGraphReplay(threadID, graphReplaySemantic, false, "")
}

// EnrichGraphBasic first adds evidenced subjects, then explicit relationships.
func (e *Engine) EnrichGraphBasic(threadID string) (*store.Turn, error) {
	return e.startGraphReplay(threadID, graphReplayBasic, false, "")
}

func (e *Engine) startGraphReplay(threadID, mode string, clear bool, expectedOwner string) (*store.Turn, error) {
	if !e.cfg.SwarmSnapshot().Graph {
		return nil, ErrGraphDisabled
	}
	caption := GraphExtractText()
	switch mode {
	case graphReplayLocal:
	case graphReplayBasic:
		caption = "Enrich the working graph with subjects and explicit relationships from this conversation."
	case graphReplaySemantic:
		caption = "Enrich the working graph with evidence from this conversation."
	default:
		return nil, errGraphReplayModeUnknown
	}
	return e.StartTurnInput(threadID, UserInput{
		Text: caption, ExtractGraph: true, ExtractClear: clear, extractOwner: expectedOwner, graphReplayMode: mode,
	})
}

// ActiveGraphReplayMode identifies the current replay for a start or resume
// event. It skips the database and ignores events from a replaced turn.
func (e *Engine) ActiveGraphReplayMode(threadID, turnID string) string {
	e.mu.Lock()
	rt := e.runtimes[threadID]
	e.mu.Unlock()
	if rt == nil {
		return ""
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.running || rt.turnID != turnID {
		return ""
	}
	return rt.graphReplayMode
}

func (e *Engine) resumeGraphReplay(restoreCtx context.Context, turn *store.Turn, snapshot *restoreSnapshot) error {
	rt := e.runtimeFor(turn.ThreadID)
	ctx, cancel := context.WithCancel(context.Background())
	idle := make(chan struct{})
	reg, _, err := rt.claimRegistry(restoreCtx, turn, cancel, idle, func() (*swarm.Registry, error) {
		return swarm.NewRegistry(), nil
	}, nil)
	if err != nil {
		cancel()
		return err
	}
	go rt.run(ctx, cancel, idle, turn, reg, nil, nil, nil, 0, nil, true, snapshot)
	return nil
}

func (rt *runtime) replayGraph(ctx context.Context, turn *store.Turn) (string, error) {
	switch turn.GraphReplayMode {
	case graphReplayLocal:
		return rt.replayGraphLocally(ctx, turn)
	case graphReplaySemantic:
		return rt.enrichGraph(ctx, turn)
	case graphReplayBasic:
		return rt.enrichGraphBasic(ctx, turn)
	default:
		return "", errGraphReplayModeUnknown
	}
}

func (e *Engine) clearGraphForReplay(ctx context.Context, turn *store.Turn) error {
	if !turn.GraphClear {
		return nil
	}
	unlock, err := e.lockGraphWrite(ctx, turn.ID)
	if err != nil {
		return err
	}
	defer unlock()
	caller := store.GraphCaller{ThreadID: turn.ThreadID, TurnID: turn.ID}
	if turn.GraphReplayMode == graphReplayLocal {
		err = e.store.ClearGraphForReplay(ctx, caller)
	} else {
		err = e.store.ClearGraph(ctx, caller)
	}
	if err != nil {
		return err
	}
	e.clearGraphPreview(caller.ThreadID)
	return nil
}
