package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

var ErrReasoningEffortUnsupported = errors.New("the selected thinking level is unavailable for this model")

// ObserveModelReasoning publishes a read-only personal catalog refresh.
func (p *Pool) ObserveModelReasoning(ctx context.Context, discoveries []config.ModelReasoningDiscovery) error {
	changed, err := p.cfg.ObserveModelReasoning(ctx, discoveries)
	if changed {
		p.catalogRevision.Add(1)
	}
	return err
}

// ParseReasoningEfforts accepts the additive model capability. Malformed or
// absent metadata leaves the model's capability unknown.
func ParseReasoningEfforts(raw json.RawMessage) []string {
	var efforts []string
	if len(raw) == 0 || json.Unmarshal(raw, &efforts) != nil {
		return nil
	}
	for _, effort := range efforts {
		if effort == "" || strings.TrimSpace(effort) != effort {
			// JSON null also decodes as an empty string in a string slice.
			return nil
		}
	}
	return config.KnownReasoningEfforts(efforts)
}

func publishedReasoningEfforts(efforts []string) *[]string {
	if efforts == nil {
		return nil
	}
	copy := slices.Clone(efforts)
	return &copy
}

// ValidateReasoningEffort checks a model already resolved for the request.
// Unknown metadata preserves passthrough and the wire response checks.
func ValidateReasoningEffort(prov config.Provider, effort string) error {
	levels := prov.ModelReasoningEfforts[strings.TrimSpace(prov.Model)]
	if effort != "" && levels != nil && !slices.Contains(levels, effort) {
		return fmt.Errorf("%w (%s). Choose another thinking level or model", ErrReasoningEffortUnsupported, effort)
	}
	return nil
}

func (p *Pool) modelReasoningEffort(prov config.Provider, effort string) (string, error) {
	explicit := config.NormalizeReasoning(effort)
	if explicit != "" {
		return explicit, ValidateReasoningEffort(prov, explicit)
	}
	inherited := p.effectiveReasoningEffort("")
	if ValidateReasoningEffort(prov, inherited) != nil {
		return "", nil
	}
	return inherited, nil
}
