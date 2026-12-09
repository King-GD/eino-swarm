package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
)

func handleCatalogRefresh(ctx context.Context, eng *engine.Engine, req Request, path, sessionID string) Response {
	if eng != nil && !eng.Providers().ModelPolicy().Configurable {
		return fail(req.ID, path, sessionID, "custom_models_disabled", "model discovery is disabled by the gateway preset")
	}
	models, discoveries, err := discoverModelViews(ctx, eng)
	if err != nil {
		// Transport errors can contain the PC's endpoint and query credentials.
		return fail(req.ID, path, sessionID, "refresh_failed", "could not refresh model list")
	}
	resp := okBase(req.ID, path, sessionID)
	resp.ComposerPredictions = new(bool)
	*resp.ComposerPredictions = eng.Config().SwarmSnapshot().ComposerPredictions
	resp.Models = models
	resp.ReasoningLevels = config.ReasoningEfforts()
	// This response contains only strings, booleans and their slices.
	raw, _ := json.Marshal(resp)
	if len(raw) > maxCatalogFrame {
		return fail(req.ID, path, sessionID, "too_large", "model list does not fit one frame")
	}
	if err := eng.Providers().ObserveModelReasoning(ctx, discoveries); err != nil {
		return fail(req.ID, path, sessionID, "refresh_failed", "could not refresh model list")
	}
	return resp
}

func discoverModelViews(ctx context.Context, eng *engine.Engine) ([]ModelView, []config.ModelReasoningDiscovery, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if eng == nil || eng.Providers() == nil {
		return nil, nil, errors.New("remote: model catalog unavailable")
	}
	if eng.Providers().IsMock() {
		return modelViews(eng), nil, nil
	}
	var providers []config.Provider
	for _, p := range eng.Config().ModelsSnapshot().Providers {
		if p.Listed() && p.EndpointReady() {
			providers = append(providers, p)
		}
	}
	results := make([][]ModelView, len(providers))
	discoveries := make([]config.ModelReasoningDiscovery, len(providers))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	for i, p := range providers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cat, err := eng.Providers().Discover(ctx, p)
			if err != nil {
				cancel()
				return
			}
			discoveries[i] = config.ModelReasoningDiscovery{Before: p, Efforts: cat.ReasoningEfforts}
			for _, name := range cat.Names {
				row := ModelView{
					ProviderID: p.ID, ProviderLabel: p.GroupName(), Model: name,
					Default: name == strings.TrimSpace(p.Model), DefaultFollowsSetting: name == strings.TrimSpace(p.Model) && strings.TrimSpace(p.Model) != "",
					Ready: true,
				}
				if efforts := cat.ReasoningEfforts[name]; efforts != nil {
					row.ReasoningEfforts = &efforts
				}
				results[i] = append(results[i], row)
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	// The account's models are already the server's current answer, refreshed
	// on its own schedule, and they always lead the list.
	models := accountModelViews(eng)
	for _, r := range results {
		models = append(models, r...)
	}
	return models, discoveries, nil
}

func accountModelViews(eng *engine.Engine) []ModelView {
	var out []ModelView
	for _, info := range eng.Providers().List() {
		if info.Source != provider.SourceAccount || strings.TrimSpace(info.Model) == "" {
			continue
		}
		if !info.Ready && !(info.Default && info.DefaultFollowsSetting) {
			continue
		}
		out = append(out, ModelView{
			CatalogGroup: info.CatalogGroup,
			ProviderID:   info.ProviderID, ProviderLabel: info.ProviderLabel, Model: info.Model,
			Default: info.Default, DefaultFollowsSetting: info.DefaultFollowsSetting, Ready: info.Ready,
			ReasoningEfforts: info.ReasoningEfforts,
		})
	}
	return out
}
