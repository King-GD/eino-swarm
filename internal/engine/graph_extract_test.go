package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The catch-up request is a standing instruction. A sample from one
// conversation, or a kind id, must not become part of it.
func TestGraphExtractTextIsGeneric(t *testing.T) {
	text := GraphExtractText()
	if !strings.Contains(text, "one completed round") {
		t.Fatalf("the replay does not say it walks rounds: %s", text)
	}
	catalog := graph.MustDefault()
	for _, id := range catalog.IDs() {
		if strings.Contains(text, id) {
			t.Errorf("kind %q leaked into the replay request", id)
		}
	}
	for _, leak := range []string{"doris", "fofa", "203.0.113", "空仓", "credential", "repository"} {
		if strings.Contains(strings.ToLower(text), leak) {
			t.Errorf("%q leaked into the replay request", leak)
		}
	}
}

func TestExtractGraphRefusesWhenTheSwitchIsOff(t *testing.T) {
	e := newTestEngine(t)
	if err := e.cfg.Update(func(c *config.Config) error {
		c.Swarm.Graph = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	th, err := e.CreateThread("extract", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.ExtractGraph(th.ID, true, th.ID); !errors.Is(err, ErrGraphDisabled) {
		t.Fatalf("graph off: %v", err)
	}
}

func TestStartGraphReplayRefusesEmptyOrUnknownMode(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("extract", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"", "legacy", "model"} {
		if _, err := e.startGraphReplay(th.ID, mode, false, ""); !errors.Is(err, errGraphReplayModeUnknown) {
			t.Fatalf("mode %q: %v", mode, err)
		}
	}
	text, err := (&runtime{engine: e}).replayGraph(context.Background(), &store.Turn{GraphReplayMode: ""})
	if text != "" || !errors.Is(err, errGraphReplayModeUnknown) {
		t.Fatalf("empty mode walker survived: %q %v", text, err)
	}
}

// Clearing is part of the walk, after the turn has been admitted. A busy
// conversation therefore never loses its graph, and the next revision is
// higher so the panel replaces the picture it already has.
func TestReplayClearsTheWorkingGraphBeforeTheWalk(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("extract", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID, GraphTools: true, GraphReplay: true, GraphClear: true, GraphReplayMode: graphReplayLocal}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.ApplyGraph(context.Background(), store.GraphCaller{ThreadID: th.ID, TurnID: turn.ID, AgentID: "manager"},
		graph.Batch{Subjects: []graph.SubjectInput{{Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.9"}}}}); err != nil {
		t.Fatal(err)
	}
	text, err := (&runtime{engine: e}).replayGraph(context.Background(), turn)
	if err != nil || text != "Recorded 0 new evidence batches." {
		t.Fatalf("%q %v", text, err)
	}
	view, err := e.store.ReadGraph(context.Background(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || len(view.Subjects) != 0 || len(view.Links) != 0 || view.Revision < 2 {
		t.Fatalf("view=%+v err=%v", view, err)
	}
}
