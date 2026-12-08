package main

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/search"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func (f *fixture) enableHistorySearch(cfg *config.Config, logger *slog.Logger) error {
	eng := f.engine
	st := eng.Store()
	older, err := eng.CreateThread("Design decisions", "", "")
	if err != nil {
		return err
	}
	for _, line := range []string{
		strings.Repeat("An earlier discussion. ", 10_000),
		"The coral-envelope decision is recorded.",
		"The review is complete.",
	} {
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
	for i := range cfg.Remote.ThreadLimit {
		extra, err := eng.CreateThread(fmt.Sprintf("Older conversation %d", i+1), "", "")
		if err != nil {
			return err
		}
		if err := st.UpdateThread(extra.ID, map[string]any{"last_active_at": time.Now().Add(-time.Duration(i+2) * time.Hour).UTC()}); err != nil {
			return err
		}
		if err := st.IndexThread(extra.ID); err != nil {
			return err
		}
	}
	index := search.New(st, eng.Providers(), cfg, logger)
	desktop, err := server.New(server.Options{Engine: eng, Logger: logger, Mode: server.ModeDesktop})
	if err != nil {
		return err
	}
	desktop.SetSearch(index)
	f.host.SetSearch(index)
	f.mu.Lock()
	f.desktop = desktop.Handler()
	f.mu.Unlock()
	return nil
}
