package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/panelplugins/fofaworld"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
)

// panelProducer is one registered source. current is the panel state the call
// starts from, so a producer can merge into what the user already sees.
type panelProducer func(context.Context, json.RawMessage, json.RawMessage, config.TaskPanelConfig, *tools.Set, func(context.Context, json.RawMessage) error) (any, error)

// This registry is the only host wiring that knows the bundled producers.
// A producer receives its input, settings and a publisher; it never adds
// business fields to the publication protocol or the turn lifecycle.
func (e *Engine) panelProducerFor(id string) panelProducer {
	switch id {
	case "fofa-world-map":
		return runFOFAWorldSource
	}
	return nil
}

func runFOFAWorldSource(ctx context.Context, raw json.RawMessage, _ json.RawMessage, settings config.TaskPanelConfig, set *tools.Set, publish func(context.Context, json.RawMessage) error) (any, error) {
	var input struct {
		Query     string `json:"query"`
		MaxAssets int    `json:"max_assets,omitempty"`
	}
	if err := decodeToolArgs(string(raw), &input); err != nil {
		return nil, err
	}
	maxAssets := settings.MaxAssets
	if input.MaxAssets < 0 || input.MaxAssets > maxAssets {
		return nil, fmt.Errorf("max_assets exceeds configured source limit")
	}
	if input.MaxAssets > 0 {
		maxAssets = input.MaxAssets
	}
	return fofaworld.Run(ctx, fofaworld.Input{Query: input.Query, ClientPath: settings.FOFAClient, Workspace: set.WorkspaceDir, MaxAssets: maxAssets, BatchSize: min(settings.BatchSize, maxAssets), Concurrency: settings.Concurrency, Timeout: time.Duration(settings.TimeoutSeconds) * time.Second, FlushInterval: time.Duration(settings.FlushIntervalMS) * time.Millisecond}, publish)
}
