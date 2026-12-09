package config

import (
	"context"
	"errors"
	"maps"
	"slices"
)

// ModelReasoningDiscovery binds the observed capability to the provider
// configuration from which discovery started.
type ModelReasoningDiscovery struct {
	Before  Provider
	Efforts map[string][]string
}

// ObserveModelReasoning updates the live cache used by the engine and both
// composers. Paired discovery does not save Settings to disk.
func (c *Config) ObserveModelReasoning(ctx context.Context, discoveries []ModelReasoningDiscovery) (bool, error) {
	c.mutex().Lock()
	defer c.mutex().Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var updated []Provider
	for _, discovery := range discoveries {
		before := discovery.Before
		index := c.providerIndex(before.ID)
		if index < 0 {
			return false, errors.New("the model endpoint changed during discovery")
		}
		current := c.Models.Providers[index]
		if !current.Listed() || current.BaseURL != before.BaseURL || current.APIKey != before.APIKey || current.APIMode != before.APIMode ||
			!maps.EqualFunc(current.ModelReasoningEfforts, before.ModelReasoningEfforts, slices.Equal[[]string]) {
			return false, errors.New("the model endpoint changed during discovery")
		}
		if !maps.EqualFunc(current.ModelReasoningEfforts, discovery.Efforts, slices.Equal[[]string]) {
			if updated == nil {
				updated = slices.Clone(c.Models.Providers)
			}
			updated[index].ModelReasoningEfforts = cleanModelReasoningEfforts(discovery.Efforts)
		}
	}
	if updated == nil {
		return false, nil
	}
	c.Models.Providers = updated
	return true, nil
}
