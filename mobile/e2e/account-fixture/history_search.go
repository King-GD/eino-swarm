package main

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/search"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func enableFixtureHistorySearch(host *remote.Host, eng *engine.Engine, cfg *config.Config, logger *slog.Logger) error {
	st := eng.Store()
	older, err := eng.CreateThread("Design decisions", "", "")
	if err != nil {
		return err
	}
	for _, line := range []string{"The coral-envelope decision is recorded.", "The review is complete."} {
		turn := &store.Turn{ThreadID: older.ID, Status: store.TurnDone, UserText: line}
		if err := st.CreateTurn(turn); err != nil {
			return err
		}
		if err := st.AppendMessages(older.ID, turn.ID, []store.Message{{Role: "user", Content: line}}); err != nil {
			return err
		}
		if err := st.AppendEvent(&store.Event{ThreadID: older.ID, TurnID: turn.ID, Kind: "user_message", Text: line}); err != nil {
			return err
		}
	}
	if err := st.IndexThread(older.ID); err != nil {
		return err
	}
	if err := st.UpdateThread(older.ID, map[string]any{"last_active_at": time.Now().Add(-time.Hour).UTC()}); err != nil {
		return err
	}
	for i := range cfg.Remote.ThreadLimit {
		if _, err := eng.CreateThread(fmt.Sprintf("Recent conversation %d", i+1), "", ""); err != nil {
			return err
		}
	}
	host.SetSearch(search.New(st, eng.Providers(), cfg, logger))
	return nil
}
