package provider

import "github.com/LubyRuffy/eino-swarm/internal/config"

// Personal conversations have no Gateway source to inherit. Project the
// chosen source's defaults without ever changing the main chat binding.
func (s *AccountSource) auxiliaryDefaults() map[string]config.ModelRef {
	if s == nil || s.unavailable {
		return nil
	}
	defaults := make(map[string]config.ModelRef)
	for _, role := range []string{"translation", "title", "compact"} {
		if !s.allowsRole(role) {
			continue
		}
		enabled, declared := s.Role(role)
		if declared && !enabled {
			continue
		}
		name := s.defaults[role]
		if name == "" && enabled && (!s.negotiated || s.managed || !s.capabilities.Capabilities[role].Configurable) {
			name = role
		}
		if name == "" && !s.negotiated && role != "translation" {
			name = s.provider("").Model
		}
		if name != "" {
			defaults[role] = config.ModelRef{ProviderID: s.id, Model: name}
		}
	}
	// Prediction is a client feature backed by the conversation capability.
	if s.allowsRole("conversation") {
		if name := s.provider("").Model; name != "" {
			defaults[config.ComposerPredictionRole] = config.ModelRef{ProviderID: s.id, Model: name}
		}
	}
	return defaults
}

// A saved functional binding wins over legacy settings. A provider-only
// pin uses that provider's own model, independent of the chat binding.
func (p *Pool) legacyAuxiliaryPin(role, fallbackProvider string) (config.ModelRef, bool) {
	swarm := p.cfg.SwarmSnapshot()
	var id, name string
	if role == "title" {
		if swarm.TitleProvider == "" && swarm.TitleModel == "" {
			return config.ModelRef{}, false
		}
		id, name = swarm.ResolveTitle(p.cfg.ModelsSnapshot().Default, "")
	} else {
		if swarm.CompactProvider == "" && swarm.CompactModel == "" {
			return config.ModelRef{}, false
		}
		id, name = swarm.ResolveCompact(fallbackProvider, "")
	}
	if name == "" {
		if row, ok := p.cfg.Provider(id); ok {
			name = row.Model
		}
	}
	return config.ModelRef{ProviderID: id, Model: name}, true
}
